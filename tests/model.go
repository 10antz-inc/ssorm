package tests

import (
	"time"

	"cloud.google.com/go/civil"
	"cloud.google.com/go/spanner"
)

// Singers は Singers テーブルに対応するモデルです。
// SELECT/INSERT/UPDATE/DELETE の統合テストで使用します。
type Singers struct {
	SingerId        int64  `ssorm_key:"primary"`
	Name            string `spanner:"FirstName"`
	FistInt         int64  `ssorm_key:"ignore_write"`       // 書き込み対象外（計算フィールド等）
	LastName        spanner.NullString                      // NULL 許容
	TestTime        spanner.NullTime     `spanner:"TestTime"` // NULL を許容する場合は spanner.NullTime を使用
	TestSpannerTime spanner.NullTime     `spanner:"TestSpannerTime"`
	TagIDs          []spanner.NullString `spanner:"TagIds"`   // 配列型カラム
	Numbers         []int64              `spanner:"Numbers"`  // INT64 配列
	DeleteTime      spanner.NullTime     `spanner:"DeleteTime" ssorm_key:"delete_time"`
	CreateTime      time.Time            `spanner:"CreateTime" ssorm_key:"create_time"`
	UpdateTime      time.Time            `spanner:"UpdateTime" ssorm_key:"update_time"`
}

// Singer はサブクエリ付き SELECT テスト用のモデルです。
// Albums / Concerts をサブクエリで ARRAY として取得します。
type Singer struct {
	SingerId        int64 `ssorm_key:"primary"`
	FirstName       string
	LastName        spanner.NullString
	LastName2       spanner.NullString
	TestTime        spanner.NullTime     `spanner:"TestTime"` // NULL を許容する場合は spanner.NullTime を使用
	TestSpannerTime spanner.NullTime     `spanner:"TestSpannerTime"`
	TagIDs          []spanner.NullString `spanner:"TagIds"`
	Numbers         []int64              `spanner:"Numbers"`
	Albums          []*Albums            `spanner:"Albums"`    // ARRAY サブクエリ
	Concerts        []*Concerts          `spanner:"Concerts"`  // ARRAY サブクエリ
	DeleteTime      spanner.NullTime     `spanner:"DeleteTime" ssorm_key:"delete_time"`
	CreateTime      time.Time            `spanner:"CreateTime" ssorm_key:"create_time"`
	UpdateTime      time.Time            `spanner:"UpdateTime" ssorm_key:"update_time"`
}

// Albums は Albums テーブルに対応するモデルです。
// Singer のサブクエリとして使用されます。
type Albums struct {
	SingerId   int64
	AlbumId    int64
	Title      string
	DeleteTime spanner.NullTime `spanner:"DeleteTime" ssorm_key:"delete_time"`
}

// Concerts は Concerts テーブルに対応するモデルです。
// Singer のサブクエリとして使用されます。
type Concerts struct {
	SingerId   int64
	ConcertId  int64
	Price      int64
	DeleteTime spanner.NullTime `spanner:"DeleteTime" ssorm_key:"delete_time"`
}

// DataTypes は DataTypes テーブルに対応するモデルです。
// 各種データ型（BOOL, FLOAT64, DATE, ARRAY 等）の統合テストに使用します。
type DataTypes struct {
	DataTypesId  int64 `ssorm_key:"primary"`
	FirstName    string
	TestTime     spanner.NullTime
	ArrayString  []spanner.NullString // ARRAY<STRING> 型
	ArrayInt64   []int64              // ARRAY<INT64> 型
	ArrayFloat64 []float64            // ARRAY<FLOAT64> 型
	BoolValue    bool                 // BOOL 型
	FloatValue   float64              // FLOAT64 型
	DateValue    civil.Date           // DATE 型
	CreateTime   time.Time            `spanner:"CreateTime" ssorm_key:"create_time"`
	UpdateTime   time.Time            `spanner:"UpdateTime" ssorm_key:"update_time"`
	DeleteTime   spanner.NullTime     `spanner:"DeleteTime" ssorm_key:"delete_time"`
}
