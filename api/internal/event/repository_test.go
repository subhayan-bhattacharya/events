package event_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/db"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
	"github.com/subhayan-bhattacharya/events/api/internal/testdb"
)

func TestLifeEventRepositoryPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test requires Docker")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	database, err := testdb.StartMigrated(ctx)
	if err != nil {
		t.Fatalf("start migrated test database: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cleanupCancel()
		if err := database.Close(cleanupCtx); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})

	setup := func(t *testing.T) (db.DBTX, *event.LifeEventRepository, uuid.UUID) {
		t.Helper()
		tx, err := database.Begin(ctx)
		if err != nil {
			t.Fatalf("begin repository test transaction: %v", err)
		}
		t.Cleanup(func() {
			rollbackCtx, rollbackCancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer rollbackCancel()
			if err := tx.Rollback(rollbackCtx); err != nil {
				t.Errorf("roll back repository test transaction: %v", err)
			}
		})

		queries := db.New(tx)
		authRepo := auth.NewSessionRepository(queries)
		userID, err := authRepo.UpsertUser(ctx, auth.UserIdentity{
			Issuer:      "dev",
			Subject:     "repo-user-" + uuid.NewString(),
			Email:       "repo-user-" + uuid.NewString() + "@example.com",
			DisplayName: "Repo Test User",
			TimeZone:    "Europe/Berlin",
		})
		if err != nil {
			t.Fatalf("upsert test user: %v", err)
		}

		return tx, event.NewLifeEventRepository(queries), userID
	}

	t.Run("create and get minimal GENERAL event", func(t *testing.T) {
		_, repo, userID := setup(t)
		startsOn := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

		created, err := repo.CreateEvent(ctx, event.CreateEventParams{
			UserID:   userID,
			Kind:     event.KindGeneral,
			Status:   event.StatusCompleted,
			Title:    "Dentist",
			StartsOn: startsOn,
		})
		if err != nil {
			t.Fatalf("CreateEvent: %v", err)
		}
		if created.ID == uuid.Nil {
			t.Fatal("expected generated event ID")
		}

		got, err := repo.GetEventByID(ctx, created.ID, userID)
		if err != nil {
			t.Fatalf("GetEventByID: %v", err)
		}
		if got.ID != created.ID || got.UserID != userID || got.Kind != event.KindGeneral || got.Status != event.StatusCompleted || got.Title != "Dentist" {
			t.Errorf("unexpected event: %+v", got)
		}
		if got.StartsOn.Format("2006-01-02") != "2026-12-20" {
			t.Errorf("StartsOn: got %s, want 2026-12-20", got.StartsOn)
		}
		if got.Description != nil || got.EndsOn != nil || got.OccurredAt != nil || got.TimeZone != nil {
			t.Errorf("expected nil optional fields, got %+v", got)
		}
		if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
			t.Errorf("expected non-zero timestamps, got %+v", got)
		}
	})

	t.Run("create and get MILESTONE event with optional fields", func(t *testing.T) {
		_, repo, userID := setup(t)
		desc := "Release day"
		startsOn := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
		endsOn := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
		occurredAt := time.Date(2026, 12, 20, 9, 30, 0, 0, time.UTC)
		tz := "Europe/Berlin"

		created, err := repo.CreateEvent(ctx, event.CreateEventParams{
			UserID:      userID,
			Kind:        event.KindMilestone,
			Status:      event.StatusPlanned,
			Title:       "Launch",
			Description: &desc,
			StartsOn:    startsOn,
			EndsOn:      &endsOn,
			OccurredAt:  &occurredAt,
			TimeZone:    &tz,
		})
		if err != nil {
			t.Fatalf("CreateEvent: %v", err)
		}

		got, err := repo.GetEventByID(ctx, created.ID, userID)
		if err != nil {
			t.Fatalf("GetEventByID: %v", err)
		}
		if got.Description == nil || *got.Description != desc {
			t.Errorf("Description: got %v, want %q", got.Description, desc)
		}
		if got.EndsOn == nil || got.EndsOn.Format("2006-01-02") != "2026-12-21" {
			t.Errorf("EndsOn: got %v, want 2026-12-21", got.EndsOn)
		}
		if got.OccurredAt == nil || !got.OccurredAt.Equal(occurredAt) {
			t.Errorf("OccurredAt: got %v, want %v", got.OccurredAt, occurredAt)
		}
		if got.TimeZone == nil || *got.TimeZone != tz {
			t.Errorf("TimeZone: got %v, want %q", got.TimeZone, tz)
		}
	})

	t.Run("GetEventByID is scoped by user_id", func(t *testing.T) {
		tx, repo, ownerID := setup(t)
		otherUserID, err := auth.NewSessionRepository(db.New(tx)).UpsertUser(ctx, auth.UserIdentity{
			Issuer:      "dev",
			Subject:     "other-user-" + uuid.NewString(),
			Email:       "other-" + uuid.NewString() + "@example.com",
			DisplayName: "Other User",
			TimeZone:    "UTC",
		})
		if err != nil {
			t.Fatalf("upsert other user: %v", err)
		}

		created, err := repo.CreateEvent(ctx, event.CreateEventParams{
			UserID:   ownerID,
			Kind:     event.KindGeneral,
			Status:   event.StatusCompleted,
			Title:    "Private note",
			StartsOn: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		})
		if err != nil {
			t.Fatalf("CreateEvent: %v", err)
		}

		_, err = repo.GetEventByID(ctx, created.ID, otherUserID)
		if !errors.Is(err, event.ErrNotFound) {
			t.Fatalf("GetEventByID for other user: got %v, want ErrNotFound", err)
		}
	})
}
