package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/db"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
	"github.com/subhayan-bhattacharya/events/api/internal/httpapi"
	"github.com/subhayan-bhattacharya/events/api/internal/logging"
	"github.com/subhayan-bhattacharya/events/api/internal/postgres"
	"github.com/subhayan-bhattacharya/events/api/internal/reminder"
)

type HealthResponse struct {
	Status string `json:"status"`
}

type Pinger interface {
	Ping(ctx context.Context) error
}

type authRoutesService interface {
	auth.DevLoginService
	httpapi.LogoutService
}

func newMux(pool Pinger, authService authRoutesService) (
	*http.ServeMux, error,
) {
	mux := http.NewServeMux()
	if err := registerDevRoutes(mux, authService); err != nil {
		return nil, err
	}
	mux.Handle(
		"POST /api/auth/logout",
		httpapi.LogoutHandler(authService, allowedOrigin),
	)
	mux.HandleFunc("GET /api/healthz", healthHandler(pool))
	return mux, nil
}

func registerEventRoutes(
	mux *http.ServeMux,
	authenticator httpapi.SessionAuthenticator,
	eventService httpapi.EventService,
) {
	mux.Handle(
		"GET /api/events/{id}",
		httpapi.RequireJSONSession(authenticator)(httpapi.GetEventHandler(eventService)),
	)
	mux.Handle(
		"POST /api/events", httpapi.RequireJSONOrigin(allowedOrigin)(
			httpapi.
				RequireJSONSession(authenticator)(
				httpapi.
					CreateEventHandler(
						eventService,
					),
			),
		),
	)
}

func registerReminderRoutes(
	mux *http.ServeMux,
	authenticator httpapi.SessionAuthenticator,
	reminderService httpapi.ReminderService,
) {
	mux.Handle(
		"GET /api/events/{event_id}/reminders",
		httpapi.RequireJSONSession(authenticator)(
			httpapi.ListRemindersHandler(reminderService),
		),
	)
	mux.Handle(
		"GET /api/events/{event_id}/reminders/{id}",
		httpapi.RequireJSONSession(authenticator)(
			httpapi.GetReminderHandler(reminderService),
		),
	)
	mux.Handle(
		"POST /api/events/{event_id}/reminders",
		httpapi.RequireJSONOrigin(allowedOrigin)(
			httpapi.RequireJSONSession(authenticator)(
				httpapi.CreateReminderHandler(reminderService),
			),
		),
	)
	mux.Handle(
		"PATCH /api/events/{event_id}/reminders/{id}",
		httpapi.RequireJSONOrigin(allowedOrigin)(
			httpapi.RequireJSONSession(authenticator)(
				httpapi.CancelReminderHandler(reminderService),
			),
		),
	)
}

func healthHandler(
	pool Pinger,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		logger := logging.FromContext(r.Context())
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		start := time.Now()
		logger.Debug("checking database health")
		resp := HealthResponse{
			Status: "ok",
		}
		statusCode := http.StatusOK
		err := pool.Ping(ctx)
		durationMS := float64(time.Since(start).Microseconds()) / 1000.0
		if err != nil {
			resp = HealthResponse{Status: "unavailable"}
			logger.Error("database health check failed",
				"error", err,
				"duration_ms", durationMS,
			)
			statusCode = http.StatusServiceUnavailable
		} else {
			logger.Debug("database health check succeeded",
				"duration_ms", durationMS,
			)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_ = json.NewEncoder(w).Encode(resp)
	}
}

func main() {
	logFormat := os.Getenv("LOG_FORMAT")
	if logFormat == "" {
		logFormat = defaultLogFormat
	}
	logLevel := os.Getenv("LOG_LEVEL")
	if logLevel == "" {
		logLevel = defaultLogLevel
	}
	logger, err := logging.New(os.Stdout, logFormat, logLevel)
	if err != nil {
		slog.New(slog.NewTextHandler(os.Stderr, nil)).Error("failed to initialize logger", "error", err)
		os.Exit(1)
	}
	slog.SetDefault(logger)

	logger.Info("starting api server",
		"build_mode", buildMode,
		"log_format", logFormat,
		"log_level", logLevel,
		"allowed_origin", allowedOrigin,
	)

	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		logger.Error("missing required environment variable", "var", "DB_URL")
		os.Exit(1)
	}
	ctx := logging.WithLogger(context.Background(), logger)
	pool, err := postgres.Connect(ctx, dbURL)
	if err != nil {
		logger.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer func() {
		logger.Info("closing postgres connection pool")
		pool.Close()
	}()
	queries := db.New(pool)
	authRepo := auth.NewSessionRepository(queries)
	authService := auth.NewService(authRepo)
	mux, err := newMux(pool, authService)
	if err != nil {
		logger.Error("failed to register base routes", "error", err)
		os.Exit(1)
	}
	eventRepo := event.NewLifeEventRepository(queries)
	eventService := event.NewService(eventRepo)
	registerEventRoutes(mux, authService, eventService)

	reminderRepo := reminder.NewPostgresRepository(pool)
	reminderService := reminder.NewService(reminderRepo)
	registerReminderRoutes(mux, authService, reminderService)

	logger.Info("routes registered",
		"routes", []string{
			"GET /api/healthz",
			"POST /api/auth/logout",
			"GET /api/events/{id}",
			"POST /api/events",
			"GET /api/events/{event_id}/reminders",
			"GET /api/events/{event_id}/reminders/{id}",
			"POST /api/events/{event_id}/reminders",
			"PATCH /api/events/{event_id}/reminders/{id}",
		},
	)

	// 3. Define the server configuration
	server := &http.Server{
		Addr:     ":8080",
		Handler:  httpapi.RequestLogger(logger)(mux),
		ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}
	// 4. Start listening and serving requests
	logger.Info("server listening",
		"addr", server.Addr,
		"health_url", "http://localhost:8080/api/healthz",
	)
	if err := server.ListenAndServe(); err != nil && !errors.Is(
		err, http.ErrServerClosed,
	) {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}
