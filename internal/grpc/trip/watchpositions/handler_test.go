package watchpositions

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.uber.org/goleak"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/trip/v1"
	"github.com/MrCat212/template/internal/usecase/trip/positions/watch"
)

type testService struct {
	pb.UnimplementedTripServiceServer
	handler *Handler
}

func (s *testService) WatchTripPositions(req *pb.WatchTripPositionsRequest, stream grpc.ServerStreamingServer[pb.Position]) error {
	return s.handler.Handle(req, stream)
}

func testClient(t *testing.T, hub *watch.Hub, repo getter) pb.TripServiceClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	pb.RegisterTripServiceServer(server, &testService{handler: New(repo, hub)})
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		server.Stop()
		_ = listener.Close()
		<-done
	})
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return pb.NewTripServiceClient(conn)
}

func subscribe(t *testing.T, ctx context.Context, client pb.TripServiceClient, id uuid.UUID) grpc.ServerStreamingClient[pb.Position] {
	t.Helper()
	stream, err := client.WatchTripPositions(ctx, &pb.WatchTripPositionsRequest{TripId: id.String()})
	if err != nil {
		t.Fatal(err)
	}
	header, err := stream.Header()
	if err != nil || len(header.Get("trip-position-stream")) != 1 {
		t.Fatalf("subscription not ready: %v", err)
	}
	return stream
}

func TestWatchPositions(t *testing.T) {
	t.Cleanup(func() { goleak.VerifyNone(t) })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hub := watch.New(4)
	defer hub.Close()
	id := uuid.New()
	repo := NewMockgetter(gomock.NewController(t))
	repo.EXPECT().Execute(gomock.Any(), id).Return(trip.Trip{ID: id, Status: trip.StatusActive}, nil).Times(2)
	client := testClient(t, hub, repo)
	first := subscribe(t, ctx, client, id)
	second := subscribe(t, ctx, client, id)
	hub.Publish(trip.Position{ID: 1, TripID: id, RecordedAt: time.Now().UTC()})
	for _, stream := range []grpc.ServerStreamingClient[pb.Position]{first, second} {
		got, err := stream.Recv()
		if err != nil || got.GetId() != 1 || got.GetTripId() != id.String() {
			t.Fatalf("position delivery failed: %v %v", got, err)
		}
	}
	hub.Complete(id)
	for _, stream := range []grpc.ServerStreamingClient[pb.Position]{first, second} {
		if _, err := stream.Recv(); !errors.Is(err, io.EOF) {
			t.Fatalf("finish must close the stream: %v", err)
		}
	}
}

func TestWatchCancellationAndShutdown(t *testing.T) {
	t.Cleanup(func() { goleak.VerifyNone(t) })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hub := watch.New(4)
	defer hub.Close()
	id := uuid.New()
	repo := NewMockgetter(gomock.NewController(t))
	repo.EXPECT().Execute(gomock.Any(), id).Return(trip.Trip{ID: id, Status: trip.StatusActive}, nil).Times(2)
	client := testClient(t, hub, repo)
	clientCtx, disconnect := context.WithCancel(ctx)
	defer disconnect()
	first := subscribe(t, clientCtx, client, id)
	second := subscribe(t, ctx, client, id)
	disconnect()
	if _, err := first.Recv(); status.Code(err) != codes.Canceled {
		t.Fatalf("unexpected cancellation: %v", err)
	}
	hub.Close()
	if _, err := second.Recv(); status.Code(err) != codes.Unavailable {
		t.Fatalf("unexpected shutdown: %v", err)
	}
}

func TestSlowSubscriber(t *testing.T) {
	t.Cleanup(func() { goleak.VerifyNone(t) })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hub := watch.New(1)
	defer hub.Close()
	id := uuid.New()
	sub := hub.Subscribe(ctx, id)
	entered := make(chan struct{})
	finished := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- sendPositions(sub, func(*pb.Position) error {
			close(entered)
			defer close(finished)
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	hub.Publish(trip.Position{TripID: id})
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal("sender did not start")
	}
	hub.Publish(trip.Position{TripID: id})
	hub.Publish(trip.Position{TripID: id})
	select {
	case err := <-result:
		if status.Code(err) != codes.ResourceExhausted {
			t.Fatalf("unexpected overflow status: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("slow client blocked the handler")
	}
	cancel()
	<-finished
}
