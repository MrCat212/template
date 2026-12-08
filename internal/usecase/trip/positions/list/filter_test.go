package list_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/mock/gomock"

	"github.com/MrCat212/template/internal/domain/trip"
	"github.com/MrCat212/template/internal/usecase/trip/positions/list"
)

func TestExecuteFiltered(t *testing.T) {
	repo := NewMockpositionRepository(gomock.NewController(t))
	u := list.New(repo)
	id := uuid.New()
	now := time.Now().UTC()
	end := now.Add(time.Second)
	repo.EXPECT().ListPositions(gomock.Any(), id).Return([]trip.Position{
		{ID: 1, RecordedAt: now.Add(-time.Second)},
		{ID: 2, RecordedAt: now},
		{ID: 3, RecordedAt: end},
		{ID: 4, RecordedAt: end.Add(time.Second)},
	}, nil).Times(2)
	got, err := u.ExecuteFiltered(context.Background(), id, list.Filter{From: &now, To: &end})
	if err != nil || len(got) != 2 || got[0].ID != 2 || got[1].ID != 3 {
		t.Fatalf("got %v, %v", got, err)
	}
	got, err = u.ExecuteFiltered(context.Background(), id, list.Filter{From: &now, Limit: 1})
	if err != nil || len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
	for _, filter := range []list.Filter{{Limit: -1}, {From: &end, To: &now}} {
		var validation *trip.ValidationError
		if _, err := u.ExecuteFiltered(context.Background(), id, filter); !errors.As(err, &validation) {
			t.Fatalf("got %v", err)
		}
	}
}
