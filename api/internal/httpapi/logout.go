package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/logging"
)

// LogoutService revokes a session identified by its raw cookie token.
// *auth.Service satisfies it.
type LogoutService interface {
	Logout(ctx context.Context, rawToken string) error
}

var _ LogoutService = (*auth.Service)(nil)

// LogoutHandler handles POST /api/auth/logout. It requires an exact match on
// allowedOrigin (D31), revokes the session stored in the __Host-session cookie
// if present, clears the host-only cookie with matching D30 attributes, and
// returns 204 No Content. Missing or already-deleted sessions are harmless.
func LogoutHandler(service LogoutService, allowedOrigin string) http.Handler {
	return requireOrigin(allowedOrigin)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			logger := logging.FromContext(r.Context())
			cookie, err := r.Cookie(sessionCookieName)
			hadCookie := err == nil && cookie.Value != ""
			if hadCookie {
				if err := service.Logout(r.Context(), cookie.Value); err != nil {
					logger.Error("logout failed", "error", err)
					http.Error(
						w, http.StatusText(http.StatusInternalServerError),
						http.StatusInternalServerError,
					)
					return
				}
			} else {
				logger.Debug("logout requested without session cookie")
			}

			http.SetCookie(w, &http.Cookie{
				Name:     sessionCookieName,
				Value:    "",
				Path:     "/",
				Domain:   "",
				MaxAge:   -1,
				Expires:  time.Unix(0, 0).UTC(),
				Secure:   true,
				HttpOnly: true,
				SameSite: http.SameSiteLaxMode,
			})
			logger.Info("logout succeeded", "had_cookie", hadCookie)
			w.WriteHeader(http.StatusNoContent)
		}),
	)
}
