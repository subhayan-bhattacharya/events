package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/db"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
	"github.com/subhayan-bhattacharya/events/api/internal/httpapi"
	"github.com/subhayan-bhattacharya/events/api/internal/postgres"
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

func healthHandler(
	pool Pinger,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		resp := HealthResponse{
			Status: "ok",
		}
		statusCode := http.StatusOK
		err := pool.Ping(ctx)
		if err != nil {
			resp = HealthResponse{Status: "unavailable"}
			log.Println(err)
			statusCode = http.StatusServiceUnavailable
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(statusCode)
		_ = json.NewEncoder(w).Encode(resp)
	}
}

func main() {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		log.Fatal("the database url is not set.")
	}
	ctx := context.Background()
	pool, err := postgres.Connect(ctx, dbURL)
	if err != nil {
		log.Fatal(err)
	}
	defer pool.Close()
	queries := db.New(pool)
	authRepo := auth.NewSessionRepository(queries)
	authService := auth.NewService(authRepo)
	mux, err := newMux(pool, authService)
	if err != nil {
		log.Fatal(err)
	}
	eventRepo := event.NewLifeEventRepository(queries)
	eventService := event.NewService(eventRepo)
	registerEventRoutes(mux, authService, eventService)

	// 3. Define the server configuration
	server := &http.Server{
		Addr:    ":8080",
		Handler: mux,
	}
	// 4. Start listening and serving requests
	log.Println("Server listening on http://localhost:8080/api/healtz")
	if err := server.ListenAndServe(); err != nil && !errors.Is(
		err, http.ErrServerClosed,
	) {
		log.Fatalf("Server failed: %v", err)
	}
}
