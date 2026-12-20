package finish

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/MrCat212/template/internal/domain/trip"
)

//go:generate go tool mockgen -source=usecase.go -destination=publisher_mock_test.go -package=finish_test

type completedPublisher interface {
	PublishCompleted(context.Context, trip.Trip)
}

type subscriptionCloser interface {
	Complete(uuid.UUID)
}

type Usecase struct {
	subscriptions subscriptionCloser
	publisher     completedPublisher
	repository    tripRepository
	txManager     txManager
}

func New(repository tripRepository, txManager txManager) *Usecase {
	return &Usecase{
		repository: repository,
		txManager:  txManager,
	}
}

func (u *Usecase) WithPublisher(publisher completedPublisher) *Usecase {
	u.publisher = publisher
	return u
}

func (u *Usecase) WithSubscriptions(subscriptions subscriptionCloser) *Usecase {
	u.subscriptions = subscriptions
	return u
}

func (u *Usecase) Execute(ctx context.Context, id uuid.UUID) (trip.Trip, error) {
	now := time.Now().UTC()

	var result trip.Trip

	err := u.txManager.Do(ctx, func(txCtx context.Context) error {
		currentTrip, err := u.repository.GetByID(txCtx, id)
		if err != nil {
			return err
		}

		previousStatus := currentTrip.Status

		if err := currentTrip.Finish(now); err != nil {
			return err
		}

		finishedTrip, err := u.repository.Finish(txCtx, id, now)
		if err != nil {
			return err
		}

		err = u.repository.AddStatusHistory(
			txCtx,
			id,
			&previousStatus,
			trip.StatusCompleted,
			"trip completed",
			now,
		)
		if err != nil {
			return err
		}

		result = finishedTrip

		return nil
	})
	if err != nil {
		return trip.Trip{}, err
	}

	if u.subscriptions != nil {
		u.subscriptions.Complete(result.ID)
	}
	if u.publisher != nil {
		u.publisher.PublishCompleted(ctx, result)
	}
	return result, nil
}
