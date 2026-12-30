//go:build !dev

package main

import (
	"log/slog"
	"net/http"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
)

// allowedOrigin is the single trusted production origin enforced on mutating
// requests (D30, D31).
const (
	allowedOrigin    = "https://events.poulomi-subhayan.click"
	buildMode        = "prod"
	defaultLogFormat = "json"
	defaultLogLevel  = "info"
)

func registerDevRoutes(
	mux *http.ServeMux,
	authService auth.DevLoginService,
) error {
	slog.Info("dev routes disabled in production build")
	return nil
}
