package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
	"github.com/subhayan-bhattacharya/events/api/internal/httpapi"
	"github.com/subhayan-bhattacharya/events/api/internal/reminder"
)

type fakeSessionAuthenticator struct {
	session auth.AuthenticatedSession
	err     error
	calls   int
}

func (f *fakeSessionAuthenticator) AuthenticateSession(
	context.Context, string,
) (auth.AuthenticatedSession, error) {
	f.calls++
	if f.err != nil {
		return auth.AuthenticatedSession{}, f.err
	}
	return f.session, nil
}

type fakeRouteEventService struct {
	gotEventID uuid.UUID
	gotUserID  uuid.UUID
	getCalls   int
	event      event.Event
}

func (f *fakeRouteEventService) Create(
	context.Context, event.CreateInput,
) (event.Event, error) {
	return f.event, nil
}

func (f *fakeRouteEventService) Get(
	_ context.Context, id, userID uuid.UUID,
) (event.Event, error) {
	f.getCalls++
	f.gotEventID = id
	f.gotUserID = userID
	return f.event, nil
}

type fakeRouteReminderService struct {
	createCalls int
	getCalls    int
	listCalls   int
	cancelCalls int
	gotInput    reminder.CreateInput
	gotEventID  uuid.UUID
	gotRuleID   uuid.UUID
	gotUserID   uuid.UUID
	rule        reminder.Rule
}

func (f *fakeRouteReminderService) Create(
	_ context.Context, input reminder.CreateInput,
) (reminder.Rule, error) {
	f.createCalls++
	f.gotInput = input
	return f.rule, nil
}

func (f *fakeRouteReminderService) Get(
	_ context.Context, eventID, ruleID, userID uuid.UUID,
) (reminder.Rule, error) {
	f.getCalls++
	f.gotEventID = eventID
	f.gotRuleID = ruleID
	f.gotUserID = userID
	return f.rule, nil
}

func (f *fakeRouteReminderService) List(
	_ context.Context, eventID, userID uuid.UUID,
) ([]reminder.Rule, error) {
	f.listCalls++
	f.gotEventID = eventID
	f.gotUserID = userID
	return []reminder.Rule{f.rule}, nil
}

func (f *fakeRouteReminderService) Cancel(
	_ context.Context, eventID, ruleID, userID uuid.UUID,
) (reminder.Rule, error) {
	f.cancelCalls++
	f.gotEventID = eventID
	f.gotRuleID = ruleID
	f.gotUserID = userID
	cancelled := f.rule
	cancelled.Status = reminder.StatusCancelled
	cancelled.NextFireAt = nil
	now := cancelled.UpdatedAt
	cancelled.StoppedAt = &now
	return cancelled, nil
}

func newTestReminderMux(
	authenticator httpapi.SessionAuthenticator,
	eventService httpapi.EventService,
	reminderService httpapi.ReminderService,
) *http.ServeMux {
	mux := http.NewServeMux()
	registerEventRoutes(mux, authenticator, eventService)
	registerReminderRoutes(mux, authenticator, reminderService)
	return mux
}

func assertErrorCode(t *testing.T, rec *httptest.ResponseRecorder, wantCode string) {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want %q", ct, "application/json")
	}
	var resp httpapi.ErrorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode error response %q: %v", rec.Body.String(), err)
	}
	if resp.Error.Code != wantCode {
		t.Errorf("error.code = %q, want %q", resp.Error.Code, wantCode)
	}
}

func sampleRouteFixture() (auth.AuthenticatedSession, event.Event, reminder.Rule) {
	userID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	eventID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	ruleID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	endpointID := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	now := time.Date(2026, time.December, 30, 10, 0, 0, 0, time.UTC)
	fireAt := now.Add(time.Hour)

	session := auth.AuthenticatedSession{
		UserID:   userID,
		TimeZone: "Europe/Berlin",
	}
	ev := event.Event{
		ID:        eventID,
		UserID:    userID,
		Kind:      event.KindGeneral,
		Status:    event.StatusCompleted,
		Title:     "Dentist",
		StartsOn:  now,
		CreatedAt: now,
		UpdatedAt: now,
	}
	rule := reminder.Rule{
		ID:           ruleID,
		EventID:      eventID,
		Name:         "Leave soon",
		FirstFireAt:  fireAt,
		NextFireAt:   &fireAt,
		TimeZone:     "Europe/Berlin",
		Frequency:    reminder.FrequencyOnce,
		Interval:     1,
		Status:       reminder.StatusActive,
		EndPointsIDs: []uuid.UUID{endpointID},
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	return session, ev, rule
}

func TestReminderRoutesOriginCheckedBeforeAuth(t *testing.T) {
	_, ev, rule := sampleRouteFixture()
	eventPath := "/api/events/" + ev.ID.String() + "/reminders"
	itemPath := eventPath + "/" + rule.ID.String()

	tests := []struct {
		name   string
		method string
		path   string
		origin string
		body   string
	}{
		{
			name:   "POST missing origin",
			method: http.MethodPost,
			path:   eventPath,
			body:   `{}`,
		},
		{
			name:   "POST wrong origin",
			method: http.MethodPost,
			path:   eventPath,
			origin: "https://evil.example",
			body:   `{}`,
		},
		{
			name:   "PATCH missing origin",
			method: http.MethodPatch,
			path:   itemPath,
			body:   `{"status":"CANCELLED"}`,
		},
		{
			name:   "PATCH wrong origin",
			method: http.MethodPatch,
			path:   itemPath,
			origin: "https://evil.example",
			body:   `{"status":"CANCELLED"}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			authSvc := &fakeSessionAuthenticator{}
			eventSvc := &fakeRouteEventService{event: ev}
			remSvc := &fakeRouteReminderService{rule: rule}
			mux := newTestReminderMux(authSvc, eventSvc, remSvc)

			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			if tt.origin != "" {
				req.Header.Set("Origin", tt.origin)
			}
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusForbidden, rec.Body.String())
			}
			assertErrorCode(t, rec, "forbidden")
			if authSvc.calls != 0 {
				t.Errorf("AuthenticateSession calls = %d, want 0", authSvc.calls)
			}
			if remSvc.createCalls+remSvc.getCalls+remSvc.listCalls+remSvc.cancelCalls != 0 {
				t.Errorf("reminder service was called unexpectedly")
			}
		})
	}
}

func TestReminderRoutesRequireSession(t *testing.T) {
	_, ev, rule := sampleRouteFixture()
	eventPath := "/api/events/" + ev.ID.String() + "/reminders"
	itemPath := eventPath + "/" + rule.ID.String()

	routes := []struct {
		name     string
		method   string
		path     string
		mutating bool
		body     string
	}{
		{name: "list", method: http.MethodGet, path: eventPath},
		{name: "get", method: http.MethodGet, path: itemPath},
		{name: "create", method: http.MethodPost, path: eventPath, mutating: true, body: `{}`},
		{name: "cancel", method: http.MethodPatch, path: itemPath, mutating: true, body: `{"status":"CANCELLED"}`},
	}

	for _, rt := range routes {
		t.Run(rt.name+" missing cookie", func(t *testing.T) {
			authSvc := &fakeSessionAuthenticator{}
			remSvc := &fakeRouteReminderService{rule: rule}
			mux := newTestReminderMux(authSvc, &fakeRouteEventService{event: ev}, remSvc)

			req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body))
			if rt.mutating {
				req.Header.Set("Origin", allowedOrigin)
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
			}
			assertErrorCode(t, rec, "unauthorized")
			if authSvc.calls != 0 {
				t.Errorf("AuthenticateSession calls = %d, want 0", authSvc.calls)
			}
			if remSvc.createCalls+remSvc.getCalls+remSvc.listCalls+remSvc.cancelCalls != 0 {
				t.Errorf("reminder service was called unexpectedly")
			}
		})

		t.Run(rt.name+" invalid session", func(t *testing.T) {
			authSvc := &fakeSessionAuthenticator{err: auth.ErrInvalidSession}
			remSvc := &fakeRouteReminderService{rule: rule}
			mux := newTestReminderMux(authSvc, &fakeRouteEventService{event: ev}, remSvc)

			req := httptest.NewRequest(rt.method, rt.path, strings.NewReader(rt.body))
			req.AddCookie(&http.Cookie{Name: "__Host-session", Value: "bad-token"})
			if rt.mutating {
				req.Header.Set("Origin", allowedOrigin)
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
			}
			assertErrorCode(t, rec, "unauthorized")
			if authSvc.calls != 1 {
				t.Errorf("AuthenticateSession calls = %d, want 1", authSvc.calls)
			}
			if remSvc.createCalls+remSvc.getCalls+remSvc.listCalls+remSvc.cancelCalls != 0 {
				t.Errorf("reminder service was called unexpectedly")
			}
		})
	}
}

func TestReminderRoutesMethodNotAllowed(t *testing.T) {
	_, ev, rule := sampleRouteFixture()
	eventPath := "/api/events/" + ev.ID.String() + "/reminders"
	itemPath := eventPath + "/" + rule.ID.String()

	tests := []struct {
		name      string
		method    string
		path      string
		wantAllow []string
	}{
		{
			name:      "DELETE collection",
			method:    http.MethodDelete,
			path:      eventPath,
			wantAllow: []string{http.MethodGet, http.MethodPost},
		},
		{
			name:      "POST item",
			method:    http.MethodPost,
			path:      itemPath,
			wantAllow: []string{http.MethodGet, http.MethodPatch},
		},
		{
			name:      "PUT item",
			method:    http.MethodPut,
			path:      itemPath,
			wantAllow: []string{http.MethodGet, http.MethodPatch},
		},
	}

	mux := newTestReminderMux(
		&fakeSessionAuthenticator{},
		&fakeRouteEventService{event: ev},
		&fakeRouteReminderService{rule: rule},
	)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, nil)
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
			}
			allow := rec.Header().Get("Allow")
			for _, method := range tt.wantAllow {
				if !strings.Contains(allow, method) {
					t.Errorf("Allow = %q, want it to contain %q", allow, method)
				}
			}
		})
	}
}

func TestEventAndReminderRoutesDispatch(t *testing.T) {
	session, ev, rule := sampleRouteFixture()
	eventPath := "/api/events/" + ev.ID.String()
	remindersPath := eventPath + "/reminders"
	reminderItemPath := remindersPath + "/" + rule.ID.String()

	authSvc := &fakeSessionAuthenticator{session: session}
	eventSvc := &fakeRouteEventService{event: ev}
	remSvc := &fakeRouteReminderService{rule: rule}
	mux := newTestReminderMux(authSvc, eventSvc, remSvc)

	addAuth := func(req *http.Request, mutating bool) {
		req.AddCookie(&http.Cookie{Name: "__Host-session", Value: "valid-token"})
		if mutating {
			req.Header.Set("Origin", allowedOrigin)
			req.Header.Set("Content-Type", "application/json")
		}
	}

	t.Run("GET event still routes to event service", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, eventPath, nil)
		addAuth(req, false)
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
		}
		if eventSvc.getCalls != 1 || eventSvc.gotEventID != ev.ID || eventSvc.gotUserID != session.UserID {
			t.Errorf("event Get called %d times with (%s, %s), want 1 time with (%s, %s)",
				eventSvc.getCalls, eventSvc.gotEventID, eventSvc.gotUserID, ev.ID, session.UserID)
		}
	})

	t.Run("POST reminder", func(t *testing.T) {
		body, err := json.Marshal(map[string]any{
			"name":          rule.Name,
			"first_fire_at": rule.FirstFireAt.Format(time.RFC3339),
			"endpoint_id":   rule.EndPointsIDs[0].String(),
		})
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		req := httptest.NewRequest(http.MethodPost, remindersPath, bytes.NewReader(body))
		addAuth(req, true)
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusCreated, rec.Body.String())
		}
		if remSvc.createCalls != 1 || remSvc.gotInput.EventID != ev.ID || remSvc.gotInput.UserID != session.UserID {
			t.Errorf("reminder Create called %d times with event=%s user=%s, want 1 with event=%s user=%s",
				remSvc.createCalls, remSvc.gotInput.EventID, remSvc.gotInput.UserID, ev.ID, session.UserID)
		}
	})

	t.Run("GET reminders list", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, remindersPath, nil)
		addAuth(req, false)
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
		}
		if remSvc.listCalls != 1 || remSvc.gotEventID != ev.ID || remSvc.gotUserID != session.UserID {
			t.Errorf("reminder List called %d times with (%s, %s), want 1 with (%s, %s)",
				remSvc.listCalls, remSvc.gotEventID, remSvc.gotUserID, ev.ID, session.UserID)
		}
	})

	t.Run("GET reminder", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, reminderItemPath, nil)
		addAuth(req, false)
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
		}
		if remSvc.getCalls != 1 || remSvc.gotEventID != ev.ID || remSvc.gotRuleID != rule.ID || remSvc.gotUserID != session.UserID {
			t.Errorf("reminder Get called %d times with (%s, %s, %s), want 1 with (%s, %s, %s)",
				remSvc.getCalls, remSvc.gotEventID, remSvc.gotRuleID, remSvc.gotUserID, ev.ID, rule.ID, session.UserID)
		}
	})

	t.Run("PATCH reminder cancel", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPatch, reminderItemPath, strings.NewReader(`{"status":"CANCELLED"}`))
		addAuth(req, true)
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
		}
		if remSvc.cancelCalls != 1 || remSvc.gotEventID != ev.ID || remSvc.gotRuleID != rule.ID || remSvc.gotUserID != session.UserID {
			t.Errorf("reminder Cancel called %d times with (%s, %s, %s), want 1 with (%s, %s, %s)",
				remSvc.cancelCalls, remSvc.gotEventID, remSvc.gotRuleID, remSvc.gotUserID, ev.ID, rule.ID, session.UserID)
		}
	})
}
