package logging

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestNewAndParseLevel(t *testing.T) {
	tests := []struct {
		name    string
		format  string
		level   string
		wantErr bool
	}{
		{name: "defaults", format: "", level: ""},
		{name: "json debug", format: "json", level: "debug"},
		{name: "text warn", format: "TEXT", level: "WARN"},
		{name: "warning alias", format: "json", level: "warning"},
		{name: "error level", format: "text", level: "error"},
		{name: "bad format", format: "yaml", level: "info", wantErr: true},
		{name: "bad level", format: "json", level: "trace", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger, err := New(&buf, tt.format, tt.level)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("New(%q, %q) error = nil, want error", tt.format, tt.level)
				}
				return
			}
			if err != nil {
				t.Fatalf("New(%q, %q) unexpected error: %v", tt.format, tt.level, err)
			}
			if logger == nil {
				t.Fatalf("New(%q, %q) returned nil logger", tt.format, tt.level)
			}
		})
	}
}

func TestContextLoggerRequestIDAndUserID(t *testing.T) {
	var buf bytes.Buffer
	base, err := New(&buf, "json", "debug")
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	ctx := WithLogger(context.Background(), base)
	ctx = WithRequestID(ctx, "req-123")
	ctx, getUserID := WithUserIDHolder(ctx)

	if id, ok := RequestIDFromContext(ctx); !ok || id != "req-123" {
		t.Fatalf("RequestIDFromContext() = (%q, %v), want (\"req-123\", true)", id, ok)
	}
	if got := getUserID(); got != "" {
		t.Fatalf("getUserID() before SetUserID = %q, want empty", got)
	}

	ctx = SetUserID(ctx, "user-456")
	if got := getUserID(); got != "user-456" {
		t.Fatalf("getUserID() after SetUserID = %q, want \"user-456\"", got)
	}

	FromContext(ctx).Info("test message", "extra", "value")

	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("decode JSON log line: %v (raw: %s)", err, buf.String())
	}
	if rec["msg"] != "test message" {
		t.Errorf("msg = %v, want \"test message\"", rec["msg"])
	}
	if rec["request_id"] != "req-123" {
		t.Errorf("request_id = %v, want \"req-123\"", rec["request_id"])
	}
	if rec["user_id"] != "user-456" {
		t.Errorf("user_id = %v, want \"user-456\"", rec["user_id"])
	}
	if rec["extra"] != "value" {
		t.Errorf("extra = %v, want \"value\"", rec["extra"])
	}
}

func TestFromContextFallsBackToDefault(t *testing.T) {
	if got := FromContext(context.Background()); got != slog.Default() {
		t.Fatalf("FromContext(empty) did not return slog.Default()")
	}
	if got := FromContext(nil); got != slog.Default() {
		t.Fatalf("FromContext(nil) did not return slog.Default()")
	}
}

func TestLevelFiltering(t *testing.T) {
	var buf bytes.Buffer
	logger, err := New(&buf, "text", "warn")
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	logger.Debug("hidden debug")
	logger.Info("hidden info")
	logger.Warn("visible warn")

	out := buf.String()
	if strings.Contains(out, "hidden") {
		t.Errorf("expected debug/info to be filtered out, got: %s", out)
	}
	if !strings.Contains(out, "visible warn") {
		t.Errorf("expected warn message to be logged, got: %s", out)
	}
}
