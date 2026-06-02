package ssorm

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"cloud.google.com/go/spanner"
	"github.com/10antz-inc/ssorm/v2/utils"
)

// Builder は Spanner 向け SQL クエリを動的に構築するビルダーです。
// Model() または SoftDeleteModel() を経由して生成されます。
type Builder struct {
	query           string
	limit           int64
	whereConditions map[string]interface{}
	selects         []string
	orders          string
	offset          int64
	tableName       string
	model           interface{}
	subBuilder      *SubBuilder
	refresh         bool
	softDelete      bool
	params          map[string]interface{}
	queryOptions    *spanner.QueryOptions
}

// SubBuilder は ARRAY 副問い合わせ（サブクエリ）情報を保持します。
type SubBuilder struct {
	subModels  []interface{}
	conditions []map[string]interface{}
}

// addSub はサブクエリ対象のモデルと WHERE 条件を追加します。
func (builder *Builder) addSub(model interface{}, query interface{}, values interface{}) {
	builder.subBuilder.subModels = append(builder.subBuilder.subModels, model)
	condition := map[string]interface{}{"query": query, "args": values}
	builder.subBuilder.conditions = append(builder.subBuilder.conditions, condition)
}

// setSelects は SELECT 対象のカラムリストを設定します。
func (builder *Builder) setSelects(query []string) {
	builder.selects = query
}

// setOffset は OFFSET 値を設定します。
func (builder *Builder) setOffset(offset int64) {
	builder.offset = offset
}

// setOrder は ORDER BY 句を設定します。
func (builder *Builder) setOrder(order string) {
	builder.orders = order
}

// setWhere は WHERE 条件を設定します。
// 複数回呼び出すと AND で結合されます（チェーン対応）。
func (builder *Builder) setWhere(query interface{}, values interface{}) {
	args := values.([]interface{})
	if len(builder.whereConditions) == 0 {
		builder.whereConditions = map[string]interface{}{"query": query, "args": args}
		return
	}
	// 既存条件に AND で結合
	existingQuery := builder.whereConditions["query"].(string)
	existingArgs := builder.whereConditions["args"].([]interface{})
	builder.whereConditions["query"] = fmt.Sprintf("%s AND %s", existingQuery, query)
	builder.whereConditions["args"] = append(existingArgs, args...)
}

// buildLimit は LIMIT 句をクエリに追加します。
func (builder *Builder) buildLimit() {
	if builder.limit > 0 {
		builder.query = fmt.Sprintf("%s %s %d", builder.query, "LIMIT", builder.limit)
	}
}

// buildOrders は ORDER BY 句をクエリに追加します。
func (builder *Builder) buildOrders() {
	if builder.orders != "" {
		builder.query = fmt.Sprintf("%s %s %s", builder.query, "ORDER BY", builder.orders)
	}
}

// buildOffset は OFFSET 句をクエリに追加します。
func (builder *Builder) buildOffset() {
	if builder.offset > 0 {
		builder.query = fmt.Sprintf("%s %s %d", builder.query, "OFFSET", builder.offset)
	}
}

// buildWhereCondition は WHERE 句の文字列を構築します。
// softDelete が有効な場合、DeleteTime IS NULL 条件を自動付与します。
// ? プレースホルダーは Spanner 名前付きパラメータ (@where_X) に変換されます。
// スライス型の引数は UNNEST() でラップされます。
func (builder *Builder) buildWhereCondition(conditions map[string]interface{}, prefix string) string {
	var deleteColumn string
	if len(conditions) == 0 {
		if !builder.softDelete {
			return ""
		}
	}
	if builder.softDelete {
		deleteColumn = utils.GetDeleteColumnName(builder.model)
		if deleteColumn != "" {
			if len(conditions) == 0 {
				conditions = map[string]interface{}{}
				conditions["query"] = fmt.Sprintf("%s IS NULL", deleteColumn)
				conditions["args"] = []interface{}(nil)
			} else {
				if conditions["query"] == "" {
					conditions["query"] = fmt.Sprintf("%s IS NULL", deleteColumn)
				} else {
					conditions["query"] = fmt.Sprintf("%s AND %s IS NULL", conditions["query"], deleteColumn)
				}

			}
		}
	}
	clause := conditions
	query := clause["query"].(string)
	args := clause["args"].([]interface{})

	buff := bytes.NewBuffer(nil)
	i := 0

	for _, s := range query {
		if s == '?' {
			id := fmt.Sprintf("@where_%s%d", prefix, i)
			if reflect.ValueOf(args[i]).Kind() == reflect.Slice {
				buff.WriteString(fmt.Sprintf("UNNEST(%s)", id))
			} else {
				buff.WriteString(id)
			}
			builder.params[fmt.Sprintf("where_%s%d", prefix, i)] = args[i]
			i++
		} else {
			buff.WriteRune(s)
		}
	}
	return buff.String()
}

// buildCondition は WHERE / ORDER BY / LIMIT / OFFSET 句をクエリに結合します。
func (builder *Builder) buildCondition() {
	condition := builder.buildWhereCondition(builder.whereConditions, "")
	if condition != "" {
		builder.query = fmt.Sprintf("%s WHERE %s", builder.query, condition)
	}
	builder.buildOrders()
	builder.buildLimit()
	builder.buildOffset()
}

// selectQuery は SELECT クエリ文字列を組み立てて返します。
func (builder *Builder) selectQuery() string {
	builder.buildSelectQuery()
	builder.buildCondition()
	return builder.query
}

// buildSelectQuery は SELECT 句を生成します。selects が nil の場合は SELECT * になります。
func (builder *Builder) buildSelectQuery() {
	if builder.selects != nil {
		selectQuery := strings.Join(builder.selects, ",")
		builder.query = fmt.Sprintf("SELECT %s FROM %s", selectQuery, builder.tableName)
	} else {
		builder.query = fmt.Sprintf("SELECT * FROM %s", builder.tableName)
	}
}

// buildSubQuery は ARRAY サブクエリを含む SELECT クエリ文字列を返します。
func (builder *Builder) buildSubQuery() string {
	if builder.selects != nil {
		selectQuery := strings.Join(builder.selects, ",")
		builder.query = fmt.Sprintf("SELECT %s", selectQuery)
	} else {
		builder.query = "SELECT *"
	}

	var subQueries []string
	index := 0
	for i, v := range builder.subBuilder.subModels {
		tableName := utils.GetTableName(v)
		query := fmt.Sprintf("SELECT AS STRUCT * FROM %s", tableName)
		if builder.subBuilder.conditions[i] != nil {
			condition := builder.buildWhereCondition(builder.subBuilder.conditions[i], fmt.Sprintf("sub_%d_", index))

			if condition != "" {
				query = fmt.Sprintf("%s WHERE %s", query, condition)
			}
			index++
		}
		query = fmt.Sprintf("ARRAY ( %s ) as %s", query, tableName)
		subQueries = append(subQueries, query)

	}
	builder.query = fmt.Sprintf("%s, %s FROM %s", builder.query, strings.Join(subQueries, ","), builder.tableName)

	builder.buildCondition()

	return builder.query
}

// buildInsertModelQuery は INSERT INTO ... VALUES ... クエリを生成します。
// ssorm_key:"create_time" / "update_time" フィールドには CURRENT_TIMESTAMP() が自動設定されます。
// ssorm_key:"delete_time" フィールドは INSERT 対象外です。
// モデルがスライスの場合は一括 INSERT クエリになります。
func (builder *Builder) buildInsertModelQuery() (string, error) {
	var (
		values []string
		cols   []string
		ret    []interface{}
	)

	builder.query = fmt.Sprintf("INSERT INTO %s", builder.tableName)

	s := reflect.Indirect(reflect.ValueOf(builder.model))
	if s.Kind() != reflect.Slice {
		ret = make([]interface{}, 1)
		ret[0] = s.Interface()
	} else {
		ret = make([]interface{}, s.Len())
		for i := 0; i < s.Len(); i++ {
			ret[i] = s.Index(i).Interface()
		}
	}

	for j := 0; j < len(ret); j++ {
		var (
			vals []string
		)
		e := reflect.Indirect(reflect.ValueOf(ret[j]))
		for i := 0; i < e.NumField(); i++ {
			addColumn := true
			isSpannerValue := false
			tag, varName, varValue, _ := utils.ReflectValues(e, i)

			if tag.Get(utils.SsormTagKey) == utils.SsormTagIgnoreWrite {
				continue
			}

			if utils.IsNullable(varValue) && !utils.IsValid(varValue) && tag.Get(utils.SsormTagKey) != utils.SsormTagNullableWrite {
				addColumn = false
			}

			switch tag.Get(utils.SsormTagKey) {
			case utils.SsormTagCreateTime:
				isSpannerValue = true
				varValue = "CURRENT_TIMESTAMP()"
			case utils.SsormTagUpdateTime:
				isSpannerValue = true
				varValue = "CURRENT_TIMESTAMP()"
			case utils.SsormTagDeleteTime:
				addColumn = false
			}

			if addColumn {
				if !isSpannerValue {
					vals = append(vals, fmt.Sprintf("@%s_%d", varName, j))
					builder.params[fmt.Sprintf("%s_%d", varName, j)] = varValue

				} else {
					vals = append(vals, varValue.(string))
				}
				if j == 0 {
					cols = append(cols, varName)
				}
			}

		}

		values = append(values, fmt.Sprintf("(%s)", strings.Join(vals, ", ")))
	}

	builder.query = fmt.Sprintf("%s (%s) VALUES %s", builder.query, strings.Join(cols, ", "), strings.Join(values, ", "))
	if builder.refresh {
		builder.query += " THEN RETURN *"
	}

	return builder.query, nil
}

// buildUpdateModelQuery は primary キーを条件にした UPDATE ... SET クエリを生成します。
// ssorm_key:"update_time" フィールドには CURRENT_TIMESTAMP() が自動設定されます。
// Nullable 型で Valid=false のフィールドは ssorm_key:"nullable_write" の場合のみ null として更新されます。
func (builder *Builder) buildUpdateModelQuery() (string, error) {
	builder.query = fmt.Sprintf("UPDATE %s SET", builder.tableName)
	e := reflect.Indirect(reflect.ValueOf(builder.model))

	var (
		conditions []string
		updateData []string
	)

	for i := 0; i < e.NumField(); i++ {
		tag, varName, varValue, _ := utils.ReflectValues(e, i)

		if tag.Get(utils.SsormTagKey) == utils.SsormTagIgnoreWrite {
			continue
		}

		if utils.IsNullable(varValue) && !utils.IsValid(varValue) {
			if tag.Get(utils.SsormTagKey) == utils.SsormTagNullableWrite {
				updateData = append(updateData, fmt.Sprintf("%s=null", varName))
			}
			continue
		}

		switch tag.Get(utils.SsormTagKey) {
		case utils.SsormTagPrimary:
			conditions = append(conditions, fmt.Sprintf("%s=@%s", varName, varName))
			builder.params[varName] = varValue
		case utils.SsormTagUpdateTime:
			updateData = append(updateData, fmt.Sprintf("%s=CURRENT_TIMESTAMP()", varName))
		case utils.SsormTagCreateTime:
		case utils.SsormTagDeleteTime:
		default:
			updateData = append(updateData, fmt.Sprintf("%s=@%s", varName, varName))
			builder.params[varName] = varValue
		}
	}

	if builder.softDelete {
		deleteColumn := utils.GetDeleteColumnName(builder.model)
		if deleteColumn != "" {
			conditions = append(conditions, fmt.Sprintf("%s IS NULL", deleteColumn))
		}
	}
	if len(conditions) == 0 {
		return "", errors.New("no primary key set")
	}
	builder.query = fmt.Sprintf("%s %s", builder.query, strings.Join(updateData, ","))
	builder.query = fmt.Sprintf("%s WHERE %s", builder.query, strings.Join(conditions, " AND "))
	if builder.refresh {
		builder.query += " THEN RETURN *"
	}

	return builder.query, nil
}

// buildUpdateColumnQuery は指定カラムのみ更新する UPDATE クエリを生成します。
// isOmit=true の場合は in に含まれるカラムを除外して更新します（UpdateOmit 用）。
// isOmit=false の場合は in に含まれるカラムのみ更新します（UpdateColumns 用）。
func (builder *Builder) buildUpdateColumnQuery(in []string, isOmit bool) (string, error) {
	builder.query = fmt.Sprintf("UPDATE %s SET", builder.tableName)
	e := reflect.Indirect(reflect.ValueOf(builder.model))

	var (
		conditions []string
		updateData []string
		addColumn  bool
	)

	for i := 0; i < e.NumField(); i++ {
		tag, varName, varValue, _ := utils.ReflectValues(e, i)
		if tag.Get(utils.SsormTagKey) == utils.SsormTagIgnoreWrite {
			continue
		}

		switch tag.Get(utils.SsormTagKey) {
		case utils.SsormTagPrimary:
			conditions = append(conditions, fmt.Sprintf("%s=@%s", varName, varName))
			builder.params[varName] = varValue
		case utils.SsormTagCreateTime:
		case utils.SsormTagDeleteTime:
		case utils.SsormTagUpdateTime:
			updateData = append(updateData, fmt.Sprintf("%s=CURRENT_TIMESTAMP()", varName))
		default:
			if isOmit {
				addColumn = !utils.ArrayContains(in, varName)
			} else {
				addColumn = utils.ArrayContains(in, varName)
			}
			if addColumn {
				updateData = append(updateData, fmt.Sprintf("%s=@%s", varName, varName))
				builder.params[varName] = varValue
			}
		}

	}
	if builder.softDelete {
		deleteColumn := utils.GetDeleteColumnName(builder.model)
		if deleteColumn != "" {
			conditions = append(conditions, fmt.Sprintf("%s IS NULL", deleteColumn))
		}
	}
	if len(conditions) == 0 {
		return "", errors.New("no primary key set")
	}
	builder.query = fmt.Sprintf("%s %s", builder.query, strings.Join(updateData, ","))
	builder.query = fmt.Sprintf("%s WHERE %s", builder.query, strings.Join(conditions, " AND "))
	if builder.refresh {
		builder.query += " THEN RETURN *"
	}

	return builder.query, nil
}

// buildUpdateParamsQuery は WHERE 条件と任意パラメータマップによる UPDATE クエリを生成します。
func (builder *Builder) buildUpdateParamsQuery(in map[string]interface{}) (string, error) {
	if len(builder.whereConditions) == 0 {
		return "", errors.New("no update condition set")
	}
	builder.query = fmt.Sprintf("UPDATE %s SET", builder.tableName)

	var (
		updateData []string
	)

	for k, v := range in {
		updateData = append(updateData, fmt.Sprintf("%s=@%s", k, k))
		builder.params[k] = v
	}

	e := reflect.Indirect(reflect.ValueOf(builder.model))
	for i := 0; i < e.NumField(); i++ {
		tag, varName, _, _ := utils.ReflectValues(e, i)

		switch tag.Get(utils.SsormTagKey) {
		case utils.SsormTagUpdateTime:
			updateData = append(updateData, fmt.Sprintf("%s=CURRENT_TIMESTAMP()", varName))
		}
	}
	builder.query = fmt.Sprintf("%s %s", builder.query, strings.Join(updateData, ","))
	condition := builder.buildWhereCondition(builder.whereConditions, "")
	if condition != "" {
		builder.query = fmt.Sprintf("%s WHERE %s", builder.query, condition)
	}
	if builder.refresh {
		builder.query += " THEN RETURN *"
	}

	return builder.query, nil
}

// buildDeleteModelQuery は primary キーを条件にした DELETE FROM クエリを生成します。
func (builder *Builder) buildDeleteModelQuery() (string, error) {
	builder.query = fmt.Sprintf("DELETE FROM %s WHERE", builder.tableName)
	e := reflect.Indirect(reflect.ValueOf(builder.model))
	var replacement []string
	for i := 0; i < e.NumField(); i++ {
		tag, varName, varValue, _ := utils.ReflectValues(e, i)

		if tag.Get(utils.SsormTagKey) == utils.SsormTagPrimary {
			replacement = append(replacement, fmt.Sprintf("%s=@%s", varName, varName))
			builder.params[varName] = varValue
		}
	}
	if len(replacement) == 0 {
		return "", errors.New("no primary key set")
	}
	builder.query = fmt.Sprintf("%s %s", builder.query, strings.Join(replacement, " AND "))

	return builder.query, nil
}

// buildDeleteWhereQuery は WHERE 条件指定の DELETE FROM クエリを生成します。
func (builder *Builder) buildDeleteWhereQuery() (string, error) {
	if len(builder.whereConditions) == 0 {
		return "", errors.New("no delete condition set")
	}
	builder.query = fmt.Sprintf("DELETE FROM %s", builder.tableName)

	condition := builder.buildWhereCondition(builder.whereConditions, "")
	if condition != "" {
		builder.query = fmt.Sprintf("%s WHERE %s", builder.query, condition)
	}

	return builder.query, nil
}

// buildSoftDeleteModelQuery は primary キーを条件にしたソフトデリート UPDATE クエリを生成します。
// ssorm_key:"delete_time" および "update_time" フィールドに CURRENT_TIMESTAMP() をセットします。
func (builder *Builder) buildSoftDeleteModelQuery() (string, error) {
	builder.query = fmt.Sprintf("UPDATE %s SET", builder.tableName)
	e := reflect.Indirect(reflect.ValueOf(builder.model))

	var (
		conditions []string
		updateData []string
	)

	for i := 0; i < e.NumField(); i++ {
		tag, varName, varValue, _ := utils.ReflectValues(e, i)
		switch tag.Get(utils.SsormTagKey) {
		case utils.SsormTagPrimary:
			conditions = append(conditions, fmt.Sprintf("%s=@%s", varName, varName))
			builder.params[varName] = varValue
		case utils.SsormTagUpdateTime:
			updateData = append(updateData, fmt.Sprintf("%s=CURRENT_TIMESTAMP()", varName))
		case utils.SsormTagCreateTime:
		case utils.SsormTagDeleteTime:
			updateData = append(updateData, fmt.Sprintf("%s=CURRENT_TIMESTAMP()", varName))
		}

	}
	if len(conditions) == 0 {
		return "", errors.New("no primary key set")
	}
	builder.query = fmt.Sprintf("%s %s", builder.query, strings.Join(updateData, ","))
	builder.query = fmt.Sprintf("%s WHERE %s", builder.query, strings.Join(conditions, " AND "))
	if builder.refresh {
		builder.query += " THEN RETURN *"
	}

	return builder.query, nil
}

// buildSoftDeleteWhereQuery は WHERE 条件指定のソフトデリート UPDATE クエリを生成します。
func (builder *Builder) buildSoftDeleteWhereQuery() (string, error) {
	if len(builder.whereConditions) == 0 {
		return "", errors.New("no delete condition set")
	}
	builder.query = fmt.Sprintf("UPDATE %s SET", builder.tableName)

	var (
		updateData []string
	)

	e := reflect.Indirect(reflect.ValueOf(builder.model))
	for i := 0; i < e.NumField(); i++ {
		tag, varName, _, _ := utils.ReflectValues(e, i)
		switch tag.Get(utils.SsormTagKey) {
		case utils.SsormTagUpdateTime:
			updateData = append(updateData, fmt.Sprintf("%s=CURRENT_TIMESTAMP()", varName))
		case utils.SsormTagDeleteTime:
			updateData = append(updateData, fmt.Sprintf("%s=CURRENT_TIMESTAMP()", varName))
		}
	}
	builder.query = fmt.Sprintf("%s %s", builder.query, strings.Join(updateData, ","))
	condition := builder.buildWhereCondition(builder.whereConditions, "")
	if condition != "" {
		builder.query = fmt.Sprintf("%s WHERE %s", builder.query, condition)
	}
	if builder.refresh {
		builder.query += " THEN RETURN *"
	}

	return builder.query, nil
}

