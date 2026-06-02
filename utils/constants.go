package utils

// SpannerKey は Spanner のカラム名マッピングに使用する構造体タグキーです。
// 例: `spanner:"ColumnName"`
const SpannerKey string = "spanner"

// SsormTagKey は SSORM 固有の構造体タグキーです。
// 例: `ssorm_key:"primary"`
const SsormTagKey string = "ssorm_key"

// SsormTagPrimary は主キーフィールドを示すタグ値です。
// WHERE 条件の自動生成に使用されます。
const SsormTagPrimary string = "primary"

// SsormTagCreateTime は作成日時フィールドを示すタグ値です。
// INSERT 時に CURRENT_TIMESTAMP() が自動設定されます。
const SsormTagCreateTime string = "create_time"

// SsormTagUpdateTime は更新日時フィールドを示すタグ値です。
// INSERT/UPDATE 時に CURRENT_TIMESTAMP() が自動設定されます。
const SsormTagUpdateTime string = "update_time"

// SsormTagDeleteTime は削除日時フィールドを示すタグ値です。
// ソフトデリート時に CURRENT_TIMESTAMP() が設定されます。
// SELECT 時には自動的に「DeleteTime IS NULL」条件が付与されます。
const SsormTagDeleteTime string = "delete_time"

// SsormTagIgnoreWrite は書き込み対象外フィールドを示すタグ値です。
// INSERT/UPDATE クエリから除外されます。
const SsormTagIgnoreWrite string = "ignore_write"

// SsormTagNullableWrite は NULL 書き込み許可フィールドを示すタグ値です。
// 通常の Nullable フィールドは Valid=false の場合 INSERT/UPDATE から除外されますが、
// このタグが付いたフィールドは Valid=false でも NULL として書き込まれます。
const SsormTagNullableWrite string = "nullable_write"
