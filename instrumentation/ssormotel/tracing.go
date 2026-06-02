package ssormotel

import (
	"context"

	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.10.0"
	"go.opentelemetry.io/otel/trace"
)

type (
	// Read は読み取り操作のコールバック関数型です。
	// context を受け取り、エラーを返します。
	Read func(ctx context.Context) error

	// Write は書き込み操作のコールバック関数型です。
	// context を受け取り、影響行数とエラーを返します。
	Write func(ctx context.Context) (int64, error)
)

// Tracing は OpenTelemetry トレーシングのインターフェースです。
// 読み取り（SELECT）と書き込み（INSERT/UPDATE/DELETE）操作にスパンを付与します。
type Tracing interface {
	// StartForRead は読み取り操作をスパンで囲んで実行します。
	StartForRead(ctx context.Context, spanName, statement string, f Read) error
	// StartForWrite は書き込み操作をスパンで囲んで実行し、影響行数を返します。
	StartForWrite(ctx context.Context, spanName, statement string, f Write) (int64, error)
}

// tracing は Tracing インターフェースの内部実装です。
type tracing struct {
	conf *config

	// spanOpts はスパン開始時に適用されるオプションです。
	// SpanKind=Client と設定済み属性が含まれます。
	spanOpts []trace.SpanStartOption
}

// NewTracing は新しい Tracing インスタンスを生成します。
// opts で TracerProvider・属性・クエリステートメント記録を設定できます。
func NewTracing(opts ...Option) Tracing {
	conf := newConfig(opts...)

	return &tracing{
		conf: conf,

		spanOpts: []trace.SpanStartOption{
			trace.WithSpanKind(trace.SpanKindClient),
			trace.WithAttributes(conf.attrs...),
		},
	}
}

// StartForRead は読み取り操作にスパンを付与して実行します。
// スパンが recording 状態でない場合は、スパンを作成せず直接 f(ctx) を呼び出します。
// enableQueryStatement が有効かつ statement が非空の場合、db.statement 属性をスパンに付与します。
// エラー発生時はスパンにエラーステータスを記録します。
func (t *tracing) StartForRead(ctx context.Context, spanName, statement string, f Read) error {
	if !trace.SpanFromContext(ctx).IsRecording() {
		return f(ctx)
	}

	spanOpts := t.spanOpts
	if t.conf.enableQueryStatement && statement != "" {
		spanOpts = append(spanOpts, trace.WithAttributes(semconv.DBStatementKey.String(statement)))
	}

	spanCtx, span := t.conf.tracer.Start(ctx, spanName, spanOpts...)
	defer span.End()

	if err := f(spanCtx); err != nil {
		recordError(spanCtx, span, err)
		return err
	}
	return nil
}

// StartForWrite は書き込み操作にスパンを付与して実行します。
// スパンが recording 状態でない場合は、スパンを作成せず直接 f(ctx) を呼び出します。
// enableQueryStatement が有効かつ statement が非空の場合、db.statement 属性をスパンに付与します。
// エラー発生時はスパンにエラーステータスを記録します。
func (t *tracing) StartForWrite(ctx context.Context, spanName, statement string, f Write) (int64, error) {
	if !trace.SpanFromContext(ctx).IsRecording() {
		return f(ctx)
	}

	spanOpts := t.spanOpts
	if t.conf.enableQueryStatement && statement != "" {
		spanOpts = append(spanOpts, trace.WithAttributes(semconv.DBStatementKey.String(statement)))
	}

	ctx, span := t.conf.tracer.Start(ctx, spanName, spanOpts...)
	defer span.End()

	row, err := f(ctx)
	if err != nil {
		recordError(ctx, span, err)
		return row, err
	}
	return row, nil
}

// recordError はスパンにエラー情報とエラーステータスを記録します。
func recordError(_ context.Context, span trace.Span, err error) {
	span.RecordError(err)
	span.SetStatus(codes.Error, err.Error())
}
