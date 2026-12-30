package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/logging"
)

// Repository is the persistence the Service needs. It is defined here, by the
// consumer, so tests can supply a fake.
type Repository interface {
	// InsertSession stores a session row keyed by the hash of its token.
	InsertSession(ctx context.Context, tokenDetails TokenDetails) error
	// UpsertUser creates the user for an identity or refreshes its profile,
	// and returns the user's ID.
	UpsertUser(ctx context.Context, userDetails UserIdentity) (uuid.UUID, error)
	// AuthenticateSession looks up an active session by its token hash at now,
	// refreshes last_seen_at, and returns the authenticated session. It returns
	// ErrInvalidSession when no active session matches.
	AuthenticateSession(
		ctx context.Context, tokenHash []byte, now time.Time,
	) (AuthenticatedSession, error)
	// DeleteSession removes the session matching tokenHash, if one exists.
	DeleteSession(ctx context.Context, tokenHash []byte) error
}

// DevLoginService is the part of the auth service that the dev-login handler
// needs: it signs in the fixed development user and returns a new session
// token. It is declared here, by its consumer, so tests can supply a fake;
// *auth.Service satisfies it.
type DevLoginService interface {
	DevLogin(ctx context.Context, devUserDetails DevUserConfig) (
		TokenData, error,
	)
}

// TokenData is a newly issued session: the raw token that goes into
// the cookie and the time the session expires. The raw token is never stored.
type TokenData struct {
	Token      string
	Expiration time.Time
}

// DevUserConfig is the fixed profile used by dev login. It comes from server
// configuration, never from an HTTP request.
type DevUserConfig struct {
	Email       string
	DisplayName string
	TimeZone    string
}

// newSessionToken returns 32 random bytes (256 bits) from crypto/rand,
// URL-base64 encoded.
func newSessionToken() (string, error) {
	b := make([]byte, 32) // 256 bits of entropy
	_, err := rand.Read(b)
	if err != nil {
		return "", err
	}

	// Base64 URLEncoding ensures the token is safe to use in HTTP headers/cookies
	return base64.URLEncoding.EncodeToString(b), nil
}

// newTokenDetails generates a session token and sets its expiry to seven days
// from now (the absolute session lifetime).
func newTokenDetails(now time.Time) (TokenData, error) {
	var tokenDetails TokenData
	token, err := newSessionToken()
	if err != nil {
		return TokenData{}, fmt.Errorf(
			"session token generation error: %w",
			err,
		)
	}
	expiresAt := now.Add(7 * 24 * time.Hour)
	tokenDetails.Token = token
	tokenDetails.Expiration = expiresAt
	return tokenDetails, nil
}

// hashSessionToken returns the SHA-256 digest of a raw session token. Both
// session creation and authentication use this so stored and looked-up hashes
// always match.
func hashSessionToken(rawToken string) []byte {
	sum := sha256.Sum256([]byte(rawToken))
	return sum[:]
}

// Service holds the login and session rules of the auth package.
type Service struct {
	repository Repository
	now        func() time.Time
}

// NewService returns a Service that persists through repository and reads wall
// time from time.Now.
func NewService(repository Repository) *Service {
	return NewServiceWithClock(repository, time.Now)
}

// NewServiceWithClock returns a Service using now as its clock (defaulting to
// time.Now if nil). Tests can supply a controllable clock to exercise session
// expiry and idle timeout boundaries without waiting.
func NewServiceWithClock(repository Repository, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{
		repository: repository,
		now:        now,
	}
}

func (s *Service) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// DevLogin signs in the fixed development identity (issuer "dev", subject
// "local"). It upserts the user with the configured profile, then creates a
// new session for it. If the upsert fails, no session is created. The two
// steps are not in one transaction, so a user may remain if session insertion
// fails. Repeated calls reuse the same user and add another session.
func (s *Service) DevLogin(
	ctx context.Context,
	devUserDetails DevUserConfig,
) (TokenData, error) {
	const issuer = "dev"
	const subject = "local"
	logger := logging.FromContext(ctx)
	logger.Debug("starting dev login",
		"issuer", issuer,
		"subject", subject,
		"time_zone", devUserDetails.TimeZone,
	)
	userDetailsIdentity := UserIdentity{
		Issuer:      issuer,
		Subject:     subject,
		Email:       devUserDetails.Email,
		DisplayName: devUserDetails.DisplayName,
		TimeZone:    devUserDetails.TimeZone,
	}
	userID, err := s.repository.UpsertUser(ctx, userDetailsIdentity)
	if err != nil {
		logger.Error("dev login failed to upsert user", "error", err)
		return TokenData{}, err
	}
	logger.Info("dev user upserted", "user_id", userID.String())
	return s.CreateSession(ctx, userID)
}

// CreateSession issues a new session for userID. Only the SHA-256 hash of the
// token is stored; the raw token and expiry are returned for the cookie.
func (s *Service) CreateSession(
	ctx context.Context, userID uuid.UUID,
) (TokenData, error) {
	logger := logging.FromContext(ctx)
	logger.Debug("creating session", "user_id", userID.String())
	tokenDetails, err := newTokenDetails(s.currentTime())
	if err != nil {
		logger.Error("failed to generate session token", "user_id", userID.String(), "error", err)
		return tokenDetails, err
	}
	repositoryTokenDetails := TokenDetails{
		TokenHash: hashSessionToken(tokenDetails.Token),
		UserID:    userID,
		ExpiresAt: tokenDetails.Expiration,
	}
	err = s.repository.InsertSession(ctx, repositoryTokenDetails)
	if err != nil {
		logger.Error("failed to save session", "user_id", userID.String(), "error", err)
		return TokenData{}, fmt.Errorf("save session: %w", err)
	}
	logger.Info("session created",
		"user_id", userID.String(),
		"expires_at", tokenDetails.Expiration.UTC().Format(time.RFC3339),
	)
	return tokenDetails, nil
}

// AuthenticateSession verifies a raw session cookie token by hashing it with
// SHA-256 and checking for an active session at the current time. An empty
// token returns ErrInvalidSession without querying the repository.
func (s *Service) AuthenticateSession(
	ctx context.Context, rawToken string,
) (AuthenticatedSession, error) {
	if rawToken == "" {
		logging.FromContext(ctx).Debug("authenticate session skipped: empty token")
		return AuthenticatedSession{}, ErrInvalidSession
	}
	return s.repository.AuthenticateSession(
		ctx, hashSessionToken(rawToken), s.currentTime(),
	)
}

// Logout revokes the session for rawToken by hashing it with SHA-256 and
// deleting the matching row. An empty token is a no-op and returns nil without
// querying the repository. Deleting an already missing session is not an error.
func (s *Service) Logout(ctx context.Context, rawToken string) error {
	logger := logging.FromContext(ctx)
	if rawToken == "" {
		logger.Debug("logout skipped: empty token")
		return nil
	}
	if err := s.repository.DeleteSession(ctx, hashSessionToken(rawToken)); err != nil {
		logger.Error("failed to revoke session", "error", err)
		return err
	}
	logger.Info("session revoked")
	return nil
}

var _ DevLoginService = (*Service)(nil)
