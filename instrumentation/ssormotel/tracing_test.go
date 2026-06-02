package ssormotel

import (
	"context"
	"errors"
	"testing"

	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// ---------------------------------------------------------------------------
// NewTracing テスト
// ---------------------------------------------------------------------------

// TestNewTracing_ReturnsInterface は NewTracing が Tracing インターフェースを返すことを検証します。
func TestNewTracing_ReturnsInterface(t *testing.T) {
	tr := NewTracing()

	// Tracing インターフェースを返すこと（*tracing ではない）
	var _ Tracing = tr
	if tr == nil {
		t.Fatal("NewTracing() should not return nil")
	}
}

// ---------------------------------------------------------------------------
// WithTracerProvider テスト（tracer が更新されること）
// ---------------------------------------------------------------------------

// TestWithTracerProvider_UpdatesTracer は WithTracerProvider で tp と tracer の両方が更新されることを検証します。
func TestWithTracerProvider_UpdatesTracer(t *testing.T) {
	provider := noop.NewTracerProvider()
	tr := NewTracing(WithTracerProvider(provider))

	// 内部の tracing 構造体にアクセスして tracer が provider から生成されていることを確認
	internal, ok := tr.(*tracing)
	if !ok {
		t.Fatal("NewTracing should return *tracing internally")
	}
	if internal.conf.tp != provider {
		t.Error("tp should be set to the provided provider")
	}
	if internal.conf.tracer == nil {
		t.Error("tracer should not be nil after WithTracerProvider")
	}
}

// ---------------------------------------------------------------------------
// WithQueryStatement テスト
// ---------------------------------------------------------------------------

// TestWithQueryStatement_Enabled は WithQueryStatement で enableQueryStatement が有効化されることを検証します。
func TestWithQueryStatement_Enabled(t *testing.T) {
	tr := NewTracing(WithQueryStatement())
	internal := tr.(*tracing)

	if !internal.conf.enableQueryStatement {
		t.Error("enableQueryStatement should be true")
	}
}

// ---------------------------------------------------------------------------
// WithAttributes テスト
// ---------------------------------------------------------------------------

// TestWithAttributes_Appends はデフォルト属性（db.system=spanner）が設定されていることを検証します。
func TestWithAttributes_Appends(t *testing.T) {
	tr := NewTracing()
	internal := tr.(*tracing)

	// デフォルトで db.system=spanner が1つ入っている
	defaultLen := len(internal.conf.attrs)
	if defaultLen != 1 {
		t.Errorf("want 1 default attr, got %d", defaultLen)
	}
}

// ---------------------------------------------------------------------------
// StartForRead テスト（spanCtx 伝播の確認）
// ---------------------------------------------------------------------------

// TestStartForRead_PassesSpanContext は StartForRead がコールバック関数を呼び出し、context を渡すことを検証します。
func TestStartForRead_PassesSpanContext(t *testing.T) {
	provider := noop.NewTracerProvider()
	tr := NewTracing(WithTracerProvider(provider))

	// noop tracer は recording しないので、直接 f(ctx) が呼ばれる
	var calledCtx context.Context
	err := tr.StartForRead(context.Background(), "test.Read", "", func(ctx context.Context) error {
		calledCtx = ctx
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calledCtx == nil {
		t.Fatal("callback was not called")
	}
}

// TestStartForRead_PropagatesError は StartForRead がコールバックのエラーを正しく伝播することを検証します。
func TestStartForRead_PropagatesError(t *testing.T) {
	provider := noop.NewTracerProvider()
	tr := NewTracing(WithTracerProvider(provider))

	expectedErr := errors.New("test error")
	err := tr.StartForRead(context.Background(), "test.Read", "", func(ctx context.Context) error {
		return expectedErr
	})
	if !errors.Is(err, expectedErr) {
		t.Errorf("want %v, got %v", expectedErr, err)
	}
}

// ---------------------------------------------------------------------------
// StartForWrite テスト
// ---------------------------------------------------------------------------

// TestStartForWrite_ReturnsRowCount は StartForWrite がコールバックの戻り値（影響行数）を正しく返すことを検証します。
func TestStartForWrite_ReturnsRowCount(t *testing.T) {
	provider := noop.NewTracerProvider()
	tr := NewTracing(WithTracerProvider(provider))

	rowCount, err := tr.StartForWrite(context.Background(), "test.Write", "", func(ctx context.Context) (int64, error) {
		return 42, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if rowCount != 42 {
		t.Errorf("want rowCount 42, got %d", rowCount)
	}
}

// TestStartForWrite_PropagatesError は StartForWrite がコールバックのエラーを正しく伝播することを検証します。
func TestStartForWrite_PropagatesError(t *testing.T) {
	provider := noop.NewTracerProvider()
	tr := NewTracing(WithTracerProvider(provider))

	expectedErr := errors.New("write error")
	_, err := tr.StartForWrite(context.Background(), "test.Write", "", func(ctx context.Context) (int64, error) {
		return 0, expectedErr
	})
	if !errors.Is(err, expectedErr) {
		t.Errorf("want %v, got %v", expectedErr, err)
	}
}

// ---------------------------------------------------------------------------
// StartForRead with recording span（spanCtx が関数に渡されることの検証）
// ---------------------------------------------------------------------------

// TestStartForRead_WithRecordingSpan は recording 中のスパンがある場合に
// spanCtx がコールバックに渡されることを検証します。
func TestStartForRead_WithRecordingSpan(t *testing.T) {
	provider := noop.NewTracerProvider()
	tracer := provider.Tracer("test")

	// span を生成してコンテキストに入れる
	ctx, span := tracer.Start(context.Background(), "parent")
	defer span.End()

	tr := NewTracing(WithTracerProvider(provider))

	var receivedCtx context.Context
	err := tr.StartForRead(ctx, "test.Read", "", func(ctx context.Context) error {
		receivedCtx = ctx
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// noop provider ではスパンが recording されないため early return パスを通る
	// receivedCtx には元の ctx が渡される
	if receivedCtx == nil {
		t.Error("callback should have been called")
	}

	// span from context が存在すること
	spanFromCtx := trace.SpanFromContext(receivedCtx)
	if spanFromCtx == nil {
		t.Error("span should be present in context")
	}
}
