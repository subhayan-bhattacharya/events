package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/db"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
	"github.com/subhayan-bhattacharya/events/api/internal/httpapi"
	"github.com/subhayan-bhattacharya/events/api/internal/reminder"
	"github.com/subhayan-bhattacharya/events/api/internal/testdb"
)

func TestReminderHandlersPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test requires Docker")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	database, err := testdb.StartMigrated(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := database.Close(cleanup); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})

	queries := db.New(database.Pool)
	users := auth.NewSessionRepository(queries)
	sessions := auth.NewService(users)
	login := func(name string) (uuid.UUID, string) {
		t.Helper()
		userID, err := users.UpsertUser(ctx, auth.UserIdentity{
			Issuer: "dev", Subject: name, Email: name + "@example.com",
			DisplayName: name, TimeZone: "Europe/Berlin",
		})
		if err != nil {
			t.Fatal(err)
		}
		session, err := sessions.CreateSession(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		return userID, session.Token
	}
	ownerID, owner := login("owner")
	otherID, other := login("other")

	now := time.Date(2030, 5, 5, 12, 0, 0, 0, time.UTC)
	planned, err := event.NewLifeEventRepository(queries).CreateEvent(ctx, event.CreateEventParams{
		UserID: ownerID, Kind: event.KindGeneral, Status: event.StatusPlanned,
		Title: "Dentist", StartsOn: now.AddDate(0, 0, 1),
	})
	if err != nil {
		t.Fatal(err)
	}
	endpointID, foreignID := uuid.New(), uuid.New()
	_, err = database.Pool.Exec(ctx, `
		INSERT INTO notification_endpoints (id, user_id, channel, endpoint, verified_at)
		VALUES ($1, $2, 'TELEGRAM', '12345', now()), ($3, $4, 'TELEGRAM', '67890', now())`,
		endpointID, ownerID, foreignID, otherID)
	if err != nil {
		t.Fatal(err)
	}

	const origin = "https://events.example.com"
	svc := reminder.NewServiceWithClock(reminder.NewPostgresRepository(database.Pool), func() time.Time { return now })
	handler := httpapi.RequireJSONOrigin(origin)(httpapi.RequireJSONSession(sessions)(reminderTestMux(svc)))
	request := func(token, method, url, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: "__Host-session", Value: token})
		if method != "GET" {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Origin", origin)
		}
		return serveReminder(t, handler, req, status)
	}

	path := "/api/events/" + planned.ID.String() + "/reminders"
	body := fmt.Sprintf(`{"name":"Dentist","message":"Leave now","endpoint_id":"%s",
		"first_fire_at":"2030-05-06T11:00:00+02:00","ends_at":"2030-05-06T12:00:00+02:00",
		"frequency":"ONCE","interval":1,"time_zone":"Europe/Paris"}`, endpointID)
	request(other, "POST", path, body, 404)
	request(owner, "POST", path, strings.Replace(body, endpointID.String(), foreignID.String(), 1), 404)
	empty := request(owner, "GET", path, "", 200)
	if strings.TrimSpace(empty.Body.String()) != `{"items":[]}` {
		t.Fatalf("expected empty list, got %s", empty.Body)
	}

	rec := request(owner, "POST", path, body, 201)
	created := readReminder(t, rec)
	if created.ID == uuid.Nil || created.EventID != planned.ID || created.EndpointID != endpointID ||
		created.Status != reminder.StatusActive || created.Name != "Dentist" || created.Message == nil ||
		*created.Message != "Leave now" || created.Frequency != reminder.FrequencyOnce || created.Interval != 1 ||
		created.TimeZone != "Europe/Paris" || created.FirstFireAt != "2030-05-06T09:00:00Z" ||
		created.NextFireAt == nil || *created.NextFireAt != created.FirstFireAt ||
		created.EndsAt == nil || *created.EndsAt != "2030-05-06T10:00:00Z" || created.StoppedAt != nil {
		t.Fatalf("unexpected created reminder: %s", rec.Body)
	}
	item := rec.Result().Header.Get("Location")
	if item != path+"/"+created.ID.String() {
		t.Fatalf("unexpected Location: %q", item)
	}
	request(other, "GET", path, "", 404)
	request(other, "GET", item, "", 404)
	request(other, "PATCH", item, cancelBody, 404)
	request(owner, "PATCH", item, `{"status":"PAUSED"}`, 400)
	for _, tc := range []struct{ method, url, body string }{
		{"POST", path, body}, {"PATCH", item, cancelBody},
	} {
		req := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
		req.Header.Set("Origin", "https://wrong.example.com")
		serveReminder(t, handler, req, 403) // Origin must be checked before the missing session.
	}
	if got := readReminder(t, request(owner, "GET", item, "", 200)); !reflect.DeepEqual(got, created) {
		t.Fatalf("saved rule differs after rejected requests: %+v", got)
	}

	stopped := readReminder(t, request(owner, "PATCH", item, cancelBody, 200))
	if stopped.ID != created.ID || stopped.Status != reminder.StatusCancelled || stopped.NextFireAt != nil ||
		stopped.StoppedAt == nil || stopped.EndsAt == nil || *stopped.EndsAt != *created.EndsAt {
		t.Fatalf("unexpected cancellation: %+v", stopped)
	}
	// Compare the stored instants as the API timestamps have only second precision.
	stopTime := func() time.Time {
		t.Helper()
		var at time.Time
		if err := database.Pool.QueryRow(ctx, "SELECT stopped_at FROM reminder_rules WHERE id = $1", created.ID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	originalStop := stopTime()
	retry := readReminder(t, request(owner, "PATCH", item, cancelBody, 200))
	if retry.StoppedAt == nil || *retry.StoppedAt != *stopped.StoppedAt || !stopTime().Equal(originalStop) {
		t.Fatal("cancellation retry changed the stop time")
	}
	list := request(owner, "GET", path, "", 200)
	var got struct {
		Items []httpapi.ReminderResponse `json:"items"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &got); err != nil || len(got.Items) != 1 || !reflect.DeepEqual(got.Items[0], retry) {
		t.Fatalf("expected the cancelled reminder in the list, got %s (%v)", list.Body, err)
	}
}
