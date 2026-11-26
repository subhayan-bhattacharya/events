//go:build !dev

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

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
