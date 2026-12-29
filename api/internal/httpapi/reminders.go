package httpapi

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/reminder"
)

type createReminderRequest struct {
	Name        string             `json:"name"`
	Message     *string            `json:"message"`
	FirstFireAt string             `json:"first_fire_at"`
	TimeZone    string             `json:"time_zone"`
	Frequency   reminder.Frequency `json:"frequency"`
	Interval    *int32             `json:"interval"`
	EndsAt      *string            `json:"ends_at"`
	EndpointID  string             `json:"endpoint_id"`
}

type patchReminderRequest struct {
	Status reminder.Status `json:"status"`
}

// ReminderResponse is the JSON representation of a reminder rule and its target.
type ReminderResponse struct {
	ID                 uuid.UUID          `json:"id"`
	EventID            uuid.UUID          `json:"event_id"`
	Name               string             `json:"name"`
	Message            *string            `json:"message,omitempty"`
	FirstFireAt        string             `json:"first_fire_at"`
	NextFireAt         *string            `json:"next_fire_at,omitempty"`
	TimeZone           string             `json:"time_zone"`
	Frequency          reminder.Frequency `json:"frequency"`
	Interval           int32              `json:"interval"`
	EndsAt             *string            `json:"ends_at,omitempty"`
	MaxOccurrences     *int32             `json:"max_occurrences,omitempty"`
	OccurrencesCreated int32              `json:"occurrences_created"`
	Status             reminder.Status    `json:"status"`
	StoppedAt          *string            `json:"stopped_at,omitempty"`
	EndpointID         uuid.UUID          `json:"endpoint_id"`
	CreatedAt          string             `json:"created_at"`
	UpdatedAt          string             `json:"updated_at"`
}

func newReminderResponse(rule reminder.Rule) (ReminderResponse, error) {
	if count := len(rule.EndPointsIDs); count != 1 {
		return ReminderResponse{}, fmt.Errorf("reminder %s: expected exactly one endpoint, got %d", rule.ID, count)
	}

	return ReminderResponse{
		ID:                 rule.ID,
		EventID:            rule.EventID,
		Name:               rule.Name,
		Message:            rule.Message,
		FirstFireAt:        rule.FirstFireAt.UTC().Format(time.RFC3339),
		NextFireAt:         formatOptionalTimestamp(rule.NextFireAt),
		TimeZone:           rule.TimeZone,
		Frequency:          rule.Frequency,
		Interval:           rule.Interval,
		EndsAt:             formatOptionalTimestamp(rule.EndsAt),
		MaxOccurrences:     rule.MaxOccurrences,
		OccurrencesCreated: rule.OccurrencesCreated,
		Status:             rule.Status,
		StoppedAt:          formatOptionalTimestamp(rule.StoppedAt),
		EndpointID:         rule.EndPointsIDs[0],
		CreatedAt:          rule.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:          rule.UpdatedAt.UTC().Format(time.RFC3339),
	}, nil
}

func formatOptionalTimestamp(t *time.Time) *string {
	if t == nil {
		return nil
	}
	formatted := t.UTC().Format(time.RFC3339)
	return &formatted
}
