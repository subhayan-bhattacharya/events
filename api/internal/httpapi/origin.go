package httpapi

import "net/http"

func requireOrigin(allowed string) func(http.Handler) http.Handler {
	return originMiddleware(allowed, false, func(w http.ResponseWriter) {
		http.Error(w, "Forbidden", http.StatusForbidden)
	})
}

// RequireJSONOrigin enforces an exact Origin header match on mutating HTTP
// methods (POST, PUT, PATCH, DELETE) and responds with a JSON 403 error on
// mismatch.
func RequireJSONOrigin(allowed string) func(http.Handler) http.Handler {
	return originMiddleware(allowed, true, func(w http.ResponseWriter) {
		writeError(w, http.StatusForbidden, "forbidden", "Origin is not allowed.")
	})
}

func originMiddleware(
	allowed string,
	mutationsOnly bool,
	onReject func(http.ResponseWriter),
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if mutationsOnly && !isMutatingMethod(r.Method) {
				next.ServeHTTP(w, r)
				return
			}
			requestOriginHeader := r.Header.Get("Origin")
			if requestOriginHeader == "" || requestOriginHeader != allowed {
				onReject(w)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}
