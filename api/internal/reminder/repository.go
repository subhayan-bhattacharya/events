package reminder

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

var ErrReminderNotFound = errors.New("reminder not found")
var ErrEventNotFound = errors.New("event not found")
var ErrEndpointNotFound = errors.New("endpoint not found")

var ErrConflict = errors.New("action not allowed")

type Frequency string

const FrequencyOnce Frequency = "ONCE"

type Status string

const (
	StatusActive    Status = "ACTIVE"
	StatusPaused    Status = "PAUSED"
	StatusCompleted Status = "COMPLETED"
	StatusCancelled Status = "CANCELLED"
)

type Channel string

const ChannelTelegram Channel = "TELEGRAM"

type Rule struct {
	ID                 uuid.UUID   // Unique identifier of the reminder rule.
	EventID            uuid.UUID   // Owning life event (D20: reminders belong to events only).
	Name               string      // Short label for the reminder.
	Message            *string     // Optional custom notification body (nil uses a default).
	FirstFireAt        time.Time   // Authoritative start instant of the schedule (UTC).
	NextFireAt         *time.Time  // Next scheduled fire instant; nil when completed or cancelled.
	TimeZone           string      // IANA time zone for local wall-clock recurrence (D25).
	Frequency          Frequency   // Recurrence cadence (ONCE in ticket 09).
	Interval           int32       // Step between occurrences (always 1 for ONCE).
	EndsAt             *time.Time  // Optional planned end instant (mutually exclusive with MaxOccurrences).
	MaxOccurrences     *int32      // Optional occurrence cap (mutually exclusive with EndsAt; nil for ONCE).
	OccurrencesCreated int32       // Number of delivery occurrences created so far.
	Status             Status      // Lifecycle state: ACTIVE, PAUSED, COMPLETED, or CANCELLED.
	StoppedAt          *time.Time  // Instant when manually cancelled; nil otherwise (D21).
	EndPointsIDs       []uuid.UUID // Target notification endpoint IDs from reminder_targets.
	CreatedAt          time.Time   // Creation timestamp (UTC).
	UpdatedAt          time.Time   // Last modification timestamp (UTC).
}

type EndPoint struct {
	ID         uuid.UUID  // Unique identifier of the notification endpoint.
	UserID     uuid.UUID  // Owner of this notification endpoint.
	Channel    Channel    // Delivery channel (TELEGRAM in v1).
	Endpoint   string     // Channel destination address (Telegram chat_id for TELEGRAM).
	Enabled    bool       // Whether deliveries to this endpoint are enabled.
	VerifiedAt *time.Time // When the user verified this endpoint (e.g. started bot chat); nil if unverified.
	CreatedAt  time.Time  // Creation timestamp (UTC).
}

type CreateRuleParams struct {
	EventID        uuid.UUID  // Owning life event (D20: reminders belong to events only).
	EndPointID     uuid.UUID  // Target notification endpoint to link in reminder_targets.
	Name           string     // Short label for the reminder.
	Message        *string    // Optional custom notification body (nil uses a default).
	FirstFireAt    time.Time  // Authoritative start instant of the schedule (UTC).
	NextFireAt     time.Time  // Initial scheduled fire instant (equals FirstFireAt for new ACTIVE rules).
	TimeZone       string     // IANA time zone for local wall-clock recurrence (D25).
	Frequency      Frequency  // Recurrence cadence (ONCE in ticket 09).
	Interval       int32      // Step between occurrences (1 for ONCE).
	Status         Status     // Initial lifecycle state (ACTIVE on create).
	EndsAt         *time.Time // Optional planned end instant (mutually exclusive with MaxOccurrences).
	MaxOccurrences *int32     // Optional occurrence cap (mutually exclusive with EndsAt; nil for ONCE).
}

type Repository interface {
	GetEventStatus(ctx context.Context, eventID, userID uuid.UUID) (
		string,
		error,
	)
	GetEndPointByID(
		ctx context.Context, endpointID,
		userID uuid.UUID,
	) (EndPoint, error)
	CreateRule(ctx context.Context, ruleParams CreateRuleParams) (Rule, error)
	GetRuleByID(
		ctx context.Context, eventID uuid.UUID, ruleID uuid.UUID,
		userID uuid.UUID,
	) (Rule, error)
	ListRulesByEvent(ctx context.Context, eventID, userID uuid.UUID) (
		[]Rule,
		error,
	)
	CancelRule(
		ctx context.Context, eventID uuid.UUID, ruleID uuid.UUID,
		userID uuid.UUID,
	) (Rule, error)
}

// DB runs queries and starts a transaction on a pool or a savepoint on a pgx.Tx.
type DB interface {
	db.DBTX
	Begin(context.Context) (pgx.Tx, error)
}

type PostgresRepository struct {
	queries *db.Queries
	conn    DB
}

var _ Repository = (*PostgresRepository)(nil)

func NewPostgresRepository(conn DB) *PostgresRepository {
	return &PostgresRepository{
		conn:    conn,
		queries: db.New(conn),
	}
}

func (p *PostgresRepository) GetEventStatus(
	ctx context.Context, eventID, userID uuid.UUID,
) (string, error) {
	start := time.Now()
	event, err := p.queries.GetLifeEventByID(
		ctx, db.GetLifeEventByIDParams{
			ID:     eventID,
			UserID: userID,
		},
	)
	durationMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			logging.FromContext(ctx).Debug("db get event status not found",
				"event_id", eventID.String(),
				"user_id", userID.String(),
				"duration_ms", durationMS,
			)
			return "", ErrEventNotFound
		}
		logging.FromContext(ctx).Error("db get event status failed",
			"event_id", eventID.String(),
			"user_id", userID.String(),
			"duration_ms", durationMS,
			"error", err,
		)
		return "", fmt.Errorf("could not get event %w", err)
	}
	logging.FromContext(ctx).Debug("db get event status succeeded",
		"event_id", eventID.String(),
		"user_id", userID.String(),
		"status", string(event.Status),
		"duration_ms", durationMS,
	)
	return string(event.Status), nil
}

func (p *PostgresRepository) GetEndPointByID(
	ctx context.Context, endpointID, userID uuid.UUID,
) (EndPoint, error) {
	start := time.Now()
	notificationEndpoint, err := p.queries.GetNotificationEndpointByID(
		ctx, db.GetNotificationEndpointByIDParams{
			ID:     endpointID,
			UserID: userID,
		},
	)
	durationMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			logging.FromContext(ctx).Debug("db get notification endpoint not found",
				"endpoint_id", endpointID.String(),
				"user_id", userID.String(),
				"duration_ms", durationMS,
			)
			return EndPoint{}, ErrEndpointNotFound
		}
		logging.FromContext(ctx).Error("db get notification endpoint failed",
			"endpoint_id", endpointID.String(),
			"user_id", userID.String(),
			"duration_ms", durationMS,
			"error", err,
		)
		return EndPoint{}, fmt.Errorf("get notification endpoint: %w", err)
	}
	logging.FromContext(ctx).Debug("db get notification endpoint succeeded",
		"endpoint_id", endpointID.String(),
		"user_id", userID.String(),
		"channel", string(notificationEndpoint.Channel),
		"enabled", notificationEndpoint.Enabled,
		"verified", notificationEndpoint.VerifiedAt.Valid,
		"duration_ms", durationMS,
	)
	return mapEndPoint(notificationEndpoint), nil
}

func (p *PostgresRepository) CreateRule(
	ctx context.Context, ruleParams CreateRuleParams,
) (Rule, error) {
	logger := logging.FromContext(ctx)
	start := time.Now()
	logger.Debug("db create reminder tx begin",
		"event_id", ruleParams.EventID.String(),
		"endpoint_id", ruleParams.EndPointID.String(),
		"frequency", string(ruleParams.Frequency),
		"time_zone", ruleParams.TimeZone,
	)
	tx, err := p.conn.Begin(ctx)
	if err != nil {
		logger.Error("db create reminder tx begin failed",
			"event_id", ruleParams.EventID.String(),
			"error", err,
		)
		return Rule{}, fmt.Errorf("could not create rule %w", err)
	}
	defer tx.Rollback(ctx)
	q := p.queries.WithTx(tx)
	reminderRule, err := q.CreateReminderRule(
		ctx, db.CreateReminderRuleParams{
			EventID: ruleParams.EventID,
			Name:    ruleParams.Name,
			FirstFireAt: pgtype.Timestamptz{
				Time: ruleParams.FirstFireAt.UTC(), Valid: true,
			},
			TimeZone:       ruleParams.TimeZone,
			Frequency:      db.RecurrenceFrequency(ruleParams.Frequency),
			IntervalValue:  ruleParams.Interval,
			EndsAt:         timestamptzPtrToPG(ruleParams.EndsAt),
			MaxOccurrences: int4PtrToPG(ruleParams.MaxOccurrences),
			NextFireAt: pgtype.Timestamptz{
				Time: ruleParams.NextFireAt.UTC(), Valid: true,
			},
			Status:  db.ReminderStatus(ruleParams.Status),
			Message: textPtrToPG(ruleParams.Message),
		},
	)
	if err != nil {
		logger.Error("db insert reminder rule failed",
			"event_id", ruleParams.EventID.String(),
			"error", err,
		)
		return Rule{}, fmt.Errorf("could not create rule %w", err)
	}
	err = q.CreateReminderTarget(
		ctx, db.CreateReminderTargetParams{
			ReminderID: reminderRule.ID,
			EndpointID: ruleParams.EndPointID,
		},
	)
	if err != nil {
		logger.Error("db insert reminder target failed",
			"event_id", ruleParams.EventID.String(),
			"reminder_id", reminderRule.ID.String(),
			"endpoint_id", ruleParams.EndPointID.String(),
			"error", err,
		)
		return Rule{}, fmt.Errorf("could not add endpoint for rule %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		logger.Error("db create reminder tx commit failed",
			"event_id", ruleParams.EventID.String(),
			"reminder_id", reminderRule.ID.String(),
			"error", err,
		)
		return Rule{}, fmt.Errorf("commit create reminder tx: %w", err)
	}
	logger.Debug("db create reminder tx committed",
		"event_id", ruleParams.EventID.String(),
		"reminder_id", reminderRule.ID.String(),
		"endpoint_id", ruleParams.EndPointID.String(),
		"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
	)
	return mapRule(reminderRule, []uuid.UUID{ruleParams.EndPointID}), nil
}

func (p *PostgresRepository) GetRuleByID(
	ctx context.Context, eventID uuid.UUID, ruleID uuid.UUID, userID uuid.UUID,
) (Rule, error) {
	start := time.Now()
	reminderRule, err := p.queries.GetReminderRuleByID(
		ctx, db.GetReminderRuleByIDParams{
			ID:      ruleID,
			EventID: eventID,
			UserID:  userID,
		},
	)
	if err != nil {
		durationMS := float64(time.Since(start).Microseconds()) / 1000.0
		if errors.Is(err, pgx.ErrNoRows) {
			logging.FromContext(ctx).Debug("db get reminder rule not found",
				"event_id", eventID.String(),
				"reminder_id", ruleID.String(),
				"user_id", userID.String(),
				"duration_ms", durationMS,
			)
			return Rule{}, ErrReminderNotFound
		}
		logging.FromContext(ctx).Error("db get reminder rule failed",
			"event_id", eventID.String(),
			"reminder_id", ruleID.String(),
			"user_id", userID.String(),
			"duration_ms", durationMS,
			"error", err,
		)
		return Rule{}, fmt.Errorf("could not get reminder rule %w", err)
	}
	endpointsForRule, err := p.queries.ListReminderTargetEndpointIDs(
		ctx,
		reminderRule.ID,
	)
	durationMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		logging.FromContext(ctx).Error("db list reminder target endpoints failed",
			"reminder_id", reminderRule.ID.String(),
			"duration_ms", durationMS,
			"error", err,
		)
		return Rule{}, fmt.Errorf("list reminder target endpoints: %w", err)
	}
	logging.FromContext(ctx).Debug("db get reminder rule succeeded",
		"event_id", eventID.String(),
		"reminder_id", ruleID.String(),
		"target_count", len(endpointsForRule),
		"status", string(reminderRule.Status),
		"duration_ms", durationMS,
	)
	return mapRule(reminderRule, endpointsForRule), nil
}

func (p *PostgresRepository) ListRulesByEvent(
	ctx context.Context, eventID, userID uuid.UUID,
) ([]Rule, error) {
	start := time.Now()
	rulesForEvent, err := p.queries.ListReminderRulesByEvent(
		ctx, db.ListReminderRulesByEventParams{
			EventID: eventID,
			UserID:  userID,
		},
	)
	if err != nil {
		logging.FromContext(ctx).Error("db list reminder rules failed",
			"event_id", eventID.String(),
			"user_id", userID.String(),
			"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
			"error", err,
		)
		return nil, fmt.Errorf("could not get reminder rules for event %w", err)
	}
	allRules := make([]Rule, 0, len(rulesForEvent))
	for _, rule := range rulesForEvent {
		endpoints, err := p.queries.ListReminderTargetEndpointIDs(ctx, rule.ID)
		if err != nil {
			logging.FromContext(ctx).Error("db list reminder target endpoints failed",
				"event_id", eventID.String(),
				"reminder_id", rule.ID.String(),
				"error", err,
			)
			return nil, fmt.Errorf("list reminder target endpoints: %w", err)
		}
		allRules = append(allRules, mapRule(rule, endpoints))
	}
	logging.FromContext(ctx).Debug("db list reminder rules succeeded",
		"event_id", eventID.String(),
		"user_id", userID.String(),
		"count", len(allRules),
		"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
	)
	return allRules, nil
}

func (p *PostgresRepository) CancelRule(
	ctx context.Context, eventID uuid.UUID, ruleID uuid.UUID, userID uuid.UUID,
) (Rule, error) {
	logger := logging.FromContext(ctx)
	start := time.Now()
	cancelledRule, err := p.queries.CancelReminderRule(
		ctx, db.CancelReminderRuleParams{
			ID:      ruleID,
			EventID: eventID,
			UserID:  userID,
		},
	)
	// Distinguish a missing/unowned rule (404) from an already-completed one (409).
	if errors.Is(err, pgx.ErrNoRows) {
		_, getErr := p.GetRuleByID(ctx, eventID, ruleID, userID)
		durationMS := float64(time.Since(start).Microseconds()) / 1000.0
		if getErr == nil {
			logger.Debug("db cancel reminder conflict",
				"event_id", eventID.String(),
				"reminder_id", ruleID.String(),
				"duration_ms", durationMS,
			)
			return Rule{}, ErrConflict
		}
		if errors.Is(getErr, ErrReminderNotFound) {
			logger.Debug("db cancel reminder not found",
				"event_id", eventID.String(),
				"reminder_id", ruleID.String(),
				"duration_ms", durationMS,
			)
			return Rule{}, ErrReminderNotFound
		}
		return Rule{}, getErr
	}
	if err != nil {
		logger.Error("db cancel reminder failed",
			"event_id", eventID.String(),
			"reminder_id", ruleID.String(),
			"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
			"error", err,
		)
		return Rule{}, fmt.Errorf("cancel reminder rule: %w", err)
	}
	endpoints, err := p.queries.ListReminderTargetEndpointIDs(
		ctx, cancelledRule.ID,
	)
	if err != nil {
		logger.Error("db list reminder target endpoints failed",
			"reminder_id", cancelledRule.ID.String(),
			"error", err,
		)
		return Rule{}, fmt.Errorf("list reminder target endpoints: %w", err)
	}
	logger.Debug("db cancel reminder succeeded",
		"event_id", eventID.String(),
		"reminder_id", ruleID.String(),
		"status", string(cancelledRule.Status),
		"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
	)
	return mapRule(cancelledRule, endpoints), nil
}

func mapEndPoint(row db.NotificationEndpoint) EndPoint {
	return EndPoint{
		ID:         row.ID,
		UserID:     row.UserID,
		Channel:    Channel(row.Channel),
		Endpoint:   row.Endpoint,
		Enabled:    row.Enabled,
		VerifiedAt: pgTimestamptzToPtr(row.VerifiedAt),
		CreatedAt:  row.CreatedAt.Time.UTC(),
	}
}

func pgTimestamptzToPtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time.UTC()
	return &v
}

func int4PtrToPG(occurrences *int32) pgtype.Int4 {
	if occurrences == nil {
		return pgtype.Int4{}
	}
	return pgtype.Int4{Int32: *occurrences, Valid: true}
}

func timestamptzPtrToPG(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
}

func textPtrToPG(message *string) pgtype.Text {
	if message == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *message, Valid: true}
}

func pgTextToPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	v := t.String
	return &v
}

func pgInt4ToPtr(i pgtype.Int4) *int32 {
	if !i.Valid {
		return nil
	}
	v := i.Int32
	return &v
}

func mapRule(row db.ReminderRule, endpointIDs []uuid.UUID) Rule {
	return Rule{
		ID:                 row.ID,
		EventID:            row.EventID,
		Name:               row.Name,
		Message:            pgTextToPtr(row.Message),
		FirstFireAt:        row.FirstFireAt.Time.UTC(),
		NextFireAt:         pgTimestamptzToPtr(row.NextFireAt),
		TimeZone:           row.TimeZone,
		Frequency:          Frequency(row.Frequency),
		Interval:           row.IntervalValue,
		EndsAt:             pgTimestamptzToPtr(row.EndsAt),
		MaxOccurrences:     pgInt4ToPtr(row.MaxOccurrences),
		OccurrencesCreated: row.OccurrencesCreated,
		Status:             Status(row.Status),
		StoppedAt:          pgTimestamptzToPtr(row.StoppedAt),
		EndPointsIDs:       endpointIDs,
		CreatedAt:          row.CreatedAt.Time.UTC(),
		UpdatedAt:          row.UpdatedAt.Time.UTC(),
	}
}
