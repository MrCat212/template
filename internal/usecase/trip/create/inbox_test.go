package create_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/MrCat212/template/internal/domain/trip"
	"github.com/MrCat212/template/internal/usecase/trip/create"
)

func TestExecuteCommand(t *testing.T) {
	for _, tt := range []struct {
		name      string
		claimed   bool
		claimErr  error
		createErr error
		commitErr error
	}{
		{name: "success", claimed: true},
		{name: "duplicate"},
		{name: "inbox error", claimErr: errors.New("inbox error")},
		{name: "driver busy", claimed: true, createErr: trip.ErrDriverBusy},
		{name: "commit error", claimed: true, commitErr: errors.New("commit error")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctrl := gomock.NewController(t)
			repo := NewMocktripRepository(ctrl)
			inbox := NewMockcommandInbox(ctrl)
			tx := NewMocktxManager(ctrl)
			input := create.Input{UserID: uuid.New(), DriverID: uuid.New(), Price: 500}
			commandID := uuid.New()
			var tripID uuid.UUID
			tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, fn func(context.Context) error) error {
				if err := fn(ctx); err != nil {
					return err
				}
				return tt.commitErr
			})
			claim := inbox.EXPECT().Claim(gomock.Any(), commandID, gomock.Any()).DoAndReturn(func(_ context.Context, _, id uuid.UUID) (bool, error) {
				tripID = id
				return tt.claimed, tt.claimErr
			})
			if tt.claimed {
				save := repo.EXPECT().Create(gomock.Any(), gomock.Any()).After(claim).DoAndReturn(func(_ context.Context, created trip.Trip) error {
					if created.ID != tripID || created.DriverID != input.DriverID {
						t.Error("incorrect trip")
					}
					return tt.createErr
				})
				if tt.createErr == nil {
					repo.EXPECT().AddStatusHistory(gomock.Any(), gomock.Any(), nil, trip.StatusActive, "trip created", gomock.Any()).After(save).Return(nil)
				}
			}
			result, duplicate, err := create.New(repo, tx).WithInbox(inbox).ExecuteCommand(context.Background(), commandID, input)
			expectedErr := errors.Join(tt.claimErr, tt.createErr, tt.commitErr)
			if expectedErr != nil {
				if err == nil || result.ID != uuid.Nil || duplicate {
					t.Fatalf("expected command failure, got %v, %v, %v", result.ID, duplicate, err)
				}
				return
			}
			if err != nil || duplicate == tt.claimed {
				t.Fatalf("unexpected result: %v, %v", duplicate, err)
			}
			if tt.claimed && result.ID != tripID {
				t.Fatal("incorrect trip id")
			}
			if !tt.claimed && result.ID != uuid.Nil {
				t.Fatal("duplicate created a trip")
			}
		})
	}
}
