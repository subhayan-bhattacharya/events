// Package logging configures structured log/slog logging and carries
// request-scoped loggers through context.Context.
package logging

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
)

type loggerContextKey struct{}
type requestIDContextKey struct{}
type userIDHolderContextKey struct{}

// New builds a structured slog.Logger writing to w with the given format
// ("json" or "text") and minimum level ("debug", "info", "warn", or "error").
// Empty values default to "json" and "info".
func New(w io.Writer, format, level string) (*slog.Logger, error) {
	slogLevel, err := ParseLevel(level)
	if err != nil {
		return nil, err
	}

	opts := &slog.HandlerOptions{
		Level: slogLevel,
	}

	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "json":
		return slog.New(slog.NewJSONHandler(w, opts)), nil
	case "text":
		return slog.New(slog.NewTextHandler(w, opts)), nil
	default:
		return nil, fmt.Errorf("invalid log format %q: expected json or text", format)
	}
}

// ParseLevel converts a level name into a slog.Level. An empty string defaults
// to slog.LevelInfo.
func ParseLevel(level string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid log level %q: expected debug, info, warn, or error", level)
	}
}

// WithLogger returns a derived context carrying logger.
func WithLogger(ctx context.Context, logger *slog.Logger) context.Context {
	if logger == nil {
		return ctx
	}
	return context.WithValue(ctx, loggerContextKey{}, logger)
}

// FromContext returns the request-scoped logger stored in ctx, or slog.Default()
// if none is present.
func FromContext(ctx context.Context) *slog.Logger {
	if ctx != nil {
		if logger, ok := ctx.Value(loggerContextKey{}).(*slog.Logger); ok && logger != nil {
			return logger
		}
	}
	return slog.Default()
}

// WithAttrs returns a derived context whose logger includes attrs on every
// subsequent log record.
func WithAttrs(ctx context.Context, attrs ...any) context.Context {
	return WithLogger(ctx, FromContext(ctx).With(attrs...))
}

// WithRequestID stores requestID on ctx and attaches it to the context logger.
func WithRequestID(ctx context.Context, requestID string) context.Context {
	ctx = context.WithValue(ctx, requestIDContextKey{}, requestID)
	return WithAttrs(ctx, "request_id", requestID)
}

// RequestIDFromContext returns the request ID stored in ctx, if any.
func RequestIDFromContext(ctx context.Context) (string, bool) {
	if ctx == nil {
		return "", false
	}
	id, ok := ctx.Value(requestIDContextKey{}).(string)
	return id, ok && id != ""
}

// WithUserIDHolder attaches a mutable holder so downstream auth middleware can
// record the authenticated user ID for the outer HTTP request completion log.
func WithUserIDHolder(ctx context.Context) (context.Context, func() string) {
	var holder atomic.Pointer[string]
	ctx = context.WithValue(ctx, userIDHolderContextKey{}, &holder)
	return ctx, func() string {
		if p := holder.Load(); p != nil {
			return *p
		}
		return ""
	}
}

// SetUserID records userID in the holder attached by WithUserIDHolder, if one
// is present, and attaches user_id to the context logger.
func SetUserID(ctx context.Context, userID string) context.Context {
	if holder, ok := ctx.Value(userIDHolderContextKey{}).(*atomic.Pointer[string]); ok && holder != nil {
		id := userID
		holder.Store(&id)
	}
	return WithAttrs(ctx, "user_id", userID)
}
