package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/subhayan-bhattacharya/events/api/internal/logging"
)

func parseJSONLogs(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var records []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("unmarshal log line %q: %v", line, err)
		}
		records = append(records, rec)
	}
	return records
}

func TestRequestLoggerSetsHeaderLogsFieldsAndRedactsSecrets(t *testing.T) {
	var buf bytes.Buffer
	logger, err := logging.New(&buf, "json", "debug")
	if err != nil {
		t.Fatalf("logging.New() error: %v", err)
	}

	handler := RequestLogger(logger)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := logging.SetUserID(r.Context(), "user-999")
		logging.FromContext(ctx).Debug("inside handler")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))

	req := httptest.NewRequest(http.MethodPost, "/api/events?secret=super-secret-query", nil)
	req.Header.Set("Cookie", "__Host-session=super-secret-cookie")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	reqID := rec.Header().Get(requestIDHeader)
	if reqID == "" {
		t.Fatal("expected X-Request-ID response header to be set")
	}

	raw := buf.String()
	if strings.Contains(raw, "super-secret-query") {
		t.Errorf("log output leaked query string: %s", raw)
	}
	if strings.Contains(raw, "super-secret-cookie") {
		t.Errorf("log output leaked cookie value: %s", raw)
	}

	records := parseJSONLogs(t, &buf)
	if len(records) < 3 {
		t.Fatalf("got %d log records, want at least 3 (started, handler, completed): %s", len(records), raw)
	}

	completed := records[len(records)-1]
	if completed["msg"] != "http request completed" {
		t.Errorf("last msg = %v, want \"http request completed\"", completed["msg"])
	}
	if completed["level"] != "INFO" {
		t.Errorf("level = %v, want \"INFO\"", completed["level"])
	}
	if completed["request_id"] != reqID {
		t.Errorf("request_id = %v, want %q", completed["request_id"], reqID)
	}
	if completed["user_id"] != "user-999" {
		t.Errorf("user_id = %v, want \"user-999\"", completed["user_id"])
	}
	if completed["method"] != http.MethodPost {
		t.Errorf("method = %v, want POST", completed["method"])
	}
	if completed["path"] != "/api/events" {
		t.Errorf("path = %v, want \"/api/events\"", completed["path"])
	}
	if completed["status"] != float64(http.StatusCreated) {
		t.Errorf("status = %v, want %d", completed["status"], http.StatusCreated)
	}
	if completed["bytes"] != float64(len(`{"ok":true}`)) {
		t.Errorf("bytes = %v, want %d", completed["bytes"], len(`{"ok":true}`))
	}
	if _, ok := completed["duration_ms"].(float64); !ok {
		t.Errorf("expected numeric duration_ms, got %T (%v)", completed["duration_ms"], completed["duration_ms"])
	}
}

func TestRequestLoggerLevelMatchesStatus(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		wantLevel string
	}{
		{name: "200 info", status: http.StatusOK, wantLevel: "INFO"},
		{name: "404 warn", status: http.StatusNotFound, wantLevel: "WARN"},
		{name: "500 error", status: http.StatusInternalServerError, wantLevel: "ERROR"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			logger, err := logging.New(&buf, "json", "info")
			if err != nil {
				t.Fatalf("logging.New() error: %v", err)
			}

			handler := RequestLogger(logger)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
			}))

			req := httptest.NewRequest(http.MethodGet, "/api/test", nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			records := parseJSONLogs(t, &buf)
			if len(records) != 1 {
				t.Fatalf("got %d log records, want 1: %s", len(records), buf.String())
			}
			if records[0]["level"] != tt.wantLevel {
				t.Errorf("level = %v, want %q", records[0]["level"], tt.wantLevel)
			}
			if records[0]["status"] != float64(tt.status) {
				t.Errorf("status = %v, want %d", records[0]["status"], tt.status)
			}
		})
	}
}
