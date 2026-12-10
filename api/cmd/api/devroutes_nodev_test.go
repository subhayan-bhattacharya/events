//go:build !dev

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
)

type fakeNoDevAuthService struct {
	logoutCalls int
	logoutToken string
	logoutErr   error
}

func (f *fakeNoDevAuthService) DevLogin(context.Context, auth.DevUserConfig) (auth.TokenData, error) {
	return auth.TokenData{}, nil
}

func (f *fakeNoDevAuthService) Logout(_ context.Context, rawToken string) error {
	f.logoutCalls++
	f.logoutToken = rawToken
	return f.logoutErr
}

func TestRegisterDevRoutesNoDev(t *testing.T) {
	mux := http.NewServeMux()
	if err := registerDevRoutes(mux, nil); err != nil {
		t.Fatalf("registerDevRoutes() error = %v, want nil", err)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/dev-login", nil)
	req.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("POST /api/auth/dev-login status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestNewMuxLogoutProductionOrigin(t *testing.T) {
	svc := &fakeNoDevAuthService{}
	mux, err := newMux(fakePinger{}, svc)
	if err != nil {
		t.Fatalf("newMux() error = %v, want nil", err)
	}

	// Dev login stays absent in a non-dev build.
	devReq := httptest.NewRequest(http.MethodPost, "/api/auth/dev-login", nil)
	devReq.Header.Set("Origin", "http://localhost:8080")
	devRec := httptest.NewRecorder()
	mux.ServeHTTP(devRec, devReq)
	if devRec.Code != http.StatusNotFound {
		t.Errorf("POST /api/auth/dev-login status = %d, want %d", devRec.Code, http.StatusNotFound)
	}

	// GET /api/auth/logout is rejected by method routing.
	getReq := httptest.NewRequest(http.MethodGet, "/api/auth/logout", nil)
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/auth/logout status = %d, want %d", getRec.Code, http.StatusMethodNotAllowed)
	}

	// Localhost Origin is rejected in production builds (D31).
	localReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	localReq.Header.Set("Origin", "http://localhost:8080")
	localReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: "prod-token"})
	localRec := httptest.NewRecorder()
	mux.ServeHTTP(localRec, localReq)
	if localRec.Code != http.StatusForbidden {
		t.Errorf("POST /api/auth/logout with localhost Origin status = %d, want %d", localRec.Code, http.StatusForbidden)
	}
	if svc.logoutCalls != 0 {
		t.Errorf("logout calls after forbidden origin = %d, want 0", svc.logoutCalls)
	}

	// Exact production HTTPS Origin succeeds and clears the cookie.
	prodReq := httptest.NewRequest(http.MethodPost, "/api/auth/logout", nil)
	prodReq.Header.Set("Origin", "https://events.poulomi-subhayan.click")
	prodReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: "prod-token"})
	prodRec := httptest.NewRecorder()
	mux.ServeHTTP(prodRec, prodReq)
	if prodRec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/auth/logout with prod Origin status = %d, want %d", prodRec.Code, http.StatusNoContent)
	}
	if svc.logoutCalls != 1 || svc.logoutToken != "prod-token" {
		t.Errorf("logout call = (%d, %q), want (1, %q)", svc.logoutCalls, svc.logoutToken, "prod-token")
	}
	cookies := prodRec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-session" || cookies[0].Value != "" || cookies[0].MaxAge >= 0 {
		t.Errorf("clearing cookie = %+v, want empty __Host-session with MaxAge < 0", cookies)
	}
}
