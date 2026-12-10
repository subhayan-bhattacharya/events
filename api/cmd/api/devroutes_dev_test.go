//go:build dev

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/db"
	"github.com/subhayan-bhattacharya/events/api/internal/httpapi"
	"github.com/subhayan-bhattacharya/events/api/internal/testdb"
)

type fakeDevLoginService struct {
	token       auth.TokenData
	err         error
	calls       int
	got         auth.DevUserConfig
	logoutCalls int
	logoutToken string
	logoutErr   error
}

func (f *fakeDevLoginService) DevLogin(_ context.Context, cfg auth.DevUserConfig) (auth.TokenData, error) {
	f.calls++
	f.got = cfg
	return f.token, f.err
}

func (f *fakeDevLoginService) Logout(_ context.Context, rawToken string) error {
	f.logoutCalls++
	f.logoutToken = rawToken
	return f.logoutErr
}

func TestRegisterDevRoutesSuccess(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("DEV_USER_EMAIL", "dev@example.com")
	t.Setenv("DEV_USER_NAME", "Local Developer")
	t.Setenv("DEV_USER_TIME_ZONE", "Europe/Berlin")

	expires := time.Date(2026, time.November, 30, 12, 0, 0, 0, time.UTC)
	svc := &fakeDevLoginService{
		token: auth.TokenData{
			Token:      "raw-session-token",
			Expiration: expires,
		},
	}

	mux := http.NewServeMux()
	if err := registerDevRoutes(mux, svc); err != nil {
		t.Fatalf("registerDevRoutes() error = %v, want nil", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/dev-login", nil)
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/auth/dev-login status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	if svc.calls != 1 {
		t.Fatalf("service call count = %d, want 1", svc.calls)
	}
	wantCfg := auth.DevUserConfig{
		Email:       "dev@example.com",
		DisplayName: "Local Developer",
		TimeZone:    "Europe/Berlin",
	}
	if svc.got != wantCfg {
		t.Errorf("service received config = %+v, want %+v", svc.got, wantCfg)
	}

	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookie count = %d, want 1", len(cookies))
	}
	if cookies[0].Name != "__Host-session" || cookies[0].Value != "raw-session-token" {
		t.Errorf("cookie = %s=%s, want __Host-session=raw-session-token", cookies[0].Name, cookies[0].Value)
	}
}

func TestRegisterDevRoutesValidationErrors(t *testing.T) {
	tests := []struct {
		name     string
		appEnv   string
		email    string
		userName string
		timeZone string
	}{
		{
			name:     "missing APP_ENV",
			appEnv:   "",
			email:    "dev@example.com",
			userName: "Local Developer",
			timeZone: "UTC",
		},
		{
			name:     "production APP_ENV",
			appEnv:   "production",
			email:    "dev@example.com",
			userName: "Local Developer",
			timeZone: "UTC",
		},
		{
			name:     "missing DEV_USER_EMAIL",
			appEnv:   "development",
			email:    "",
			userName: "Local Developer",
			timeZone: "UTC",
		},
		{
			name:     "missing DEV_USER_NAME",
			appEnv:   "development",
			email:    "dev@example.com",
			userName: "",
			timeZone: "UTC",
		},
		{
			name:     "missing DEV_USER_TIME_ZONE",
			appEnv:   "development",
			email:    "dev@example.com",
			userName: "Local Developer",
			timeZone: "",
		},
		{
			name:     "invalid IANA DEV_USER_TIME_ZONE",
			appEnv:   "development",
			email:    "dev@example.com",
			userName: "Local Developer",
			timeZone: "Not/AZone",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("APP_ENV", tt.appEnv)
			t.Setenv("DEV_USER_EMAIL", tt.email)
			t.Setenv("DEV_USER_NAME", tt.userName)
			t.Setenv("DEV_USER_TIME_ZONE", tt.timeZone)

			mux := http.NewServeMux()
			svc := &fakeDevLoginService{}

			err := registerDevRoutes(mux, svc)
			if err == nil {
				t.Fatal("registerDevRoutes() error = nil, want non-nil error")
			}

			req := httptest.NewRequest(http.MethodPost, "/api/auth/dev-login", nil)
			req.Header.Set("Origin", "http://localhost:8080")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Errorf("POST /api/auth/dev-login after failed registration status = %d, want %d", rec.Code, http.StatusNotFound)
			}
			if svc.calls != 0 {
				t.Errorf("service call count = %d, want 0", svc.calls)
			}
		})
	}
}

func TestNewMuxDevLogoutAndMethods(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("DEV_USER_EMAIL", "dev@example.com")
	t.Setenv("DEV_USER_NAME", "Local Developer")
	t.Setenv("DEV_USER_TIME_ZONE", "Europe/Berlin")

	svc := &fakeDevLoginService{}
	mux, err := newMux(fakePinger{}, svc)
	if err != nil {
		t.Fatalf("newMux() error = %v, want nil", err)
	}

	// Wrong HTTP methods are rejected by ServeMux.
	for _, path := range []string{"/api/auth/dev-login", "/api/auth/logout"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("GET %s status = %d, want %d", path, rec.Code, http.StatusMethodNotAllowed)
		}
	}

	// Production origin is rejected in a dev-tagged build; only localhost:8080 matches.
	prodReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	prodReq.Header.Set("Origin", "https://events.poulomi-subhayan.click")
	prodReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: "dev-token"})
	prodRec := httptest.NewRecorder()
	mux.ServeHTTP(prodRec, prodReq)
	if prodRec.Code != http.StatusForbidden {
		t.Errorf("POST /api/auth/logout with prod Origin status = %d, want %d", prodRec.Code, http.StatusForbidden)
	}
	if svc.logoutCalls != 0 {
		t.Errorf("logout calls after forbidden origin = %d, want 0", svc.logoutCalls)
	}

	// Exact local dev Origin succeeds and clears the cookie.
	localReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	localReq.Header.Set("Origin", "http://localhost:8080")
	localReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: "dev-token"})
	localRec := httptest.NewRecorder()
	mux.ServeHTTP(localRec, localReq)
	if localRec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/auth/logout with localhost Origin status = %d, want %d", localRec.Code, http.StatusNoContent)
	}
	if svc.logoutCalls != 1 || svc.logoutToken != "dev-token" {
		t.Errorf("logout call = (%d, %q), want (1, %q)", svc.logoutCalls, svc.logoutToken, "dev-token")
	}
	cookies := localRec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-session" || cookies[0].Value != "" || cookies[0].MaxAge >= 0 {
		t.Errorf("clearing cookie = %+v, want empty __Host-session with MaxAge < 0", cookies)
	}
}

func TestDevLoginEndToEndIntegration(t *testing.T) {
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

	t.Setenv("APP_ENV", "development")
	t.Setenv("DEV_USER_EMAIL", "dev@example.com")
	t.Setenv("DEV_USER_NAME", "Local Developer")
	t.Setenv("DEV_USER_TIME_ZONE", "Europe/Berlin")

	authRepo := auth.NewSessionRepository(db.New(tx))
	authService := auth.NewService(authRepo)
	mux, err := newMux(database.Pool, authService)
	if err != nil {
		t.Fatalf("newMux() error = %v, want nil", err)
	}

	postDevLogin := func(t *testing.T) *http.Cookie {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/auth/dev-login", nil)
		req.Header.Set("Origin", "http://localhost:8080")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusNoContent {
			t.Fatalf("POST /api/auth/dev-login status = %d, want %d", rec.Code, http.StatusNoContent)
		}
		if body := rec.Body.String(); body != "" {
			t.Errorf("response body = %q, want empty", body)
		}
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("cookie count = %d, want 1", len(cookies))
		}
		cookie := cookies[0]
		if cookie.Name != "__Host-session" {
			t.Errorf("cookie.Name = %q, want %q", cookie.Name, "__Host-session")
		}
		if cookie.Value == "" {
			t.Fatal("cookie.Value is empty")
		}
		if !cookie.Secure || !cookie.HttpOnly || cookie.Path != "/" || cookie.Domain != "" || cookie.SameSite != http.SameSiteLaxMode {
			t.Errorf("cookie attributes = %+v, want Secure, HttpOnly, Path=/, empty Domain, SameSite=Lax", cookie)
		}
		return cookie
	}

	firstCookie := postDevLogin(t)
	firstHash := sha256.Sum256([]byte(firstCookie.Value))

	var firstUserID uuid.UUID
	var storedEmail, storedName, storedTZ string
	if err := tx.QueryRow(
		ctx,
		`SELECT id, email, display_name, time_zone
		 FROM users
		 WHERE oidc_issuer = 'dev' AND oidc_subject = 'local'`,
	).Scan(&firstUserID, &storedEmail, &storedName, &storedTZ); err != nil {
		t.Fatalf("query dev user after first login: %v", err)
	}
	if storedEmail != "dev@example.com" || storedName != "Local Developer" || storedTZ != "Europe/Berlin" {
		t.Errorf("stored dev user = (%q, %q, %q), want (dev@example.com, Local Developer, Europe/Berlin)", storedEmail, storedName, storedTZ)
	}

	var storedSessionUserID uuid.UUID
	if err := tx.QueryRow(
		ctx,
		`SELECT user_id FROM sessions WHERE token_hash = $1`,
		firstHash[:],
	).Scan(&storedSessionUserID); err != nil {
		t.Fatalf("query session by SHA-256 hash of raw cookie token: %v", err)
	}
	if storedSessionUserID != firstUserID {
		t.Errorf("first session user_id = %s, want %s", storedSessionUserID, firstUserID)
	}

	var rawMatches int
	if err := tx.QueryRow(
		ctx,
		`SELECT count(*) FROM sessions WHERE token_hash = $1`,
		[]byte(firstCookie.Value),
	).Scan(&rawMatches); err != nil {
		t.Fatalf("check raw cookie token not stored in sessions: %v", err)
	}
	if rawMatches != 0 {
		t.Errorf("sessions matching raw cookie bytes = %d, want 0", rawMatches)
	}

	secondCookie := postDevLogin(t)
	if secondCookie.Value == firstCookie.Value {
		t.Fatal("second login returned identical session token; want distinct token")
	}
	secondHash := sha256.Sum256([]byte(secondCookie.Value))
	if bytes.Equal(firstHash[:], secondHash[:]) {
		t.Fatal("second login produced identical token hash")
	}

	var userCount int
	var secondUserID uuid.UUID
	if err := tx.QueryRow(
		ctx,
		`SELECT count(*), max(id::text)::uuid
		 FROM users
		 WHERE oidc_issuer = 'dev' AND oidc_subject = 'local'`,
	).Scan(&userCount, &secondUserID); err != nil {
		t.Fatalf("query dev user after second login: %v", err)
	}
	if userCount != 1 {
		t.Errorf("dev user count after repeat login = %d, want 1", userCount)
	}
	if secondUserID != firstUserID {
		t.Errorf("dev user ID after repeat login = %s, want %s", secondUserID, firstUserID)
	}

	var sessionCount int
	if err := tx.QueryRow(
		ctx,
		`SELECT count(*) FROM sessions WHERE user_id = $1`,
		firstUserID,
	).Scan(&sessionCount); err != nil {
		t.Fatalf("count sessions for dev user: %v", err)
	}
	if sessionCount != 2 {
		t.Errorf("session count for dev user after two logins = %d, want 2", sessionCount)
	}

	// Verify the cookie issued by POST /api/auth/dev-login authenticates a
	// RequireSession-protected HTTP route on the same router.
	var gotSession auth.AuthenticatedSession
	mux.Handle("GET /api/protected", httpapi.RequireSession(authService)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			session, ok := httpapi.SessionFromContext(r.Context())
			if !ok {
				t.Error("SessionFromContext returned ok=false inside protected route")
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			gotSession = session
			w.WriteHeader(http.StatusOK)
		}),
	))

	unauthReq := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	unauthRec := httptest.NewRecorder()
	mux.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Errorf("GET /api/protected without cookie status = %d, want %d", unauthRec.Code, http.StatusUnauthorized)
	}

	authReq := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	authReq.AddCookie(firstCookie)
	authRec := httptest.NewRecorder()
	mux.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusOK {
		t.Fatalf("GET /api/protected with dev-login cookie status = %d, want %d", authRec.Code, http.StatusOK)
	}
	if gotSession.UserID != firstUserID ||
		gotSession.Email != "dev@example.com" ||
		gotSession.DisplayName != "Local Developer" ||
		gotSession.TimeZone != "Europe/Berlin" ||
		gotSession.PreferredCurrency != "EUR" {
		t.Errorf("authenticated session from dev-login cookie = %+v", gotSession)
	}

	// Verify POST /api/auth/logout revokes only firstCookie, clears the cookie,
	// rejects firstCookie on subsequent requests, and leaves secondCookie active.
	logoutReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	logoutReq.Header.Set("Origin", "http://localhost:8080")
	logoutReq.AddCookie(firstCookie)
	logoutRec := httptest.NewRecorder()
	mux.ServeHTTP(logoutRec, logoutReq)
	if logoutRec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/auth/logout status = %d, want %d", logoutRec.Code, http.StatusNoContent)
	}
	logoutCookies := logoutRec.Result().Cookies()
	if len(logoutCookies) != 1 || logoutCookies[0].Name != "__Host-session" || logoutCookies[0].Value != "" || logoutCookies[0].MaxAge >= 0 {
		t.Errorf("logout clearing cookie = %+v, want empty __Host-session with MaxAge < 0", logoutCookies)
	}

	revokedReq := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	revokedReq.AddCookie(firstCookie)
	revokedRec := httptest.NewRecorder()
	mux.ServeHTTP(revokedRec, revokedReq)
	if revokedRec.Code != http.StatusUnauthorized {
		t.Errorf("GET /api/protected with logged-out cookie status = %d, want %d", revokedRec.Code, http.StatusUnauthorized)
	}

	secondAuthReq := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	secondAuthReq.AddCookie(secondCookie)
	secondAuthRec := httptest.NewRecorder()
	mux.ServeHTTP(secondAuthRec, secondAuthReq)
	if secondAuthRec.Code != http.StatusOK {
		t.Errorf("GET /api/protected with second cookie after first logout status = %d, want %d", secondAuthRec.Code, http.StatusOK)
	}

	if err := tx.QueryRow(
		ctx,
		`SELECT count(*) FROM sessions WHERE user_id = $1`,
		firstUserID,
	).Scan(&sessionCount); err != nil {
		t.Fatalf("count sessions after logout: %v", err)
	}
	if sessionCount != 1 {
		t.Errorf("session count after logging out one session = %d, want 1", sessionCount)
	}
}
