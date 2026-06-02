package logger

// OutputQueryLogType はクエリログの出力種別を表す文字列型です。
type OutputQueryLogType string

const (
	// OutputQueryLogTypeNone はクエリログを一切出力しません。
	OutputQueryLogTypeNone OutputQueryLogType = "none"

	// OutputQueryLogTypeAll は全てのクエリログ（読み取り・書き込み）を出力します。
	OutputQueryLogTypeAll OutputQueryLogType = "all"

	// OutputQueryLogTypeReadOnly は SELECT クエリのログのみ出力します。
	OutputQueryLogTypeReadOnly OutputQueryLogType = "read"

	// OutputQueryLogTypeWriteOnly は INSERT/UPDATE/DELETE クエリのログのみ出力します。
	OutputQueryLogTypeWriteOnly OutputQueryLogType = "write"
)

// config はロガーの内部設定を保持します。
type config struct {
	// fields はログ出力時に付加されるカスタムフィールドです。
	fields map[string]any
	// outputQueryLogType はクエリログの出力種別です。
	outputQueryLogType OutputQueryLogType
}

// Option はロガー設定を変更するためのインターフェースです。
type Option interface {
	apply(conf *config)
}

// option は Option インターフェースの関数型実装です。
type option func(conf *config)

// apply は option 関数を実行します。
func (fn option) apply(conf *config) {
	fn(conf)
}

// newConfig はデフォルト設定で config を生成し、opts を順に適用して返します。
// デフォルトでは全クエリログ（OutputQueryLogTypeAll）が有効です。
func newConfig(opts ...Option) *config {
	conf := &config{
		outputQueryLogType: OutputQueryLogTypeAll,
	}

	for _, opt := range opts {
		opt.apply(conf)
	}

	return conf
}

// WithLogFields はログ出力に付加するカスタムフィールドを設定します。
// 例: WithLogFields(map[string]any{"service": "api", "env": "prod"})
func WithLogFields(fields map[string]any) Option {
	return option(func(conf *config) {
		conf.fields = fields
	})
}

// WithOutputQueryLogType はクエリログの出力種別を設定します。
// OutputQueryLogTypeNone / All / ReadOnly / WriteOnly から選択できます。
func WithOutputQueryLogType(t OutputQueryLogType) Option {
	return option(func(conf *config) {
		conf.outputQueryLogType = t
	})
}

// AllowReadLog は現在のログ種別で読み取りクエリのログ出力が許可されているかを返します。
// All または ReadOnly の場合に true を返します。
func (t OutputQueryLogType) AllowReadLog() bool {
	return t == OutputQueryLogTypeAll || t == OutputQueryLogTypeReadOnly
}

// AllowWriteLog は現在のログ種別で書き込みクエリのログ出力が許可されているかを返します。
// All または WriteOnly の場合に true を返します。
func (t OutputQueryLogType) AllowWriteLog() bool {
	return t == OutputQueryLogTypeAll || t == OutputQueryLogTypeWriteOnly
}
