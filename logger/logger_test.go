package logger

import (
	"context"
	"errors"
	"testing"
)

// ---------------------------------------------------------------------------
// NewLogger テスト
// ---------------------------------------------------------------------------

// TestNewLogger_Default はデフォルト設定で Logger が正しく生成されることを検証します。
func TestNewLogger_Default(t *testing.T) {
	l := NewLogger()
	if l == nil {
		t.Fatal("NewLogger() should not return nil")
	}
	if l.conf.outputQueryLogType != OutputQueryLogTypeAll {
		t.Errorf("default outputQueryLogType should be 'all', got %q", l.conf.outputQueryLogType)
	}
	if l.conf.fields != nil {
		t.Error("default fields should be nil")
	}
}

// ---------------------------------------------------------------------------
// WithLogFields テスト
// ---------------------------------------------------------------------------

// TestWithLogFields は WithLogFields でカスタムフィールドが設定されることを検証します。
func TestWithLogFields(t *testing.T) {
	fields := map[string]any{"service": "test"}
	l := NewLogger(WithLogFields(fields))

	if l.conf.fields["service"] != "test" {
		t.Errorf("want fields[service]='test', got %v", l.conf.fields["service"])
	}
}

// ---------------------------------------------------------------------------
// WithOutputQueryLogType テスト
// ---------------------------------------------------------------------------

// TestWithOutputQueryLogType は WithOutputQueryLogType でログ種別が設定されることを検証します。
func TestWithOutputQueryLogType(t *testing.T) {
	l := NewLogger(WithOutputQueryLogType(OutputQueryLogTypeReadOnly))
	if l.conf.outputQueryLogType != OutputQueryLogTypeReadOnly {
		t.Errorf("want 'read', got %q", l.conf.outputQueryLogType)
	}
}

// ---------------------------------------------------------------------------
// AllowReadLog / AllowWriteLog テスト
// ---------------------------------------------------------------------------

// TestAllowReadLog は各ログ種別で読み取りログの許可状態が正しいことを検証します。
func TestAllowReadLog(t *testing.T) {
	tests := []struct {
		logType OutputQueryLogType
		expect  bool
	}{
		{OutputQueryLogTypeAll, true},
		{OutputQueryLogTypeReadOnly, true},
		{OutputQueryLogTypeWriteOnly, false},
		{OutputQueryLogTypeNone, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.logType), func(t *testing.T) {
			if got := tt.logType.AllowReadLog(); got != tt.expect {
				t.Errorf("AllowReadLog(%q) = %v, want %v", tt.logType, got, tt.expect)
			}
		})
	}
}

// TestAllowWriteLog は各ログ種別で書き込みログの許可状態が正しいことを検証します。
func TestAllowWriteLog(t *testing.T) {
	tests := []struct {
		logType OutputQueryLogType
		expect  bool
	}{
		{OutputQueryLogTypeAll, true},
		{OutputQueryLogTypeReadOnly, false},
		{OutputQueryLogTypeWriteOnly, true},
		{OutputQueryLogTypeNone, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.logType), func(t *testing.T) {
			if got := tt.logType.AllowWriteLog(); got != tt.expect {
				t.Errorf("AllowWriteLog(%q) = %v, want %v", tt.logType, got, tt.expect)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// ReadLog / WriteLog — ログ種別による出力制御テスト
// 全パターンでパニックしないことを確認します。
// （zerolog は context にロガーがなくても安全に動作します）
// ---------------------------------------------------------------------------

// TestReadLog_NoPanic は ReadLog が全ログ種別でパニックしないことを検証します。
func TestReadLog_NoPanic(t *testing.T) {
	tests := []struct {
		name    string
		logType OutputQueryLogType
	}{
		{"all", OutputQueryLogTypeAll},
		{"read", OutputQueryLogTypeReadOnly},
		{"write", OutputQueryLogTypeWriteOnly},
		{"none", OutputQueryLogTypeNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := NewLogger(WithOutputQueryLogType(tt.logType))
			l.ReadLog(context.Background(), "SELECT * FROM %s", "test")
		})
	}
}

// TestWriteLog_NoPanic は WriteLog が全ログ種別でパニックしないことを検証します。
func TestWriteLog_NoPanic(t *testing.T) {
	tests := []struct {
		name    string
		logType OutputQueryLogType
	}{
		{"all", OutputQueryLogTypeAll},
		{"read", OutputQueryLogTypeReadOnly},
		{"write", OutputQueryLogTypeWriteOnly},
		{"none", OutputQueryLogTypeNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l := NewLogger(WithOutputQueryLogType(tt.logType))
			l.WriteLog(context.Background(), "INSERT INTO %s", "test")
		})
	}
}

// TestErrorLog_NoPanic は ErrorLog がパニックしないことを検証します。
func TestErrorLog_NoPanic(t *testing.T) {
	l := NewLogger()
	l.ErrorLog(context.Background(), errors.New("test error"), "operation %s failed", "insert")
}

// ---------------------------------------------------------------------------
// 複数オプション同時適用テスト
// ---------------------------------------------------------------------------

// TestMultipleOptions は複数オプションが正しく同時適用されることを検証します。
func TestMultipleOptions(t *testing.T) {
	fields := map[string]any{"env": "test"}
	l := NewLogger(
		WithLogFields(fields),
		WithOutputQueryLogType(OutputQueryLogTypeWriteOnly),
	)
	if l.conf.outputQueryLogType != OutputQueryLogTypeWriteOnly {
		t.Errorf("want 'write', got %q", l.conf.outputQueryLogType)
	}
	if l.conf.fields["env"] != "test" {
		t.Errorf("want fields[env]='test', got %v", l.conf.fields["env"])
	}
}
