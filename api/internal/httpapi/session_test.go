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

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/db"
	"github.com/subhayan-bhattacharya/events/api/internal/httpapi"
	"github.com/subhayan-bhattacharya/events/api/internal/testdb"
)

type fakeSessionAuthenticator struct {
	calls   int
	ctx     context.Context
	token   string
	session auth.AuthenticatedSession
	err     error
}

var _ httpapi.SessionAuthenticator = (*fakeSessionAuthenticator)(nil)

func (f *fakeSessionAuthenticator) AuthenticateSession(
	ctx context.Context, rawToken string,
) (auth.AuthenticatedSession, error) {
	f.calls++
	f.ctx = ctx
	f.token = rawToken
	if f.err != nil {
		return auth.AuthenticatedSession{}, f.err
	}
	return f.session, nil
}

func TestRequireSessionRejectsMissingAndEmptyCookies(t *testing.T) {
	tests := []struct {
		name   string
		cookie *http.Cookie
	}{
		{name: "missing cookie", cookie: nil},
		{name: "empty cookie value", cookie: &http.Cookie{Name: "__Host-session", Value: ""}},
		{name: "different cookie name", cookie: &http.Cookie{Name: "session", Value: "some-token"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			authenticator := &fakeSessionAuthenticator{}
			nextCalled := false
			handler := httpapi.RequireSession(authenticator)(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					nextCalled = true
					w.WriteHeader(http.StatusOK)
				}),
			)

			req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
			if tt.cookie != nil {
				req.AddCookie(tt.cookie)
			}
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("status: got %d, want %d", rec.Code, http.StatusUnauthorized)
			}
			if authenticator.calls != 0 {
				t.Errorf("authenticator calls: got %d, want 0", authenticator.calls)
			}
			if nextCalled {
				t.Error("next handler was called; want skipped")
			}
		})
	}
}

func TestRequireSessionRejectsInvalidSession(t *testing.T) {
	authenticator := &fakeSessionAuthenticator{err: auth.ErrInvalidSession}
	nextCalled := false
	handler := httpapi.RequireSession(authenticator)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			nextCalled = true
			w.WriteHeader(http.StatusOK)
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-session", Value: "expired-or-unknown-token"})
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if authenticator.calls != 1 {
		t.Fatalf("authenticator calls: got %d, want 1", authenticator.calls)
	}
	if authenticator.token != "expired-or-unknown-token" {
		t.Errorf("token passed to authenticator: got %q, want %q", authenticator.token, "expired-or-unknown-token")
	}
	if nextCalled {
		t.Error("next handler was called; want skipped")
	}
}

func TestRequireSessionReturns500OnBackendError(t *testing.T) {
	backendErr := errors.New("private database connection detail")
	authenticator := &fakeSessionAuthenticator{err: backendErr}
	nextCalled := false
	handler := httpapi.RequireSession(authenticator)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			nextCalled = true
			w.WriteHeader(http.StatusOK)
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-session", Value: "secret-raw-token"})
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status: got %d, want %d", rec.Code, http.StatusInternalServerError)
	}
	if nextCalled {
		t.Error("next handler was called; want skipped")
	}
	body := rec.Body.String()
	if strings.Contains(body, backendErr.Error()) {
		t.Errorf("response leaked backend error: %q", body)
	}
	if strings.Contains(body, "secret-raw-token") {
		t.Errorf("response leaked raw token: %q", body)
	}
}

func TestRequireSessionAttachesSessionToContext(t *testing.T) {
	if _, ok := httpapi.SessionFromContext(context.Background()); ok {
		t.Fatal("SessionFromContext returned ok=true on empty context")
	}

	wantSession := auth.AuthenticatedSession{
		UserID:            uuid.MustParse("59528d0e-70e6-4bc4-8d05-13264a8a2980"),
		Email:             "developer@example.com",
		DisplayName:       "Local Developer",
		TimeZone:          "Europe/Berlin",
		PreferredCurrency: "EUR",
		ExpiresAt:         time.Date(2030, time.May, 8, 10, 0, 0, 0, time.UTC),
	}
	authenticator := &fakeSessionAuthenticator{session: wantSession}

	var gotSession auth.AuthenticatedSession
	var gotOK bool
	handler := httpapi.RequireSession(authenticator)(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotSession, gotOK = httpapi.SessionFromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		}),
	)

	req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
	req.AddCookie(&http.Cookie{Name: "__Host-session", Value: "valid-raw-token"})
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want %d", rec.Code, http.StatusOK)
	}
	if authenticator.calls != 1 {
		t.Fatalf("authenticator calls: got %d, want 1", authenticator.calls)
	}
	if authenticator.ctx != req.Context() {
		t.Error("authenticator did not receive the request context")
	}
	if authenticator.token != "valid-raw-token" {
		t.Errorf("token passed to authenticator: got %q, want %q", authenticator.token, "valid-raw-token")
	}
	if !gotOK {
		t.Fatal("SessionFromContext returned ok=false inside protected handler")
	}
	if gotSession != wantSession {
		t.Errorf("session in context: got %+v, want %+v", gotSession, wantSession)
	}
}

// TestRequireSessionEndToEndFlow exercises the full outermost HTTP request flow:
// HTTP request -> httpapi.RequireSession -> auth.Service -> auth.SessionRepository -> PostgreSQL 17.
func TestRequireSessionEndToEndFlow(t *testing.T) {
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

	type testEnv struct {
		tx              pgx.Tx
		authService     *auth.Service
		mux             *http.ServeMux
		now             *time.Time
		protectedCalled *bool
		lastSession     *auth.AuthenticatedSession
	}

	setup := func(t *testing.T) testEnv {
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

		// Anchor the controllable clock right after Begin so Postgres's
		// DEFAULT now() on sessions.last_seen_at matches the login instant.
		currentTime := time.Now().UTC().Truncate(time.Microsecond)
		authRepo := auth.NewSessionRepository(db.New(tx))
		authService := auth.NewServiceWithClock(authRepo, func() time.Time {
			return currentTime
		})

		protectedCalled := false
		var lastSession auth.AuthenticatedSession
		mux := http.NewServeMux()
		mux.Handle("GET /api/protected", httpapi.RequireSession(authService)(
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				protectedCalled = true
				session, ok := httpapi.SessionFromContext(r.Context())
				if !ok {
					t.Error("protected handler ran without session in context")
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				lastSession = session
				w.WriteHeader(http.StatusOK)
			}),
		))

		return testEnv{
			tx:              tx,
			authService:     authService,
			mux:             mux,
			now:             &currentTime,
			protectedCalled: &protectedCalled,
			lastSession:     &lastSession,
		}
	}

	callProtected := func(env testEnv, rawToken string) int {
		*env.protectedCalled = false
		*env.lastSession = auth.AuthenticatedSession{}
		req := httptest.NewRequest(http.MethodGet, "/api/protected", nil)
		if rawToken != "" {
			req.AddCookie(&http.Cookie{Name: "__Host-session", Value: rawToken})
		}
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		return rec.Code
	}

	readSessionTimes := func(t *testing.T, tx pgx.Tx, rawToken string) (lastSeenAt, expiresAt time.Time) {
		t.Helper()
		hash := sha256.Sum256([]byte(rawToken))
		if err := tx.QueryRow(
			ctx,
			`SELECT last_seen_at, expires_at
			 FROM sessions
			 WHERE token_hash = $1`,
			hash[:],
		).Scan(&lastSeenAt, &expiresAt); err != nil {
			t.Fatalf("read stored session timestamps: %v", err)
		}
		return lastSeenAt, expiresAt
	}

	t.Run("unauthenticated and tampered cookies get 401", func(t *testing.T) {
		env := setup(t)

		if status := callProtected(env, ""); status != http.StatusUnauthorized {
			t.Errorf("missing cookie status: got %d, want %d", status, http.StatusUnauthorized)
		}
		if *env.protectedCalled {
			t.Error("protected handler called without cookie")
		}

		if status := callProtected(env, "tampered-unknown-cookie-token"); status != http.StatusUnauthorized {
			t.Errorf("unknown cookie status: got %d, want %d", status, http.StatusUnauthorized)
		}
		if *env.protectedCalled {
			t.Error("protected handler called with unknown cookie")
		}
	})

	t.Run("active session authenticates, refreshes last_seen_at without extending expires_at, and times out after 24h idle", func(t *testing.T) {
		env := setup(t)
		loginTime := *env.now

		// Step 1: User signs in and receives a raw session token.
		tokenData, err := env.authService.DevLogin(ctx, auth.DevUserConfig{
			Email:       "developer@example.com",
			DisplayName: "Local Developer",
			TimeZone:    "Europe/Berlin",
		})
		if err != nil {
			t.Fatalf("dev login: %v", err)
		}
		wantExpiry := loginTime.Add(7 * 24 * time.Hour)

		// Step 2: 2 hours later, user sends the cookie to a protected route -> 200 OK.
		afterTwoHours := loginTime.Add(2 * time.Hour)
		*env.now = afterTwoHours
		if status := callProtected(env, tokenData.Token); status != http.StatusOK {
			t.Fatalf("active session status: got %d, want %d", status, http.StatusOK)
		}
		if !*env.protectedCalled {
			t.Fatal("protected handler was not called for active session")
		}
		if env.lastSession.UserID == uuid.Nil {
			t.Error("authenticated session user ID is nil")
		}
		if env.lastSession.Email != "developer@example.com" ||
			env.lastSession.DisplayName != "Local Developer" ||
			env.lastSession.TimeZone != "Europe/Berlin" ||
			env.lastSession.PreferredCurrency != "EUR" {
			t.Errorf("authenticated session profile: got %+v", *env.lastSession)
		}
		if !env.lastSession.ExpiresAt.Equal(wantExpiry) {
			t.Errorf("authenticated session expires_at: got %s, want %s", env.lastSession.ExpiresAt, wantExpiry)
		}

		// Verify last_seen_at advanced while expires_at stayed fixed at loginTime + 7d.
		storedLastSeen, storedExpires := readSessionTimes(t, env.tx, tokenData.Token)
		if !storedLastSeen.Equal(afterTwoHours) {
			t.Errorf("stored last_seen_at: got %s, want %s", storedLastSeen, afterTwoHours)
		}
		if !storedExpires.Equal(wantExpiry) {
			t.Errorf("stored expires_at moved: got %s, want %s", storedExpires, wantExpiry)
		}

		// Step 3: 23h 59m 59s later (1 second before idle timeout) -> still 200 OK and refreshes last_seen_at.
		justBeforeIdle := afterTwoHours.Add(24*time.Hour - time.Second)
		*env.now = justBeforeIdle
		if status := callProtected(env, tokenData.Token); status != http.StatusOK {
			t.Fatalf("just-before-idle status: got %d, want %d", status, http.StatusOK)
		}
		storedLastSeen, _ = readSessionTimes(t, env.tx, tokenData.Token)
		if !storedLastSeen.Equal(justBeforeIdle) {
			t.Errorf("last_seen_at after near-idle refresh: got %s, want %s", storedLastSeen, justBeforeIdle)
		}

		// Step 4: Exactly 24 hours of inactivity later -> 401 Unauthorized and last_seen_at untouched.
		*env.now = justBeforeIdle.Add(24 * time.Hour)
		if status := callProtected(env, tokenData.Token); status != http.StatusUnauthorized {
			t.Fatalf("idle-expired status: got %d, want %d", status, http.StatusUnauthorized)
		}
		if *env.protectedCalled {
			t.Error("protected handler was called for idle-expired session")
		}
		storedLastSeen, _ = readSessionTimes(t, env.tx, tokenData.Token)
		if !storedLastSeen.Equal(justBeforeIdle) {
			t.Errorf("last_seen_at changed after rejected idle auth: got %s, want %s", storedLastSeen, justBeforeIdle)
		}
	})

	t.Run("continuously active session still expires at 7-day absolute cap", func(t *testing.T) {
		env := setup(t)
		loginTime := *env.now

		tokenData, err := env.authService.DevLogin(ctx, auth.DevUserConfig{
			Email:       "active-daily@example.com",
			DisplayName: "Daily User",
			TimeZone:    "UTC",
		})
		if err != nil {
			t.Fatalf("dev login: %v", err)
		}

		// User uses the app every 20 hours all the way up to 1 hour before the 7-day cap.
		for offset := 20 * time.Hour; offset < 7*24*time.Hour; offset += 20 * time.Hour {
			*env.now = loginTime.Add(offset)
			if status := callProtected(env, tokenData.Token); status != http.StatusOK {
				t.Fatalf("request at +%s status: got %d, want %d", offset, status, http.StatusOK)
			}
		}
		oneHourBeforeCap := loginTime.Add(7*24*time.Hour - time.Hour)
		*env.now = oneHourBeforeCap
		if status := callProtected(env, tokenData.Token); status != http.StatusOK {
			t.Fatalf("request 1h before 7-day cap status: got %d, want %d", status, http.StatusOK)
		}

		// 1 hour later (exact 7-day expiry): rejected even though the user was active 1 hour ago.
		*env.now = loginTime.Add(7 * 24 * time.Hour)
		if status := callProtected(env, tokenData.Token); status != http.StatusUnauthorized {
			t.Fatalf("at 7-day cap status: got %d, want %d", status, http.StatusUnauthorized)
		}
		if *env.protectedCalled {
			t.Error("protected handler was called past 7-day expiry")
		}
		storedLastSeen, _ := readSessionTimes(t, env.tx, tokenData.Token)
		if !storedLastSeen.Equal(oneHourBeforeCap) {
			t.Errorf("last_seen_at changed after rejected expired auth: got %s, want %s", storedLastSeen, oneHourBeforeCap)
		}
	})

	t.Run("user with SQL NULL display_name authenticates cleanly", func(t *testing.T) {
		env := setup(t)

		var userID uuid.UUID
		if err := env.tx.QueryRow(
			ctx,
			`INSERT INTO users (oidc_issuer, oidc_subject, email, display_name, time_zone)
			 VALUES ($1, $2, $3, NULL, $4)
			 RETURNING id`,
			"https://accounts.google.com",
			"null-name-subject",
			"noname@example.com",
			"UTC",
		).Scan(&userID); err != nil {
			t.Fatalf("insert user with NULL display_name: %v", err)
		}

		tokenData, err := env.authService.CreateSession(ctx, userID)
		if err != nil {
			t.Fatalf("create session: %v", err)
		}

		*env.now = env.now.Add(time.Hour)
		if status := callProtected(env, tokenData.Token); status != http.StatusOK {
			t.Fatalf("status: got %d, want %d", status, http.StatusOK)
		}
		if env.lastSession.UserID != userID {
			t.Errorf("user ID: got %s, want %s", env.lastSession.UserID, userID)
		}
		if env.lastSession.DisplayName != "" {
			t.Errorf("display name: got %q, want empty string", env.lastSession.DisplayName)
		}
	})
}
