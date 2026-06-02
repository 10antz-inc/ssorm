package utils

import (
	"reflect"
	"testing"
	"time"

	"cloud.google.com/go/spanner"
)

// ---------------------------------------------------------------------------
// テスト用モデル
// ---------------------------------------------------------------------------

// sampleModel は GetTableName / GetDeleteColumnName / ReflectValues テスト用の構造体です。
type sampleModel struct {
	ID         int64            `ssorm_key:"primary"`
	Name       string           `spanner:"UserName"`
	DeleteTime spanner.NullTime `spanner:"DeleteTime" ssorm_key:"delete_time"`
}

// noDeleteModel は delete_time フィールドを持たないモデルです。
type noDeleteModel struct {
	ID   int64  `ssorm_key:"primary"`
	Name string `spanner:"Name"`
}

// ptrSliceModel はポインタスライスのテーブル名取得テスト用です。
type ptrSliceModel struct {
	ID int64 `ssorm_key:"primary"`
}

// ---------------------------------------------------------------------------
// GetTableName テスト
// ---------------------------------------------------------------------------

// TestGetTableName_Struct は構造体からテーブル名を取得できることを検証します。
func TestGetTableName_Struct(t *testing.T) {
	m := sampleModel{}
	name := GetTableName(m)
	if name != "sampleModel" {
		t.Errorf("want 'sampleModel', got %q", name)
	}
}

// TestGetTableName_Ptr はポインタからテーブル名を取得できることを検証します。
func TestGetTableName_Ptr(t *testing.T) {
	m := &sampleModel{}
	name := GetTableName(m)
	if name != "sampleModel" {
		t.Errorf("want 'sampleModel', got %q", name)
	}
}

// TestGetTableName_Slice はスライスからテーブル名を取得できることを検証します。
func TestGetTableName_Slice(t *testing.T) {
	var m []sampleModel
	name := GetTableName(&m)
	if name != "sampleModel" {
		t.Errorf("want 'sampleModel', got %q", name)
	}
}

// TestGetTableName_PtrSlice はポインタスライスからテーブル名を取得できることを検証します。
func TestGetTableName_PtrSlice(t *testing.T) {
	var m []*ptrSliceModel
	name := GetTableName(&m)
	if name != "ptrSliceModel" {
		t.Errorf("want 'ptrSliceModel', got %q", name)
	}
}

// TestGetTableName_String は文字列をそのままテーブル名として返すことを検証します。
func TestGetTableName_String(t *testing.T) {
	name := GetTableName("CustomTable")
	if name != "CustomTable" {
		t.Errorf("want 'CustomTable', got %q", name)
	}
}

// ---------------------------------------------------------------------------
// GetDeleteColumnName テスト
// ---------------------------------------------------------------------------

// TestGetDeleteColumnName_WithDeleteTime は delete_time フィールドのカラム名を取得できることを検証します。
func TestGetDeleteColumnName_WithDeleteTime(t *testing.T) {
	m := &sampleModel{}
	col := GetDeleteColumnName(m)
	if col != "DeleteTime" {
		t.Errorf("want 'DeleteTime', got %q", col)
	}
}

// TestGetDeleteColumnName_WithoutDeleteTime は delete_time フィールドがないモデルで空文字を返すことを検証します。
func TestGetDeleteColumnName_WithoutDeleteTime(t *testing.T) {
	m := &noDeleteModel{}
	col := GetDeleteColumnName(m)
	if col != "" {
		t.Errorf("want empty string, got %q", col)
	}
}

// TestGetDeleteColumnName_Slice はポインタスライスから delete_time カラム名を取得できることを検証します。
func TestGetDeleteColumnName_Slice(t *testing.T) {
	var m []*sampleModel
	col := GetDeleteColumnName(&m)
	if col != "DeleteTime" {
		t.Errorf("want 'DeleteTime', got %q", col)
	}
}

// TestGetDeleteColumnName_NonPtrSlice は非ポインタスライスから delete_time カラム名を取得できることを検証します。
func TestGetDeleteColumnName_NonPtrSlice(t *testing.T) {
	var m []sampleModel
	col := GetDeleteColumnName(&m)
	if col != "DeleteTime" {
		t.Errorf("want 'DeleteTime', got %q", col)
	}
}

// TestGetDeleteColumnName_Struct は構造体（非ポインタ）から delete_time カラム名を取得できることを検証します。
func TestGetDeleteColumnName_Struct(t *testing.T) {
	m := sampleModel{}
	col := GetDeleteColumnName(m)
	if col != "DeleteTime" {
		t.Errorf("want 'DeleteTime', got %q", col)
	}
}

// ---------------------------------------------------------------------------
// ReflectValues テスト
// ---------------------------------------------------------------------------

// TestReflectValues_SpannerTag は spanner タグが設定されたフィールドの値を正しく取得できることを検証します。
func TestReflectValues_SpannerTag(t *testing.T) {
	m := sampleModel{ID: 42, Name: "Test"}
	e := reflect.Indirect(reflect.ValueOf(m))

	// index 1 = Name (spanner:"UserName")
	tag, varName, varValue, varType := ReflectValues(e, 1)

	if varName != "UserName" {
		t.Errorf("want varName 'UserName', got %q", varName)
	}
	if varValue != "Test" {
		t.Errorf("want varValue 'Test', got %v", varValue)
	}
	if varType != reflect.TypeOf("") {
		t.Errorf("want string type, got %v", varType)
	}
	if tag.Get(SpannerKey) != "UserName" {
		t.Errorf("want spanner tag 'UserName', got %q", tag.Get(SpannerKey))
	}
}

// TestReflectValues_NoSpannerTag は spanner タグがないフィールドでフィールド名が使用されることを検証します。
func TestReflectValues_NoSpannerTag(t *testing.T) {
	m := sampleModel{ID: 42}
	e := reflect.Indirect(reflect.ValueOf(m))

	// index 0 = ID（spanner タグなし → フィールド名が使われる）
	_, varName, varValue, _ := ReflectValues(e, 0)

	if varName != "ID" {
		t.Errorf("want varName 'ID', got %q", varName)
	}
	if varValue != int64(42) {
		t.Errorf("want varValue 42, got %v", varValue)
	}
}

// ---------------------------------------------------------------------------
// fieldCache テスト（キャッシュの動作確認）
// ---------------------------------------------------------------------------

// TestFieldCache_CachesOnSecondCall は 2 回目の呼び出しでキャッシュが使用されることを検証します。
func TestFieldCache_CachesOnSecondCall(t *testing.T) {
	m := sampleModel{}
	tp := reflect.TypeOf(m)

	// 1 回目：キャッシュなし → 新規作成
	metas1 := getFieldMetas(tp)
	// 2 回目：キャッシュあり → 同じポインタ
	metas2 := getFieldMetas(tp)

	if len(metas1) != len(metas2) {
		t.Errorf("cached metas length mismatch: %d vs %d", len(metas1), len(metas2))
	}
	if len(metas1) != 3 {
		t.Errorf("sampleModel should have 3 fields, got %d", len(metas1))
	}
}

// ---------------------------------------------------------------------------
// IsNullable テスト
// ---------------------------------------------------------------------------

// TestIsNullable は Spanner Null 型の判定が正しく動作することを検証します。
// 値型とポインタ型の両方をテストします。
func TestIsNullable(t *testing.T) {
	tests := []struct {
		name   string
		value  interface{}
		expect bool
	}{
		{"NullInt64", spanner.NullInt64{}, true},
		{"*NullInt64", &spanner.NullInt64{}, true},
		{"NullFloat64", spanner.NullFloat64{}, true},
		{"*NullFloat64", &spanner.NullFloat64{}, true},
		{"NullString", spanner.NullString{}, true},
		{"*NullString", &spanner.NullString{}, true},
		{"NullDate", spanner.NullDate{}, true},
		{"*NullDate", &spanner.NullDate{}, true},
		{"NullTime", spanner.NullTime{}, true},
		{"*NullTime", &spanner.NullTime{}, true},
		{"NullRow", spanner.NullRow{}, true},
		{"*NullRow", &spanner.NullRow{}, true},
		{"string", "hello", false},
		{"int64", int64(1), false},
		{"time.Time", time.Time{}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := IsNullable(tt.value)
			if got != tt.expect {
				t.Errorf("IsNullable(%T) = %v, want %v", tt.value, got, tt.expect)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// IsValid テスト
// ---------------------------------------------------------------------------

// TestIsValid は Spanner Null 型の Valid フィールド判定が正しく動作することを検証します。
// nil、値型、ポインタ型、非 Null 型のケースをテストします。
func TestIsValid(t *testing.T) {
	tests := []struct {
		name   string
		value  interface{}
		expect bool
	}{
		{"nil", nil, false},
		{"NullInt64_valid", spanner.NullInt64{Int64: 1, Valid: true}, true},
		{"NullInt64_invalid", spanner.NullInt64{Valid: false}, false},
		{"*NullInt64_valid", &spanner.NullInt64{Int64: 1, Valid: true}, true},
		{"*NullInt64_invalid", &spanner.NullInt64{Valid: false}, false},
		{"NullFloat64_valid", spanner.NullFloat64{Float64: 1.5, Valid: true}, true},
		{"NullFloat64_invalid", spanner.NullFloat64{Valid: false}, false},
		{"NullString_valid", spanner.NullString{StringVal: "x", Valid: true}, true},
		{"NullString_invalid", spanner.NullString{Valid: false}, false},
		{"*NullString_valid", &spanner.NullString{StringVal: "x", Valid: true}, true},
		{"*NullString_invalid", &spanner.NullString{Valid: false}, false},
		{"NullTime_valid", spanner.NullTime{Time: time.Now(), Valid: true}, true},
		{"NullTime_invalid", spanner.NullTime{Valid: false}, false},
		{"*NullTime_valid", &spanner.NullTime{Time: time.Now(), Valid: true}, true},
		{"*NullTime_invalid", &spanner.NullTime{Valid: false}, false},
		{"string_not_null_type", "hello", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := IsValid(tt.value)
			if got != tt.expect {
				t.Errorf("IsValid(%T) = %v, want %v", tt.value, got, tt.expect)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// ArrayContains テスト
// ---------------------------------------------------------------------------

// TestArrayContains は文字列スライスの包含判定が正しく動作することを検証します。
func TestArrayContains(t *testing.T) {
	arr := []string{"a", "b", "c"}

	if !ArrayContains(arr, "b") {
		t.Error("ArrayContains should return true for 'b'")
	}
	if ArrayContains(arr, "d") {
		t.Error("ArrayContains should return false for 'd'")
	}
	if ArrayContains(nil, "a") {
		t.Error("ArrayContains should return false for nil slice")
	}
	if ArrayContains([]string{}, "a") {
		t.Error("ArrayContains should return false for empty slice")
	}
}
