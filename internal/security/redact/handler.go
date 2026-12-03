package redact

import (
	"context"
	"log/slog"
	"regexp"
	"strings"
)

var (
	dsnPattern    = regexp.MustCompile(`([^:/\s]+):([^@/\s]+)@tcp\(`)
	sensitiveKeys = []string{"password", "passphrase", "secret", "token", "dsn", "key"}
)

type Handler struct {
	next slog.Handler
}

func NewHandler(next slog.Handler) *Handler {
	return &Handler{next: next}
}

func (h *Handler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	clean := slog.NewRecord(r.Time, r.Level, scrubString(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		clean.AddAttrs(scrubAttr(a))
		return true
	})
	return h.next.Handle(ctx, clean)
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	redacted := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		redacted[i] = scrubAttr(a)
	}
	return &Handler{next: h.next.WithAttrs(redacted)}
}

func (h *Handler) WithGroup(name string) slog.Handler {
	return &Handler{next: h.next.WithGroup(name)}
}

func scrubAttr(a slog.Attr) slog.Attr {
	lower := strings.ToLower(a.Key)
	for _, k := range sensitiveKeys {
		if strings.Contains(lower, k) {
			return slog.String(a.Key, "[REDACTED]")
		}
	}
	if a.Value.Kind() == slog.KindString {
		return slog.String(a.Key, scrubString(a.Value.String()))
	}
	return a
}

func scrubString(s string) string {
	return dsnPattern.ReplaceAllString(s, "$1:[REDACTED]@tcp(")
}