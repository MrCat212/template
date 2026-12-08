package finish_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/MrCat212/template/internal/domain/trip"
	"github.com/MrCat212/template/internal/usecase/trip/finish"
	"github.com/MrCat212/template/internal/usecase/trip/positions/watch"
)

func TestPublishAfterCommit(t *testing.T) {
	for _, commitErr := range []error{nil, errors.New("commit failed")} {
		ctrl := gomock.NewController(t)
		repo := NewMocktripRepository(ctrl)
		tx := NewMocktxManager(ctrl)
		publisher := NewMockcompletedPublisher(ctrl)
		id := uuid.New()
		hub := watch.New(1)
		sub := hub.Subscribe(context.Background(), id)
		committed := false
		item := trip.Trip{ID: id, Status: trip.StatusCompleted}
		repo.EXPECT().GetByID(gomock.Any(), id).Return(trip.Trip{ID: id, Status: trip.StatusActive}, nil)
		repo.EXPECT().Finish(gomock.Any(), id, gomock.Any()).DoAndReturn(func(_ context.Context, _ uuid.UUID, at time.Time) (trip.Trip, error) {
			item.FinishedAt = &at
			return item, nil
		})
		repo.EXPECT().AddStatusHistory(gomock.Any(), id, gomock.Any(), trip.StatusCompleted, "trip completed", gomock.Any()).Return(nil)
		tx.EXPECT().Do(gomock.Any(), gomock.Any()).DoAndReturn(func(ctx context.Context, f func(context.Context) error) error {
			if err := f(ctx); err != nil {
				return err
			}
			if sub.Context().Err() != nil {
				t.Error("stream closed before commit")
			}
			committed = commitErr == nil
			return commitErr
		})
		if commitErr == nil {
			publisher.EXPECT().PublishCompleted(gomock.Any(), gomock.Any()).Do(func(_ context.Context, published trip.Trip) {
				if !committed || published.ID != id {
					t.Error("published before commit or wrong trip")
				}
			})
		}
		_, err := finish.New(repo, tx).WithPublisher(publisher).WithSubscriptions(hub).Execute(context.Background(), id)
		if !errors.Is(err, commitErr) {
			t.Fatalf("unexpected error: %v", err)
		}
		if commitErr == nil && !errors.Is(context.Cause(sub.Context()), watch.ErrFinished) {
			t.Error("stream not closed after commit")
		}
		if commitErr != nil && sub.Context().Err() != nil {
			t.Error("stream closed after rollback")
		}
		hub.Close()
		ctrl.Finish()
	}
}
