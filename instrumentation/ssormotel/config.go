package ssormotel

import (
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	semconv "go.opentelemetry.io/otel/semconv/v1.10.0"
	"go.opentelemetry.io/otel/trace"
)

// name はこのインストルメンテーションライブラリの識別名です。
// OpenTelemetry の Tracer 名として使用されます。
const (
	name = "github.com/10antz-inc/ssorm/v2/instrumentation/ssormotel"
)

// config はトレーシングの内部設定を保持します。
type config struct {
	// tp は TracerProvider です。
	tp trace.TracerProvider
	// tracer は tp から生成された Tracer です。
	tracer trace.Tracer

	// attrs はスパンに付与される属性のリストです。
	// デフォルトで db.system=spanner が含まれます。
	attrs []attribute.KeyValue
	// enableQueryStatement が true の場合、スパンに SQL ステートメントを記録します。
	enableQueryStatement bool
}

// Option はトレーシング設定を変更するためのインターフェースです。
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
// デフォルト設定:
//   - TracerProvider: otel.GetTracerProvider()（グローバル）
//   - attrs: [db.system=spanner]
//   - enableQueryStatement: false
func newConfig(opts ...Option) *config {
	tp := otel.GetTracerProvider()
	conf := &config{
		tp:     tp,
		tracer: tp.Tracer(name),
		attrs: []attribute.KeyValue{
			semconv.DBSystemKey.String("spanner"),
		},
		enableQueryStatement: false,
	}
	for _, opt := range opts {
		opt.apply(conf)
	}
	return conf
}

// WithAttributes はスパンに付与する追加属性を設定します。
// デフォルトの db.system=spanner に追加されます。
func WithAttributes(attrs ...attribute.KeyValue) Option {
	return option(func(conf *config) {
		conf.attrs = append(conf.attrs, attrs...)
	})
}

// WithTracerProvider はカスタム TracerProvider を設定します。
// tp と tracer の両方が更新されます。
func WithTracerProvider(provider trace.TracerProvider) Option {
	return option(func(conf *config) {
		conf.tp = provider
		conf.tracer = provider.Tracer(name)
	})
}

// WithQueryStatement はスパンに SQL ステートメントを記録する機能を有効化します。
// 有効時、db.statement 属性にクエリ文字列が付与されます。
func WithQueryStatement() Option {
	return option(func(conf *config) {
		conf.enableQueryStatement = true
	})
}
