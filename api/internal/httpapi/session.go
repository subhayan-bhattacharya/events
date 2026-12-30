package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/logging"
)

const sessionCookieName = "__Host-session"

// SessionAuthenticator verifies a raw session cookie token and returns the
// authenticated session. *auth.Service satisfies it.
type SessionAuthenticator interface {
	AuthenticateSession(
		ctx context.Context, rawToken string,
	) (auth.AuthenticatedSession, error)
}

var _ SessionAuthenticator = (*auth.Service)(nil)

type sessionContextKey struct{}

// SessionFromContext returns the authenticated session attached to ctx by
// RequireSession, if present.
func SessionFromContext(ctx context.Context) (auth.AuthenticatedSession, bool) {
	session, ok := ctx.Value(sessionContextKey{}).(auth.AuthenticatedSession)
	return session, ok
}

// RequireSession returns middleware that authenticates requests using the
// __Host-session cookie. Requests with a missing, empty, unknown, expired, or
// idle-expired session receive 401 Unauthorized without calling next.
// Unexpected backend errors return 500 Internal Server Error without leaking
// internal details.
func RequireSession(authenticator SessionAuthenticator) func(http.Handler) http.Handler {
	return sessionMiddleware(authenticator, func(w http.ResponseWriter, status int) {
		http.Error(w, http.StatusText(status), status)
	})
}

// RequireJSONSession returns middleware that authenticates requests using the
// __Host-session cookie and writes JSON error responses (401 or 500) on
// failure.
func RequireJSONSession(authenticator SessionAuthenticator) func(http.Handler) http.Handler {
	return sessionMiddleware(authenticator, func(w http.ResponseWriter, status int) {
		if status == http.StatusUnauthorized {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required.")
			return
		}
		writeError(w, http.StatusInternalServerError, "internal_error", "Internal server error.")
	})
}

func sessionMiddleware(
	authenticator SessionAuthenticator,
	onError func(http.ResponseWriter, int),
) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			logger := logging.FromContext(r.Context())
			cookie, err := r.Cookie(sessionCookieName)
			if err != nil || cookie.Value == "" {
				logger.Warn("authentication failed: missing session cookie",
					"method", r.Method,
					"path", r.URL.Path,
				)
				onError(w, http.StatusUnauthorized)
				return
			}

			session, err := authenticator.AuthenticateSession(r.Context(), cookie.Value)
			if err != nil {
				if errors.Is(err, auth.ErrInvalidSession) {
					logger.Warn("authentication failed: invalid or expired session",
						"method", r.Method,
						"path", r.URL.Path,
					)
					onError(w, http.StatusUnauthorized)
					return
				}
				logger.Error("authentication failed: backend error",
					"method", r.Method,
					"path", r.URL.Path,
					"error", err,
				)
				onError(w, http.StatusInternalServerError)
				return
			}

			ctx := logging.SetUserID(r.Context(), session.UserID.String())
			ctx = context.WithValue(ctx, sessionContextKey{}, session)
			logging.FromContext(ctx).Debug("session authenticated",
				"time_zone", session.TimeZone,
				"session_expires_at", session.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z07:00"),
			)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
