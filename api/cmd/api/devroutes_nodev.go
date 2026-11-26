//go:build !dev

package main

import (
	"net/http"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
)

func registerDevRoutes(
	mux *http.ServeMux,
	authService auth.DevLoginService,
) error {
	return nil
}
