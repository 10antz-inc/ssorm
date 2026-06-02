package ssorm

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"

	"github.com/10antz-inc/ssorm/v2/instrumentation/ssormotel"
	"github.com/10antz-inc/ssorm/v2/logger"
	"github.com/10antz-inc/ssorm/v2/utils"

	"cloud.google.com/go/spanner"
	"google.golang.org/api/iterator"
)

// atomicTracing / atomicLogger はデータレースを防ぐため sync/atomic で保護されたグローバル変数です。
// UseTrace() / LoggerConfig() で実行時に差し替え可能です。
var (
	atomicTracing atomic.Value // stores ssormotel.Tracing
	atomicLogger  atomic.Value // stores *logger.Logger
)

func init() {
	atomicLogger.Store(logger.NewLogger())
}

// UseTrace は OpenTelemetry トレーシングを有効化します。
// opts でトレーサー・属性・DB ステートメント出力などを設定できます。
func UseTrace(opts ...ssormotel.Option) {
	atomicTracing.Store(ssormotel.NewTracing(opts...))
}

// LoggerConfig は SSORM のロガー設定を更新します。
func LoggerConfig(opts ...logger.Option) {
	atomicLogger.Store(logger.NewLogger(opts...))
}

// getTracing は atomic.Value から Tracing インターフェースを取得します。
// UseTrace() が呼ばれていない場合は nil を返します。
func getTracing() ssormotel.Tracing {
	v := atomicTracing.Load()
	if v == nil {
		return nil
	}
	return v.(ssormotel.Tracing)
}

// getLogger は atomic.Value から Logger を取得します。
func getLogger() *logger.Logger {
	return atomicLogger.Load().(*logger.Logger)
}

// Option は DB インスタンスの設定関数型です。
type Option func(*DB)

// DB は SSORM のクエリ実行コンテキストです。
// Model() または SoftDeleteModel() から生成します。
type DB struct {
	builder *Builder
}

// Model はモデルを元に DB インスタンスを生成します。ソフトデリートは無効です。
func Model(model interface{}, opts ...Option) *DB {
	db := &DB{}
	db.builder = &Builder{
		subBuilder: &SubBuilder{},
		model:      model,
		tableName:  utils.GetTableName(model),
		params:     make(map[string]interface{}),
		softDelete: false,
	}
	return db
}

// SoftDeleteModel はソフトデリートを有効にして DB インスタンスを生成します。
// ssorm_key:"delete_time" フィールドを持つモデルに使用します。
func SoftDeleteModel(model interface{}, opts ...Option) *DB {
	db := &DB{}
	db.builder = &Builder{
		subBuilder: &SubBuilder{},
		model:      model,
		tableName:  utils.GetTableName(model),
		softDelete: true,
		params:     make(map[string]interface{}),
	}
	return db
}

// QueryOptions は Spanner のクエリオプションを設定します。
func (db *DB) QueryOptions(opt *spanner.QueryOptions) *DB {
	db.builder.queryOptions = opt
	return db
}

// ToRefresh は INSERT/UPDATE 後に THEN RETURN * を付与し、
// 生成カラム（Generated Column）を含む最新値をモデルに反映します。
func (db *DB) ToRefresh() *DB {
	db.builder.refresh = true
	return db
}

// TableName はテーブル名を明示的に上書き設定します。
func (db *DB) TableName(tableName string) *DB {
	db.builder.tableName = tableName
	return db
}

// AddSub は ARRAY 副問い合わせ（サブクエリ）のモデルと WHERE 条件を追加します。
func (db *DB) AddSub(model interface{}, query interface{}, values ...interface{}) *DB {
	db.builder.addSub(model, query, values)
	return db
}

// Select は SELECT 対象カラムを指定します。未指定の場合は SELECT * になります。
func (db *DB) Select(query []string) *DB {
	db.builder.setSelects(query)
	return db
}

// Offset は OFFSET 値を設定します。
func (db *DB) Offset(offset int64) *DB {
	db.builder.setOffset(offset)
	return db
}

// Order は ORDER BY 句を設定します。
func (db *DB) Order(order string) *DB {
	db.builder.setOrder(order)
	return db
}

// Where は WHERE 条件を設定します。? は Spanner 名前付きパラメータに変換されます。
// 複数回呼び出すと AND で結合されます（チェーン対応）。
func (db *DB) Where(query interface{}, values ...interface{}) *DB {
	db.builder.setWhere(query, values)
	return db
}

// Limit は LIMIT 値を設定します。
func (db *DB) Limit(limit int64) *DB {
	db.builder.limit = limit
	return db
}

// Find は条件に一致するレコードをすべて取得し、model スライスに結果を格納します。
func (db *DB) Find(ctx context.Context, spannerTransaction interface{}) error {
	cmd := db.find(ctx, spannerTransaction)
	if t := getTracing(); t != nil {
		return t.StartForRead(ctx, "ssorm.Find", "", cmd)
	}

	return cmd(ctx)
}

// First は条件に一致する最初の 1 件を取得し、model に結果を格納します。
func (db *DB) First(ctx context.Context, spannerTransaction interface{}) error {
	cmd := db.first(ctx, spannerTransaction)
	if t := getTracing(); t != nil {
		return t.StartForRead(ctx, "ssorm.First", "", cmd)
	}

	return cmd(ctx)
}

// Count は条件に一致するレコード数を cnt に格納します。
func (db *DB) Count(ctx context.Context, spannerTransaction interface{}, cnt interface{}) error {
	cmd := db.count(ctx, spannerTransaction, cnt)
	if t := getTracing(); t != nil {
		return t.StartForRead(ctx, "ssorm.Count", "", cmd)
	}

	return cmd(ctx)
}

// Insert はモデルの内容で INSERT を実行します。影響行数を返します。
func (db *DB) Insert(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction) (int64, error) {
	cmd := db.insert(ctx, spannerTransaction)
	if t := getTracing(); t != nil {
		return t.StartForWrite(ctx, "ssorm.Insert", "", cmd)
	}

	return cmd(ctx)
}

// Update は primary キーを条件にモデルの内容で UPDATE を実行します。
func (db *DB) Update(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction) (int64, error) {
	cmd := db.update(ctx, spannerTransaction)
	if t := getTracing(); t != nil {
		return t.StartForWrite(ctx, "ssorm.Update", "", cmd)
	}

	return cmd(ctx)
}

// UpdateColumns は in で指定したカラムのみ UPDATE します。
func (db *DB) UpdateColumns(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, in []string) (int64, error) {
	cmd := db.updateColumns(ctx, spannerTransaction, in)
	if t := getTracing(); t != nil {
		return t.StartForWrite(ctx, "ssorm.UpdateColumns", "", cmd)
	}

	return cmd(ctx)
}

// UpdateOmit は in で指定したカラムを除外して UPDATE します。
func (db *DB) UpdateOmit(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, in []string) (int64, error) {
	cmd := db.updateOmit(ctx, spannerTransaction, in)
	if t := getTracing(); t != nil {
		return t.StartForWrite(ctx, "ssorm.UpdateOmit", "", cmd)
	}

	return cmd(ctx)
}

// UpdateParams は任意のパラメータマップと WHERE 条件で UPDATE します。
func (db *DB) UpdateParams(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, in map[string]interface{}) (int64, error) {
	cmd := db.updateParams(ctx, spannerTransaction, in)
	if t := getTracing(); t != nil {
		return t.StartForWrite(ctx, "ssorm.UpdateParams", "", cmd)
	}

	return cmd(ctx)
}

// DeleteModel は primary キーを条件に DELETE（ソフトデリート有効時は UPDATE）を実行します。
func (db *DB) DeleteModel(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction) (int64, error) {
	cmd := db.deleteModel(ctx, spannerTransaction)
	if t := getTracing(); t != nil {
		return t.StartForWrite(ctx, "ssorm.DeleteModel", "", cmd)
	}

	return cmd(ctx)
}

// DeleteWhere は WHERE 条件で DELETE（ソフトデリート有効時は UPDATE）を実行します。
func (db *DB) DeleteWhere(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction) (int64, error) {
	cmd := db.deleteWhere(ctx, spannerTransaction)
	if t := getTracing(); t != nil {
		return t.StartForWrite(ctx, "ssorm.DeleteWhere", "", cmd)
	}

	return cmd(ctx)
}

// SimpleQueryRead は SQL とパラメータを直接指定して SELECT を実行します。
func SimpleQueryRead(ctx context.Context, spannerTransaction interface{}, query string, params map[string]interface{}, result interface{}) error {
	return SimpleQueryReadWithOptions(ctx, spannerTransaction, query, params, result, nil)
}

// SimpleQueryReadWithOptions は QueryOptions を指定できる SimpleQueryRead です。
func SimpleQueryReadWithOptions(ctx context.Context, spannerTransaction interface{}, query string, params map[string]interface{}, result interface{}, queryOpts *spanner.QueryOptions) error {
	cmd := simpleQueryRead(ctx, spannerTransaction, query, params, result, queryOpts)
	if t := getTracing(); t != nil {
		return t.StartForRead(ctx, "ssorm.SimpleQueryRead", fmt.Sprintf("%s, params: %+v", query, params), cmd)
	}

	return cmd(ctx)
}

// SimpleQueryWrite は SQL とパラメータを直接指定して DML（INSERT/UPDATE/DELETE）を実行します。
func SimpleQueryWrite(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, query string, params map[string]interface{}) (int64, error) {
	return SimpleQueryWriteWithOptions(ctx, spannerTransaction, query, params, nil)
}

// SimpleQueryWriteWithOptions は QueryOptions を指定できる SimpleQueryWrite です。
func SimpleQueryWriteWithOptions(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, query string, params map[string]interface{}, queryOpts *spanner.QueryOptions) (int64, error) {
	cmd := simpleQueryWrite(ctx, spannerTransaction, query, params, queryOpts)
	if t := getTracing(); t != nil {
		return t.StartForWrite(ctx, "ssorm.SimpleQueryWrite", fmt.Sprintf("%s, params: %+v", query, params), cmd)
	}

	return cmd(ctx)
}

func (db *DB) find(ctx context.Context, spannerTransaction interface{}) func(context.Context) error {
	return func(ctx context.Context) error {
		var query string
		if db.builder.subBuilder.subModels != nil {
			query = db.builder.buildSubQuery()
		} else {
			query = db.builder.selectQuery()
		}

		return simpleQueryRead(ctx, spannerTransaction, query, db.builder.params, db.builder.model, db.builder.queryOptions)(ctx)
	}
}

func (db *DB) first(ctx context.Context, spannerTransaction interface{}) func(context.Context) error {
	return func(ctx context.Context) error {
		db.builder.limit = 1
		var query string
		if db.builder.subBuilder.subModels != nil {
			query = db.builder.buildSubQuery()
		} else {
			query = db.builder.selectQuery()
		}

		return simpleQueryRead(ctx, spannerTransaction, query, db.builder.params, db.builder.model, db.builder.queryOptions)(ctx)
	}
}

func (db *DB) count(ctx context.Context, spannerTransaction interface{}, cnt interface{}) func(context.Context) error {
	return func(ctx context.Context) error {
		var (
			err  error
			iter *spanner.RowIterator
			row  *spanner.Row
		)
		if db.builder.tableName == "" {
			return errors.New("undefined table name: please set ssorm.Model(&struct{})")
		}
		query := db.Select([]string{"COUNT(1) AS CNT"}).builder.selectQuery()

		stmt := spanner.Statement{SQL: query, Params: db.builder.params}

		getLogger().ReadLog(ctx, "Select Query: %s Param: %+v", stmt.SQL, db.builder.params)

		rot, readOnly := spannerTransaction.(*spanner.ReadOnlyTransaction)
		rwt, readWrite := spannerTransaction.(*spanner.ReadWriteTransaction)
		if readOnly {
			iter = rot.Query(ctx, stmt)
		} else if readWrite {
			iter = rwt.Query(ctx, stmt)
		} else {
			return errors.New("unsupported transaction type")
		}

		defer iter.Stop()
		row, err = iter.Next()
		if errors.Is(err, iterator.Done) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := row.ColumnByName("CNT", cnt); err != nil {
			getLogger().ErrorLog(ctx, err, "")
			return err
		}

		return nil
	}
}

func (db *DB) insert(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		query, err := db.builder.buildInsertModelQuery()
		if err != nil {
			return 0, err
		}
		return execQueryWriter(ctx, spannerTransaction, query, db.builder)
	}
}

func (db *DB) update(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		query, err := db.builder.buildUpdateModelQuery()
		if err != nil {
			return 0, err
		}
		return execQueryWriter(ctx, spannerTransaction, query, db.builder)
	}
}

func (db *DB) updateColumns(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, in []string) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		query, err := db.builder.buildUpdateColumnQuery(in, false)
		if err != nil {
			return 0, err
		}
		return execQueryWriter(ctx, spannerTransaction, query, db.builder)
	}
}

func (db *DB) updateOmit(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, in []string) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		query, err := db.builder.buildUpdateColumnQuery(in, true)
		if err != nil {
			return 0, err
		}
		return execQueryWriter(ctx, spannerTransaction, query, db.builder)
	}
}

func (db *DB) updateParams(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, in map[string]interface{}) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		query, err := db.builder.buildUpdateParamsQuery(in)
		if err != nil {
			return 0, err
		}
		return execQueryWriter(ctx, spannerTransaction, query, db.builder)
	}
}

func (db *DB) deleteModel(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		if db.builder.softDelete {
			query, err := db.builder.buildSoftDeleteModelQuery()
			if err != nil {
				return 0, err
			}
			return execQueryWriter(ctx, spannerTransaction, query, db.builder)
		}

		query, err := db.builder.buildDeleteModelQuery()
		if err != nil {
			return 0, err
		}
		return execQueryWriter(ctx, spannerTransaction, query, db.builder)
	}
}

func (db *DB) deleteWhere(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		if db.builder.softDelete {
			query, err := db.builder.buildSoftDeleteWhereQuery()
			if err != nil {
				return 0, err
			}
			return execQueryWriter(ctx, spannerTransaction, query, db.builder)
		}

		query, err := db.builder.buildDeleteWhereQuery()
		if err != nil {
			return 0, err
		}
		return execQueryWriter(ctx, spannerTransaction, query, db.builder)
	}
}

// simpleQueryRead は内部向け SELECT 実行関数です。トレーシングは呼び出し元が担います。
// QueryOptions が指定されている場合は QueryWithOptions を使用します。
func simpleQueryRead(ctx context.Context, spannerTransaction interface{}, query string, params map[string]interface{}, result interface{}, queryOpts *spanner.QueryOptions) func(ctx context.Context) error {
	return func(ctx context.Context) error {
		var iter *spanner.RowIterator

		stmt := spanner.Statement{SQL: query, Params: params}
		getLogger().ReadLog(ctx, "Select Query: %s Param: %+v", stmt.SQL, params)

		switch {
		case queryOpts != nil:
			switch txn := spannerTransaction.(type) {
			case interface {
				QueryWithOptions(context.Context, spanner.Statement, spanner.QueryOptions) *spanner.RowIterator
			}:
				iter = txn.QueryWithOptions(ctx, stmt, *queryOpts)
			}
		default:
			switch txn := spannerTransaction.(type) {
			case interface {
				Query(context.Context, spanner.Statement) *spanner.RowIterator
			}:
				iter = txn.Query(ctx, stmt)
			}
		}

		if iter == nil {
			return errors.New("unsupported transaction type")
		}

		defer iter.Stop()

		return reflectValues(ctx, result, iter)
	}
}

// reflectValues は RowIterator の結果を result に反映します。
// result がスライスの場合は全件、それ以外は先頭 1 件を格納します。
func reflectValues(ctx context.Context, result interface{}, iter *spanner.RowIterator) error {
	var (
		err   error
		row   *spanner.Row
		isPtr bool
	)
	results := reflect.Indirect(reflect.ValueOf(result))
	var resultType reflect.Type
	if kind := results.Kind(); kind == reflect.Slice {
		resultType = results.Type().Elem()

		results.Set(reflect.MakeSlice(results.Type(), 0, 0))

		if resultType.Kind() == reflect.Ptr {
			isPtr = true
			resultType = resultType.Elem()
		}
		for {
			if row, err = iter.Next(); err != nil {
				if errors.Is(err, iterator.Done) {
					return nil
				}
				return err
			}
			elem := reflect.New(resultType).Interface()
			if err := row.ToStruct(elem); err != nil {
				getLogger().ErrorLog(ctx, err, "")
				return err
			}

			if isPtr {
				results.Set(reflect.Append(results, reflect.ValueOf(elem).Elem().Addr()))
			} else {
				results.Set(reflect.Append(results, reflect.ValueOf(elem).Elem()))
			}
		}
	} else {
		for {
			if row, err = iter.Next(); err != nil {
				if errors.Is(err, iterator.Done) {
					return nil
				}
				return err
			}

			if err := row.ToStruct(result); err != nil {
				getLogger().ErrorLog(ctx, err, "")
				return err
			}
			break
		}
	}

	return err
}

// execQueryWriter は DML クエリを実行します。
// refresh=true の場合は THEN RETURN * 付きクエリを Query として実行し、生成カラムをモデルに反映します。
func execQueryWriter(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, query string, builder *Builder) (int64, error) {
	switch {
	case builder.refresh:
		return simpleQueryWriteForRefresh(ctx, spannerTransaction, query, builder)(ctx)
	default:
		return simpleQueryWrite(ctx, spannerTransaction, query, builder.params, builder.queryOptions)(ctx)
	}
}

// simpleQueryWrite は内部向け DML 実行関数です。トレーシングは呼び出し元が担います。
func simpleQueryWrite(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, query string, params map[string]interface{}, queryOpts *spanner.QueryOptions) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		getLogger().WriteLog(ctx, "Simple Write Query: %s Param: %+v", query, params)
		switch {
		case queryOpts != nil:
			return spannerTransaction.UpdateWithOptions(ctx, spanner.Statement{SQL: query, Params: params}, *queryOpts)
		default:
			return spannerTransaction.Update(ctx, spanner.Statement{SQL: query, Params: params})
		}
	}
}

// simpleQueryWriteForRefresh は THEN RETURN * 付き DML を Query として実行し、
// 生成カラムを含む最新値をモデルに反映します。
func simpleQueryWriteForRefresh(ctx context.Context, spannerTransaction *spanner.ReadWriteTransaction, query string, builder *Builder) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		getLogger().WriteLog(ctx, "Simple Write Query: %s Param: %+v", query, builder.params)
		var iter *spanner.RowIterator
		switch {
		case builder.queryOptions != nil:
			iter = spannerTransaction.QueryWithOptions(ctx, spanner.Statement{SQL: query, Params: builder.params}, *builder.queryOptions)
		default:
			iter = spannerTransaction.Query(ctx, spanner.Statement{SQL: query, Params: builder.params})
		}
		defer iter.Stop()
		err := reflectValues(ctx, builder.model, iter)
		return iter.RowCount, err
	}
}
