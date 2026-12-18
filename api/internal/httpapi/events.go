package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
)

const dateFormat = "2006-01-02"

// EventService is the part of the event service that the HTTP handlers need.
// *event.Service satisfies it.
type EventService interface {
	Create(ctx context.Context, input event.CreateInput) (event.Event, error)
	Get(ctx context.Context, id, userID uuid.UUID) (event.Event, error)
}

var _ EventService = (*event.Service)(nil)

type createEventRequest struct {
	Kind        event.Kind   `json:"kind"`
	Status      event.Status `json:"status"`
	Title       string       `json:"title"`
	Description *string      `json:"description"`
	StartsOn    string       `json:"starts_on"`
	EndsOn      *string      `json:"ends_on"`
	StartsAt    *string      `json:"starts_at"`
}

func parseCreateEventInput(
	input createEventRequest,
	session auth.AuthenticatedSession,
) (event.CreateInput, map[string]string) {
	fields := make(map[string]string)
	startsOn := time.Time{}
	if input.StartsOn == "" {
		fields["starts_on"] = "enter a start date."
	} else {
		t, err := time.Parse(dateFormat, input.StartsOn)
		if err != nil {
			fields["starts_on"] = "Use YYYY-MM-DD."
		}
		startsOn = t
	}

	parsedCreateEventInput := event.CreateInput{
		UserID:       session.UserID,
		UserTimeZone: session.TimeZone,
		Kind:         input.Kind,
		Status:       input.Status,
		Title:        input.Title,
		Description:  input.Description,
		StartsOn:     startsOn,
		EndsOn:       nil,
		StartsAt:     nil,
	}
	if input.EndsOn != nil {
		endsOn, err := time.Parse(dateFormat, *input.EndsOn)
		if err != nil {
			fields["ends_on"] = "Use YYYY-MM-DD."
		} else {
			parsedCreateEventInput.EndsOn = &endsOn
		}
	}

	if input.StartsAt != nil {
		startsAt, err := time.Parse(time.RFC3339, *input.StartsAt)
		if err != nil {
			fields["starts_at"] = "Use RFC 3339 format."
		} else {
			parsedCreateEventInput.StartsAt = &startsAt
		}
	}

	return parsedCreateEventInput, fields
}

// EventResponse is the JSON representation of a basic life event.
type EventResponse struct {
	ID          uuid.UUID    `json:"id"`
	Kind        event.Kind   `json:"kind"`
	Status      event.Status `json:"status"`
	Title       string       `json:"title"`
	Description *string      `json:"description,omitempty"`
	StartsOn    string       `json:"starts_on"`
	EndsOn      *string      `json:"ends_on,omitempty"`
	StartsAt    *string      `json:"starts_at,omitempty"`
	CreatedAt   string       `json:"created_at"`
	UpdatedAt   string       `json:"updated_at"`
}

func newEventResponse(ev event.Event) EventResponse {
	resp := EventResponse{
		ID:          ev.ID,
		Kind:        ev.Kind,
		Status:      ev.Status,
		Title:       ev.Title,
		Description: ev.Description,
		StartsOn:    ev.StartsOn.Format(dateFormat),
		CreatedAt:   ev.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   ev.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if ev.EndsOn != nil {
		s := ev.EndsOn.Format(dateFormat)
		resp.EndsOn = &s
	}
	if ev.OccurredAt != nil {
		s := ev.OccurredAt.UTC().Format(time.RFC3339)
		resp.StartsAt = &s
	}
	return resp
}

func CreateEventHandler(svc EventService) http.Handler {
	return http.HandlerFunc(
		func(writer http.ResponseWriter, request *http.Request) {
			session, ok := SessionFromContext(request.Context())
			if !ok {
				writeError(
					writer, http.StatusUnauthorized, "unauthorized",
					"Authentication required.",
				)
				return
			}
			var req createEventRequest
			if !decodeJSON(writer, request, &req) {
				return
			}
			input, fields := parseCreateEventInput(req, session)
			if len(fields) > 0 {
				writeValidationError(writer, fields)
				return
			}
			createdEvent, err := svc.Create(request.Context(), input)
			if err != nil {
				if valErr, ok := errors.AsType[*event.ValidationError](err); ok {
					writeValidationError(writer, valErr.Fields)
					return
				}
				writeError(
					writer, http.StatusInternalServerError,
					"internal_error",
					"Internal server error.",
				)
				return
			}
			writeJSON(
				writer, http.StatusCreated,
				newEventResponse(createdEvent),
			)
			return
		},
	)
}

// GetEventHandler handles GET /api/events/{id} for an authenticated user.
func GetEventHandler(svc EventService) http.Handler {
	return http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			session, ok := SessionFromContext(r.Context())
			if !ok {
				writeError(
					w, http.StatusUnauthorized, "unauthorized",
					"Authentication required.",
				)
				return
			}

			id, err := uuid.Parse(r.PathValue("id"))
			if err != nil {
				writeError(
					w, http.StatusNotFound, "not_found", "Event not found.",
				)
				return
			}

			ev, err := svc.Get(r.Context(), id, session.UserID)
			if err != nil {
				if errors.Is(err, event.ErrNotFound) {
					writeError(
						w, http.StatusNotFound, "not_found", "Event not found.",
					)
					return
				}
				writeError(
					w, http.StatusInternalServerError, "internal_error",
					"Internal server error.",
				)
				return
			}

			writeJSON(w, http.StatusOK, newEventResponse(ev))
		},
	)
}
