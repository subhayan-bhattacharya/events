package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/subhayan-bhattacharya/events/api/internal/logging"
)

const maxJSONBodyBytes = 64 << 10 // 64 KiB

// ErrorResponse is the standard JSON error envelope for feature endpoints.
type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail describes a machine-readable error code, human-readable message,
// and optional field-level validation messages keyed by JSON field name.
type ErrorDetail struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, ErrorResponse{
		Error: ErrorDetail{
			Code:    code,
			Message: message,
		},
	})
}

func writeValidationError(w http.ResponseWriter, fields map[string]string) {
	writeJSON(w, http.StatusBadRequest, ErrorResponse{
		Error: ErrorDetail{
			Code:    "validation_failed",
			Message: "Some fields are invalid.",
			Fields:  fields,
		},
	})
}

// decodeJSON validates the Content-Type, enforces the 64 KiB body limit, and
// decodes a single JSON value into dst without unknown fields. When decoding
// fails, it writes the appropriate JSON error response and returns false.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	logger := logging.FromContext(r.Context())
	contentType := r.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil || mediaType != "application/json" {
		logger.Warn("json decode rejected: unsupported media type",
			"method", r.Method,
			"path", r.URL.Path,
			"content_type", contentType,
		)
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json.")
		return false
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			logger.Warn("json decode rejected: request body too large",
				"method", r.Method,
				"path", r.URL.Path,
				"limit_bytes", maxJSONBodyBytes,
			)
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "Request body must not exceed 64 KiB.")
			return false
		}
		logger.Warn("json decode rejected: invalid json",
			"method", r.Method,
			"path", r.URL.Path,
			"error", err,
		)
		writeError(w, http.StatusBadRequest, "invalid_json", "Request body must be valid JSON.")
		return false
	}

	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			logger.Warn("json decode rejected: request body too large",
				"method", r.Method,
				"path", r.URL.Path,
				"limit_bytes", maxJSONBodyBytes,
			)
			writeError(w, http.StatusRequestEntityTooLarge, "request_too_large", "Request body must not exceed 64 KiB.")
			return false
		}
		logger.Warn("json decode rejected: trailing json data",
			"method", r.Method,
			"path", r.URL.Path,
		)
		writeError(w, http.StatusBadRequest, "invalid_json", "Request body must contain a single JSON value.")
		return false
	}

	return true
}
