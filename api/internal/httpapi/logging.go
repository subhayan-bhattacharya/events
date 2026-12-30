package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/logging"
)

const requestIDHeader = "X-Request-ID"

type statusRecorder struct {
	http.ResponseWriter
	status      int
	bytes       int
	wroteHeader bool
}

func (sr *statusRecorder) WriteHeader(code int) {
	if sr.wroteHeader {
		return
	}
	sr.status = code
	sr.wroteHeader = true
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRecorder) Write(p []byte) (int, error) {
	if !sr.wroteHeader {
		sr.WriteHeader(http.StatusOK)
	}
	n, err := sr.ResponseWriter.Write(p)
	sr.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController access the underlying ResponseWriter.
func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

// RequestLogger wraps next with structured request/response logging and assigns
// a fresh X-Request-ID header to every request. It logs r.URL.Path (never raw
// query strings, Cookie headers, or request bodies) so tokens and secrets
// cannot leak into logs.
func RequestLogger(base *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			reqID := uuid.NewString()
			w.Header().Set(requestIDHeader, reqID)

			logger := base
			if logger == nil {
				logger = slog.Default()
			}
			ctx := logging.WithLogger(r.Context(), logger)
			ctx = logging.WithRequestID(ctx, reqID)
			ctx, getUserID := logging.WithUserIDHolder(ctx)
			r = r.WithContext(ctx)

			reqLogger := logging.FromContext(ctx)
			reqLogger.Debug("http request started",
				"method", r.Method,
				"path", r.URL.Path,
				"remote_addr", r.RemoteAddr,
				"user_agent", r.UserAgent(),
			)

			rec := &statusRecorder{
				ResponseWriter: w,
				status:         http.StatusOK,
			}
			next.ServeHTTP(rec, r)

			durationMS := float64(time.Since(start).Microseconds()) / 1000.0
			attrs := []any{
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"bytes", rec.bytes,
				"duration_ms", durationMS,
			}
			if r.Pattern != "" {
				attrs = append(attrs, "route", r.Pattern)
			}
			if userID := getUserID(); userID != "" {
				attrs = append(attrs, "user_id", userID)
			}

			switch {
			case rec.status >= http.StatusInternalServerError:
				reqLogger.Error("http request completed", attrs...)
			case rec.status >= http.StatusBadRequest:
				reqLogger.Warn("http request completed", attrs...)
			default:
				reqLogger.Info("http request completed", attrs...)
			}
		})
	}
}
