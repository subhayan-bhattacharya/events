//go:build !dev

package main

import (
	"net/http"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
)

// allowedOrigin is the single trusted production origin enforced on mutating
// requests (D30, D31).
const allowedOrigin = "https://events.poulomi-subhayan.click"

func registerDevRoutes(
	mux *http.ServeMux,
	authService auth.DevLoginService,
) error {
	return nil
}
