package auth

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

// ErrInvalidSession reports that a session token hash does not match an active
// (non-expired, non-idle) session.
var ErrInvalidSession = errors.New("invalid session")

// AuthenticatedSession holds the user profile and session expiry returned after
// authenticating an active session.
type AuthenticatedSession struct {
	UserID            uuid.UUID
	Email             string
	DisplayName       string
	TimeZone          string
	PreferredCurrency string
	ExpiresAt         time.Time
}

// TokenDetails is what is stored for a session: the hash of its token, the
// owning user and the absolute expiry.
type TokenDetails struct {
	TokenHash []byte
	UserID    uuid.UUID
	ExpiresAt time.Time
}

// UserIdentity identifies an account by OIDC issuer and subject (D4) and
// carries the profile fields written with it.
type UserIdentity struct {
	Issuer      string
	Subject     string
	Email       string
	DisplayName string
	TimeZone    string
}

// SessionRepository implements Repository on top of the sqlc queries.
type SessionRepository struct {
	queries *db.Queries
}

// NewSessionRepository returns a SessionRepository using queries.
func NewSessionRepository(queries *db.Queries) *SessionRepository {
	return &SessionRepository{queries: queries}
}

// InsertSession stores a session row for the given token hash.
func (r *SessionRepository) InsertSession(
	ctx context.Context, tokenDetails TokenDetails,
) error {
	start := time.Now()
	err := r.queries.CreateSession(
		ctx, db.CreateSessionParams{
			TokenHash: tokenDetails.TokenHash,
			UserID:    tokenDetails.UserID,
			ExpiresAt: pgtype.Timestamptz{
				Time: tokenDetails.ExpiresAt, Valid: true,
			},
		},
	)
	durationMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		logging.FromContext(ctx).Error("db insert session failed",
			"user_id", tokenDetails.UserID.String(),
			"duration_ms", durationMS,
			"error", err,
		)
		return err
	}
	logging.FromContext(ctx).Debug("db insert session succeeded",
		"user_id", tokenDetails.UserID.String(),
		"expires_at", tokenDetails.ExpiresAt.UTC().Format(time.RFC3339),
		"duration_ms", durationMS,
	)
	return nil
}

// UpsertUser inserts the user for the identity, or updates email, display name
// and time zone if the identity exists, and returns the user's ID. The display
// name is always stored as non-NULL, even when empty.
func (r *SessionRepository) UpsertUser(
	ctx context.Context, userDetails UserIdentity,
) (uuid.UUID, error) {
	start := time.Now()
	user, err := r.queries.UpsertUserByIdentity(
		ctx, db.UpsertUserByIdentityParams{
			OidcIssuer:  userDetails.Issuer,
			OidcSubject: userDetails.Subject,
			Email:       userDetails.Email,
			DisplayName: pgtype.Text{
				String: userDetails.DisplayName, Valid: true,
			},
			TimeZone: userDetails.TimeZone,
		},
	)
	durationMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		logging.FromContext(ctx).Error("db upsert user failed",
			"issuer", userDetails.Issuer,
			"subject", userDetails.Subject,
			"duration_ms", durationMS,
			"error", err,
		)
		return uuid.Nil, fmt.Errorf("upsert user: %w", err)
	}
	logging.FromContext(ctx).Debug("db upsert user succeeded",
		"user_id", user.ID.String(),
		"issuer", userDetails.Issuer,
		"subject", userDetails.Subject,
		"time_zone", userDetails.TimeZone,
		"duration_ms", durationMS,
	)
	return user.ID, nil
}

// AuthenticateSession looks up an active session by tokenHash at now, refreshes
// its last_seen_at timestamp without extending expires_at, and returns the
// owning user and session expiry. It returns ErrInvalidSession when no active
// session matches (unknown, absolutely expired, or idle past 24 hours).
func (r *SessionRepository) AuthenticateSession(
	ctx context.Context, tokenHash []byte, now time.Time,
) (AuthenticatedSession, error) {
	start := time.Now()
	row, err := r.queries.AuthenticateSession(
		ctx, db.AuthenticateSessionParams{
			Now: pgtype.Timestamptz{
				Time: now, Valid: true,
			},
			TokenHash: tokenHash,
		},
	)
	durationMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			logging.FromContext(ctx).Debug("db authenticate session missed",
				"duration_ms", durationMS,
			)
			return AuthenticatedSession{}, ErrInvalidSession
		}
		logging.FromContext(ctx).Error("db authenticate session failed",
			"duration_ms", durationMS,
			"error", err,
		)
		return AuthenticatedSession{}, fmt.Errorf("authenticate session: %w", err)
	}

	logging.FromContext(ctx).Debug("db authenticate session matched",
		"user_id", row.ID.String(),
		"duration_ms", durationMS,
	)

	displayName := ""
	if row.DisplayName.Valid {
		displayName = row.DisplayName.String
	}

	return AuthenticatedSession{
		UserID:            row.ID,
		Email:             row.Email,
		DisplayName:       displayName,
		TimeZone:          row.TimeZone,
		PreferredCurrency: row.PreferredCurrency,
		ExpiresAt:         row.ExpiresAt.Time,
	}, nil
}

// DeleteSession removes the session matching tokenHash, if one exists.
// Deleting an already missing session succeeds without error.
func (r *SessionRepository) DeleteSession(
	ctx context.Context, tokenHash []byte,
) error {
	start := time.Now()
	err := r.queries.DeleteSession(ctx, tokenHash)
	durationMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		logging.FromContext(ctx).Error("db delete session failed",
			"duration_ms", durationMS,
			"error", err,
		)
		return fmt.Errorf("delete session: %w", err)
	}
	logging.FromContext(ctx).Debug("db delete session succeeded",
		"duration_ms", durationMS,
	)
	return nil
}

var _ Repository = (*SessionRepository)(nil)
