package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/httpapi"
	"github.com/subhayan-bhattacharya/events/api/internal/reminder"
)

const cancelBody = `{"status":"CANCELLED"}`

type fakeReminderService struct {
	input                   reminder.CreateInput
	calls                   []string
	eventID, ruleID, userID uuid.UUID

	rule  reminder.Rule
	rules []reminder.Rule
	err   error
}

func (f *fakeReminderService) Create(_ context.Context, input reminder.CreateInput) (reminder.Rule, error) {
	f.calls = append(f.calls, "Create")
	f.input = input
	return f.rule, f.err
}

func (f *fakeReminderService) Get(_ context.Context, eventID, ruleID, userID uuid.UUID) (reminder.Rule, error) {
	f.calls = append(f.calls, "Get")
	f.eventID, f.ruleID, f.userID = eventID, ruleID, userID
	return f.rule, f.err
}

func (f *fakeReminderService) List(_ context.Context, eventID, userID uuid.UUID) ([]reminder.Rule, error) {
	f.calls = append(f.calls, "List")
	f.eventID, f.userID = eventID, userID
	return f.rules, f.err
}

func (f *fakeReminderService) Cancel(_ context.Context, eventID, ruleID, userID uuid.UUID) (reminder.Rule, error) {
	f.calls = append(f.calls, "Cancel")
	f.eventID, f.ruleID, f.userID = eventID, ruleID, userID
	return f.rule, f.err
}

func reminderTestMux(svc httpapi.ReminderService) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("POST /api/events/{event_id}/reminders", httpapi.CreateReminderHandler(svc))
	mux.Handle("GET /api/events/{event_id}/reminders", httpapi.ListRemindersHandler(svc))
	mux.Handle("GET /api/events/{event_id}/reminders/{id}", httpapi.GetReminderHandler(svc))
	mux.Handle("PATCH /api/events/{event_id}/reminders/{id}", httpapi.CancelReminderHandler(svc))
	return mux
}

func serveReminder(t *testing.T, handler http.Handler, req *http.Request, status int) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != status || rec.Result().Header.Get("Content-Type") != "application/json" {
		t.Fatalf("%s %s: want JSON with status %d, got %d %v: %s", req.Method, req.URL, status, rec.Code, rec.Header(), rec.Body)
	}
	return rec
}

func readReminder(t *testing.T, rec *httptest.ResponseRecorder) httpapi.ReminderResponse {
	t.Helper()
	var got httpapi.ReminderResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode reminder: %v", err)
	}
	return got
}

func TestCreateReminderHandler(t *testing.T) {
	session := auth.AuthenticatedSession{UserID: uuid.New(), TimeZone: "Europe/Berlin"}
	eventID, endpointID := uuid.New(), uuid.New()
	path := "/api/events/" + eventID.String() + "/reminders"
	body := fmt.Sprintf(`{"name":"Dentist","endpoint_id":"%s","first_fire_at":"2030-05-06T11:00:00+02:00"}`, endpointID)
	fire := time.Date(2030, 5, 6, 11, 0, 0, 0, time.FixedZone("CEST", 2*3600))
	rule := reminder.Rule{
		ID: uuid.New(), EventID: eventID, EndPointsIDs: []uuid.UUID{endpointID},
		Name: "Dentist", FirstFireAt: fire, NextFireAt: &fire, TimeZone: session.TimeZone,
		Frequency: reminder.FrequencyOnce, Interval: 1, Status: reminder.StatusActive,
		CreatedAt: fire.Add(-time.Hour), UpdatedAt: fire.Add(-time.Minute),
	}

	t.Run("omitted end stays nil and Location points to saved rule", func(t *testing.T) {
		svc := &fakeReminderService{rule: rule}
		rec := serveReminder(t, withTestSession(session, reminderTestMux(svc)), newAuthedJSONRequest("POST", path, body), 201)
		in := svc.input
		if len(svc.calls) != 1 || in.UserID != session.UserID || in.UserTimeZone != session.TimeZone ||
			in.EventID != eventID || in.EndPointID != endpointID || in.Name != rule.Name ||
			!in.FirstFireAt.Equal(fire) || in.EndsAt != nil || in.Interval != nil || in.Message != nil {
			t.Fatalf("unexpected create input: %+v", in)
		}
		if got := rec.Result().Header.Get("Location"); got != path+"/"+rule.ID.String() {
			t.Errorf("unexpected Location: %q", got)
		}
		// Check the public JSON keys independently of the response struct's tags.
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got["id"] != rule.ID.String() || got["event_id"] != eventID.String() || got["endpoint_id"] != endpointID.String() ||
			got["status"] != "ACTIVE" || got["first_fire_at"] != "2030-05-06T09:00:00Z" ||
			got["next_fire_at"] != got["first_fire_at"] || got["ends_at"] != nil ||
			got["created_at"] != "2030-05-06T08:00:00Z" || got["updated_at"] != "2030-05-06T08:59:00Z" {
			t.Errorf("unexpected created reminder: %+v", got)
		}
	})

	t.Run("optional fields reach the service without defaulting an explicit zero", func(t *testing.T) {
		svc := &fakeReminderService{err: &reminder.ValidationError{Fields: map[string]string{
			"interval": "The interval must be 1 for a one-time reminder.",
		}}}
		payload := fmt.Sprintf(`{"name":"Dentist","endpoint_id":"%s","first_fire_at":"2030-05-06T09:00:00Z",
			"message":"Leave now","time_zone":"Europe/Paris","frequency":"ONCE",
			"interval":0,"ends_at":"2030-05-06T12:00:00+02:00"}`, endpointID)
		req := newAuthedJSONRequest("POST", path, payload)
		serveReminder(t, withTestSession(session, reminderTestMux(svc)), req, 400)
		in := svc.input
		if in.EndsAt == nil || !in.EndsAt.Equal(fire.Add(time.Hour)) || in.Interval == nil || *in.Interval != 0 ||
			in.Message == nil || *in.Message != "Leave now" || in.TimeZone != "Europe/Paris" || in.Frequency != reminder.FrequencyOnce {
			t.Errorf("unexpected optional fields: %+v", in)
		}
	})

	t.Run("service validation keeps field details", func(t *testing.T) {
		fields := map[string]string{"name": "Enter a reminder name."}
		svc := &fakeReminderService{err: fmt.Errorf("create: %w", &reminder.ValidationError{Fields: fields})}
		rec := serveReminder(t, withTestSession(session, reminderTestMux(svc)), newAuthedJSONRequest("POST", path, body), 400)
		got := decodeErrorBody(t, rec).Error
		if got.Code != "validation_failed" || !reflect.DeepEqual(got.Fields, fields) {
			t.Errorf("unexpected validation response: %+v", got)
		}
	})

	for _, tc := range []struct {
		name          string
		err           error
		status        int
		code, message string
	}{
		{"missing event", reminder.ErrEventNotFound, 404, "not_found", "Event or notification endpoint not found."},
		{"missing endpoint", reminder.ErrEndpointNotFound, 404, "not_found", "Event or notification endpoint not found."},
		{"cancelled event", reminder.ErrConflict, 409, "conflict", "Cannot create a reminder for a cancelled event."},
		{"unexpected failure", errors.New("private database detail"), 500, "internal_error", "Internal server error."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeReminderService{err: fmt.Errorf("create: %w", tc.err)}
			rec := serveReminder(t, withTestSession(session, reminderTestMux(svc)), newAuthedJSONRequest("POST", path, body), tc.status)
			got := decodeErrorBody(t, rec).Error
			if got.Code != tc.code || got.Message != tc.message || rec.Header().Get("Location") != "" {
				t.Errorf("unexpected response: %+v, headers %v", got, rec.Header())
			}
		})
	}
}

func TestReminderHandlersRejectInvalidRequests(t *testing.T) {
	session := auth.AuthenticatedSession{UserID: uuid.New()}
	path := "/api/events/" + uuid.NewString() + "/reminders"
	item := path + "/" + uuid.NewString()
	badEvent := "/api/events/bad/reminders"
	for _, tc := range []struct {
		name, method, url, body string
		status                  int
		code                    string
		fields                  []string
	}{
		{"create invalid event", "POST", badEvent, "", 404, "not_found", nil},
		{"list invalid event", "GET", badEvent, "", 404, "not_found", nil},
		{"get invalid event", "GET", badEvent + "/" + uuid.NewString(), "", 404, "not_found", nil},
		{"get invalid reminder", "GET", path + "/bad", "", 404, "not_found", nil},
		{"cancel invalid reminder", "PATCH", path + "/bad", cancelBody, 404, "not_found", nil},
		{"cancel invalid event", "PATCH", badEvent + "/" + uuid.NewString(), cancelBody, 404, "not_found", nil},
		{"malformed create", "POST", path, "{", 400, "invalid_json", nil},
		{"unknown create field", "POST", path, `{"user_id":"untrusted"}`, 400, "invalid_json", nil},
		{"aggregate parse errors", "POST", path, `{"endpoint_id":"bad","first_fire_at":"bad","ends_at":"bad"}`,
			400, "validation_failed", []string{"endpoint_id", "first_fire_at", "ends_at"}},
		{"missing status", "PATCH", item, "{}", 400, "validation_failed", []string{"status"}},
		{"null status", "PATCH", item, `{"status":null}`, 400, "validation_failed", []string{"status"}},
		{"unsupported transition", "PATCH", item, `{"status":"PAUSED"}`, 400, "validation_failed", []string{"status"}},
		{"extra patch field", "PATCH", item, `{"status":"CANCELLED","name":"edit"}`, 400, "invalid_json", nil},
		{"multiple values", "PATCH", item, cancelBody + " {}", 400, "invalid_json", nil},
		{"oversize patch", "PATCH", item, strings.Repeat(" ", 65536) + cancelBody, 413, "request_too_large", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeReminderService{}
			req := newAuthedJSONRequest(tc.method, tc.url, tc.body)
			rec := serveReminder(t, withTestSession(session, reminderTestMux(svc)), req, tc.status)
			got := decodeErrorBody(t, rec).Error
			if got.Code != tc.code || len(got.Fields) != len(tc.fields) || len(svc.calls) != 0 {
				t.Fatalf("unexpected error %+v or service calls %v", got, svc.calls)
			}
			for _, field := range tc.fields {
				if got.Fields[field] == "" {
					t.Errorf("missing error for %s", field)
				}
			}
		})
	}

	t.Run("unsupported media type", func(t *testing.T) {
		svc := &fakeReminderService{}
		req := newAuthedJSONRequest("PATCH", item, cancelBody)
		req.Header.Set("Content-Type", "text/plain")
		rec := serveReminder(t, withTestSession(session, reminderTestMux(svc)), req, 415)
		if got := decodeErrorBody(t, rec).Error.Code; got != "unsupported_media_type" || len(svc.calls) != 0 {
			t.Errorf("got %s, calls %v", got, svc.calls)
		}
	})
}

func TestReminderHandlersRequireSession(t *testing.T) {
	path := "/api/events/" + uuid.NewString() + "/reminders"
	item := path + "/" + uuid.NewString()
	for _, tc := range []struct{ method, url string }{
		{"GET", path}, {"GET", item}, {"POST", path}, {"PATCH", item},
	} {
		svc := &fakeReminderService{}
		req := httptest.NewRequest(tc.method, tc.url, nil)
		rec := serveReminder(t, reminderTestMux(svc), req, 401)
		if got := decodeErrorBody(t, rec).Error.Code; got != "unauthorized" || len(svc.calls) != 0 {
			t.Errorf("%s %s: got %s, calls %v", tc.method, tc.url, got, svc.calls)
		}
	}
}

func TestReminderHandlersServiceErrors(t *testing.T) {
	session := auth.AuthenticatedSession{UserID: uuid.New()}
	eventID, ruleID := uuid.New(), uuid.New()
	path := "/api/events/" + eventID.String() + "/reminders"
	item := path + "/" + ruleID.String()
	internal := errors.New("private database detail")

	for _, tc := range []struct {
		call, method, url string
		err               error
		status            int
		code              string
	}{
		{"Get", "GET", item, reminder.ErrReminderNotFound, 404, "not_found"},
		{"Get", "GET", item, internal, 500, "internal_error"},
		{"List", "GET", path, reminder.ErrEventNotFound, 404, "not_found"},
		{"List", "GET", path, internal, 500, "internal_error"},
		{"Cancel", "PATCH", item, reminder.ErrReminderNotFound, 404, "not_found"},
		{"Cancel", "PATCH", item, reminder.ErrConflict, 409, "conflict"},
		{"Cancel", "PATCH", item, internal, 500, "internal_error"},
	} {
		t.Run(tc.call+" "+tc.code, func(t *testing.T) {
			svc := &fakeReminderService{err: fmt.Errorf("wrapped: %w", tc.err)}
			body := ""
			if tc.method == "PATCH" {
				body = cancelBody
			}
			req := newAuthedJSONRequest(tc.method, tc.url, body)
			rec := serveReminder(t, withTestSession(session, reminderTestMux(svc)), req, tc.status)
			if len(svc.calls) != 1 || svc.calls[0] != tc.call || svc.userID != session.UserID ||
				svc.eventID != eventID || (tc.url == item && svc.ruleID != ruleID) {
				t.Fatalf("unexpected service call: %+v", svc)
			}
			if got := decodeErrorBody(t, rec).Error; got.Code != tc.code || strings.Contains(got.Message, internal.Error()) {
				t.Errorf("unexpected error: %+v", got)
			}
		})
	}
}

func TestReminderHandlersReturnCancelledRule(t *testing.T) {
	session := auth.AuthenticatedSession{UserID: uuid.New()}
	stopped := time.Date(2030, 5, 6, 8, 0, 0, 0, time.UTC)
	end := stopped.Add(2 * time.Hour)
	rule := reminder.Rule{
		ID: uuid.New(), EventID: uuid.New(), EndPointsIDs: []uuid.UUID{uuid.New()},
		Status: reminder.StatusCancelled, FirstFireAt: stopped.Add(time.Hour),
		StoppedAt: &stopped, EndsAt: &end,
	}
	item := fmt.Sprintf("/api/events/%s/reminders/%s", rule.EventID, rule.ID)
	for _, tc := range []struct{ method, body, call string }{
		{"GET", "", "Get"}, {"PATCH", cancelBody, "Cancel"},
	} {
		t.Run(tc.call, func(t *testing.T) {
			svc := &fakeReminderService{rule: rule}
			req := newAuthedJSONRequest(tc.method, item, tc.body)
			rec := serveReminder(t, withTestSession(session, reminderTestMux(svc)), req, 200)
			got := readReminder(t, rec)
			if len(svc.calls) != 1 || svc.calls[0] != tc.call || got.ID != rule.ID ||
				got.Status != rule.Status || got.NextFireAt != nil ||
				got.StoppedAt == nil || *got.StoppedAt != "2030-05-06T08:00:00Z" ||
				got.EndsAt == nil || *got.EndsAt != "2030-05-06T10:00:00Z" {
				t.Errorf("calls %v, response %s", svc.calls, rec.Body)
			}
		})
	}
}

func TestListRemindersHandler(t *testing.T) {
	session := auth.AuthenticatedSession{UserID: uuid.New()}
	eventID := uuid.New()
	path := "/api/events/" + eventID.String() + "/reminders"
	first := reminder.Rule{ID: uuid.New(), EventID: eventID, EndPointsIDs: []uuid.UUID{uuid.New()}}
	second := reminder.Rule{ID: uuid.New(), EventID: eventID, EndPointsIDs: []uuid.UUID{uuid.New()}}
	for _, tc := range []struct {
		name  string
		rules []reminder.Rule
	}{
		{"empty array", nil},
		{"preserves service order", []reminder.Rule{first, second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeReminderService{rules: tc.rules}
			req := newAuthedJSONRequest("GET", path, "")
			rec := serveReminder(t, withTestSession(session, reminderTestMux(svc)), req, 200)
			var got struct {
				Items []httpapi.ReminderResponse `json:"items"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Items == nil || len(got.Items) != len(tc.rules) {
				t.Fatalf("unexpected list: %s (%v)", rec.Body, err)
			}
			for i, rule := range tc.rules {
				if got.Items[i].ID != rule.ID || got.Items[i].EndpointID != rule.EndPointsIDs[0] {
					t.Errorf("unexpected item %d: %+v", i, got.Items[i])
				}
			}
		})
	}
}

func TestReminderHandlersConversionFailure(t *testing.T) {
	session := auth.AuthenticatedSession{UserID: uuid.New()}
	path := "/api/events/" + uuid.NewString() + "/reminders"
	item := path + "/" + uuid.NewString()
	valid := reminder.Rule{EndPointsIDs: []uuid.UUID{uuid.New()}}
	invalid := reminder.Rule{EndPointsIDs: []uuid.UUID{uuid.New(), uuid.New()}}
	svc := &fakeReminderService{rules: []reminder.Rule{valid, invalid}}
	handler := withTestSession(session, reminderTestMux(svc))
	for _, tc := range []struct{ method, url, body string }{
		{"POST", path, fmt.Sprintf(`{"first_fire_at":"2030-05-06T09:00:00Z","endpoint_id":"%s","name":"Dentist"}`, uuid.New())},
		{"GET", item, ""},
		{"GET", path, ""},
		{"PATCH", item, cancelBody},
	} {
		req := newAuthedJSONRequest(tc.method, tc.url, tc.body)
		rec := serveReminder(t, handler, req, 500)
		got := decodeErrorBody(t, rec).Error
		if got.Code != "internal_error" || got.Message != "Internal server error." || rec.Header().Get("Location") != "" {
			t.Errorf("%s %s: unexpected response %+v", tc.method, tc.url, got)
		}
	}
}
