package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/db"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
	"github.com/subhayan-bhattacharya/events/api/internal/httpapi"
	"github.com/subhayan-bhattacharya/events/api/internal/testdb"
)

type fakeEventService struct {
	createCalls int
	createInput event.CreateInput
	createEvent event.Event
	createErr   error

	getCalls  int
	getID     uuid.UUID
	getUserID uuid.UUID
	getEvent  event.Event
	getErr    error
}

var _ httpapi.EventService = (*fakeEventService)(nil)

func (f *fakeEventService) Create(_ context.Context, input event.CreateInput) (event.Event, error) {
	f.createCalls++
	f.createInput = input
	return f.createEvent, f.createErr
}

func (f *fakeEventService) Get(_ context.Context, id, userID uuid.UUID) (event.Event, error) {
	f.getCalls++
	f.getID = id
	f.getUserID = userID
	return f.getEvent, f.getErr
}

type fakeSessionAuth struct {
	session auth.AuthenticatedSession
	err     error
}

func (f fakeSessionAuth) AuthenticateSession(_ context.Context, _ string) (auth.AuthenticatedSession, error) {
	return f.session, f.err
}

func withTestSession(session auth.AuthenticatedSession, next http.Handler) http.Handler {
	return httpapi.RequireJSONSession(fakeSessionAuth{session: session})(next)
}

func newAuthedJSONRequest(method, target, body string) *http.Request {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "__Host-session", Value: "test-session-token"})
	return req
}

func decodeErrorBody(t *testing.T, rec *httptest.ResponseRecorder) httpapi.ErrorResponse {
	t.Helper()
	var resp httpapi.ErrorResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	return resp
}

func TestCreateEventHandlerSuccess(t *testing.T) {
	userID := uuid.New()
	eventID := uuid.New()
	session := auth.AuthenticatedSession{
		UserID:   userID,
		TimeZone: "Europe/Berlin",
	}
	createdAt := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	updatedAt := time.Date(2026, 12, 18, 20, 5, 0, 0, time.UTC)
	startsOn := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	endsOn := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	occurredAt := time.Date(2026, 12, 20, 9, 30, 0, 0, time.FixedZone("CET", 3600))
	desc := "Annual trip"

	t.Run("minimal GENERAL event", func(t *testing.T) {
		svc := &fakeEventService{
			createEvent: event.Event{
				ID:        eventID,
				UserID:    userID,
				Kind:      event.KindGeneral,
				Status:    event.StatusCompleted,
				Title:     "Dentist",
				StartsOn:  startsOn,
				CreatedAt: createdAt,
				UpdatedAt: updatedAt,
			},
		}
		handler := withTestSession(session, httpapi.CreateEventHandler(svc))
		req := newAuthedJSONRequest(
			http.MethodPost, "/api/events",
			`{"kind":"GENERAL","title":"Dentist","starts_on":"2026-12-20"}`,
		)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status: got %d, want %d (body: %s)", rec.Code, http.StatusCreated, rec.Body.String())
		}
		if svc.createCalls != 1 {
			t.Fatalf("svc.Create calls: got %d, want 1", svc.createCalls)
		}
		if svc.createInput.UserID != userID {
			t.Errorf("UserID: got %s, want %s", svc.createInput.UserID, userID)
		}
		if svc.createInput.UserTimeZone != "Europe/Berlin" {
			t.Errorf("UserTimeZone: got %q, want %q", svc.createInput.UserTimeZone, "Europe/Berlin")
		}
		if svc.createInput.StartsOn.Format("2006-01-02") != "2026-12-20" {
			t.Errorf("StartsOn: got %s, want 2026-12-20", svc.createInput.StartsOn)
		}

		var got httpapi.EventResponse
		if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if got.ID != eventID || got.Kind != event.KindGeneral || got.Status != event.StatusCompleted || got.Title != "Dentist" {
			t.Errorf("unexpected response: %+v", got)
		}
		if got.StartsOn != "2026-12-20" {
			t.Errorf("starts_on: got %q, want 2026-12-20", got.StartsOn)
		}
		if got.EndsOn != nil || got.StartsAt != nil || got.Description != nil {
			t.Errorf("expected nil optional fields, got %+v", got)
		}
		if got.CreatedAt != "2026-12-18T20:00:00Z" || got.UpdatedAt != "2026-12-18T20:05:00Z" {
			t.Errorf("unexpected timestamps: %+v", got)
		}
	})

	t.Run("MILESTONE with optional fields", func(t *testing.T) {
		svc := &fakeEventService{
			createEvent: event.Event{
				ID:          eventID,
				UserID:      userID,
				Kind:        event.KindMilestone,
				Status:      event.StatusPlanned,
				Title:       "Launch",
				Description: &desc,
				StartsOn:    startsOn,
				EndsOn:      &endsOn,
				OccurredAt:  &occurredAt,
				CreatedAt:   createdAt,
				UpdatedAt:   updatedAt,
			},
		}
		handler := withTestSession(session, httpapi.CreateEventHandler(svc))
		req := newAuthedJSONRequest(
			http.MethodPost, "/api/events",
			`{"kind":"MILESTONE","status":"PLANNED","title":"Launch","description":"Annual trip","starts_on":"2026-12-20","ends_on":"2026-12-22","starts_at":"2026-12-20T09:30:00+01:00"}`,
		)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status: got %d, want %d (body: %s)", rec.Code, http.StatusCreated, rec.Body.String())
		}
		if svc.createInput.EndsOn == nil || svc.createInput.EndsOn.Format("2006-01-02") != "2026-12-22" {
			t.Errorf("EndsOn: got %v, want 2026-12-22", svc.createInput.EndsOn)
		}
		if svc.createInput.StartsAt == nil || !svc.createInput.StartsAt.Equal(occurredAt) {
			t.Errorf("StartsAt: got %v, want %v", svc.createInput.StartsAt, occurredAt)
		}

		var got httpapi.EventResponse
		if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if got.EndsOn == nil || *got.EndsOn != "2026-12-22" {
			t.Errorf("response ends_on: got %v, want 2026-12-22", got.EndsOn)
		}
		if got.StartsAt == nil || *got.StartsAt != "2026-12-20T08:30:00Z" {
			t.Errorf("response starts_at: got %v, want 2026-12-20T08:30:00Z", got.StartsAt)
		}
		if got.Description == nil || *got.Description != desc {
			t.Errorf("response description: got %v, want %q", got.Description, desc)
		}
	})
}

func TestCreateEventHandlerAuthAndJSONErrors(t *testing.T) {
	session := auth.AuthenticatedSession{UserID: uuid.New(), TimeZone: "UTC"}

	t.Run("missing session in context returns 401", func(t *testing.T) {
		svc := &fakeEventService{}
		handler := httpapi.CreateEventHandler(svc)
		req := httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if errResp := decodeErrorBody(t, rec); errResp.Error.Code != "unauthorized" {
			t.Errorf("error code: got %q, want unauthorized", errResp.Error.Code)
		}
		if svc.createCalls != 0 {
			t.Errorf("svc.Create should not be called, got %d", svc.createCalls)
		}
	})

	cases := []struct {
		name        string
		contentType string
		body        string
		wantStatus  int
		wantCode    string
	}{
		{
			name:        "unsupported content type",
			contentType: "text/plain",
			body:        `{"kind":"GENERAL","title":"Test","starts_on":"2026-12-20"}`,
			wantStatus:  http.StatusUnsupportedMediaType,
			wantCode:    "unsupported_media_type",
		},
		{
			name:        "malformed json",
			contentType: "application/json",
			body:        `{bad`,
			wantStatus:  http.StatusBadRequest,
			wantCode:    "invalid_json",
		},
		{
			name:        "unknown field rejected",
			contentType: "application/json",
			body:        `{"kind":"GENERAL","title":"Test","starts_on":"2026-12-20","extra":1}`,
			wantStatus:  http.StatusBadRequest,
			wantCode:    "invalid_json",
		},
		{
			name:        "trailing json rejected",
			contentType: "application/json",
			body:        `{"kind":"GENERAL","title":"Test","starts_on":"2026-12-20"}{}`,
			wantStatus:  http.StatusBadRequest,
			wantCode:    "invalid_json",
		},
		{
			name:        "body over 64 KiB rejected",
			contentType: "application/json",
			body:        `{"title":"` + strings.Repeat("a", 65<<10) + `"}`,
			wantStatus:  http.StatusRequestEntityTooLarge,
			wantCode:    "request_too_large",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeEventService{}
			handler := withTestSession(session, httpapi.CreateEventHandler(svc))
			req := httptest.NewRequest(http.MethodPost, "/api/events", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			req.AddCookie(&http.Cookie{Name: "__Host-session", Value: "test-session-token"})
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status: got %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
			if errResp := decodeErrorBody(t, rec); errResp.Error.Code != tc.wantCode {
				t.Errorf("error code: got %q, want %q", errResp.Error.Code, tc.wantCode)
			}
			if svc.createCalls != 0 {
				t.Errorf("svc.Create should not be called, got %d", svc.createCalls)
			}
		})
	}
}

func TestCreateEventHandlerValidationAndServiceErrors(t *testing.T) {
	session := auth.AuthenticatedSession{UserID: uuid.New(), TimeZone: "UTC"}

	t.Run("parse validation errors return 400 without calling service", func(t *testing.T) {
		svc := &fakeEventService{}
		handler := withTestSession(session, httpapi.CreateEventHandler(svc))
		req := newAuthedJSONRequest(
			http.MethodPost, "/api/events",
			`{"kind":"GENERAL","title":"Test","starts_on":"20-12-2026","ends_on":"bad","starts_at":"not-rfc3339"}`,
		)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusBadRequest)
		}
		errResp := decodeErrorBody(t, rec)
		if errResp.Error.Code != "validation_failed" {
			t.Errorf("error code: got %q, want validation_failed", errResp.Error.Code)
		}
		for _, field := range []string{"starts_on", "ends_on", "starts_at"} {
			if errResp.Error.Fields[field] == "" {
				t.Errorf("expected validation error for %q, got %+v", field, errResp.Error.Fields)
			}
		}
		if svc.createCalls != 0 {
			t.Errorf("svc.Create should not be called, got %d", svc.createCalls)
		}
	})

	t.Run("missing starts_on returns 400 without calling service", func(t *testing.T) {
		svc := &fakeEventService{}
		handler := withTestSession(session, httpapi.CreateEventHandler(svc))
		req := newAuthedJSONRequest(
			http.MethodPost, "/api/events",
			`{"kind":"GENERAL","title":"Test"}`,
		)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusBadRequest)
		}
		errResp := decodeErrorBody(t, rec)
		if errResp.Error.Fields["starts_on"] == "" {
			t.Errorf("expected starts_on error, got %+v", errResp.Error.Fields)
		}
		if svc.createCalls != 0 {
			t.Errorf("svc.Create should not be called, got %d", svc.createCalls)
		}
	})

	t.Run("domain ValidationError returns 400 with fields", func(t *testing.T) {
		svc := &fakeEventService{
			createErr: &event.ValidationError{
				Fields: map[string]string{"kind": "Choose GENERAL or MILESTONE."},
			},
		}
		handler := withTestSession(session, httpapi.CreateEventHandler(svc))
		req := newAuthedJSONRequest(
			http.MethodPost, "/api/events",
			`{"kind":"VACATION","title":"Trip","starts_on":"2026-12-20"}`,
		)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusBadRequest)
		}
		errResp := decodeErrorBody(t, rec)
		if errResp.Error.Code != "validation_failed" {
			t.Errorf("error code: got %q, want validation_failed", errResp.Error.Code)
		}
		if errResp.Error.Fields["kind"] != "Choose GENERAL or MILESTONE." {
			t.Errorf("fields: got %+v", errResp.Error.Fields)
		}
	})

	t.Run("unexpected service error returns 500", func(t *testing.T) {
		svc := &fakeEventService{
			createErr: errors.New("database unavailable"),
		}
		handler := withTestSession(session, httpapi.CreateEventHandler(svc))
		req := newAuthedJSONRequest(
			http.MethodPost, "/api/events",
			`{"kind":"GENERAL","title":"Test","starts_on":"2026-12-20"}`,
		)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if errResp := decodeErrorBody(t, rec); errResp.Error.Code != "internal_error" {
			t.Errorf("error code: got %q, want internal_error", errResp.Error.Code)
		}
	})
}

func TestGetEventHandler(t *testing.T) {
	userID := uuid.New()
	eventID := uuid.New()
	session := auth.AuthenticatedSession{UserID: userID, TimeZone: "UTC"}

	t.Run("missing session returns 401", func(t *testing.T) {
		svc := &fakeEventService{}
		mux := http.NewServeMux()
		mux.Handle("GET /api/events/{id}", httpapi.GetEventHandler(svc))
		req := httptest.NewRequest(http.MethodGet, "/api/events/"+eventID.String(), nil)
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if svc.getCalls != 0 {
			t.Errorf("svc.Get should not be called, got %d", svc.getCalls)
		}
	})

	t.Run("invalid uuid returns 404 without calling service", func(t *testing.T) {
		svc := &fakeEventService{}
		mux := http.NewServeMux()
		mux.Handle("GET /api/events/{id}", withTestSession(session, httpapi.GetEventHandler(svc)))
		req := newAuthedJSONRequest(http.MethodGet, "/api/events/not-a-uuid", "")
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusNotFound)
		}
		if errResp := decodeErrorBody(t, rec); errResp.Error.Code != "not_found" {
			t.Errorf("error code: got %q, want not_found", errResp.Error.Code)
		}
		if svc.getCalls != 0 {
			t.Errorf("svc.Get should not be called, got %d", svc.getCalls)
		}
	})

	t.Run("ErrNotFound returns 404", func(t *testing.T) {
		svc := &fakeEventService{getErr: event.ErrNotFound}
		mux := http.NewServeMux()
		mux.Handle("GET /api/events/{id}", withTestSession(session, httpapi.GetEventHandler(svc)))
		req := newAuthedJSONRequest(http.MethodGet, "/api/events/"+eventID.String(), "")
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusNotFound)
		}
		if svc.getID != eventID || svc.getUserID != userID {
			t.Errorf("svc.Get called with (%s, %s), want (%s, %s)", svc.getID, svc.getUserID, eventID, userID)
		}
	})

	t.Run("unexpected service error returns 500", func(t *testing.T) {
		svc := &fakeEventService{getErr: errors.New("boom")}
		mux := http.NewServeMux()
		mux.Handle("GET /api/events/{id}", withTestSession(session, httpapi.GetEventHandler(svc)))
		req := newAuthedJSONRequest(http.MethodGet, "/api/events/"+eventID.String(), "")
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if errResp := decodeErrorBody(t, rec); errResp.Error.Code != "internal_error" {
			t.Errorf("error code: got %q, want internal_error", errResp.Error.Code)
		}
	})

	t.Run("returns 200 with EventResponse", func(t *testing.T) {
		createdAt := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
		updatedAt := time.Date(2026, 12, 18, 20, 5, 0, 0, time.UTC)
		startsOn := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
		svc := &fakeEventService{
			getEvent: event.Event{
				ID:        eventID,
				UserID:    userID,
				Kind:      event.KindGeneral,
				Status:    event.StatusCompleted,
				Title:     "Dentist",
				StartsOn:  startsOn,
				CreatedAt: createdAt,
				UpdatedAt: updatedAt,
			},
		}
		mux := http.NewServeMux()
		mux.Handle("GET /api/events/{id}", withTestSession(session, httpapi.GetEventHandler(svc)))
		req := newAuthedJSONRequest(http.MethodGet, "/api/events/"+eventID.String(), "")
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusOK)
		}
		var got httpapi.EventResponse
		if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if got.ID != eventID || got.Title != "Dentist" || got.StartsOn != "2026-12-20" {
			t.Errorf("unexpected response: %+v", got)
		}
	})
}

func TestRequireJSONOrigin(t *testing.T) {
	const allowed = "https://events.poulomi-subhayan.click"
	called := 0
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called++
		w.WriteHeader(http.StatusOK)
	})
	handler := httpapi.RequireJSONOrigin(allowed)(next)

	t.Run("rejects POST without Origin", func(t *testing.T) {
		called = 0
		req := httptest.NewRequest(http.MethodPost, "/api/events", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusForbidden)
		}
		if errResp := decodeErrorBody(t, rec); errResp.Error.Code != "forbidden" {
			t.Errorf("error code: got %q, want forbidden", errResp.Error.Code)
		}
		if called != 0 {
			t.Errorf("next should not be called, got %d", called)
		}
	})

	t.Run("rejects POST with wrong Origin", func(t *testing.T) {
		called = 0
		req := httptest.NewRequest(http.MethodPost, "/api/events", nil)
		req.Header.Set("Origin", "https://evil.example")
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("status: got %d, want %d", rec.Code, http.StatusForbidden)
		}
		if called != 0 {
			t.Errorf("next should not be called, got %d", called)
		}
	})

	t.Run("allows POST with exact Origin", func(t *testing.T) {
		called = 0
		req := httptest.NewRequest(http.MethodPost, "/api/events", nil)
		req.Header.Set("Origin", allowed)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK || called != 1 {
			t.Fatalf("got status %d and called %d, want 200 and 1", rec.Code, called)
		}
	})

	t.Run("allows GET without Origin", func(t *testing.T) {
		called = 0
		req := httptest.NewRequest(http.MethodGet, "/api/events/123", nil)
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK || called != 1 {
			t.Fatalf("got status %d and called %d, want 200 and 1", rec.Code, called)
		}
	})
}

// TestEventsEndToEndFlow exercises POST /api/events and GET /api/events/{id}
// through Origin + session middleware, event.Service, event.LifeEventRepository,
// and PostgreSQL 17.
func TestEventsEndToEndFlow(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test requires Docker")
	}

	const testOrigin = "https://events.poulomi-subhayan.click"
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

	type e2eEnv struct {
		mux         *http.ServeMux
		authService *auth.Service
		createUser  func(t *testing.T, timeZone string) (uuid.UUID, string)
		execSQL     func(t *testing.T, query string, args ...any)
	}

	setup := func(t *testing.T) e2eEnv {
		t.Helper()
		tx, err := database.Begin(ctx)
		if err != nil {
			t.Fatalf("begin e2e transaction: %v", err)
		}
		t.Cleanup(func() {
			rollbackCtx, rollbackCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer rollbackCancel()
			if err := tx.Rollback(rollbackCtx); err != nil {
				t.Errorf("roll back e2e transaction: %v", err)
			}
		})

		queries := db.New(tx)
		authRepo := auth.NewSessionRepository(queries)
		authService := auth.NewService(authRepo)
		eventRepo := event.NewLifeEventRepository(queries)
		eventService := event.NewService(eventRepo)

		mux := http.NewServeMux()
		mux.Handle(
			"POST /api/events",
			httpapi.RequireJSONOrigin(testOrigin)(
				httpapi.RequireJSONSession(authService)(
					httpapi.CreateEventHandler(eventService),
				),
			),
		)
		mux.Handle(
			"GET /api/events/{id}",
			httpapi.RequireJSONSession(authService)(
				httpapi.GetEventHandler(eventService),
			),
		)

		return e2eEnv{
			mux:         mux,
			authService: authService,
			createUser: func(t *testing.T, timeZone string) (uuid.UUID, string) {
				t.Helper()
				uid := uuid.NewString()
				userID, err := authRepo.UpsertUser(ctx, auth.UserIdentity{
					Issuer:      "dev",
					Subject:     "e2e-" + uid,
					Email:       "e2e-" + uid + "@example.com",
					DisplayName: "E2E User",
					TimeZone:    timeZone,
				})
				if err != nil {
					t.Fatalf("upsert user: %v", err)
				}
				tokenData, err := authService.CreateSession(ctx, userID)
				if err != nil {
					t.Fatalf("create session: %v", err)
				}
				return userID, tokenData.Token
			},
			execSQL: func(t *testing.T, query string, args ...any) {
				t.Helper()
				if _, err := tx.Exec(ctx, query, args...); err != nil {
					t.Fatalf("exec SQL: %v", err)
				}
			},
		}
	}

	t.Run("create and get MILESTONE event round-trip", func(t *testing.T) {
		env := setup(t)
		_, token := env.createUser(t, "Europe/Berlin")

		postReq := httptest.NewRequest(
			http.MethodPost, "/api/events",
			strings.NewReader(`{"kind":"MILESTONE","status":"PLANNED","title":"Launch","description":"v1","starts_on":"2026-12-20","ends_on":"2026-12-21","starts_at":"2026-12-20T09:30:00+01:00"}`),
		)
		postReq.Header.Set("Content-Type", "application/json")
		postReq.Header.Set("Origin", testOrigin)
		postReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: token})
		postRec := httptest.NewRecorder()

		env.mux.ServeHTTP(postRec, postReq)
		if postRec.Code != http.StatusCreated {
			t.Fatalf("POST status: got %d, want %d (body: %s)", postRec.Code, http.StatusCreated, postRec.Body.String())
		}

		var created httpapi.EventResponse
		if err := json.NewDecoder(postRec.Body).Decode(&created); err != nil {
			t.Fatalf("decode POST response: %v", err)
		}
		if created.ID == uuid.Nil || created.StartsOn != "2026-12-20" || created.StartsAt == nil || *created.StartsAt != "2026-12-20T08:30:00Z" {
			t.Fatalf("unexpected created response: %+v", created)
		}

		getReq := httptest.NewRequest(http.MethodGet, "/api/events/"+created.ID.String(), nil)
		getReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: token})
		getRec := httptest.NewRecorder()

		env.mux.ServeHTTP(getRec, getReq)
		if getRec.Code != http.StatusOK {
			t.Fatalf("GET status: got %d, want %d (body: %s)", getRec.Code, http.StatusOK, getRec.Body.String())
		}

		var fetched httpapi.EventResponse
		if err := json.NewDecoder(getRec.Body).Decode(&fetched); err != nil {
			t.Fatalf("decode GET response: %v", err)
		}
		if fetched.ID != created.ID || fetched.Title != "Launch" || fetched.EndsOn == nil || *fetched.EndsOn != "2026-12-21" {
			t.Errorf("unexpected fetched response: %+v", fetched)
		}
	})

	t.Run("starts_at local-date validation uses user time_zone", func(t *testing.T) {
		env := setup(t)
		_, token := env.createUser(t, "America/New_York")

		// 2026-12-20T02:00:00Z is 2026-12-19 21:00 in America/New_York (different local date).
		postReq := httptest.NewRequest(
			http.MethodPost, "/api/events",
			strings.NewReader(`{"kind":"GENERAL","title":"Late night","starts_on":"2026-12-20","starts_at":"2026-12-20T02:00:00Z"}`),
		)
		postReq.Header.Set("Content-Type", "application/json")
		postReq.Header.Set("Origin", testOrigin)
		postReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: token})
		postRec := httptest.NewRecorder()

		env.mux.ServeHTTP(postRec, postReq)
		if postRec.Code != http.StatusBadRequest {
			t.Fatalf("POST status: got %d, want %d (body: %s)", postRec.Code, http.StatusBadRequest, postRec.Body.String())
		}
		errResp := decodeErrorBody(t, postRec)
		if errResp.Error.Code != "validation_failed" || errResp.Error.Fields["starts_at"] == "" {
			t.Errorf("expected starts_at validation error, got %+v", errResp)
		}
	})

	t.Run("another user's event returns 404", func(t *testing.T) {
		env := setup(t)
		_, ownerToken := env.createUser(t, "UTC")
		_, otherToken := env.createUser(t, "UTC")

		postReq := httptest.NewRequest(
			http.MethodPost, "/api/events",
			strings.NewReader(`{"kind":"GENERAL","title":"Private","starts_on":"2026-12-20"}`),
		)
		postReq.Header.Set("Content-Type", "application/json")
		postReq.Header.Set("Origin", testOrigin)
		postReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: ownerToken})
		postRec := httptest.NewRecorder()
		env.mux.ServeHTTP(postRec, postReq)
		if postRec.Code != http.StatusCreated {
			t.Fatalf("POST status: got %d, want %d", postRec.Code, http.StatusCreated)
		}
		var created httpapi.EventResponse
		if err := json.NewDecoder(postRec.Body).Decode(&created); err != nil {
			t.Fatalf("decode POST response: %v", err)
		}

		getReq := httptest.NewRequest(http.MethodGet, "/api/events/"+created.ID.String(), nil)
		getReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: otherToken})
		getRec := httptest.NewRecorder()
		env.mux.ServeHTTP(getRec, getReq)
		if getRec.Code != http.StatusNotFound {
			t.Fatalf("GET status for other user: got %d, want %d", getRec.Code, http.StatusNotFound)
		}
	})

	t.Run("unsupported kind event returns 404", func(t *testing.T) {
		env := setup(t)
		userID, token := env.createUser(t, "UTC")
		vacationID := uuid.New()
		env.execSQL(
			t,
			`INSERT INTO life_events (id, user_id, kind, status, title, starts_on)
			 VALUES ($1, $2, 'VACATION', 'PLANNED', 'Italy', '2026-12-20')`,
			vacationID, userID,
		)

		getReq := httptest.NewRequest(http.MethodGet, "/api/events/"+vacationID.String(), nil)
		getReq.AddCookie(&http.Cookie{Name: "__Host-session", Value: token})
		getRec := httptest.NewRecorder()
		env.mux.ServeHTTP(getRec, getReq)
		if getRec.Code != http.StatusNotFound {
			t.Fatalf("GET status for VACATION: got %d, want %d", getRec.Code, http.StatusNotFound)
		}
	})
}
