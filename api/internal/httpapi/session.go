package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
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
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cookie, err := r.Cookie(sessionCookieName)
			if err != nil || cookie.Value == "" {
				http.Error(
					w, http.StatusText(http.StatusUnauthorized),
					http.StatusUnauthorized,
				)
				return
			}

			session, err := authenticator.AuthenticateSession(r.Context(), cookie.Value)
			if err != nil {
				if errors.Is(err, auth.ErrInvalidSession) {
					http.Error(
						w, http.StatusText(http.StatusUnauthorized),
						http.StatusUnauthorized,
					)
					return
				}
				http.Error(
					w, http.StatusText(http.StatusInternalServerError),
					http.StatusInternalServerError,
				)
				return
			}

			ctx := context.WithValue(r.Context(), sessionContextKey{}, session)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
