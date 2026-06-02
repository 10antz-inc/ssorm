package utils

import (
	"reflect"
	"sync"

	"cloud.google.com/go/spanner"
)

// fieldMeta は構造体フィールドの静的（不変）メタデータを保持します。
// リフレクションのコストを削減するため、型ごとにキャッシュされます。
type fieldMeta struct {
	tag     reflect.StructTag // 構造体タグ全体
	varName string            // Spanner カラム名（spanner タグ or フィールド名）
	varType reflect.Type      // フィールドの型
}

// fieldCache は reflect.Type をキーとして fieldMeta スライスをキャッシュする sync.Map です。
// 同一型に対するリフレクション処理を 1 回で済ませます。
var fieldCache sync.Map // map[reflect.Type][]fieldMeta

// getFieldMetas は指定された型の全フィールドメタデータを返します。
// 初回呼び出し時にメタデータを生成してキャッシュし、2 回目以降はキャッシュを返します。
func getFieldMetas(t reflect.Type) []fieldMeta {
	if v, ok := fieldCache.Load(t); ok {
		return v.([]fieldMeta)
	}
	metas := make([]fieldMeta, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name := f.Tag.Get(SpannerKey)
		if name == "" {
			name = f.Name
		}
		metas[i] = fieldMeta{tag: f.Tag, varName: name, varType: f.Type}
	}
	fieldCache.Store(t, metas)
	return metas
}

// GetTableName はモデルからテーブル名を取得します。
// 対応する型:
//   - string: そのまま返す
//   - *Struct: 構造体名を返す
//   - &[]Struct / &[]*Struct: 要素の構造体名を返す
//   - Struct: 構造体名を返す
func GetTableName(model interface{}) string {
	results := reflect.Indirect(reflect.ValueOf(model))

	if reflect.TypeOf(model).Kind() == reflect.String {
		return model.(string)
	}

	if kind := results.Kind(); kind == reflect.Slice {
		resultType := results.Type().Elem()
		if resultType.Kind() == reflect.Ptr {
			resultType = resultType.Elem()
			elem := reflect.New(resultType).Interface()
			return reflect.TypeOf(elem).Elem().Name()
		}
		return resultType.Name()
	}

	if reflect.TypeOf(model).Kind() == reflect.Ptr {
		modelType := reflect.TypeOf(model)
		modelValue := reflect.New(modelType.Elem()).Interface()
		return reflect.TypeOf(modelValue).Elem().Name()
	}

	return results.Type().Name()
}

// GetDeleteColumnName はモデルから ssorm_key:"delete_time" のカラム名を取得します。
// ソフトデリート条件の自動付与に使用されます。
// 対応する型: Struct, *Struct, &[]Struct, &[]*Struct
// 該当フィールドがない場合は空文字を返します。
func GetDeleteColumnName(model interface{}) string {
	results := reflect.Indirect(reflect.ValueOf(model))
	if kind := results.Kind(); kind == reflect.Slice {
		resultType := results.Type().Elem()
		if resultType.Kind() == reflect.Ptr {
			resultType = resultType.Elem()
		}
		elem := reflect.New(resultType).Interface()
		e := reflect.Indirect(reflect.ValueOf(elem))
		for i := 0; i < e.NumField(); i++ {
			tag, varName, _, _ := ReflectValues(e, i)
			if tag.Get(SsormTagKey) == SsormTagDeleteTime {
				return varName
			}
		}
		return ""
	}

	if reflect.TypeOf(model).Kind() == reflect.Ptr {
		modelType := reflect.TypeOf(model)
		modelValue := reflect.New(modelType.Elem()).Interface()
		e := reflect.Indirect(reflect.ValueOf(modelValue))
		for i := 0; i < e.NumField(); i++ {
			tag, varName, _, _ := ReflectValues(e, i)
			if tag.Get(SsormTagKey) == SsormTagDeleteTime {
				return varName
			}
		}
	}

	if reflect.TypeOf(model).Kind() == reflect.Struct {
		e := reflect.Indirect(reflect.ValueOf(model))
		for i := 0; i < e.NumField(); i++ {
			tag, varName, _, _ := ReflectValues(e, i)
			if tag.Get(SsormTagKey) == SsormTagDeleteTime {
				return varName
			}
		}
	}

	return ""
}

// ArrayContains は文字列スライス内に指定文字列が含まれるかを判定します。
// UpdateColumns / UpdateOmit でカラムの包含・除外判定に使用されます。
func ArrayContains(arr []string, str string) bool {
	for _, v := range arr {
		if v == str {
			return true
		}
	}
	return false
}

// ReflectValues は構造体の i 番目のフィールドから以下を返します:
//   - tag: 構造体タグ
//   - varName: Spanner カラム名（spanner タグがあればその値、なければフィールド名）
//   - varValue: フィールドの値（interface{} 型）
//   - varType: フィールドの型
//
// 内部的に fieldMeta キャッシュを使用するため、リフレクションコストは初回のみです。
func ReflectValues(reflectValue reflect.Value, i int) (reflect.StructTag, string, interface{}, reflect.Type) {
	m := getFieldMetas(reflectValue.Type())[i]
	return m.tag, m.varName, reflectValue.Field(i).Interface(), m.varType
}

// IsNullable は値が Spanner の Null 型（NullInt64, NullString 等）であるかを判定します。
// ポインタ型（*NullInt64 等）にも対応しています。
func IsNullable(value interface{}) bool {
	switch value.(type) {
	case spanner.NullInt64, spanner.NullFloat64, spanner.NullString, spanner.NullDate, spanner.NullTime, spanner.NullRow,
		*spanner.NullInt64, *spanner.NullFloat64, *spanner.NullString, *spanner.NullDate, *spanner.NullTime, *spanner.NullRow:
		return true
	}
	return false
}

// IsValid は Spanner Null 型の Valid フィールドを確認し、値が有効かを返します。
// nil または非 Null 型の場合は false を返します。
func IsValid(value interface{}) bool {
	if value == nil {
		return false
	}
	switch value.(type) {
	case spanner.NullInt64:
		return value.(spanner.NullInt64).Valid
	case *spanner.NullInt64:
		return value.(*spanner.NullInt64).Valid
	case spanner.NullFloat64:
		return value.(spanner.NullFloat64).Valid
	case *spanner.NullFloat64:
		return value.(*spanner.NullFloat64).Valid
	case spanner.NullString:
		return value.(spanner.NullString).Valid
	case *spanner.NullString:
		return value.(*spanner.NullString).Valid
	case spanner.NullDate:
		return value.(spanner.NullDate).Valid
	case *spanner.NullDate:
		return value.(*spanner.NullDate).Valid
	case spanner.NullTime:
		return value.(spanner.NullTime).Valid
	case *spanner.NullTime:
		return value.(*spanner.NullTime).Valid
	case spanner.NullRow:
		return value.(spanner.NullRow).Valid
	case *spanner.NullRow:
		return value.(*spanner.NullRow).Valid
	}
	return false
}
