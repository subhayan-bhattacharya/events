package reminder

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
	"github.com/subhayan-bhattacharya/events/api/internal/logging"
)

// CreateInput combines the authenticated user's details with the event,
// notification endpoint and schedule for a one-time reminder.
type CreateInput struct {
	UserID       uuid.UUID
	UserTimeZone string
	EventID      uuid.UUID
	EndPointID   uuid.UUID
	Name         string
	Message      *string
	FirstFireAt  time.Time
	TimeZone     string
	Frequency    Frequency
	Interval     *int32
	EndsAt       *time.Time
}

// ValidationError groups input errors by their JSON field names.
type ValidationError struct {
	Fields map[string]string
}

// Error returns a summary. Fields holds the individual validation messages.
func (e *ValidationError) Error() string {
	return "validation failed"
}

// Service applies the business rules for event reminders.
type Service struct {
	repo Repository
	now  func() time.Time
}

// NewService returns a reminder service that uses the system clock.
func NewService(repo Repository) *Service {
	return NewServiceWithClock(repo, time.Now)
}

// NewServiceWithClock uses now to check reminder times. A nil clock defaults to time.Now.
func NewServiceWithClock(repo Repository, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{
		repo: repo,
		now:  now,
	}
}

func isValidTimezone(tz string) bool {
	if strings.TrimSpace(tz) == "" || tz == "Local" {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

// Create validates and saves a one-time reminder for an owned event and
// an enabled, verified Telegram endpoint.
func (s *Service) Create(ctx context.Context, input CreateInput) (Rule, error) {
	logger := logging.FromContext(ctx)
	if input.UserID == uuid.Nil {
		logger.Error("create reminder service: missing user ID")
		return Rule{}, fmt.Errorf("create rule: missing user ID")
	}
	logger.Debug("creating reminder rule",
		"event_id", input.EventID.String(),
		"endpoint_id", input.EndPointID.String(),
		"frequency", string(input.Frequency),
		"time_zone", input.TimeZone,
		"first_fire_at", input.FirstFireAt.UTC().Format(time.RFC3339),
	)
	fields := map[string]string{}
	if strings.TrimSpace(input.Name) == "" {
		fields["name"] = "Enter a reminder name."
	}
	if input.EndPointID == uuid.Nil {
		fields["endpoint_id"] = "Choose a notification endpoint."
	}
	now := s.now()
	if input.FirstFireAt.IsZero() || !input.FirstFireAt.After(now) {
		fields["first_fire_at"] = "Choose a reminder time in the future."
	} else if input.EndsAt != nil && input.EndsAt.Before(input.FirstFireAt) {
		fields["ends_at"] = "End time must be on or after the first reminder time."
	}
	if input.TimeZone == "" {
		if !isValidTimezone(input.UserTimeZone) {
			logger.Error("create reminder service: invalid user time zone", "user_time_zone", input.UserTimeZone)
			return Rule{}, fmt.Errorf("the user time zone is invalid")
		}
		input.TimeZone = input.UserTimeZone
	} else if !isValidTimezone(input.TimeZone) {
		fields["time_zone"] = "Enter a valid time zone."
	}
	if input.Frequency == "" {
		input.Frequency = FrequencyOnce
	} else if input.Frequency != FrequencyOnce {
		fields["frequency"] = "Only one-time reminders (ONCE) are supported."
	}

	if input.Interval != nil && *input.Interval != 1 {
		fields["interval"] = "The interval must be 1 for a one-time reminder."
	}

	if len(fields) > 0 {
		logger.Debug("create reminder validation failed",
			"event_id", input.EventID.String(),
			"fields", fields,
		)
		return Rule{}, &ValidationError{Fields: fields}
	}
	eventStatus, err := s.repo.GetEventStatus(ctx, input.EventID, input.UserID)
	if err != nil {
		return Rule{}, err
	}
	if eventStatus == string(event.StatusCancelled) {
		logger.Debug("create reminder rejected: event is cancelled", "event_id", input.EventID.String())
		return Rule{}, ErrConflict
	}
	endpoint, err := s.repo.GetEndPointByID(ctx, input.EndPointID, input.UserID)
	if err != nil {
		return Rule{}, err
	}
	switch {
	case !endpoint.Enabled:
		fields["endpoint_id"] = "The notification endpoint is disabled."
	case endpoint.Channel != ChannelTelegram:
		fields["endpoint_id"] = "Choose a Telegram endpoint."
	case endpoint.VerifiedAt == nil:
		fields["endpoint_id"] = "Verify the notification endpoint first."
	}
	if len(fields) > 0 {
		logger.Debug("create reminder endpoint validation failed",
			"event_id", input.EventID.String(),
			"endpoint_id", input.EndPointID.String(),
			"enabled", endpoint.Enabled,
			"channel", string(endpoint.Channel),
			"verified", endpoint.VerifiedAt != nil,
		)
		return Rule{}, &ValidationError{Fields: fields}
	}

	fireAt := input.FirstFireAt.UTC()
	var endsAt *time.Time
	if input.EndsAt != nil {
		end := input.EndsAt.UTC()
		endsAt = &end
	}
	return s.repo.CreateRule(
		ctx, CreateRuleParams{
			EventID:     input.EventID,
			EndPointID:  input.EndPointID,
			Name:        input.Name,
			Message:     input.Message,
			FirstFireAt: fireAt,
			NextFireAt:  fireAt,
			TimeZone:    input.TimeZone,
			Frequency:   input.Frequency,
			Interval:    1,
			Status:      StatusActive,
			EndsAt:      endsAt,
		},
	)
}

// Get returns the rule and its targets, or ErrReminderNotFound if the rule
// is missing, belongs to another event, or the user does not own the event.
func (s *Service) Get(
	ctx context.Context, eventID, ruleID,
	userID uuid.UUID,
) (Rule, error) {
	logger := logging.FromContext(ctx)
	if ruleID == uuid.Nil || eventID == uuid.Nil || userID == uuid.Nil {
		logger.Debug("get reminder service: nil id")
		return Rule{}, ErrReminderNotFound
	}
	logger.Debug("getting reminder rule",
		"event_id", eventID.String(),
		"reminder_id", ruleID.String(),
	)
	return s.repo.GetRuleByID(ctx, eventID, ruleID, userID)
}

// List returns reminders for an owned event, including cancelled events.
// An owned event with no reminders yields an empty slice. A missing or
// unowned event yields ErrEventNotFound.
func (s *Service) List(
	ctx context.Context, eventID,
	userID uuid.UUID,
) ([]Rule, error) {
	logger := logging.FromContext(ctx)
	if eventID == uuid.Nil || userID == uuid.Nil {
		logger.Debug("list reminders service: nil id")
		return nil, ErrEventNotFound
	}
	logger.Debug("listing reminder rules", "event_id", eventID.String())
	if _, err := s.repo.GetEventStatus(ctx, eventID, userID); err != nil {
		return nil, err
	}
	return s.repo.ListRulesByEvent(ctx, eventID, userID)
}

// Cancel stops an owned reminder. Retries preserve the original stop time.
// Completed reminders return ErrConflict.
func (s *Service) Cancel(ctx context.Context, eventID, ruleID, userID uuid.UUID) (Rule, error) {
	logger := logging.FromContext(ctx)
	if eventID == uuid.Nil || ruleID == uuid.Nil || userID == uuid.Nil {
		logger.Debug("cancel reminder service: nil id")
		return Rule{}, ErrReminderNotFound
	}
	logger.Debug("cancelling reminder rule",
		"event_id", eventID.String(),
		"reminder_id", ruleID.String(),
	)
	return s.repo.CancelRule(ctx, eventID, ruleID, userID)
}
