package push

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/push/v1"
)

type pushStub struct {
	pb.UnimplementedPushServiceServer
	send func(context.Context, *pb.SendPushRequest) (*pb.SendPushResponse, error)
}

func (s *pushStub) SendPush(ctx context.Context, req *pb.SendPushRequest) (*pb.SendPushResponse, error) {
	return s.send(ctx, req)
}

func testGRPCClient(t *testing.T, timeout time.Duration, stub *pushStub) *GRPCClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	pb.RegisterPushServiceServer(server, stub)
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
	client, err := newGRPC("passthrough:///push", timeout,
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client
}

func TestGRPCRequestPosition(t *testing.T) {
	item := trip.StaleTrip{ID: uuid.New(), DriverID: uuid.New()}
	received := make(chan *pb.SendPushRequest, 2)
	client := testGRPCClient(t, time.Second, &pushStub{
		send: func(_ context.Context, req *pb.SendPushRequest) (*pb.SendPushResponse, error) {
			received <- req
			return &pb.SendPushResponse{MessageId: uuid.NewString()}, nil
		},
	})
	for range 2 {
		if err := client.RequestPosition(context.Background(), item); err != nil {
			t.Fatal(err)
		}
		req := <-received
		if _, err := uuid.Parse(req.GetRequestId()); err != nil {
			t.Fatalf("invalid request id: %v", err)
		}
		if req.GetRecipientId() != item.DriverID.String() || req.GetKind().String() != "PUSH_KIND_REQUEST_POSITION" || req.GetData()["trip_id"] != item.ID.String() {
			t.Fatalf("unexpected push: %v", req)
		}
	}
}

func TestGRPCStatusCodes(t *testing.T) {
	for _, code := range []codes.Code{codes.Unavailable, codes.DeadlineExceeded, codes.ResourceExhausted} {
		t.Run(code.String(), func(t *testing.T) {
			client := testGRPCClient(t, time.Second, &pushStub{
				send: func(context.Context, *pb.SendPushRequest) (*pb.SendPushResponse, error) {
					return nil, status.Error(code, "stub failure")
				},
			})
			err := client.RequestPosition(context.Background(), trip.StaleTrip{ID: uuid.New(), DriverID: uuid.New()})
			if status.Code(err) != code {
				t.Fatalf("expected %s, got %v", code, err)
			}
		})
	}
}

func TestGRPCDeadline(t *testing.T) {
	client := testGRPCClient(t, 100*time.Millisecond, &pushStub{
		send: func(ctx context.Context, _ *pb.SendPushRequest) (*pb.SendPushResponse, error) {
			<-ctx.Done()
			return nil, status.FromContextError(ctx.Err()).Err()
		},
	})
	err := client.RequestPosition(context.Background(), trip.StaleTrip{ID: uuid.New(), DriverID: uuid.New()})
	if status.Code(err) != codes.DeadlineExceeded || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}

func TestGRPCCanceled(t *testing.T) {
	client := testGRPCClient(t, time.Second, &pushStub{
		send: func(ctx context.Context, _ *pb.SendPushRequest) (*pb.SendPushResponse, error) {
			<-ctx.Done()
			return nil, status.FromContextError(ctx.Err()).Err()
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := client.RequestPosition(ctx, trip.StaleTrip{ID: uuid.New(), DriverID: uuid.New()})
	if status.Code(err) != codes.Canceled || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected canceled, got %v", err)
	}
}

func TestGRPCInvalidConfig(t *testing.T) {
	for _, tc := range []struct {
		addr    string
		timeout time.Duration
	}{{"", time.Second}, {"localhost:9095", 0}} {
		client, err := NewGRPC(tc.addr, tc.timeout)
		if err == nil {
			client.Close()
			t.Fatal("expected invalid configuration")
		}
	}
}
