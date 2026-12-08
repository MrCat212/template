//go:build integration

package trip_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	domain "github.com/MrCat212/template/internal/domain/trip"
	"github.com/MrCat212/template/internal/infra/postgres"
	"github.com/MrCat212/template/internal/usecase/trip/create"
)

func TestCommandInbox(t *testing.T) {
	pool, repo := setupRepository(t)
	ctx := context.Background()
	tx := postgres.NewTxManager(pool, 3*time.Second)
	uc := create.New(repo, tx).WithInbox(repo)
	commandID := uuid.New()
	input := create.Input{UserID: uuid.New(), DriverID: uuid.New(), Price: 500}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if _, err := pool.Exec(cleanupCtx, "DELETE FROM trips WHERE driver_id = $1", input.DriverID); err != nil {
			t.Error(err)
		}
	})
	first, duplicate, err := uc.ExecuteCommand(ctx, commandID, input)
	if err != nil || duplicate || first.ID == uuid.Nil {
		t.Fatalf("first command: %v, %v", duplicate, err)
	}
	_, duplicate, err = uc.ExecuteCommand(ctx, commandID, input)
	if err != nil || !duplicate {
		t.Fatalf("duplicate: %v, %v", duplicate, err)
	}
	otherID := uuid.New()
	_, duplicate, err = uc.ExecuteCommand(ctx, otherID, input)
	if !errors.Is(err, domain.ErrDriverBusy) || duplicate {
		t.Fatalf("expected driver busy: %v, %v", duplicate, err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM processed_commands WHERE command_id = $1", otherID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("inbox must roll back: %d, %v", count, err)
	}
	if _, err := repo.Finish(ctx, first.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	_, duplicate, err = uc.ExecuteCommand(ctx, commandID, input)
	if err != nil || !duplicate {
		t.Fatalf("duplicate after finish: %v, %v", duplicate, err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM trips WHERE driver_id = $1", input.DriverID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected one trip: %d, %v", count, err)
	}
	var savedTripID uuid.UUID
	if err := pool.QueryRow(ctx, "SELECT trip_id FROM processed_commands WHERE command_id = $1", commandID).Scan(&savedTripID); err != nil || savedTripID != first.ID {
		t.Fatalf("incorrect inbox entry: %v, %v", savedTripID, err)
	}
	second, duplicate, err := uc.ExecuteCommand(ctx, otherID, input)
	if err != nil || duplicate || second.ID == first.ID || second.ID == uuid.Nil {
		t.Fatalf("new command after finish: %v, %v", duplicate, err)
	}
}
