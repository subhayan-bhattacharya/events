package reminder_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/subhayan-bhattacharya/events/api/internal/auth"
	"github.com/subhayan-bhattacharya/events/api/internal/db"
	"github.com/subhayan-bhattacharya/events/api/internal/event"
	"github.com/subhayan-bhattacharya/events/api/internal/reminder"
	"github.com/subhayan-bhattacharya/events/api/internal/testdb"
)

func TestReminderRepositoryPostgres(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test requires Docker")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	database, err := testdb.StartMigrated(ctx)
	if err != nil {
		t.Fatalf("start migrated test database: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := database.Close(ctx); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})

	setup := func(t *testing.T) fixture {
		t.Helper()
		tx, err := database.Begin(ctx)
		if err != nil {
			t.Fatalf("begin test transaction: %v", err)
		}
		t.Cleanup(func() {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if err := tx.Rollback(cleanupCtx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
				t.Errorf("roll back test transaction: %v", err)
			}
		})

		queries := db.New(tx)
		createUser := func(name string) uuid.UUID {
			t.Helper()
			id, err := auth.NewSessionRepository(queries).UpsertUser(ctx, auth.UserIdentity{
				Issuer: "dev", Subject: name, Email: name + "@example.com",
				DisplayName: name, TimeZone: "UTC",
			})
			if err != nil {
				t.Fatalf("create %s: %v", name, err)
			}
			return id
		}
		userID := createUser("owner")
		fireAt := time.Date(2030, 5, 6, 9, 0, 0, 0, time.UTC)
		planned, err := event.NewLifeEventRepository(queries).CreateEvent(ctx, event.CreateEventParams{
			UserID: userID, Kind: event.KindGeneral, Status: event.StatusPlanned,
			Title: "Dentist", StartsOn: fireAt,
		})
		if err != nil {
			t.Fatalf("create event: %v", err)
		}
		var endpointID uuid.UUID
		err = tx.QueryRow(ctx, `
			INSERT INTO notification_endpoints (user_id, channel, endpoint, verified_at)
			VALUES ($1, 'TELEGRAM', '12345', now())
			RETURNING id`, userID).Scan(&endpointID)
		if err != nil {
			t.Fatalf("create endpoint: %v", err)
		}

		params := reminder.CreateRuleParams{
			EventID: planned.ID, EndPointID: endpointID, Name: "Leave for dentist",
			FirstFireAt: fireAt, NextFireAt: fireAt, TimeZone: "UTC",
			Frequency: reminder.FrequencyOnce, Interval: 1, Status: reminder.StatusActive,
		}

		return fixture{
			tx: tx, repo: reminder.NewPostgresRepository(tx),
			owner: userID, other: createUser("other"), params: params,
		}
	}

	t.Run("CreateRule saves rule and target atomically", func(t *testing.T) {
		f := setup(t)
		repo, params := f.repo, f.params
		outside := reminder.NewPostgresRepository(database.Pool)
		created := f.create(t, params)
		got := f.read(t, created.ID)
		if got.Message != nil || got.EndsAt != nil || got.MaxOccurrences != nil || got.StoppedAt != nil {
			t.Errorf("unexpected optional fields on minimal rule: %+v", got)
		}
		if got.Name != params.Name || len(got.EndPointsIDs) != 1 || got.EndPointsIDs[0] != params.EndPointID {
			t.Fatalf("want saved rule with target %s, got %+v", params.EndPointID, got)
		}

		// Releasing CreateRule's savepoint must leave the outer transaction uncommitted.
		_, err := outside.GetRuleByID(ctx, params.EventID, created.ID, f.owner)
		if !errors.Is(err, reminder.ErrReminderNotFound) {
			t.Fatalf("read outside test transaction: want ErrReminderNotFound, got %v", err)
		}

		// Fail the second insert. The earlier rule must survive and the new one must disappear.
		params.Name = "Missing target"
		params.EndPointID = uuid.New()
		_, err = repo.CreateRule(ctx, params)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23503" || pgErr.ConstraintName != "fk_reminder_targets_endpoint" {
			t.Fatalf("want endpoint foreign key violation, got %v", err)
		}
		rules, err := repo.ListRulesByEvent(ctx, params.EventID, f.owner)
		if err != nil {
			t.Fatalf("list rules after failed insert: %v", err)
		}
		if len(rules) != 1 || rules[0].ID != created.ID {
			t.Fatalf("want only the original rule %s, got %+v", created.ID, rules)
		}

		if err := f.tx.Rollback(ctx); err != nil {
			t.Fatalf("roll back test transaction: %v", err)
		}
		_, err = outside.GetRuleByID(ctx, params.EventID, created.ID, f.owner)
		if !errors.Is(err, reminder.ErrReminderNotFound) {
			t.Fatalf("read after test rollback: want ErrReminderNotFound, got %v", err)
		}
	})

	t.Run("GetEventStatus and GetEndPointByID enforce ownership", func(t *testing.T) {
		f := setup(t)
		eventID, endpointID := f.params.EventID, f.params.EndPointID
		status, err := f.repo.GetEventStatus(ctx, eventID, f.owner)
		if err != nil || status != "PLANNED" {
			t.Fatalf("get planned event: got %q, %v", status, err)
		}
		endpoint, err := f.repo.GetEndPointByID(ctx, endpointID, f.owner)
		if err != nil {
			t.Fatal(err)
		}
		if endpoint.ID != endpointID || endpoint.UserID != f.owner || endpoint.Channel != reminder.ChannelTelegram ||
			endpoint.Endpoint != "12345" || !endpoint.Enabled || endpoint.VerifiedAt == nil ||
			endpoint.CreatedAt.IsZero() || !endpoint.VerifiedAt.Equal(endpoint.CreatedAt) {
			t.Errorf("unexpected verified endpoint: %+v", endpoint)
		}

		for _, tc := range []struct {
			name                        string
			eventID, endpointID, userID uuid.UUID
		}{
			{"missing", uuid.New(), uuid.New(), f.owner},
			{"other user", eventID, endpointID, f.other},
		} {
			_, err := f.repo.GetEventStatus(ctx, tc.eventID, tc.userID)
			if !errors.Is(err, reminder.ErrEventNotFound) {
				t.Errorf("%s event: want ErrEventNotFound, got %v", tc.name, err)
			}
			_, err = f.repo.GetEndPointByID(ctx, tc.endpointID, tc.userID)
			if !errors.Is(err, reminder.ErrEndpointNotFound) {
				t.Errorf("%s endpoint: want ErrEndpointNotFound, got %v", tc.name, err)
			}
		}

		// The service needs these states to decide whether scheduling is allowed.
		if _, err := f.tx.Exec(ctx, "UPDATE life_events SET status = 'CANCELLED' WHERE id = $1", eventID); err != nil {
			t.Fatal(err)
		}
		status, err = f.repo.GetEventStatus(ctx, eventID, f.owner)
		if err != nil || status != "CANCELLED" {
			t.Errorf("get cancelled event: got %q, %v", status, err)
		}
		if _, err := f.tx.Exec(ctx, "UPDATE notification_endpoints SET enabled = false, verified_at = NULL WHERE id = $1", endpointID); err != nil {
			t.Fatal(err)
		}
		endpoint, err = f.repo.GetEndPointByID(ctx, endpointID, f.owner)
		if err != nil || endpoint.ID != endpointID || endpoint.Enabled || endpoint.VerifiedAt != nil {
			t.Errorf("get disabled, unverified endpoint: got %+v, %v", endpoint, err)
		}
	})

	t.Run("CreateRule rejects invalid rules without leaving rows", func(t *testing.T) {
		f := setup(t)
		limit := int32(1)
		before := f.params.FirstFireAt.Add(-time.Second)
		for _, tc := range []struct {
			constraint string
			change     func(*reminder.CreateRuleParams)
		}{
			{"fk_reminder_rules_event", func(p *reminder.CreateRuleParams) { p.EventID = uuid.New() }},
			{"ck_reminder_rules_name_nonblank", func(p *reminder.CreateRuleParams) { p.Name = "  " }},
			{"ck_reminder_once", func(p *reminder.CreateRuleParams) { p.Interval = 2 }},
			{"ck_reminder_once", func(p *reminder.CreateRuleParams) { p.MaxOccurrences = &limit }},
			{"ck_reminder_end", func(p *reminder.CreateRuleParams) { p.EndsAt = &before }},
		} {
			p := f.params
			tc.change(&p)
			_, err := f.repo.CreateRule(ctx, p)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.ConstraintName != tc.constraint {
				t.Errorf("want %s, got %v for %+v", tc.constraint, err, p)
			}
		}
		rules, err := f.repo.ListRulesByEvent(ctx, f.params.EventID, f.owner)
		if err != nil || len(rules) != 0 {
			t.Fatalf("want empty list after rejected inserts, got %+v, %v", rules, err)
		}
	})

	t.Run("GetRuleByID and CancelRule hide missing and unowned rules", func(t *testing.T) {
		f := setup(t)
		created := f.create(t, f.params)
		otherEvent := f.anotherEvent(t)
		for _, tc := range []struct {
			name                    string
			eventID, ruleID, userID uuid.UUID
		}{
			{"missing rule", created.EventID, uuid.New(), f.owner},
			{"wrong event", otherEvent, created.ID, f.owner},
			{"other user", created.EventID, created.ID, f.other},
		} {
			_, err := f.repo.GetRuleByID(ctx, tc.eventID, tc.ruleID, tc.userID)
			if !errors.Is(err, reminder.ErrReminderNotFound) {
				t.Errorf("get %s: want ErrReminderNotFound, got %v", tc.name, err)
			}
			_, err = f.repo.CancelRule(ctx, tc.eventID, tc.ruleID, tc.userID)
			if !errors.Is(err, reminder.ErrReminderNotFound) {
				t.Errorf("cancel %s: want ErrReminderNotFound, got %v", tc.name, err)
			}
		}
		if got := f.read(t, created.ID); !reflect.DeepEqual(got, created) {
			t.Fatalf("failed cancellations changed the rule: %+v", got)
		}
	})

	t.Run("ListRulesByEvent scopes and orders rules with their own targets", func(t *testing.T) {
		f := setup(t)
		first := f.create(t, f.params)
		p := f.params
		p.Name = "Second"
		err := f.tx.QueryRow(ctx, `
			INSERT INTO notification_endpoints (user_id, channel, endpoint, verified_at)
			VALUES ($1, 'TELEGRAM', '67890', now()) RETURNING id`, f.owner).Scan(&p.EndPointID)
		if err != nil {
			t.Fatal(err)
		}
		second := f.create(t, p)
		// Both inserts share a transaction timestamp. The ID breaks the tie.
		if first.ID.String() > second.ID.String() {
			first, second = second, first
		}
		p.EventID = f.anotherEvent(t)
		f.create(t, p)
		rules, err := f.repo.ListRulesByEvent(ctx, f.params.EventID, f.owner)
		if err != nil || !reflect.DeepEqual(rules, []reminder.Rule{first, second}) {
			t.Fatalf("want rules %s then %s with matching targets, got %+v, %v", first.ID, second.ID, rules, err)
		}
		// Different creation times take precedence over ID order.
		_, err = f.tx.Exec(ctx, "UPDATE reminder_rules SET created_at = created_at - interval '1 hour' WHERE id = $1", second.ID)
		if err != nil {
			t.Fatal(err)
		}
		rules, err = f.repo.ListRulesByEvent(ctx, f.params.EventID, f.owner)
		if err != nil || len(rules) != 2 || rules[0].ID != second.ID || rules[1].ID != first.ID {
			t.Fatalf("want oldest rule first, got %+v, %v", rules, err)
		}
		rules, err = f.repo.ListRulesByEvent(ctx, f.params.EventID, f.other)
		if err != nil || len(rules) != 0 {
			t.Fatalf("other user: want empty list, got %+v, %v", rules, err)
		}
	})

	t.Run("CancelRule clears the next fire time and preserves planned end and target", func(t *testing.T) {
		f := setup(t)
		p := f.params
		message := "Bring the insurance card"
		fire := time.Date(2030, 5, 6, 11, 0, 0, 0, time.FixedZone("CEST", 2*60*60))
		end := fire.Add(time.Hour)
		p.FirstFireAt, p.NextFireAt, p.EndsAt = fire, fire, &end
		p.TimeZone, p.Message = "Europe/Berlin", &message
		created := f.create(t, p)
		if created.ID == uuid.Nil || created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
			t.Fatalf("missing generated fields: %+v", created)
		}
		nextUTC, endUTC := fire.UTC(), end.UTC()
		want := reminder.Rule{
			ID: created.ID, EventID: p.EventID, Name: p.Name, Message: &message,
			FirstFireAt: fire.UTC(), NextFireAt: &nextUTC, EndsAt: &endUTC, TimeZone: p.TimeZone,
			Frequency: reminder.FrequencyOnce, Interval: 1, Status: reminder.StatusActive,
			EndPointsIDs: []uuid.UUID{p.EndPointID}, CreatedAt: created.CreatedAt, UpdatedAt: created.UpdatedAt,
		}
		f.checkSaved(t, created, want)

		stopped, err := f.repo.CancelRule(ctx, p.EventID, created.ID, f.owner)
		if err != nil || stopped.StoppedAt == nil || !stopped.StoppedAt.Equal(created.CreatedAt) {
			t.Fatalf("want recorded stop time, got %+v, %v", stopped, err)
		}
		want.Status, want.NextFireAt = reminder.StatusCancelled, nil
		want.StoppedAt, want.UpdatedAt = stopped.StoppedAt, stopped.UpdatedAt
		f.checkSaved(t, stopped, want)

		// now() is fixed in this transaction. Give the previous stop a distinct time.
		earlier := stopped.StoppedAt.Add(-time.Hour)
		if _, err := f.tx.Exec(ctx, "UPDATE reminder_rules SET stopped_at = $1 WHERE id = $2", earlier, created.ID); err != nil {
			t.Fatal(err)
		}
		again, err := f.repo.CancelRule(ctx, p.EventID, created.ID, f.owner)
		if err != nil {
			t.Fatalf("repeat cancellation: %v", err)
		}
		want.StoppedAt = &earlier
		f.checkSaved(t, again, want)
	})

	t.Run("CancelRule conflicts on a completed rule without changing it", func(t *testing.T) {
		f := setup(t)
		created := f.create(t, f.params)
		_, err := f.tx.Exec(ctx, `
			UPDATE reminder_rules SET status = 'COMPLETED', next_fire_at = NULL, occurrences_created = 1
			WHERE id = $1`, created.ID)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.repo.CancelRule(ctx, created.EventID, created.ID, f.owner)
		if !errors.Is(err, reminder.ErrConflict) {
			t.Fatalf("want ErrConflict, got %v", err)
		}
		got := f.read(t, created.ID)
		if got.Status != reminder.StatusCompleted || got.NextFireAt != nil || got.StoppedAt != nil || got.OccurrencesCreated != 1 {
			t.Fatalf("unexpected completed rule: %+v", got)
		}
	})

	t.Run("database errors remain distinguishable from missing records", func(t *testing.T) {
		f := setup(t)
		if err := f.tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		check := func(method string, err error) {
			t.Helper()
			if !errors.Is(err, pgx.ErrTxClosed) {
				t.Errorf("%s: want wrapped ErrTxClosed, got %v", method, err)
			}
		}
		eventID, ruleID := f.params.EventID, uuid.New()
		_, err := f.repo.GetEventStatus(ctx, eventID, f.owner)
		check("GetEventStatus", err)
		_, err = f.repo.GetEndPointByID(ctx, f.params.EndPointID, f.owner)
		check("GetEndPointByID", err)
		_, err = f.repo.CreateRule(ctx, f.params)
		check("CreateRule", err)
		_, err = f.repo.GetRuleByID(ctx, eventID, ruleID, f.owner)
		check("GetRuleByID", err)
		_, err = f.repo.ListRulesByEvent(ctx, eventID, f.owner)
		check("ListRulesByEvent", err)
		_, err = f.repo.CancelRule(ctx, eventID, ruleID, f.owner)
		check("CancelRule", err)
	})
}

type fixture struct {
	tx           pgx.Tx
	repo         *reminder.PostgresRepository
	owner, other uuid.UUID
	params       reminder.CreateRuleParams
}

func (f fixture) create(t *testing.T, params reminder.CreateRuleParams) reminder.Rule {
	t.Helper()
	rule, err := f.repo.CreateRule(t.Context(), params)
	if err != nil {
		t.Fatalf("create rule: %v", err)
	}
	return rule
}

func (f fixture) read(t *testing.T, id uuid.UUID) reminder.Rule {
	t.Helper()
	rule, err := f.repo.GetRuleByID(t.Context(), f.params.EventID, id, f.owner)
	if err != nil {
		t.Fatalf("read rule: %v", err)
	}
	return rule
}

func (f fixture) checkSaved(t *testing.T, returned, want reminder.Rule) {
	t.Helper()
	if !reflect.DeepEqual(returned, want) {
		t.Errorf("returned rule: got %+v, want %+v", returned, want)
	}
	if saved := f.read(t, want.ID); !reflect.DeepEqual(saved, want) {
		t.Fatalf("stored rule: got %+v, want %+v", saved, want)
	}
}

func (f fixture) anotherEvent(t *testing.T) uuid.UUID {
	t.Helper()
	other, err := event.NewLifeEventRepository(db.New(f.tx)).CreateEvent(t.Context(), event.CreateEventParams{
		UserID: f.owner, Kind: event.KindGeneral, Status: event.StatusPlanned,
		Title: "Eye exam", StartsOn: f.params.FirstFireAt,
	})
	if err != nil {
		t.Fatalf("create second event: %v", err)
	}
	return other.ID
}
