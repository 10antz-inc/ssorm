package logger

import (
	"context"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// Logger は SSORM のクエリログとエラーログを出力する構造体です。
// config の設定に従ってログ出力を制御します。
type Logger struct {
	conf *config
}

// NewLogger は新しい Logger を生成します。
// opts で WithLogFields / WithOutputQueryLogType を指定して設定をカスタマイズできます。
func NewLogger(opts ...Option) *Logger {
	return &Logger{
		conf: newConfig(opts...),
	}
}

// ctx は context から zerolog.Logger を取得し、カスタムフィールドを付加して返します。
// context にロガーが設定されていない場合はグローバルロガーが使用されます。
func (l *Logger) ctx(ctx context.Context) *zerolog.Logger {
	logger := log.Ctx(ctx).With().Logger()
	return &logger
}

// ReadLog は SELECT クエリのログを Info レベルで出力します。
// outputQueryLogType が All または ReadOnly の場合のみ出力されます。
func (l *Logger) ReadLog(ctx context.Context, format string, v ...any) {
	if l.conf.outputQueryLogType.AllowReadLog() {
		l.ctx(ctx).Info().Fields(l.conf.fields).Msgf(format, v...)
	}
}

// WriteLog は INSERT/UPDATE/DELETE クエリのログを Info レベルで出力します。
// outputQueryLogType が All または WriteOnly の場合のみ出力されます。
func (l *Logger) WriteLog(ctx context.Context, format string, v ...any) {
	if l.conf.outputQueryLogType.AllowWriteLog() {
		l.ctx(ctx).Info().Fields(l.conf.fields).Msgf(format, v...)
	}
}

// ErrorLog はエラーログを Error レベルで出力します。
// ログ種別に関係なく常に出力されます。
func (l *Logger) ErrorLog(ctx context.Context, err error, format string, v ...any) {
	l.ctx(ctx).Error().Fields(l.conf.fields).AnErr("error", err).Msgf(format, v...)
}
