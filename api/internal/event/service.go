package event

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/logging"
)

// ValidationError reports one or more field-level validation failures keyed by
// API JSON field name.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	return "validation failed"
}

// CreateInput holds the user-supplied fields and authenticated account context
// needed to create a basic life event.
type CreateInput struct {
	UserID       uuid.UUID
	UserTimeZone string
	Kind         Kind
	Status       Status
	Title        string
	Description  *string
	StartsOn     time.Time
	EndsOn       *time.Time
	StartsAt     *time.Time
}

// Service implements business rules for basic life events.
type Service struct {
	repo Repository
}

// NewService returns a Service backed by repo.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// Create validates input and persists a GENERAL or MILESTONE life event.
func (s *Service) Create(
	ctx context.Context, input CreateInput,
) (Event, error) {
	logger := logging.FromContext(ctx)
	if input.UserID == uuid.Nil {
		logger.Error("create event service: missing user ID")
		return Event{}, fmt.Errorf("create event: missing user ID")
	}
	logger.Debug("creating event",
		"kind", string(input.Kind),
		"status", string(input.Status),
		"has_ends_on", input.EndsOn != nil,
		"has_starts_at", input.StartsAt != nil,
	)

	fields := make(map[string]string)

	if !isSupportedKind(input.Kind) {
		fields["kind"] = "Choose GENERAL or MILESTONE."
	}

	status := input.Status
	if status == "" {
		status = StatusCompleted
	} else if status != StatusPlanned && status != StatusCompleted {
		fields["status"] = "Choose PLANNED or COMPLETED."
	}

	if strings.TrimSpace(input.Title) == "" {
		fields["title"] = "Enter a title."
	}

	var startsOn time.Time
	if input.StartsOn.IsZero() {
		fields["starts_on"] = "Enter a start date."
	} else {
		startsOn = dateOnlyUTC(input.StartsOn)
	}

	var endsOn *time.Time
	if input.EndsOn != nil {
		if input.EndsOn.IsZero() {
			fields["ends_on"] = "Enter a valid end date."
		} else {
			d := dateOnlyUTC(*input.EndsOn)
			if !startsOn.IsZero() && d.Before(startsOn) {
				fields["ends_on"] = "End date must be on or after start date."
			}
			endsOn = &d
		}
	}

	var occurredAt *time.Time
	var timeZone *string
	if input.StartsAt != nil {
		if input.UserTimeZone == "" {
			logger.Error("create event service: missing user time zone")
			return Event{}, fmt.Errorf("create event: missing user time zone")
		}
		loc, err := time.LoadLocation(input.UserTimeZone)
		if err != nil {
			logger.Error("create event service: invalid user time zone",
				"time_zone", input.UserTimeZone,
				"error", err,
			)
			return Event{}, fmt.Errorf("load user time zone %q: %w", input.UserTimeZone, err)
		}
		local := input.StartsAt.In(loc)
		if !startsOn.IsZero() && !sameCalendarDate(local, startsOn) {
			fields["starts_at"] = "Start time must fall on starts_on in your account time zone."
		}
		utc := input.StartsAt.UTC()
		occurredAt = &utc
		tz := input.UserTimeZone
		timeZone = &tz
	}

	if len(fields) > 0 {
		logger.Debug("create event validation failed", "fields", fields)
		return Event{}, &ValidationError{Fields: fields}
	}

	return s.repo.CreateEvent(
		ctx, CreateEventParams{
			UserID:      input.UserID,
			Kind:        input.Kind,
			Status:      status,
			Title:       input.Title,
			Description: input.Description,
			StartsOn:    startsOn,
			EndsOn:      endsOn,
			OccurredAt:  occurredAt,
			TimeZone:    timeZone,
		},
	)
}

// Get returns the owned basic life event for id and userID, or ErrNotFound if
// it does not exist, belongs to another user, or has an unsupported kind.
func (s *Service) Get(
	ctx context.Context, id, userID uuid.UUID,
) (Event, error) {
	logger := logging.FromContext(ctx)
	if id == uuid.Nil || userID == uuid.Nil {
		logger.Debug("get event service: nil id or user id")
		return Event{}, ErrNotFound
	}
	logger.Debug("getting event", "event_id", id.String())
	ev, err := s.repo.GetEventByID(ctx, id, userID)
	if err != nil {
		return Event{}, err
	}
	if !isSupportedKind(ev.Kind) {
		logger.Debug("get event service: unsupported event kind hidden",
			"event_id", id.String(),
			"kind", string(ev.Kind),
		)
		return Event{}, ErrNotFound
	}
	return ev, nil
}

func isSupportedKind(k Kind) bool {
	return k == KindGeneral || k == KindMilestone
}

func dateOnlyUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func sameCalendarDate(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}
