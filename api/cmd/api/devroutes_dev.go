//go:build dev

package main

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/httpapi"
)

// allowedOrigin is the exact trusted local origin accepted by mutating routes
// in a dev-tagged build (ticket 03). registerDevRoutes ensures APP_ENV is
// "development" before the server serves any requests.
const (
	allowedOrigin    = "http://localhost:8080"
	buildMode        = "dev"
	defaultLogFormat = "text"
	defaultLogLevel  = "debug"
)

func registerDevRoutes(
	mux *http.ServeMux,
	authService auth.DevLoginService,
) error {
	appEnv := os.Getenv("APP_ENV")
	if appEnv != "development" {
		return errors.New("dev build requires development as app env")
	}
	devUserEmail := os.Getenv("DEV_USER_EMAIL")
	devUserName := os.Getenv("DEV_USER_NAME")
	devUserTimeZone := os.Getenv("DEV_USER_TIME_ZONE")
	if devUserEmail == "" || devUserName == "" || devUserTimeZone == "" {
		return errors.New("email , user name and time zone is required")
	}
	_, err := time.LoadLocation(devUserTimeZone)
	if err != nil {
		return fmt.Errorf("invalid time zone %w", err)
	}
	devUserConfig := auth.DevUserConfig{
		Email:       devUserEmail,
		DisplayName: devUserName,
		TimeZone:    devUserTimeZone,
	}
	mux.Handle(
		"POST /api/auth/dev-login", httpapi.DevLoginHandler(
			authService, devUserConfig,
		),
	)
	slog.Warn("dev login route enabled",
		"route", "POST /api/auth/dev-login",
		"dev_user_time_zone", devUserTimeZone,
	)
	return nil
}
