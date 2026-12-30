package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/logging"
	"github.com/subhayan-bhattacharya/events/api/internal/reminder"
)

// ReminderService defines the reminder operations used by the HTTP handlers.
type ReminderService interface {
	Create(ctx context.Context, input reminder.CreateInput) (
		reminder.Rule, error,
	)
	Get(ctx context.Context, eventID, ruleID, userID uuid.UUID) (
		reminder.Rule, error,
	)
	List(ctx context.Context, eventID, userID uuid.UUID) (
		[]reminder.Rule,
		error,
	)
	Cancel(
		ctx context.Context, eventID, ruleID,
		userID uuid.UUID,
	) (reminder.Rule, error)
}

var _ ReminderService = (*reminder.Service)(nil)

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

type listRemindersResponse struct {
	Items []ReminderResponse `json:"items"`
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
		return ReminderResponse{}, fmt.Errorf(
			"reminder %s: expected exactly one endpoint, got %d", rule.ID,
			count,
		)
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

func parseCreateReminderInput(
	input createReminderRequest,
	session auth.AuthenticatedSession,
	eventID uuid.UUID,
) (reminder.CreateInput, map[string]string) {
	fields := map[string]string{}
	endpointID, err := uuid.Parse(input.EndpointID)
	if err != nil {
		fields["endpoint_id"] = "Enter a valid endpoint ID."
	}
	firstFireAt, err := time.Parse(time.RFC3339, input.FirstFireAt)
	if err != nil {
		fields["first_fire_at"] = "Use RFC 3339 format."
	}
	var endsAt *time.Time
	if input.EndsAt != nil {
		parsedEnd, err := time.Parse(time.RFC3339, *input.EndsAt)
		if err != nil {
			fields["ends_at"] = "Use RFC 3339 format."
		} else {
			endsAt = &parsedEnd
		}
	}
	return reminder.CreateInput{
		UserID:       session.UserID,
		UserTimeZone: session.TimeZone,
		EventID:      eventID,
		EndPointID:   endpointID,
		Name:         input.Name,
		Message:      input.Message,
		FirstFireAt:  firstFireAt,
		TimeZone:     input.TimeZone,
		Frequency:    input.Frequency,
		Interval:     input.Interval,
		EndsAt:       endsAt,
	}, fields
}

func CreateReminderHandler(svc ReminderService) http.Handler {
	return http.HandlerFunc(
		func(
			writer http.ResponseWriter,
			request *http.Request,
		) {
			logger := logging.FromContext(request.Context())
			session, ok := SessionFromContext(request.Context())
			if !ok {
				logger.Error("create reminder: missing session in context")
				writeError(
					writer, http.StatusUnauthorized, "unauthorized",
					"Authentication required.",
				)
				return
			}
			rawEventID := request.PathValue("event_id")
			eventID, err := uuid.Parse(rawEventID)
			if err != nil {
				logger.Warn("create reminder: invalid event id", "raw_event_id", rawEventID)
				writeError(
					writer, http.StatusNotFound, "not_found",
					"Invalid event id.",
				)
				return
			}
			var req createReminderRequest
			if !decodeJSON(writer, request, &req) {
				return
			}
			input, fields := parseCreateReminderInput(req, session, eventID)
			if len(fields) > 0 {
				logger.Warn("create reminder validation failed", "event_id", eventID.String(), "fields", fields)
				writeValidationError(writer, fields)
				return
			}
			rule, err := svc.Create(request.Context(), input)
			if err != nil {
				if valErr, ok := errors.AsType[*reminder.ValidationError](err); ok {
					logger.Warn("create reminder validation failed", "event_id", eventID.String(), "fields", valErr.Fields)
					writeValidationError(writer, valErr.Fields)
					return
				}
				switch {
				case errors.Is(err, reminder.ErrEventNotFound), errors.Is(err, reminder.ErrEndpointNotFound):
					logger.Warn("create reminder: target not found", "event_id", eventID.String(), "error", err)
					writeError(
						writer, http.StatusNotFound,
						"not_found",
						"Event or notification endpoint not found.",
					)
				case errors.Is(err, reminder.ErrConflict):
					logger.Warn("create reminder: conflict", "event_id", eventID.String(), "error", err)
					writeError(
						writer, http.StatusConflict,
						"conflict",
						"Cannot create a reminder for a cancelled event.",
					)
				default:
					logger.Error("create reminder failed", "event_id", eventID.String(), "error", err)
					writeError(
						writer, http.StatusInternalServerError,
						"internal_error",
						"Internal server error.",
					)
				}
				return
			}
			response, err := newReminderResponse(rule)
			if err != nil {
				logger.Error("create reminder: response mapping failed",
					"event_id", eventID.String(),
					"reminder_id", rule.ID.String(),
					"error", err,
				)
				writeError(
					writer, http.StatusInternalServerError,
					"internal_error", "Internal server error.",
				)
				return
			}
			logger.Info("reminder created",
				"event_id", eventID.String(),
				"reminder_id", rule.ID.String(),
				"endpoint_id", response.EndpointID.String(),
				"frequency", string(rule.Frequency),
				"status", string(rule.Status),
				"first_fire_at", response.FirstFireAt,
			)
			writer.Header().Set(
				"Location",
				fmt.Sprintf("/api/events/%s/reminders/%s", eventID, rule.ID),
			)
			writeJSON(
				writer, http.StatusCreated,
				response,
			)
			return
		},
	)
}

// GetReminderHandler handles GET /api/events/{event_id}/reminders/{id} for an authenticated user.
func GetReminderHandler(svc ReminderService) http.Handler {
	return http.HandlerFunc(
		func(
			writer http.ResponseWriter,
			request *http.Request,
		) {
			logger := logging.FromContext(request.Context())
			session, ok := SessionFromContext(request.Context())
			if !ok {
				logger.Error("get reminder: missing session in context")
				writeError(
					writer, http.StatusUnauthorized, "unauthorized",
					"Authentication required.",
				)
				return
			}

			rawEventID := request.PathValue("event_id")
			rawRuleID := request.PathValue("id")
			eventID, eventErr := uuid.Parse(rawEventID)
			ruleID, ruleErr := uuid.Parse(rawRuleID)
			if eventErr != nil || ruleErr != nil {
				logger.Warn("get reminder: invalid path id",
					"raw_event_id", rawEventID,
					"raw_reminder_id", rawRuleID,
				)
				writeError(
					writer, http.StatusNotFound, "not_found",
					"Reminder not found.",
				)
				return
			}

			rule, err := svc.Get(request.Context(), eventID, ruleID, session.UserID)
			if err != nil {
				if errors.Is(err, reminder.ErrReminderNotFound) {
					logger.Warn("get reminder: not found",
						"event_id", eventID.String(),
						"reminder_id", ruleID.String(),
					)
					writeError(
						writer, http.StatusNotFound, "not_found",
						"Reminder not found.",
					)
					return
				}
				logger.Error("get reminder failed",
					"event_id", eventID.String(),
					"reminder_id", ruleID.String(),
					"error", err,
				)
				writeError(
					writer, http.StatusInternalServerError, "internal_error",
					"Internal server error.",
				)
				return
			}

			response, err := newReminderResponse(rule)
			if err != nil {
				logger.Error("get reminder: response mapping failed",
					"event_id", eventID.String(),
					"reminder_id", ruleID.String(),
					"error", err,
				)
				writeError(
					writer, http.StatusInternalServerError,
					"internal_error", "Internal server error.",
				)
				return
			}
			logger.Debug("reminder fetched",
				"event_id", eventID.String(),
				"reminder_id", ruleID.String(),
				"status", string(rule.Status),
			)
			writeJSON(writer, http.StatusOK, response)
		},
	)
}

// ListRemindersHandler handles GET /api/events/{event_id}/reminders.
func ListRemindersHandler(svc ReminderService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger := logging.FromContext(r.Context())
		session, ok := SessionFromContext(r.Context())
		if !ok {
			logger.Error("list reminders: missing session in context")
			writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required.")
			return
		}

		rawEventID := r.PathValue("event_id")
		eventID, err := uuid.Parse(rawEventID)
		if err != nil {
			logger.Warn("list reminders: invalid event id", "raw_event_id", rawEventID)
			writeError(w, http.StatusNotFound, "not_found", "Event not found.")
			return
		}

		rules, err := svc.List(r.Context(), eventID, session.UserID)
		if err != nil {
			if errors.Is(err, reminder.ErrEventNotFound) {
				logger.Warn("list reminders: event not found", "event_id", eventID.String())
				writeError(w, http.StatusNotFound, "not_found", "Event not found.")
				return
			}
			logger.Error("list reminders failed", "event_id", eventID.String(), "error", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "Internal server error.")
			return
		}

		items := make([]ReminderResponse, 0, len(rules))
		for _, rule := range rules {
			item, err := newReminderResponse(rule)
			if err != nil {
				logger.Error("list reminders: response mapping failed",
					"event_id", eventID.String(),
					"reminder_id", rule.ID.String(),
					"error", err,
				)
				writeError(w, http.StatusInternalServerError, "internal_error", "Internal server error.")
				return
			}
			items = append(items, item)
		}
		logger.Debug("reminders listed",
			"event_id", eventID.String(),
			"count", len(items),
		)
		writeJSON(w, http.StatusOK, listRemindersResponse{Items: items})
	})
}

// CancelReminderHandler handles PATCH /api/events/{event_id}/reminders/{id}.
func CancelReminderHandler(svc ReminderService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logger := logging.FromContext(r.Context())
		session, ok := SessionFromContext(r.Context())
		if !ok {
			logger.Error("cancel reminder: missing session in context")
			writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required.")
			return
		}

		rawEventID := r.PathValue("event_id")
		rawRuleID := r.PathValue("id")
		eventID, eventErr := uuid.Parse(rawEventID)
		ruleID, ruleErr := uuid.Parse(rawRuleID)
		if eventErr != nil || ruleErr != nil {
			logger.Warn("cancel reminder: invalid path id",
				"raw_event_id", rawEventID,
				"raw_reminder_id", rawRuleID,
			)
			writeError(w, http.StatusNotFound, "not_found", "Reminder not found.")
			return
		}

		var req patchReminderRequest
		if !decodeJSON(w, r, &req) {
			return
		}
		if req.Status != reminder.StatusCancelled {
			fields := map[string]string{"status": "Status must be CANCELLED."}
			logger.Warn("cancel reminder validation failed",
				"event_id", eventID.String(),
				"reminder_id", ruleID.String(),
				"fields", fields,
			)
			writeValidationError(w, fields)
			return
		}

		rule, err := svc.Cancel(r.Context(), eventID, ruleID, session.UserID)
		if err != nil {
			switch {
			case errors.Is(err, reminder.ErrReminderNotFound):
				logger.Warn("cancel reminder: not found",
					"event_id", eventID.String(),
					"reminder_id", ruleID.String(),
				)
				writeError(w, http.StatusNotFound, "not_found", "Reminder not found.")
			case errors.Is(err, reminder.ErrConflict):
				logger.Warn("cancel reminder: conflict",
					"event_id", eventID.String(),
					"reminder_id", ruleID.String(),
				)
				writeError(w, http.StatusConflict, "conflict", "Cannot cancel a completed reminder.")
			default:
				logger.Error("cancel reminder failed",
					"event_id", eventID.String(),
					"reminder_id", ruleID.String(),
					"error", err,
				)
				writeError(w, http.StatusInternalServerError, "internal_error", "Internal server error.")
			}
			return
		}

		response, err := newReminderResponse(rule)
		if err != nil {
			logger.Error("cancel reminder: response mapping failed",
				"event_id", eventID.String(),
				"reminder_id", ruleID.String(),
				"error", err,
			)
			writeError(w, http.StatusInternalServerError, "internal_error", "Internal server error.")
			return
		}
		attrs := []any{
			"event_id", eventID.String(),
			"reminder_id", ruleID.String(),
			"status", string(rule.Status),
		}
		if response.StoppedAt != nil {
			attrs = append(attrs, "stopped_at", *response.StoppedAt)
		}
		logger.Info("reminder cancelled", attrs...)
		writeJSON(w, http.StatusOK, response)
	})
}
