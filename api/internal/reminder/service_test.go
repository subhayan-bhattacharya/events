package reminder_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
	"github.com/subhayan-bhattacharya/events/api/internal/reminder"
)

// fakeRepository models one user's event and its reminders.
type fakeRepository struct {
	eventID     uuid.UUID
	eventOwner  uuid.UUID
	status      event.Status
	endpoint    reminder.EndPoint
	eventErr    error
	endpointErr error
	createErr   error
	getErr      error
	listErr     error
	cancelErr   error
	lookups     int
	listCalls   int
	cancelCalls int
	writes      []reminder.CreateRuleParams
	saved       reminder.Rule
	rules       []reminder.Rule
}

func (r *fakeRepository) GetEventStatus(_ context.Context, eventID, userID uuid.UUID) (string, error) {
	r.lookups++
	if eventID != r.eventID || userID != r.eventOwner {
		return "", reminder.ErrEventNotFound
	}
	return string(r.status), r.eventErr
}

func (r *fakeRepository) GetEndPointByID(_ context.Context, endpointID, userID uuid.UUID) (reminder.EndPoint, error) {
	r.lookups++
	if endpointID != r.endpoint.ID || userID != r.endpoint.UserID {
		return reminder.EndPoint{}, reminder.ErrEndpointNotFound
	}
	return r.endpoint, r.endpointErr
}

func (r *fakeRepository) CreateRule(_ context.Context, params reminder.CreateRuleParams) (reminder.Rule, error) {
	r.writes = append(r.writes, params)
	if r.createErr != nil {
		return reminder.Rule{}, r.createErr
	}
	return r.saved, nil
}

func (r *fakeRepository) GetRuleByID(_ context.Context, eventID, ruleID, userID uuid.UUID) (reminder.Rule, error) {
	r.lookups++
	if eventID != r.saved.EventID || ruleID != r.saved.ID || userID != r.eventOwner {
		return reminder.Rule{}, reminder.ErrReminderNotFound
	}
	if r.getErr != nil {
		return reminder.Rule{}, r.getErr
	}
	rule := r.saved
	rule.EndPointsIDs = slices.Clone(rule.EndPointsIDs)
	return rule, nil
}

func (r *fakeRepository) ListRulesByEvent(_ context.Context, eventID, userID uuid.UUID) ([]reminder.Rule, error) {
	r.listCalls++
	if eventID != r.eventID || userID != r.eventOwner {
		// Like the SQL query, a list alone cannot distinguish an unowned event.
		return []reminder.Rule{}, nil
	}
	// Keep the expected order and target IDs independent of the returned slice.
	rules := slices.Clone(r.rules)
	for i := range rules {
		rules[i].EndPointsIDs = slices.Clone(rules[i].EndPointsIDs)
	}
	return rules, r.listErr
}

func (r *fakeRepository) CancelRule(_ context.Context, eventID, ruleID, userID uuid.UUID) (reminder.Rule, error) {
	r.cancelCalls++
	if eventID != r.saved.EventID || ruleID != r.saved.ID || userID != r.eventOwner {
		return reminder.Rule{}, reminder.ErrReminderNotFound
	}
	if r.cancelErr != nil {
		return reminder.Rule{}, r.cancelErr
	}
	rule := r.saved
	rule.EndPointsIDs = slices.Clone(rule.EndPointsIDs)
	return rule, nil
}

func setupCreate() (*reminder.Service, *fakeRepository, reminder.CreateInput) {
	now := time.Date(2020, 5, 6, 8, 0, 0, 0, time.UTC)
	input := reminder.CreateInput{
		UserID: uuid.New(), EventID: uuid.New(), EndPointID: uuid.New(),
		Name: "Leave for dentist", UserTimeZone: "Europe/Berlin",
		FirstFireAt: now.Add(time.Hour),
	}
	repo := &fakeRepository{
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
		change     func(*fakeRepository)
		wantErr    error
		wantWrites int
	}{
		{"missing event", func(r *fakeRepository) { r.eventID = uuid.New() }, reminder.ErrEventNotFound, 0},
		{"another user's event", func(r *fakeRepository) { r.eventOwner = uuid.New() }, reminder.ErrEventNotFound, 0},
		{"event lookup failed", func(r *fakeRepository) { r.eventErr = failure }, failure, 0},
		{"cancelled event", func(r *fakeRepository) { r.status = event.StatusCancelled }, reminder.ErrConflict, 0},
		{"missing endpoint", func(r *fakeRepository) { r.endpoint.ID = uuid.New() }, reminder.ErrEndpointNotFound, 0},
		{"another user's endpoint", func(r *fakeRepository) { r.endpoint.UserID = uuid.New() }, reminder.ErrEndpointNotFound, 0},
		{"endpoint lookup failed", func(r *fakeRepository) { r.endpointErr = failure }, failure, 0},
		{"write failed", func(r *fakeRepository) { r.createErr = failure }, failure, 1},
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

func TestServiceGet(t *testing.T) {
	eventID, ruleID, owner := uuid.New(), uuid.New(), uuid.New()
	saved := reminder.Rule{
		ID: ruleID, EventID: eventID, Name: "Dentist", Status: reminder.StatusCancelled,
		EndPointsIDs: []uuid.UUID{uuid.New()},
	}
	failure := errors.New("rule lookup failed")
	missing := reminder.ErrReminderNotFound
	for _, tc := range []struct {
		name                    string
		eventID, ruleID, userID uuid.UUID
		getErr, wantErr         error
		wantLookups             int
	}{
		{"owned cancelled rule with targets", eventID, ruleID, owner, nil, nil, 1},
		{"zero event ID", uuid.Nil, ruleID, owner, nil, missing, 0},
		{"zero rule ID", eventID, uuid.Nil, owner, nil, missing, 0},
		{"zero user ID", eventID, ruleID, uuid.Nil, nil, missing, 0},
		{"wrong event", uuid.New(), ruleID, owner, nil, missing, 1},
		{"missing rule", eventID, uuid.New(), owner, nil, missing, 1},
		{"another user's rule", eventID, ruleID, uuid.New(), nil, missing, 1},
		{"repository failure", eventID, ruleID, owner, failure, failure, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{eventID: eventID, eventOwner: owner, saved: saved, getErr: tc.getErr}
			svc := reminder.NewServiceWithClock(repo, unexpectedClock(t))
			got, err := svc.Get(t.Context(), tc.eventID, tc.ruleID, tc.userID)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Get error = %v, want %v", err, tc.wantErr)
			}
			want := saved
			if tc.wantErr != nil {
				want = reminder.Rule{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Get = %+v, want %+v", got, want)
			}
			if repo.lookups != tc.wantLookups {
				t.Errorf("lookups = %d, want %d", repo.lookups, tc.wantLookups)
			}
		})
	}
}

func TestServiceList(t *testing.T) {
	eventID, owner := uuid.New(), uuid.New()
	fireAt := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
	active := reminder.Rule{
		ID: uuid.New(), EventID: eventID, Status: reminder.StatusActive,
		FirstFireAt: fireAt, NextFireAt: &fireAt, EndPointsIDs: []uuid.UUID{uuid.New()},
	}
	completed := reminder.Rule{ID: uuid.New(), EventID: eventID, Status: reminder.StatusCompleted, EndPointsIDs: []uuid.UUID{uuid.New()}}
	cancelled := reminder.Rule{ID: uuid.New(), EventID: eventID, Status: reminder.StatusCancelled, EndPointsIDs: []uuid.UUID{uuid.New()}}
	for _, tc := range []struct {
		name   string
		status event.Status
		rules  []reminder.Rule
	}{
		{"owned event without reminders", event.StatusPlanned, []reminder.Rule{}},
		{"upcoming reminder retains its schedule", event.StatusPlanned, []reminder.Rule{active}},
		{"preserves order and targets", event.StatusCompleted, []reminder.Rule{completed, active, cancelled}},
		{"cancelled event remains readable", event.StatusCancelled, []reminder.Rule{completed, cancelled}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{eventID: eventID, eventOwner: owner, status: tc.status, rules: tc.rules}
			svc := reminder.NewServiceWithClock(repo, unexpectedClock(t))
			got, err := svc.List(t.Context(), eventID, owner)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.rules) {
				t.Errorf("List = %#v, want %#v", got, tc.rules)
			}
			if repo.lookups != 1 || repo.listCalls != 1 {
				t.Errorf("got %d lookups and %d lists, want one of each", repo.lookups, repo.listCalls)
			}
		})
	}
}

func TestServiceListErrors(t *testing.T) {
	eventID, owner := uuid.New(), uuid.New()
	missing := reminder.ErrEventNotFound
	eventErr := errors.New("event lookup failed")
	listErr := errors.New("list failed")
	for _, tc := range []struct {
		name                       string
		eventID, userID            uuid.UUID
		eventErr, listErr, wantErr error
		wantLookups, wantLists     int
	}{
		{"zero event ID", uuid.Nil, owner, nil, nil, missing, 0, 0},
		{"zero user ID", eventID, uuid.Nil, nil, nil, missing, 0, 0},
		{"missing event", uuid.New(), owner, nil, nil, missing, 1, 0},
		{"another user's event", eventID, uuid.New(), nil, nil, missing, 1, 0},
		{"event lookup failed", eventID, owner, eventErr, nil, eventErr, 1, 0},
		{"list failed", eventID, owner, nil, listErr, listErr, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{
				eventID: eventID, eventOwner: owner, status: event.StatusPlanned,
				eventErr: tc.eventErr, listErr: tc.listErr,
			}
			svc := reminder.NewServiceWithClock(repo, unexpectedClock(t))
			got, err := svc.List(t.Context(), tc.eventID, tc.userID)
			if !errors.Is(err, tc.wantErr) || got != nil {
				t.Errorf("List = %#v, %v, want nil, %v", got, err, tc.wantErr)
			}
			if repo.lookups != tc.wantLookups || repo.listCalls != tc.wantLists {
				t.Errorf("lookups = %d, lists = %d, want %d and %d", repo.lookups, repo.listCalls, tc.wantLookups, tc.wantLists)
			}
		})
	}
}

func TestServiceCancel(t *testing.T) {
	owner, eventID, ruleID, endpointID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	stop := time.Date(2030, 5, 6, 8, 0, 0, 0, time.UTC)
	fire := stop.Add(time.Hour)
	end := fire.Add(time.Hour)
	repo := &fakeRepository{
		eventID: eventID, eventOwner: owner,
		saved: reminder.Rule{
			ID: ruleID, EventID: eventID, Status: reminder.StatusCancelled,
			FirstFireAt: fire, EndsAt: new(end), StoppedAt: new(stop),
			EndPointsIDs: []uuid.UUID{endpointID},
		},
	}
	svc := reminder.NewServiceWithClock(repo, unexpectedClock(t))
	// A later update can change updated_at while stopped_at stays fixed.
	for _, tc := range []struct {
		name      string
		updatedAt time.Time
	}{
		{"first cancellation", stop},
		{"repeat cancellation", stop.Add(time.Minute)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo.saved.UpdatedAt = tc.updatedAt
			before := repo.cancelCalls
			got, err := svc.Cancel(t.Context(), eventID, ruleID, owner)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, repo.saved) {
				t.Errorf("Cancel = %+v, want saved rule %+v", got, repo.saved)
			}
			if got.StoppedAt == nil || !got.StoppedAt.Equal(stop) {
				t.Errorf("original stop time lost: %v", got.StoppedAt)
			}
			if got.EndsAt == nil || !got.EndsAt.Equal(end) {
				t.Errorf("planned end changed: %v", got.EndsAt)
			}
			if repo.cancelCalls != before+1 || repo.lookups != 0 {
				t.Errorf("got %d cancellations and %d lookups, want one cancellation without prefetching", repo.cancelCalls-before, repo.lookups)
			}
		})
	}
}

func TestServiceCancelErrors(t *testing.T) {
	eventID, ruleID, owner := uuid.New(), uuid.New(), uuid.New()
	missing := reminder.ErrReminderNotFound
	failure := errors.New("cancel failed")
	for _, tc := range []struct {
		name                    string
		eventID, ruleID, userID uuid.UUID
		cancelErr, wantErr      error
		wantCalls               int
	}{
		{"zero event ID", uuid.Nil, ruleID, owner, nil, missing, 0},
		{"zero rule ID", eventID, uuid.Nil, owner, nil, missing, 0},
		{"zero user ID", eventID, ruleID, uuid.Nil, nil, missing, 0},
		{"wrong event", uuid.New(), ruleID, owner, nil, missing, 1},
		{"missing rule", eventID, uuid.New(), owner, nil, missing, 1},
		{"another user's rule", eventID, ruleID, uuid.New(), nil, missing, 1},
		{"completed rule", eventID, ruleID, owner, reminder.ErrConflict, reminder.ErrConflict, 1},
		{"repository failure", eventID, ruleID, owner, failure, failure, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{
				eventID: eventID, eventOwner: owner, cancelErr: tc.cancelErr,
				saved: reminder.Rule{ID: ruleID, EventID: eventID},
			}
			svc := reminder.NewServiceWithClock(repo, unexpectedClock(t))
			got, err := svc.Cancel(t.Context(), tc.eventID, tc.ruleID, tc.userID)
			if !errors.Is(err, tc.wantErr) || !reflect.DeepEqual(got, reminder.Rule{}) {
				t.Errorf("Cancel = %+v, %v, want zero rule, %v", got, err, tc.wantErr)
			}
			if repo.cancelCalls != tc.wantCalls || repo.lookups != 0 {
				t.Errorf("got %d cancellations and %d lookups, want %d cancellations and no lookups", repo.cancelCalls, repo.lookups, tc.wantCalls)
			}
		})
	}
}

func unexpectedClock(t *testing.T) func() time.Time {
	return func() time.Time {
		t.Error("unexpected use of the service clock")
		return time.Time{}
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
