package create

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/MrCat212/template/internal/domain/trip"
)

type Input struct {
	UserID         uuid.UUID
	DriverID       uuid.UUID
	StartLatitude  float64
	StartLongitude float64
	EndLatitude    float64
	EndLongitude   float64
	Price          int64
}

type Usecase struct {
	repository tripRepository
	txManager  txManager
	inbox      commandInbox
}

func New(repository tripRepository, txManager txManager) *Usecase {
	return &Usecase{repository: repository, txManager: txManager}
}

func (u *Usecase) WithInbox(inbox commandInbox) *Usecase {
	u.inbox = inbox
	return u
}

func (u *Usecase) Execute(ctx context.Context, input Input) (trip.Trip, error) {
	result, _, err := u.execute(ctx, input, uuid.Nil)
	return result, err
}

func (u *Usecase) ExecuteCommand(ctx context.Context, commandID uuid.UUID, input Input) (trip.Trip, bool, error) {
	if commandID == uuid.Nil {
		return trip.Trip{}, false, &trip.ValidationError{Field: "command_id", Reason: reasonRequired}
	}
	if u.inbox == nil {
		return trip.Trip{}, false, fmt.Errorf("command inbox is not configured")
	}
	return u.execute(ctx, input, commandID)
}

func (u *Usecase) execute(ctx context.Context, input Input, commandID uuid.UUID) (trip.Trip, bool, error) {
	if err := input.Validate(); err != nil {
		return trip.Trip{}, false, err
	}
	now := time.Now().UTC()
	newTrip := trip.Trip{
		ID: uuid.New(), UserID: input.UserID, DriverID: input.DriverID,
		StartLatitude: input.StartLatitude, StartLongitude: input.StartLongitude,
		EndLatitude: input.EndLatitude, EndLongitude: input.EndLongitude,
		Price: input.Price, Status: trip.StatusActive, StartedAt: now,
	}
	duplicate := false
	err := u.txManager.Do(ctx, func(txCtx context.Context) error {
		if commandID != uuid.Nil {
			inserted, err := u.inbox.Claim(txCtx, commandID, newTrip.ID)
			if err != nil {
				return err
			}
			if !inserted {
				duplicate = true
				return nil
			}
		}
		if err := u.repository.Create(txCtx, newTrip); err != nil {
			return err
		}
		return u.repository.AddStatusHistory(txCtx, newTrip.ID, nil, trip.StatusActive, "trip created", now)
	})
	if err != nil {
		return trip.Trip{}, false, err
	}
	if duplicate {
		return trip.Trip{}, true, nil
	}
	return newTrip, false, nil
}
