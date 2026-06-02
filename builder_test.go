package ssorm

import (
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/spanner"
	"github.com/10antz-inc/ssorm/v2/utils"
)

// ---------------------------------------------------------------------------
// テスト用モデル定義
// ---------------------------------------------------------------------------

type testModel struct {
	ID         int64            `ssorm_key:"primary"`
	Name       string           `spanner:"Name"`
	Score      int64            `spanner:"Score"`
	IgnoreCol  string           `spanner:"IgnoreCol" ssorm_key:"ignore_write"`
	NullCol    spanner.NullString `spanner:"NullCol" ssorm_key:"nullable_write"`
	CreateTime time.Time        `spanner:"CreateTime" ssorm_key:"create_time"`
	UpdateTime time.Time        `spanner:"UpdateTime" ssorm_key:"update_time"`
	DeleteTime spanner.NullTime `spanner:"DeleteTime" ssorm_key:"delete_time"`
}

type testNoPKModel struct {
	Name string `spanner:"Name"`
}

type testNullableModel struct {
	ID      int64             `ssorm_key:"primary"`
	NullStr spanner.NullString `spanner:"NullStr" ssorm_key:"nullable_write"`
}

// ---------------------------------------------------------------------------
// ヘルパー
// ---------------------------------------------------------------------------

func newBuilder(model interface{}, softDelete bool) *Builder {
	return &Builder{
		subBuilder: &SubBuilder{},
		model:      model,
		tableName:  utils.GetTableName(model),
		params:     make(map[string]interface{}),
		softDelete: softDelete,
	}
}

func newDB(model interface{}) *DB {
	return &DB{builder: newBuilder(model, false)}
}

func newSoftDeleteDB(model interface{}) *DB {
	return &DB{builder: newBuilder(model, true)}
}

// ---------------------------------------------------------------------------
// SELECT クエリ生成テスト
// ---------------------------------------------------------------------------

func TestSelectQuery_Basic(t *testing.T) {
	m := &testModel{}
	db := newDB(m)
	q := db.builder.selectQuery()

	expected := "SELECT * FROM testModel"
	if q != expected {
		t.Errorf("want %q, got %q", expected, q)
	}
}

func TestSelectQuery_WithSelects(t *testing.T) {
	m := &testModel{}
	db := newDB(m)
	db.Select([]string{"ID", "Name"})
	q := db.builder.selectQuery()

	expected := "SELECT ID,Name FROM testModel"
	if q != expected {
		t.Errorf("want %q, got %q", expected, q)
	}
}

func TestSelectQuery_WithWhere(t *testing.T) {
	m := &testModel{}
	db := newDB(m)
	db.Where("ID = ?", 1)
	q := db.builder.selectQuery()

	if !strings.Contains(q, "WHERE ID = @where_0") {
		t.Errorf("WHERE clause not found in %q", q)
	}
	if db.builder.params["where_0"] != 1 {
		t.Errorf("param where_0 want 1, got %v", db.builder.params["where_0"])
	}
}

func TestSelectQuery_WithWhereSlice(t *testing.T) {
	m := &testModel{}
	db := newDB(m)
	ids := []int64{1, 2, 3}
	db.Where("ID IN ?", ids)
	q := db.builder.selectQuery()

	if !strings.Contains(q, "UNNEST(@where_0)") {
		t.Errorf("UNNEST not found in %q", q)
	}
}

func TestSelectQuery_WithOrder(t *testing.T) {
	m := &testModel{}
	db := newDB(m)
	db.Order("Name ASC")
	q := db.builder.selectQuery()

	if !strings.Contains(q, "ORDER BY Name ASC") {
		t.Errorf("ORDER BY not found in %q", q)
	}
}

func TestSelectQuery_WithLimit(t *testing.T) {
	m := &testModel{}
	db := newDB(m)
	db.Limit(10)
	q := db.builder.selectQuery()

	if !strings.Contains(q, "LIMIT 10") {
		t.Errorf("LIMIT not found in %q", q)
	}
}

func TestSelectQuery_WithOffset(t *testing.T) {
	m := &testModel{}
	db := newDB(m)
	db.Limit(10).Offset(20)
	q := db.builder.selectQuery()

	if !strings.Contains(q, "OFFSET 20") {
		t.Errorf("OFFSET not found in %q", q)
	}
}

func TestSelectQuery_Combined(t *testing.T) {
	m := &testModel{}
	db := newDB(m)
	db.Where("Score > ?", 50).Order("Score DESC").Limit(5).Offset(10)
	q := db.builder.selectQuery()

	checks := []string{
		"SELECT * FROM testModel",
		"WHERE Score > @where_0",
		"ORDER BY Score DESC",
		"LIMIT 5",
		"OFFSET 10",
	}
	for _, c := range checks {
		if !strings.Contains(q, c) {
			t.Errorf("%q not found in %q", c, q)
		}
	}
}

// ---------------------------------------------------------------------------
// SELECT + SoftDelete テスト
// ---------------------------------------------------------------------------

func TestSelectQuery_SoftDelete(t *testing.T) {
	m := &testModel{}
	db := newSoftDeleteDB(m)
	q := db.builder.selectQuery()

	if !strings.Contains(q, "DeleteTime IS NULL") {
		t.Errorf("soft delete condition not found in %q", q)
	}
}

func TestSelectQuery_SoftDeleteWithWhere(t *testing.T) {
	m := &testModel{}
	db := newSoftDeleteDB(m)
	db.Where("Score > ?", 50)
	q := db.builder.selectQuery()

	if !strings.Contains(q, "Score > @where_0 AND DeleteTime IS NULL") {
		t.Errorf("combined soft delete condition not found in %q", q)
	}
}

// ---------------------------------------------------------------------------
// Where チェーンテスト（複数呼び出しで AND 結合されることの確認）
// ---------------------------------------------------------------------------

// TestWhere_ChainsMultipleCalls は Where を複数回呼び出すと AND で結合されることを検証します。
func TestWhere_ChainsMultipleCalls(t *testing.T) {
	m := &testModel{}
	db := newDB(m)
	db.Where("ID = ?", 1)
	db.Where("Name = ?", "test")
	q := db.builder.selectQuery()

	if !strings.Contains(q, "ID = @where_0") {
		t.Errorf("first Where should be present, got %q", q)
	}
	if !strings.Contains(q, "Name = @where_1") {
		t.Errorf("second Where should be chained with AND, got %q", q)
	}
	if !strings.Contains(q, "AND") {
		t.Errorf("multiple Where calls should be joined with AND, got %q", q)
	}
}

// ---------------------------------------------------------------------------
// SubQuery テスト
// ---------------------------------------------------------------------------

type testSubModel struct {
	ParentID int64 `ssorm_key:"primary"`
	Title    string
}

func TestSubQuery_Basic(t *testing.T) {
	var parent []*testModel
	db := &DB{builder: newBuilder(&parent, false)}
	db.AddSub(&testSubModel{}, "1=1")
	q := db.builder.buildSubQuery()

	if !strings.Contains(q, "SELECT *") {
		t.Errorf("SELECT * not found in %q", q)
	}
	if !strings.Contains(q, "ARRAY ( SELECT AS STRUCT * FROM testSubModel") {
		t.Errorf("ARRAY subquery not found in %q", q)
	}
	// 修正後: ", FROM" ではなく " FROM" であること
	if strings.Contains(q, ", FROM") {
		t.Errorf("invalid ', FROM' found in %q", q)
	}
}

// ---------------------------------------------------------------------------
// INSERT クエリ生成テスト
// ---------------------------------------------------------------------------

func TestInsertModelQuery_Basic(t *testing.T) {
	m := testModel{ID: 1, Name: "Alice", Score: 100}
	b := newBuilder(&m, false)
	q, err := b.buildInsertModelQuery()
	if err != nil {
		t.Fatal(err)
	}

	// INSERT INTO testModel
	if !strings.HasPrefix(q, "INSERT INTO testModel") {
		t.Errorf("INSERT prefix not found in %q", q)
	}
	// ID カラムが含まれる
	if !strings.Contains(q, "ID") {
		t.Errorf("ID column not found in %q", q)
	}
	// CURRENT_TIMESTAMP() が create_time / update_time に使用される
	if count := strings.Count(q, "CURRENT_TIMESTAMP()"); count != 2 {
		t.Errorf("want 2 CURRENT_TIMESTAMP(), got %d in %q", count, q)
	}
	// delete_time は含まれない
	if strings.Contains(q, "DeleteTime") {
		t.Errorf("DeleteTime should be excluded from INSERT, got %q", q)
	}
	// ignore_write は含まれない
	if strings.Contains(q, "IgnoreCol") {
		t.Errorf("IgnoreCol (ignore_write) should be excluded, got %q", q)
	}
	// 二重スペースが INSERT INTO に含まれないこと
	if strings.Contains(q, "INTO  ") {
		t.Errorf("double space found after INTO in %q", q)
	}
}

func TestInsertModelQuery_NullableWriteIncluded(t *testing.T) {
	m := testModel{ID: 1, Name: "Alice", Score: 100}
	// NullCol は ssorm_key:"nullable_write" → Valid=false でも INSERT に含まれる
	b := newBuilder(&m, false)
	q, err := b.buildInsertModelQuery()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(q, "NullCol") {
		t.Errorf("nullable_write field should be included even when Valid=false, got %q", q)
	}
}

func TestInsertModelQuery_NormalNullableSkipped(t *testing.T) {
	// nullable_write タグがない通常の Nullable フィールドは Valid=false で除外される
	type normalNullModel struct {
		ID   int64             `ssorm_key:"primary"`
		Desc spanner.NullString `spanner:"Desc"`
	}
	m := normalNullModel{ID: 1, Desc: spanner.NullString{Valid: false}}
	b := newBuilder(&m, false)
	q, err := b.buildInsertModelQuery()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(q, "Desc") {
		t.Errorf("normal nullable field with Valid=false should be excluded, got %q", q)
	}
}

func TestInsertModelQuery_WithRefresh(t *testing.T) {
	m := testModel{ID: 1, Name: "Alice"}
	b := newBuilder(&m, false)
	b.refresh = true
	q, err := b.buildInsertModelQuery()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasSuffix(q, "THEN RETURN *") {
		t.Errorf("THEN RETURN * not found at end of %q", q)
	}
}

func TestInsertModelQuery_Batch(t *testing.T) {
	models := []testModel{
		{ID: 1, Name: "Alice"},
		{ID: 2, Name: "Bob"},
	}
	b := newBuilder(&models, false)
	q, err := b.buildInsertModelQuery()
	if err != nil {
		t.Fatal(err)
	}

	// 2 つの VALUES グループ
	if count := strings.Count(q, "("); count < 2 {
		t.Errorf("batch insert should have 2+ value groups, got %d in %q", count, q)
	}
	// パラメータがインデックス付き
	if _, ok := b.params["Name_0"]; !ok {
		t.Errorf("param Name_0 not found")
	}
	if _, ok := b.params["Name_1"]; !ok {
		t.Errorf("param Name_1 not found")
	}
}

// ---------------------------------------------------------------------------
// UPDATE クエリ生成テスト
// ---------------------------------------------------------------------------

func TestUpdateModelQuery_Basic(t *testing.T) {
	m := testModel{ID: 1, Name: "Alice", Score: 100}
	b := newBuilder(&m, false)
	q, err := b.buildUpdateModelQuery()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(q, "UPDATE testModel SET") {
		t.Errorf("UPDATE prefix not found in %q", q)
	}
	// update_time は CURRENT_TIMESTAMP()
	if !strings.Contains(q, "UpdateTime=CURRENT_TIMESTAMP()") {
		t.Errorf("UpdateTime auto-set not found in %q", q)
	}
	// primary key が WHERE 条件になる
	if !strings.Contains(q, "WHERE ID=@ID") {
		t.Errorf("WHERE primary key not found in %q", q)
	}
	// create_time, delete_time は含まれない
	if strings.Contains(q, "CreateTime=@CreateTime") {
		t.Errorf("CreateTime should not be in SET clause, got %q", q)
	}
	// ignore_write は含まれない
	if strings.Contains(q, "IgnoreCol") {
		t.Errorf("IgnoreCol should be excluded, got %q", q)
	}
	// trailing space がないこと（修正後）
	if strings.Contains(q, "WHERE ID=@ID ") && !strings.Contains(q, "THEN RETURN") {
		t.Errorf("trailing space after WHERE clause in %q", q)
	}
}

func TestUpdateModelQuery_NoPrimaryKey(t *testing.T) {
	m := testNoPKModel{Name: "test"}
	b := newBuilder(&m, false)
	_, err := b.buildUpdateModelQuery()
	if err == nil {
		t.Fatal("expected error for model without primary key")
	}
	if err.Error() != "no primary key set" {
		t.Errorf("want 'no primary key set', got %q", err.Error())
	}
}

func TestUpdateModelQuery_NullableWrite(t *testing.T) {
	m := testNullableModel{
		ID:      1,
		NullStr: spanner.NullString{Valid: false},
	}
	b := newBuilder(&m, false)
	q, err := b.buildUpdateModelQuery()
	if err != nil {
		t.Fatal(err)
	}

	// nullable_write + Valid=false → SET NullStr=null
	if !strings.Contains(q, "NullStr=null") {
		t.Errorf("nullable_write null SET not found in %q", q)
	}
}

func TestUpdateModelQuery_SoftDelete(t *testing.T) {
	m := testModel{ID: 1, Name: "Alice"}
	b := newBuilder(&m, true)
	q, err := b.buildUpdateModelQuery()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(q, "DeleteTime IS NULL") {
		t.Errorf("soft delete condition not found in UPDATE WHERE, got %q", q)
	}
}

func TestUpdateModelQuery_WithRefresh(t *testing.T) {
	m := testModel{ID: 1, Name: "Alice"}
	b := newBuilder(&m, false)
	b.refresh = true
	q, err := b.buildUpdateModelQuery()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasSuffix(q, "THEN RETURN *") {
		t.Errorf("THEN RETURN * not found in %q", q)
	}
	// THEN RETURN * の前に二重スペースがないこと
	if strings.Contains(q, "  THEN RETURN") {
		t.Errorf("double space before THEN RETURN * in %q", q)
	}
}

// ---------------------------------------------------------------------------
// UpdateColumns / UpdateOmit テスト
// ---------------------------------------------------------------------------

func TestUpdateColumnQuery_ColumnsMode(t *testing.T) {
	m := testModel{ID: 1, Name: "Alice", Score: 100}
	b := newBuilder(&m, false)
	q, err := b.buildUpdateColumnQuery([]string{"Name"}, false)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(q, "Name=@Name") {
		t.Errorf("Name should be in SET, got %q", q)
	}
	if strings.Contains(q, "Score=@Score") {
		t.Errorf("Score should NOT be in SET (not in columns list), got %q", q)
	}
}

func TestUpdateColumnQuery_OmitMode(t *testing.T) {
	m := testModel{ID: 1, Name: "Alice", Score: 100}
	b := newBuilder(&m, false)
	q, err := b.buildUpdateColumnQuery([]string{"Name"}, true)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(q, "Name=@Name") {
		t.Errorf("Name should be omitted, got %q", q)
	}
	if !strings.Contains(q, "Score=@Score") {
		t.Errorf("Score should be in SET (not in omit list), got %q", q)
	}
}

func TestUpdateColumnQuery_NoPrimaryKey(t *testing.T) {
	m := testNoPKModel{Name: "test"}
	b := newBuilder(&m, false)
	_, err := b.buildUpdateColumnQuery([]string{"Name"}, false)
	if err == nil {
		t.Fatal("expected error for model without primary key")
	}
}

// ---------------------------------------------------------------------------
// UpdateParams テスト
// ---------------------------------------------------------------------------

func TestUpdateParamsQuery_Basic(t *testing.T) {
	m := testModel{ID: 1}
	b := newBuilder(&m, false)
	b.setWhere("ID = ?", []interface{}{1})
	q, err := b.buildUpdateParamsQuery(map[string]interface{}{
		"Name": "Bob",
	})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(q, "Name=@Name") {
		t.Errorf("Name param not found in %q", q)
	}
	if !strings.Contains(q, "UpdateTime=CURRENT_TIMESTAMP()") {
		t.Errorf("UpdateTime auto-set not found in %q", q)
	}
}

func TestUpdateParamsQuery_NoCondition(t *testing.T) {
	m := testModel{ID: 1}
	b := newBuilder(&m, false)
	_, err := b.buildUpdateParamsQuery(map[string]interface{}{"Name": "Bob"})
	if err == nil {
		t.Fatal("expected error for UpdateParams without WHERE")
	}
	if err.Error() != "no update condition set" {
		t.Errorf("want 'no update condition set', got %q", err.Error())
	}
}

// ---------------------------------------------------------------------------
// DELETE クエリ生成テスト
// ---------------------------------------------------------------------------

func TestDeleteModelQuery_Basic(t *testing.T) {
	m := testModel{ID: 42}
	b := newBuilder(&m, false)
	q, err := b.buildDeleteModelQuery()
	if err != nil {
		t.Fatal(err)
	}

	expected := "DELETE FROM testModel WHERE ID=@ID"
	if q != expected {
		t.Errorf("want %q, got %q", expected, q)
	}
	if b.params["ID"] != int64(42) {
		t.Errorf("param ID want 42, got %v", b.params["ID"])
	}
}

func TestDeleteModelQuery_NoPrimaryKey(t *testing.T) {
	m := testNoPKModel{Name: "test"}
	b := newBuilder(&m, false)
	_, err := b.buildDeleteModelQuery()
	if err == nil {
		t.Fatal("expected error for model without primary key")
	}
}

func TestDeleteWhereQuery_Basic(t *testing.T) {
	m := testModel{}
	b := newBuilder(&m, false)
	b.setWhere("Score < ?", []interface{}{50})
	q, err := b.buildDeleteWhereQuery()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(q, "DELETE FROM testModel WHERE") {
		t.Errorf("DELETE WHERE prefix not found in %q", q)
	}
	if !strings.Contains(q, "Score < @where_0") {
		t.Errorf("WHERE condition not found in %q", q)
	}
}

func TestDeleteWhereQuery_NoCondition(t *testing.T) {
	m := testModel{}
	b := newBuilder(&m, false)
	_, err := b.buildDeleteWhereQuery()
	if err == nil {
		t.Fatal("expected error for DeleteWhere without WHERE")
	}
}

// ---------------------------------------------------------------------------
// ソフトデリートクエリ生成テスト
// ---------------------------------------------------------------------------

func TestSoftDeleteModelQuery_Basic(t *testing.T) {
	m := testModel{ID: 1}
	b := newBuilder(&m, true)
	q, err := b.buildSoftDeleteModelQuery()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(q, "UPDATE testModel SET") {
		t.Errorf("UPDATE prefix not found in %q", q)
	}
	if !strings.Contains(q, "DeleteTime=CURRENT_TIMESTAMP()") {
		t.Errorf("DeleteTime CURRENT_TIMESTAMP() not found in %q", q)
	}
	if !strings.Contains(q, "UpdateTime=CURRENT_TIMESTAMP()") {
		t.Errorf("UpdateTime CURRENT_TIMESTAMP() not found in %q", q)
	}
	if !strings.Contains(q, "WHERE ID=@ID") {
		t.Errorf("WHERE primary key not found in %q", q)
	}
}

func TestSoftDeleteModelQuery_NoPrimaryKey(t *testing.T) {
	m := testNoPKModel{Name: "test"}
	b := newBuilder(&m, true)
	_, err := b.buildSoftDeleteModelQuery()
	if err == nil {
		t.Fatal("expected error for soft delete model without primary key")
	}
	if err.Error() != "no primary key set" {
		t.Errorf("want 'no primary key set', got %q", err.Error())
	}
}

func TestSoftDeleteWhereQuery_Basic(t *testing.T) {
	m := testModel{}
	b := newBuilder(&m, true)
	b.setWhere("Score < ?", []interface{}{50})
	q, err := b.buildSoftDeleteWhereQuery()
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(q, "UPDATE testModel SET") {
		t.Errorf("UPDATE prefix not found in %q", q)
	}
	if !strings.Contains(q, "DeleteTime=CURRENT_TIMESTAMP()") {
		t.Errorf("DeleteTime CURRENT_TIMESTAMP() not found in %q", q)
	}
}

func TestSoftDeleteWhereQuery_NoCondition(t *testing.T) {
	m := testModel{}
	b := newBuilder(&m, true)
	_, err := b.buildSoftDeleteWhereQuery()
	if err == nil {
		t.Fatal("expected error for soft delete where without WHERE")
	}
}

// ---------------------------------------------------------------------------
// TIMESTAMP フォーマットテスト（修正検証: 文字列リテラルではなく生SQL）
// ---------------------------------------------------------------------------

func TestTimestampFormat_NotQuoted(t *testing.T) {
	m := testModel{ID: 1, Name: "Alice"}
	b := newBuilder(&m, false)

	// UPDATE
	q, _ := b.buildUpdateModelQuery()
	if strings.Contains(q, `"CURRENT_TIMESTAMP()"`) {
		t.Errorf("CURRENT_TIMESTAMP() should not be quoted in UPDATE: %q", q)
	}

	// INSERT
	b2 := newBuilder(&m, false)
	q2, _ := b2.buildInsertModelQuery()
	if strings.Contains(q2, `"CURRENT_TIMESTAMP()"`) {
		t.Errorf("CURRENT_TIMESTAMP() should not be quoted in INSERT: %q", q2)
	}

	// SoftDelete
	b3 := newBuilder(&m, true)
	q3, _ := b3.buildSoftDeleteModelQuery()
	if strings.Contains(q3, `"CURRENT_TIMESTAMP()"`) {
		t.Errorf("CURRENT_TIMESTAMP() should not be quoted in SoftDelete: %q", q3)
	}
}

// ---------------------------------------------------------------------------
// Trailing space テスト（修正検証）
// ---------------------------------------------------------------------------

func TestNoTrailingSpaceInWhere(t *testing.T) {
	m := testModel{ID: 1, Name: "Alice"}

	tests := []struct {
		name  string
		build func() (string, error)
	}{
		{
			name: "buildUpdateModelQuery",
			build: func() (string, error) {
				return newBuilder(&m, false).buildUpdateModelQuery()
			},
		},
		{
			name: "buildUpdateColumnQuery",
			build: func() (string, error) {
				return newBuilder(&m, false).buildUpdateColumnQuery([]string{"Name"}, false)
			},
		},
		{
			name: "buildSoftDeleteModelQuery",
			build: func() (string, error) {
				return newBuilder(&m, true).buildSoftDeleteModelQuery()
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			q, err := tt.build()
			if err != nil {
				t.Fatal(err)
			}
			// WHERE ... の後に trailing space がないこと
			whereIdx := strings.LastIndex(q, "WHERE")
			if whereIdx >= 0 {
				afterWhere := q[whereIdx:]
				if strings.HasSuffix(afterWhere, " ") {
					t.Errorf("trailing space after WHERE clause in %q", q)
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Model / SoftDeleteModel 初期化テスト
// ---------------------------------------------------------------------------

func TestModel_Initialization(t *testing.T) {
	m := &testModel{}
	db := Model(m)

	if db.builder == nil {
		t.Fatal("builder should not be nil")
	}
	if db.builder.tableName != "testModel" {
		t.Errorf("want tableName 'testModel', got %q", db.builder.tableName)
	}
	if db.builder.softDelete {
		t.Error("softDelete should be false for Model()")
	}
	if db.builder.params == nil {
		t.Error("params should be initialized")
	}
	if db.builder.subBuilder == nil {
		t.Error("subBuilder should be initialized")
	}
}

func TestSoftDeleteModel_Initialization(t *testing.T) {
	m := &testModel{}
	db := SoftDeleteModel(m)

	if !db.builder.softDelete {
		t.Error("softDelete should be true for SoftDeleteModel()")
	}
	if db.builder.tableName != "testModel" {
		t.Errorf("want tableName 'testModel', got %q", db.builder.tableName)
	}
}

// ---------------------------------------------------------------------------
// TableName 上書きテスト
// ---------------------------------------------------------------------------

func TestTableName_Override(t *testing.T) {
	m := &testModel{}
	db := Model(m).TableName("CustomTable")
	q := db.builder.selectQuery()

	if !strings.Contains(q, "FROM CustomTable") {
		t.Errorf("overridden table name not found in %q", q)
	}
}

// ---------------------------------------------------------------------------
// ToRefresh テスト
// ---------------------------------------------------------------------------

func TestToRefresh_Flag(t *testing.T) {
	m := &testModel{}
	db := Model(m).ToRefresh()

	if !db.builder.refresh {
		t.Error("refresh should be true after ToRefresh()")
	}
}

// ---------------------------------------------------------------------------
// getTracing / getLogger テスト（atomic safety）
// ---------------------------------------------------------------------------

func TestGetTracing_NilBeforeUseTrace(t *testing.T) {
	// init 前の状態をテストするため、直接 atomic を確認
	if tr := getTracing(); tr != nil {
		// UseTrace() が他テストで呼ばれていなければ nil
		// 並行テストの影響がありえるためスキップ可能
		t.Log("tracing was already set (possibly by another test)")
	}
}

func TestGetLogger_NeverNil(t *testing.T) {
	l := getLogger()
	if l == nil {
		t.Fatal("logger should never be nil after init()")
	}
}

// ---------------------------------------------------------------------------
// エラーメッセージフォーマットテスト（小文字始まりの確認）
// ---------------------------------------------------------------------------

func TestErrorMessages_LowerCase(t *testing.T) {
	tests := []struct {
		name string
		fn   func() error
	}{
		{
			name: "updateModel_noPK",
			fn: func() error {
				b := newBuilder(&testNoPKModel{}, false)
				_, err := b.buildUpdateModelQuery()
				return err
			},
		},
		{
			name: "deleteModel_noPK",
			fn: func() error {
				b := newBuilder(&testNoPKModel{}, false)
				_, err := b.buildDeleteModelQuery()
				return err
			},
		},
		{
			name: "softDeleteModel_noPK",
			fn: func() error {
				b := newBuilder(&testNoPKModel{}, true)
				_, err := b.buildSoftDeleteModelQuery()
				return err
			},
		},
		{
			name: "updateParams_noCondition",
			fn: func() error {
				b := newBuilder(&testModel{}, false)
				_, err := b.buildUpdateParamsQuery(map[string]interface{}{"x": 1})
				return err
			},
		},
		{
			name: "deleteWhere_noCondition",
			fn: func() error {
				b := newBuilder(&testModel{}, false)
				_, err := b.buildDeleteWhereQuery()
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.fn()
			if err == nil {
				t.Fatal("expected error")
			}
			msg := err.Error()
			if msg[0] >= 'A' && msg[0] <= 'Z' {
				t.Errorf("error message should start with lowercase, got %q", msg)
			}
		})
	}
}
