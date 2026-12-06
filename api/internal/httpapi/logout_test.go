package httpapi_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/db"
	"github.com/subhayan-bhattacharya/events/api/internal/httpapi"
	"github.com/subhayan-bhattacharya/events/api/internal/testdb"
)

const testLogoutOrigin = "https://events.poulomi-subhayan.click"

type fakeLogoutService struct {
	calls int
	ctx   context.Context
	token string
	err   error
}

var _ httpapi.LogoutService = (*fakeLogoutService)(nil)

func (f *fakeLogoutService) Logout(ctx context.Context, rawToken string) error {
	f.calls++
	f.ctx = ctx
	f.token = rawToken
	return f.err
}

func assertClearingSessionCookie(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()

	if got := len(rec.Header().Values("Set-Cookie")); got != 1 {
		t.Fatalf("Set-Cookie headers: got %d, want 1", got)
	}
	res := rec.Result()
	defer res.Body.Close()
	cookies := res.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("response cookies: got %d, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != "__Host-session" {
		t.Errorf("cookie name: got %q, want %q", cookie.Name, "__Host-session")
	}
	if cookie.Value != "" {
		t.Errorf("cookie value: got %q, want empty", cookie.Value)
	}
	if cookie.Path != "/" {
		t.Errorf("cookie path: got %q, want /", cookie.Path)
	}
	if cookie.Domain != "" {
		t.Errorf("cookie domain: got %q, want empty", cookie.Domain)
	}
	if cookie.MaxAge >= 0 {
		t.Errorf("cookie MaxAge: got %d, want < 0", cookie.MaxAge)
	}
	if cookie.Expires.IsZero() || !cookie.Expires.Before(time.Now()) {
		t.Errorf("cookie Expires: got %s, want a timestamp in the past", cookie.Expires)
	}
	if !cookie.Secure {
		t.Error("cookie is not Secure")
	}
	if !cookie.HttpOnly {
		t.Error("cookie is not HttpOnly")
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie SameSite: got %v, want Lax", cookie.SameSite)
	}
}

func TestLogoutHandlerSuccess(t *testing.T) {
	service := &fakeLogoutService{}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	req.Header.Set("Origin", testLogoutOrigin)
	req.AddCookie(&http.Cookie{Name: "__Host-session", Value: "raw-session-token"})
	rec := httptest.NewRecorder()

	httpapi.LogoutHandler(service, testLogoutOrigin).ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status: got %d, want %d", rec.Code, http.StatusNoContent)
	}
	if got := rec.Body.String(); got != "" {
		t.Errorf("body: got %q, want empty", got)
	}
	if service.calls != 1 {
		t.Fatalf("service calls: got %d, want 1", service.calls)
	}
	if service.ctx != req.Context() {
		t.Error("service did not receive the request context")
	}
	if service.token != "raw-session-token" {
		t.Errorf("token passed to service: got %q, want %q", service.token, "raw-session-token")
	}
	assertClearingSessionCookie(t, rec)
}

func TestLogoutHandlerWithoutCookieIsHarmless(t *testing.T) {
	tests := []struct {
		name   string
		cookie *http.Cookie
	}{
		{name: "missing cookie", cookie: nil},
		{name: "empty cookie value", cookie: &http.Cookie{Name: "__Host-session", Value: ""}},
		{name: "different cookie name", cookie: &http.Cookie{Name: "session", Value: "other-token"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &fakeLogoutService{}
			req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
			req.Header.Set("Origin", testLogoutOrigin)
			if tt.cookie != nil {
				req.AddCookie(tt.cookie)
			}
			rec := httptest.NewRecorder()

			httpapi.LogoutHandler(service, testLogoutOrigin).ServeHTTP(rec, req)

			if rec.Code != http.StatusNoContent {
				t.Fatalf("status: got %d, want %d", rec.Code, http.StatusNoContent)
			}
			if got := rec.Body.String(); got != "" {
				t.Errorf("body: got %q, want empty", got)
			}
			if service.calls != 0 {
				t.Errorf("service calls: got %d, want 0", service.calls)
			}
			assertClearingSessionCookie(t, rec)
		})
	}
}

func TestLogoutHandlerRejectsInvalidOrigin(t *testing.T) {
	tests := []struct {
		name          string
		allowedOrigin string
		requestOrigin string
	}{
		{name: "missing Origin", allowedOrigin: testLogoutOrigin, requestOrigin: ""},
		{name: "wrong Origin", allowedOrigin: testLogoutOrigin, requestOrigin: "https://evil.poulomi-subhayan.click"},
		{name: "localhost rejected in production", allowedOrigin: testLogoutOrigin, requestOrigin: "http://localhost:8080"},
		{name: "empty allowed Origin", allowedOrigin: "", requestOrigin: testLogoutOrigin},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := &fakeLogoutService{}
			req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
			if tt.requestOrigin != "" {
				req.Header.Set("Origin", tt.requestOrigin)
			}
			req.AddCookie(&http.Cookie{Name: "__Host-session", Value: "raw-session-token"})
			rec := httptest.NewRecorder()

			httpapi.LogoutHandler(service, tt.allowedOrigin).ServeHTTP(rec, req)

			if rec.Code != http.StatusForbidden {
				t.Errorf("status: got %d, want %d", rec.Code, http.StatusForbidden)
			}
			if service.calls != 0 {
				t.Errorf("service calls: got %d, want 0", service.calls)
			}
			if got := rec.Header().Values("Set-Cookie"); len(got) != 0 {
				t.Errorf("Set-Cookie headers: got %q, want none", got)
			}
		})
	}
}

func TestLogoutHandlerServiceFailure(t *testing.T) {
	serviceErr := errors.New("private database failure")
	service := &fakeLogoutService{err: serviceErr}
	req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	req.Header.Set("Origin", testLogoutOrigin)
	req.AddCookie(&http.Cookie{Name: "__Host-session", Value: "secret-raw-token"})
	rec := httptest.NewRecorder()

	httpapi.LogoutHandler(service, testLogoutOrigin).ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if service.calls != 1 {
		t.Errorf("service calls: got %d, want 1", service.calls)
	}
	if got := rec.Header().Values("Set-Cookie"); len(got) != 0 {
		t.Errorf("Set-Cookie headers: got %q, want none", got)
	}
	body := rec.Body.String()
	if strings.Contains(body, serviceErr.Error()) {
		t.Errorf("response leaked backend error: %q", body)
	}
	if strings.Contains(body, "secret-raw-token") {
		t.Errorf("response leaked raw token: %q", body)
	}
}

// TestLogoutEndToEndFlow exercises the full logout HTTP flow against
// PostgreSQL 17: login -> protected 200 -> logout 204 -> revoked cookie 401.
func TestLogoutEndToEndFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test requires Docker")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	database, err := testdb.StartMigrated(ctx)
	if err != nil {
		t.Fatalf("start migrated test database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if err := database.Close(cleanupCtx); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})

	setup := func(t *testing.T) (*auth.Service, *http.ServeMux, func(rawToken string) int) {
		t.Helper()
		tx, err := database.Begin(ctx)
		if err != nil {
			t.Fatalf("begin test transaction: %v", err)
		}
		t.Cleanup(func() {
			rollbackCtx, rollbackCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer rollbackCancel()
			if err := tx.Rollback(rollbackCtx); err != nil {
				t.Errorf("roll back test transaction: %v", err)
			}
		})

		authRepo := auth.NewSessionRepository(db.New(tx))
		authService := auth.NewService(authRepo)
		mux := http.NewServeMux()
		mux.Handle("POST /api/auth/logout", httpapi.LogoutHandler(authService, testLogoutOrigin))
		mux.Handle("GET /api/protected", httpapi.RequireSession(authService)(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusOK)
			}),
		))

		countSessionRows := func(rawToken string) int {
			t.Helper()
			hash := sha256.Sum256([]byte(rawToken))
			var count int
			if err := tx.QueryRow(
				ctx,
				`SELECT count(*) FROM sessions WHERE token_hash = $1`,
				hash[:],
			).Scan(&count); err != nil {
				t.Fatalf("count session rows: %v", err)
			}
			return count
		}

		return authService, mux, countSessionRows
	}

	callProtected := func(mux *http.ServeMux, rawToken string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
		req.AddCookie(&http.Cookie{Name: "__Host-session", Value: rawToken})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	t.Run("logout revokes only the presented session and is idempotent", func(t *testing.T) {
		authService, mux, countSessionRows := setup(t)
		cfg := auth.DevUserConfig{
			Email:       "developer@example.com",
			DisplayName: "Local Developer",
			TimeZone:    "Europe/Berlin",
		}

		sessionA, err := authService.DevLogin(ctx, cfg)
		if err != nil {
			t.Fatalf("login session A: %v", err)
		}
		sessionB, err := authService.DevLogin(ctx, cfg)
		if err != nil {
			t.Fatalf("login session B: %v", err)
		}

		if status := callProtected(mux, sessionA.Token); status != http.StatusOK {
			t.Fatalf("session A before logout: got %d, want %d", status, http.StatusOK)
		}
		if status := callProtected(mux, sessionB.Token); status != http.StatusOK {
			t.Fatalf("session B before logout: got %d, want %d", status, http.StatusOK)
		}

		logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
		logoutReq.Header.Set("Origin", testLogoutOrigin)
		logoutReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: sessionA.Token})
		logoutRec := httptest.NewRecorder()
		mux.ServeHTTP(logoutRec, logoutReq)

		if logoutRec.Code != http.StatusNoContent {
			t.Fatalf("logout status: got %d, want %d", logoutRec.Code, http.StatusNoContent)
		}
		assertClearingSessionCookie(t, logoutRec)

		if got := countSessionRows(sessionA.Token); got != 0 {
			t.Errorf("session A rows after logout: got %d, want 0", got)
		}
		if status := callProtected(mux, sessionA.Token); status != http.StatusUnauthorized {
			t.Errorf("session A after logout: got %d, want %d", status, http.StatusUnauthorized)
		}

		// A second session for the same user (another device) remains valid.
		if got := countSessionRows(sessionB.Token); got != 1 {
			t.Errorf("session B rows after session A logout: got %d, want 1", got)
		}
		if status := callProtected(mux, sessionB.Token); status != http.StatusOK {
			t.Errorf("session B after session A logout: got %d, want %d", status, http.StatusOK)
		}

		// Repeating logout with the already-revoked cookie is harmless.
		repeatReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
		repeatReq.Header.Set("Origin", testLogoutOrigin)
		repeatReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: sessionA.Token})
		repeatRec := httptest.NewRecorder()
		mux.ServeHTTP(repeatRec, repeatReq)

		if repeatRec.Code != http.StatusNoContent {
			t.Errorf("repeat logout status: got %d, want %d", repeatRec.Code, http.StatusNoContent)
		}
		assertClearingSessionCookie(t, repeatRec)
	})

	t.Run("wrong or missing Origin returns 403 without deleting the session", func(t *testing.T) {
		authService, mux, countSessionRows := setup(t)
		session, err := authService.DevLogin(ctx, auth.DevUserConfig{
			Email:       "developer@example.com",
			DisplayName: "Local Developer",
			TimeZone:    "Europe/Berlin",
		})
		if err != nil {
			t.Fatalf("dev login: %v", err)
		}

		for _, origin := range []string{"", "https://evil.poulomi-subhayan.click"} {
			req := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
			if origin != "" {
				req.Header.Set("Origin", origin)
			}
			req.AddCookie(&http.Cookie{Name: "__Host-session", Value: session.Token})
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusForbidden {
				t.Errorf("logout with Origin=%q status: got %d, want %d", origin, rec.Code, http.StatusForbidden)
			}
			if got := rec.Header().Values("Set-Cookie"); len(got) != 0 {
				t.Errorf("logout with Origin=%q set cookies %q, want none", origin, got)
			}
		}

		if got := countSessionRows(session.Token); got != 1 {
			t.Errorf("session rows after rejected logout: got %d, want 1", got)
		}
		if status := callProtected(mux, session.Token); status != http.StatusOK {
			t.Errorf("protected route after rejected logout: got %d, want %d", status, http.StatusOK)
		}
	})
}
