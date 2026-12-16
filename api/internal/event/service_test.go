package event_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
)

type fakeRepository struct {
	createdEvent event.Event
	createErr    error
	gotEvent     event.Event
	getErr       error

	createCalls    int
	getCalls       int
	createContexts []context.Context
	getContexts    []context.Context
	createParams   []event.CreateEventParams
	getIDs         []uuid.UUID
	getUserIDs     []uuid.UUID
}

var _ event.Repository = (*fakeRepository)(nil)

func (r *fakeRepository) CreateEvent(
	ctx context.Context, params event.CreateEventParams,
) (event.Event, error) {
	r.createCalls++
	r.createContexts = append(r.createContexts, ctx)
	r.createParams = append(r.createParams, params)
	if r.createErr != nil {
		return event.Event{}, r.createErr
	}
	return r.createdEvent, nil
}

func (r *fakeRepository) GetEventByID(
	ctx context.Context, id, userID uuid.UUID,
) (event.Event, error) {
	r.getCalls++
	r.getContexts = append(r.getContexts, ctx)
	r.getIDs = append(r.getIDs, id)
	r.getUserIDs = append(r.getUserIDs, userID)
	if r.getErr != nil {
		return event.Event{}, r.getErr
	}
	return r.gotEvent, nil
}

func TestServiceCreateSuccess(t *testing.T) {
	userID := uuid.New()
	eventID := uuid.New()
	desc := "Annual checkup"
	startsOn := time.Date(2026, 6, 16, 14, 30, 0, 0, time.FixedZone("IST", 5*3600+30*60))
	endsOn := time.Date(2026, 6, 17, 9, 15, 0, 0, time.FixedZone("IST", 5*3600+30*60))
	// 2026-06-15 22:30 UTC is 2026-06-16 04:00 in Asia/Kolkata.
	startsAt := time.Date(2026, 6, 15, 22, 30, 0, 0, time.UTC)

	tests := []struct {
		name       string
		input      event.CreateInput
		wantParams event.CreateEventParams
	}{
		{
			name: "minimal general event defaults status to COMPLETED",
			input: event.CreateInput{
				UserID:   userID,
				Kind:     event.KindGeneral,
				Title:    "Dentist",
				StartsOn: time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC),
			},
			wantParams: event.CreateEventParams{
				UserID:   userID,
				Kind:     event.KindGeneral,
				Status:   event.StatusCompleted,
				Title:    "Dentist",
				StartsOn: time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC),
			},
		},
		{
			name: "planned milestone with ends_on and starts_at in user timezone",
			input: event.CreateInput{
				UserID:       userID,
				UserTimeZone: "Asia/Kolkata",
				Kind:         event.KindMilestone,
				Status:       event.StatusPlanned,
				Title:        "Doctor visit",
				Description:  &desc,
				StartsOn:     startsOn,
				EndsOn:       &endsOn,
				StartsAt:     &startsAt,
			},
			wantParams: event.CreateEventParams{
				UserID:      userID,
				Kind:        event.KindMilestone,
				Status:      event.StatusPlanned,
				Title:       "Doctor visit",
				Description: &desc,
				StartsOn:    time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC),
				EndsOn:      ptrTime(time.Date(2026, 6, 17, 0, 0, 0, 0, time.UTC)),
				OccurredAt:  ptrTime(startsAt.UTC()),
				TimeZone:    ptrString("Asia/Kolkata"),
			},
		},
		{
			name: "ends_on equal to starts_on is allowed",
			input: event.CreateInput{
				UserID:   userID,
				Kind:     event.KindGeneral,
				Title:    "One day event",
				StartsOn: time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC),
				EndsOn:   ptrTime(time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC)),
			},
			wantParams: event.CreateEventParams{
				UserID:   userID,
				Kind:     event.KindGeneral,
				Status:   event.StatusCompleted,
				Title:    "One day event",
				StartsOn: time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC),
				EndsOn:   ptrTime(time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC)),
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			wantEvent := event.Event{
				ID:     eventID,
				UserID: userID,
				Kind:   tc.wantParams.Kind,
				Status: tc.wantParams.Status,
				Title:  tc.wantParams.Title,
			}
			repo := &fakeRepository{createdEvent: wantEvent}
			svc := event.NewService(repo)

			ctx := context.Background()
			got, err := svc.Create(ctx, tc.input)
			if err != nil {
				t.Fatalf("Create() unexpected error: %v", err)
			}
			if got.ID != wantEvent.ID {
				t.Errorf("Create() ID = %v, want %v", got.ID, wantEvent.ID)
			}
			if repo.createCalls != 1 {
				t.Fatalf("repo.CreateEvent calls = %d, want 1", repo.createCalls)
			}

			p := repo.createParams[0]
			if p.UserID != tc.wantParams.UserID {
				t.Errorf("UserID = %v, want %v", p.UserID, tc.wantParams.UserID)
			}
			if p.Kind != tc.wantParams.Kind {
				t.Errorf("Kind = %q, want %q", p.Kind, tc.wantParams.Kind)
			}
			if p.Status != tc.wantParams.Status {
				t.Errorf("Status = %q, want %q", p.Status, tc.wantParams.Status)
			}
			if p.Title != tc.wantParams.Title {
				t.Errorf("Title = %q, want %q", p.Title, tc.wantParams.Title)
			}
			if !equalStringPtr(p.Description, tc.wantParams.Description) {
				t.Errorf("Description = %v, want %v", p.Description, tc.wantParams.Description)
			}
			if !p.StartsOn.Equal(tc.wantParams.StartsOn) || p.StartsOn.Location() != time.UTC {
				t.Errorf("StartsOn = %v (%v), want %v (UTC)", p.StartsOn, p.StartsOn.Location(), tc.wantParams.StartsOn)
			}
			if !equalTimePtr(p.EndsOn, tc.wantParams.EndsOn) {
				t.Errorf("EndsOn = %v, want %v", p.EndsOn, tc.wantParams.EndsOn)
			}
			if !equalTimePtr(p.OccurredAt, tc.wantParams.OccurredAt) {
				t.Errorf("OccurredAt = %v, want %v", p.OccurredAt, tc.wantParams.OccurredAt)
			}
			if !equalStringPtr(p.TimeZone, tc.wantParams.TimeZone) {
				t.Errorf("TimeZone = %v, want %v", p.TimeZone, tc.wantParams.TimeZone)
			}
		})
	}
}

func TestServiceCreateValidationErrors(t *testing.T) {
	userID := uuid.New()
	validDate := time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC)
	// 2026-06-15 22:30 UTC is 2026-06-16 in Asia/Kolkata, so starts_on=2026-06-15 mismatches.
	mismatchedStartsAt := time.Date(2026, 6, 15, 22, 30, 0, 0, time.UTC)

	tests := []struct {
		name       string
		input      event.CreateInput
		wantFields []string
	}{
		{
			name: "unsupported kind",
			input: event.CreateInput{
				UserID:   userID,
				Kind:     event.Kind("VACATION"),
				Title:    "Trip",
				StartsOn: validDate,
			},
			wantFields: []string{"kind"},
		},
		{
			name: "unsupported status",
			input: event.CreateInput{
				UserID:   userID,
				Kind:     event.KindGeneral,
				Status:   event.StatusCancelled,
				Title:    "Cancelled",
				StartsOn: validDate,
			},
			wantFields: []string{"status"},
		},
		{
			name: "blank title",
			input: event.CreateInput{
				UserID:   userID,
				Kind:     event.KindGeneral,
				Title:    "   \t\n ",
				StartsOn: validDate,
			},
			wantFields: []string{"title"},
		},
		{
			name: "missing starts_on",
			input: event.CreateInput{
				UserID: userID,
				Kind:   event.KindGeneral,
				Title:  "No date",
			},
			wantFields: []string{"starts_on"},
		},
		{
			name: "zero ends_on",
			input: event.CreateInput{
				UserID:   userID,
				Kind:     event.KindGeneral,
				Title:    "Zero end",
				StartsOn: validDate,
				EndsOn:   ptrTime(time.Time{}),
			},
			wantFields: []string{"ends_on"},
		},
		{
			name: "ends_on before starts_on",
			input: event.CreateInput{
				UserID:   userID,
				Kind:     event.KindGeneral,
				Title:    "Backwards",
				StartsOn: validDate,
				EndsOn:   ptrTime(validDate.AddDate(0, 0, -1)),
			},
			wantFields: []string{"ends_on"},
		},
		{
			name: "starts_at on different local date in user timezone",
			input: event.CreateInput{
				UserID:       userID,
				UserTimeZone: "Asia/Kolkata",
				Kind:         event.KindGeneral,
				Title:        "Timezone mismatch",
				StartsOn:     time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC),
				StartsAt:     &mismatchedStartsAt,
			},
			wantFields: []string{"starts_at"},
		},
		{
			name: "multiple invalid fields collected together",
			input: event.CreateInput{
				UserID: userID,
				Kind:   event.Kind("OTHER"),
				Status: event.Status("BOGUS"),
				Title:  "",
			},
			wantFields: []string{"kind", "status", "title", "starts_on"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{}
			svc := event.NewService(repo)

			_, err := svc.Create(context.Background(), tc.input)
			if err == nil {
				t.Fatal("Create() expected ValidationError, got nil")
			}

			var vErr *event.ValidationError
			if !errors.As(err, &vErr) {
				t.Fatalf("Create() error = %T (%v), want *event.ValidationError", err, err)
			}
			if len(vErr.Fields) != len(tc.wantFields) {
				t.Fatalf("ValidationError.Fields = %v, want keys %v", vErr.Fields, tc.wantFields)
			}
			for _, field := range tc.wantFields {
				if vErr.Fields[field] == "" {
					t.Errorf("ValidationError.Fields[%q] is empty or missing", field)
				}
			}
			if repo.createCalls != 0 {
				t.Errorf("repo.CreateEvent calls = %d, want 0", repo.createCalls)
			}
		})
	}
}

func TestServiceCreateErrors(t *testing.T) {
	validDate := time.Date(2026, 6, 16, 0, 0, 0, 0, time.UTC)
	startsAt := time.Date(2026, 6, 16, 10, 0, 0, 0, time.UTC)
	repoErr := errors.New("db failure")

	tests := []struct {
		name      string
		input     event.CreateInput
		repoErr   error
		wantCalls int
	}{
		{
			name: "missing user ID",
			input: event.CreateInput{
				Kind:     event.KindGeneral,
				Title:    "No user",
				StartsOn: validDate,
			},
			wantCalls: 0,
		},
		{
			name: "starts_at with empty user timezone",
			input: event.CreateInput{
				UserID:   uuid.New(),
				Kind:     event.KindGeneral,
				Title:    "Missing TZ",
				StartsOn: validDate,
				StartsAt: &startsAt,
			},
			wantCalls: 0,
		},
		{
			name: "starts_at with invalid user timezone",
			input: event.CreateInput{
				UserID:       uuid.New(),
				UserTimeZone: "Mars/Olympus",
				Kind:         event.KindGeneral,
				Title:        "Bad TZ",
				StartsOn:     validDate,
				StartsAt:     &startsAt,
			},
			wantCalls: 0,
		},
		{
			name: "repository error is propagated",
			input: event.CreateInput{
				UserID:   uuid.New(),
				Kind:     event.KindGeneral,
				Title:    "DB fail",
				StartsOn: validDate,
			},
			repoErr:   repoErr,
			wantCalls: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{createErr: tc.repoErr}
			svc := event.NewService(repo)

			_, err := svc.Create(context.Background(), tc.input)
			if err == nil {
				t.Fatal("Create() expected error, got nil")
			}

			var vErr *event.ValidationError
			if errors.As(err, &vErr) {
				t.Fatalf("Create() returned ValidationError (%v), want non-validation error", vErr)
			}
			if tc.repoErr != nil && !errors.Is(err, tc.repoErr) {
				t.Errorf("Create() error = %v, want %v", err, tc.repoErr)
			}
			if repo.createCalls != tc.wantCalls {
				t.Errorf("repo.CreateEvent calls = %d, want %d", repo.createCalls, tc.wantCalls)
			}
		})
	}
}

func TestServiceGet(t *testing.T) {
	eventID := uuid.New()
	userID := uuid.New()
	repoErr := errors.New("db error")

	tests := []struct {
		name      string
		id        uuid.UUID
		userID    uuid.UUID
		repoEvent event.Event
		repoErr   error
		wantErr   error
		wantCalls int
	}{
		{
			name:      "returns GENERAL event",
			id:        eventID,
			userID:    userID,
			repoEvent: event.Event{ID: eventID, UserID: userID, Kind: event.KindGeneral, Title: "General"},
			wantCalls: 1,
		},
		{
			name:      "returns MILESTONE event",
			id:        eventID,
			userID:    userID,
			repoEvent: event.Event{ID: eventID, UserID: userID, Kind: event.KindMilestone, Title: "Milestone"},
			wantCalls: 1,
		},
		{
			name:      "nil event ID returns ErrNotFound without calling repo",
			id:        uuid.Nil,
			userID:    userID,
			wantErr:   event.ErrNotFound,
			wantCalls: 0,
		},
		{
			name:      "nil user ID returns ErrNotFound without calling repo",
			id:        eventID,
			userID:    uuid.Nil,
			wantErr:   event.ErrNotFound,
			wantCalls: 0,
		},
		{
			name:      "repo ErrNotFound is returned",
			id:        eventID,
			userID:    userID,
			repoErr:   event.ErrNotFound,
			wantErr:   event.ErrNotFound,
			wantCalls: 1,
		},
		{
			name:      "repo error is propagated",
			id:        eventID,
			userID:    userID,
			repoErr:   repoErr,
			wantErr:   repoErr,
			wantCalls: 1,
		},
		{
			name:      "unsupported event kind returns ErrNotFound",
			id:        eventID,
			userID:    userID,
			repoEvent: event.Event{ID: eventID, UserID: userID, Kind: event.Kind("VACATION"), Title: "Trip"},
			wantErr:   event.ErrNotFound,
			wantCalls: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := &fakeRepository{
				gotEvent: tc.repoEvent,
				getErr:   tc.repoErr,
			}
			svc := event.NewService(repo)

			got, err := svc.Get(context.Background(), tc.id, tc.userID)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Get() error = %v, want %v", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatalf("Get() unexpected error: %v", err)
			} else if got.ID != tc.repoEvent.ID {
				t.Errorf("Get() ID = %v, want %v", got.ID, tc.repoEvent.ID)
			}

			if repo.getCalls != tc.wantCalls {
				t.Errorf("repo.GetEventByID calls = %d, want %d", repo.getCalls, tc.wantCalls)
			}
			if tc.wantCalls == 1 {
				if repo.getIDs[0] != tc.id || repo.getUserIDs[0] != tc.userID {
					t.Errorf("repo.GetEventByID(%v, %v), want (%v, %v)", repo.getIDs[0], repo.getUserIDs[0], tc.id, tc.userID)
				}
			}
		})
	}
}

func ptrTime(t time.Time) *time.Time {
	return &t
}

func ptrString(s string) *string {
	return &s
}

func equalTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func equalStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
