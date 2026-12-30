package event

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/subhayan-bhattacharya/events/api/internal/db"
	"github.com/subhayan-bhattacharya/events/api/internal/logging"
)

// ErrNotFound reports that no matching event exists for the user.
var ErrNotFound = errors.New("event not found")

// Kind identifies the type of a life event.
type Kind string

const (
	KindGeneral   Kind = "GENERAL"
	KindMilestone Kind = "MILESTONE"
)

// Status represents the lifecycle state of a life event.
type Status string

const (
	StatusPlanned   Status = "PLANNED"
	StatusCompleted Status = "COMPLETED"
	StatusCancelled Status = "CANCELLED"
)

// Event is the domain representation of a life_events row.
type Event struct {
	ID          uuid.UUID
	UserID      uuid.UUID
	Kind        Kind
	Status      Status
	Title       string
	Description *string
	StartsOn    time.Time
	EndsOn      *time.Time
	OccurredAt  *time.Time
	TimeZone    *string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// CreateEventParams holds the validated fields required to insert a life event.
type CreateEventParams struct {
	UserID      uuid.UUID
	Kind        Kind
	Status      Status
	Title       string
	Description *string
	StartsOn    time.Time
	EndsOn      *time.Time
	OccurredAt  *time.Time
	TimeZone    *string
}

// Repository defines the persistence operations required by the event service.
type Repository interface {
	// CreateEvent inserts a new life event scoped to params.UserID and returns
	// the persisted record.
	CreateEvent(ctx context.Context, params CreateEventParams) (Event, error)
	// GetEventByID fetches a single life event by id and userID. It returns
	// ErrNotFound when no matching row exists.
	GetEventByID(ctx context.Context, id, userID uuid.UUID) (Event, error)
}

// LifeEventRepository implements Repository using sqlc-generated queries.
type LifeEventRepository struct {
	queries *db.Queries
}

// NewLifeEventRepository returns a LifeEventRepository backed by queries.
func NewLifeEventRepository(queries *db.Queries) *LifeEventRepository {
	return &LifeEventRepository{queries: queries}
}

// CreateEvent inserts a new life_events row and returns the mapped Event.
func (r *LifeEventRepository) CreateEvent(
	ctx context.Context, params CreateEventParams,
) (Event, error) {
	start := time.Now()
	row, err := r.queries.CreateLifeEvent(
		ctx, db.CreateLifeEventParams{
			UserID:      params.UserID,
			Kind:        db.EventKind(params.Kind),
			Status:      db.EventStatus(params.Status),
			Title:       params.Title,
			Description: textPtrToPG(params.Description),
			StartsOn:    pgtype.Date{Time: params.StartsOn, Valid: true},
			EndsOn:      datePtrToPG(params.EndsOn),
			OccurredAt:  timestamptzPtrToPG(params.OccurredAt),
			TimeZone:    textPtrToPG(params.TimeZone),
		},
	)
	durationMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		logging.FromContext(ctx).Error("db create life event failed",
			"user_id", params.UserID.String(),
			"kind", string(params.Kind),
			"duration_ms", durationMS,
			"error", err,
		)
		return Event{}, fmt.Errorf("create life event: %w", err)
	}
	logging.FromContext(ctx).Debug("db create life event succeeded",
		"event_id", row.ID.String(),
		"user_id", row.UserID.String(),
		"kind", string(row.Kind),
		"status", string(row.Status),
		"duration_ms", durationMS,
	)
	return mapLifeEvent(row), nil
}

// GetEventByID returns the life event for id and userID, or ErrNotFound if no
// matching row exists.
func (r *LifeEventRepository) GetEventByID(
	ctx context.Context, id, userID uuid.UUID,
) (Event, error) {
	start := time.Now()
	row, err := r.queries.GetLifeEventByID(
		ctx, db.GetLifeEventByIDParams{
			ID:     id,
			UserID: userID,
		},
	)
	durationMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			logging.FromContext(ctx).Debug("db get life event not found",
				"event_id", id.String(),
				"user_id", userID.String(),
				"duration_ms", durationMS,
			)
			return Event{}, ErrNotFound
		}
		logging.FromContext(ctx).Error("db get life event failed",
			"event_id", id.String(),
			"user_id", userID.String(),
			"duration_ms", durationMS,
			"error", err,
		)
		return Event{}, fmt.Errorf("get life event by id: %w", err)
	}
	logging.FromContext(ctx).Debug("db get life event succeeded",
		"event_id", row.ID.String(),
		"user_id", row.UserID.String(),
		"kind", string(row.Kind),
		"status", string(row.Status),
		"duration_ms", durationMS,
	)
	return mapLifeEvent(row), nil
}

func mapLifeEvent(row db.LifeEvent) Event {
	return Event{
		ID:          row.ID,
		UserID:      row.UserID,
		Kind:        Kind(row.Kind),
		Status:      Status(row.Status),
		Title:       row.Title,
		Description: pgTextToPtr(row.Description),
		StartsOn:    row.StartsOn.Time,
		EndsOn:      pgDateToPtr(row.EndsOn),
		OccurredAt:  pgTimestamptzToPtr(row.OccurredAt),
		TimeZone:    pgTextToPtr(row.TimeZone),
		CreatedAt:   row.CreatedAt.Time.UTC(),
		UpdatedAt:   row.UpdatedAt.Time.UTC(),
	}
}

func textPtrToPG(s *string) pgtype.Text {
	if s == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *s, Valid: true}
}

func pgTextToPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}

func datePtrToPG(d *time.Time) pgtype.Date {
	if d == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *d, Valid: true}
}

func pgDateToPtr(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	v := d.Time
	return &v
}

func timestamptzPtrToPG(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

func pgTimestamptzToPtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time.UTC()
	return &v
}

var _ Repository = (*LifeEventRepository)(nil)
