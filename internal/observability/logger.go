package observability

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"

	"go.opentelemetry.io/otel/trace"

	"github.com/ianmckee66/L200-ianmckee/internal/privacy"
)

// Logger wraps Go's structured JSON slog.Logger and automatically scrubs PII
// via privacy.Redactor and enriches entries with OpenTelemetry trace/span IDs.
type Logger struct {
	slog     *slog.Logger
	redactor privacy.Redactor
}

// NewLogger creates a structured JSON logger writing to w (defaults to os.Stdout).
func NewLogger(w io.Writer, redactor privacy.Redactor) *Logger {
	if w == nil {
		w = os.Stdout
	}
	if redactor == nil {
		redactor = privacy.NewRegexRedactor()
	}
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})
	return &Logger{
		slog:     slog.New(handler),
		redactor: redactor,
	}
}

// Info emits a structured JSON info log with trace correlation and PII redaction.
func (l *Logger) Info(ctx context.Context, msg string, attrs ...slog.Attr) {
	l.log(ctx, slog.LevelInfo, msg, attrs...)
}

// Warn emits a structured JSON warning log with trace correlation and PII redaction.
func (l *Logger) Warn(ctx context.Context, msg string, attrs ...slog.Attr) {
	l.log(ctx, slog.LevelWarn, msg, attrs...)
}

// Error emits a structured JSON error log with trace correlation and PII redaction.
func (l *Logger) Error(ctx context.Context, msg string, attrs ...slog.Attr) {
	l.log(ctx, slog.LevelError, msg, attrs...)
}

func (l *Logger) log(ctx context.Context, level slog.Level, msg string, attrs ...slog.Attr) {
	redactedMsg := l.redactor.Redact(ctx, msg)
	all := make([]slog.Attr, 0, len(attrs)+2)

	if sc := trace.SpanFromContext(ctx).SpanContext(); sc.IsValid() {
		all = append(all,
			slog.String("trace_id", sc.TraceID().String()),
			slog.String("span_id", sc.SpanID().String()),
		)
	}

	for _, a := range attrs {
		all = append(all, l.redactAttr(ctx, a))
	}
	l.slog.LogAttrs(ctx, level, redactedMsg, all...)
}

func (l *Logger) redactAttr(ctx context.Context, a slog.Attr) slog.Attr {
	switch a.Value.Kind() {
	case slog.KindString:
		return slog.String(a.Key, l.redactor.Redact(ctx, a.Value.String()))
	case slog.KindAny:
		b, err := json.Marshal(a.Value.Any())
		if err != nil {
			return a
		}
		return slog.String(a.Key, l.redactor.Redact(ctx, string(b)))
	default:
		return a
	}
}
