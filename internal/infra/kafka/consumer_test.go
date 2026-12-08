package kafka

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
	"go.uber.org/mock/gomock"
)

func TestPartitionProgress(t *testing.T) {
	ctrl := gomock.NewController(t)
	handler := NewMockcommandHandler(ctrl)
	c := &Consumer{handler: handler, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	first := &kgo.Record{Partition: 0, Offset: 0}
	bad := &kgo.Record{Partition: 0, Offset: 1}
	skipped := &kgo.Record{Partition: 0, Offset: 2}
	other := &kgo.Record{Partition: 1, Offset: 0}
	failure := errors.New("DLQ unavailable")
	gomock.InOrder(handler.EXPECT().Process(gomock.Any(), first).Return(nil), handler.EXPECT().Process(gomock.Any(), bad).Return(failure))
	handler.EXPECT().Process(gomock.Any(), other).Return(nil)
	completed, err := c.processBatch(context.Background(), context.Background(), []*kgo.Record{first, bad, skipped, other})
	if !errors.Is(err, failure) || len(completed) != 2 {
		t.Fatalf("unexpected batch result: %v %v", completed, err)
	}
	for _, item := range completed {
		if item != first && item != other {
			t.Error("committed failed or unprocessed record")
		}
	}
}

func TestPartitionContinuesAfterDLQ(t *testing.T) {
	handler := NewMockcommandHandler(gomock.NewController(t))
	c := &Consumer{handler: handler}
	first := &kgo.Record{Partition: 0, Offset: 0}
	next := &kgo.Record{Partition: 0, Offset: 1}
	gomock.InOrder(handler.EXPECT().Process(gomock.Any(), first).Return(nil), handler.EXPECT().Process(gomock.Any(), next).Return(nil))
	completed, err := c.processBatch(context.Background(), context.Background(), []*kgo.Record{first, next})
	if err != nil || len(completed) != 1 || completed[0] != next {
		t.Fatalf("unexpected batch result: %v %v", completed, err)
	}
}

func TestPartitionShutdown(t *testing.T) {
	handler := NewMockcommandHandler(gomock.NewController(t))
	c := &Consumer{handler: handler}
	first := &kgo.Record{Partition: 0, Offset: 0}
	next := &kgo.Record{Partition: 0, Offset: 1}
	pollCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	handler.EXPECT().Process(gomock.Any(), first).DoAndReturn(func(ctx context.Context, _ *kgo.Record) error {
		cancel()
		if ctx.Err() != nil {
			t.Error("current processing was interrupted")
		}
		return nil
	})
	completed, err := c.processBatch(pollCtx, context.Background(), []*kgo.Record{first, next})
	if err != nil || len(completed) != 1 || completed[0] != first {
		t.Fatalf("unexpected shutdown result: %v %v", completed, err)
	}
}
