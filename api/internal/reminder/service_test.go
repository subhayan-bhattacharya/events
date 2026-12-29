package reminder_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
	"github.com/subhayan-bhattacharya/events/api/internal/reminder"
)

// createRepository supplies the three operations used by Service.Create.
type createRepository struct {
	reminder.Repository
	eventID     uuid.UUID
	eventOwner  uuid.UUID
	status      event.Status
	endpoint    reminder.EndPoint
	eventErr    error
	endpointErr error
	createErr   error
	lookups     int
	writes      []reminder.CreateRuleParams
	saved       reminder.Rule
}

func (r *createRepository) GetEventStatus(_ context.Context, eventID, userID uuid.UUID) (string, error) {
	r.lookups++
	if eventID != r.eventID || userID != r.eventOwner {
		return "", reminder.ErrEventNotFound
	}
	return string(r.status), r.eventErr
}

func (r *createRepository) GetEndPointByID(_ context.Context, endpointID, userID uuid.UUID) (reminder.EndPoint, error) {
	r.lookups++
	if endpointID != r.endpoint.ID || userID != r.endpoint.UserID {
		return reminder.EndPoint{}, reminder.ErrEndpointNotFound
	}
	return r.endpoint, r.endpointErr
}

func (r *createRepository) CreateRule(_ context.Context, params reminder.CreateRuleParams) (reminder.Rule, error) {
	r.writes = append(r.writes, params)
	if r.createErr != nil {
		return reminder.Rule{}, r.createErr
	}
	return r.saved, nil
}

func setupCreate() (*reminder.Service, *createRepository, reminder.CreateInput) {
	now := time.Date(2020, 5, 6, 8, 0, 0, 0, time.UTC)
	input := reminder.CreateInput{
		UserID: uuid.New(), EventID: uuid.New(), EndPointID: uuid.New(),
		Name: "Leave for dentist", UserTimeZone: "Europe/Berlin",
		FirstFireAt: now.Add(time.Hour),
	}
	repo := &createRepository{
		eventID: input.EventID, eventOwner: input.UserID, status: event.StatusPlanned,
		endpoint: reminder.EndPoint{
			ID: input.EndPointID, UserID: input.UserID, Channel: reminder.ChannelTelegram,
			Enabled: true, VerifiedAt: &now,
		},
		saved: reminder.Rule{ID: uuid.New(), EventID: input.EventID, CreatedAt: now},
	}
	return reminder.NewServiceWithClock(repo, func() time.Time { return now }), repo, input
}

func TestServiceCreate(t *testing.T) {
	fireAt := time.Date(2020, 5, 6, 9, 0, 0, 0, time.UTC)
	local := time.Date(2020, 5, 6, 14, 30, 0, 0, time.FixedZone("IST", 5*3600+30*60))
	localEnd := local.Add(time.Hour)
	endUTC := fireAt.Add(time.Hour)
	message := "Bring the insurance card"
	for _, tc := range []struct {
		name           string
		status         event.Status
		first          time.Time
		end, wantEnd   *time.Time
		zone, wantZone string
		message        *string
		frequency      reminder.Frequency
		interval       *int32
	}{
		{
			name: "defaults on a planned event", status: event.StatusPlanned,
			first: fireAt, wantZone: "Europe/Berlin",
		},
		{
			name: "explicit schedule on a completed event", status: event.StatusCompleted,
			first: local, end: &localEnd, wantEnd: &endUTC,
			zone: "Asia/Kolkata", wantZone: "Asia/Kolkata", message: &message,
			frequency: reminder.FrequencyOnce, interval: new(int32(1)),
		},
		{
			name: "end equal to first fire", status: event.StatusPlanned,
			first: fireAt, end: &fireAt, wantEnd: &fireAt, wantZone: "Europe/Berlin",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, input := setupCreate()
			repo.status = tc.status
			input.FirstFireAt, input.EndsAt = tc.first, tc.end
			input.TimeZone, input.Message = tc.zone, tc.message
			input.Frequency, input.Interval = tc.frequency, tc.interval

			got, err := svc.Create(t.Context(), input)
			if err != nil {
				t.Fatal(err)
			}
			want := reminder.CreateRuleParams{
				EventID: input.EventID, EndPointID: input.EndPointID, Name: input.Name,
				FirstFireAt: fireAt, NextFireAt: fireAt, TimeZone: tc.wantZone,
				Frequency: reminder.FrequencyOnce, Interval: 1, Status: reminder.StatusActive,
				Message: tc.message, EndsAt: tc.wantEnd,
			}
			if !reflect.DeepEqual(repo.writes, []reminder.CreateRuleParams{want}) {
				t.Errorf("writes = %+v, want one write with %+v", repo.writes, want)
			}
			if !reflect.DeepEqual(got, repo.saved) {
				t.Errorf("returned rule = %+v, want saved rule %+v", got, repo.saved)
			}
		})
	}
}

func TestServiceCreateInvalidInput(t *testing.T) {
	now := time.Date(2020, 5, 6, 8, 0, 0, 0, time.UTC)
	earlier := now.Add(-time.Hour)
	for _, tc := range []struct {
		name   string
		change func(*reminder.CreateInput)
		fields []string
	}{
		{"collect independent errors", func(in *reminder.CreateInput) {
			in.Name, in.EndPointID = " \t", uuid.Nil
			in.TimeZone, in.Frequency, in.Interval = "Invalid/Zone", "DAILY", new(int32(0))
			in.EndsAt = &now
		}, []string{"name", "endpoint_id", "time_zone", "frequency", "interval", "ends_at"}},
		{"missing fire time", func(in *reminder.CreateInput) {
			in.FirstFireAt = time.Time{}
		}, []string{"first_fire_at"}},
		{"past fire time", func(in *reminder.CreateInput) {
			in.FirstFireAt = earlier
		}, []string{"first_fire_at"}},
		{"now is invalid and skips end comparison", func(in *reminder.CreateInput) {
			in.FirstFireAt, in.EndsAt = now, &earlier
		}, []string{"first_fire_at"}},
		{"interval above one", func(in *reminder.CreateInput) {
			in.Interval = new(int32(2))
		}, []string{"interval"}},
		{"machine local time zone", func(in *reminder.CreateInput) {
			in.TimeZone = "Local"
		}, []string{"time_zone"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, input := setupCreate()
			tc.change(&input)
			_, err := svc.Create(t.Context(), input)
			checkValidationFields(t, err, tc.fields...)
			if repo.lookups != 0 || len(repo.writes) != 0 {
				t.Error("invalid input reached the repository")
			}
		})
	}
}

func TestServiceCreateInvalidAccount(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*reminder.CreateInput)
	}{
		{"missing user", func(in *reminder.CreateInput) { in.UserID = uuid.Nil }},
		{"invalid default zone", func(in *reminder.CreateInput) { in.UserTimeZone = "Invalid/Zone" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, input := setupCreate()
			tc.change(&input)
			_, err := svc.Create(t.Context(), input)
			var validation *reminder.ValidationError
			if err == nil || errors.As(err, &validation) {
				t.Fatalf("want an internal error, got %v", err)
			}
			if repo.lookups != 0 || len(repo.writes) != 0 {
				t.Error("invalid account reached the repository")
			}
		})
	}
}

func TestServiceCreateIneligibleEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*reminder.EndPoint)
	}{
		{"disabled", func(e *reminder.EndPoint) { e.Enabled = false }},
		{"unsupported channel", func(e *reminder.EndPoint) { e.Channel = "EMAIL" }},
		{"unverified", func(e *reminder.EndPoint) { e.VerifiedAt = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, input := setupCreate()
			tc.change(&repo.endpoint)
			_, err := svc.Create(t.Context(), input)
			checkValidationFields(t, err, "endpoint_id")
			if len(repo.writes) != 0 {
				t.Error("attempted to save a rule for an ineligible endpoint")
			}
		})
	}
}

func TestServiceCreateRepositoryErrors(t *testing.T) {
	failure := errors.New("database unavailable")
	for _, tc := range []struct {
		name       string
		change     func(*createRepository)
		wantErr    error
		wantWrites int
	}{
		{"missing event", func(r *createRepository) { r.eventID = uuid.New() }, reminder.ErrEventNotFound, 0},
		{"another user's event", func(r *createRepository) { r.eventOwner = uuid.New() }, reminder.ErrEventNotFound, 0},
		{"event lookup failed", func(r *createRepository) { r.eventErr = failure }, failure, 0},
		{"cancelled event", func(r *createRepository) { r.status = event.StatusCancelled }, reminder.ErrConflict, 0},
		{"missing endpoint", func(r *createRepository) { r.endpoint.ID = uuid.New() }, reminder.ErrEndpointNotFound, 0},
		{"another user's endpoint", func(r *createRepository) { r.endpoint.UserID = uuid.New() }, reminder.ErrEndpointNotFound, 0},
		{"endpoint lookup failed", func(r *createRepository) { r.endpointErr = failure }, failure, 0},
		{"write failed", func(r *createRepository) { r.createErr = failure }, failure, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, repo, input := setupCreate()
			tc.change(repo)
			_, err := svc.Create(t.Context(), input)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("want %v, got %v", tc.wantErr, err)
			}
			if len(repo.writes) != tc.wantWrites {
				t.Errorf("write attempts = %d, want %d", len(repo.writes), tc.wantWrites)
			}
		})
	}
}

func checkValidationFields(t *testing.T, err error, keys ...string) {
	t.Helper()
	var validation *reminder.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("want ValidationError, got %v", err)
	}
	if len(validation.Fields) != len(keys) {
		t.Fatalf("want fields %v, got %v", keys, validation.Fields)
	}
	for _, key := range keys {
		if validation.Fields[key] == "" {
			t.Errorf("missing message for %s in %v", key, validation.Fields)
		}
	}
}
