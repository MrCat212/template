package push

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/MrCat212/template/internal/domain/trip"
	pb "github.com/MrCat212/template/internal/generated/push/v1"
)

type GRPCClient struct {
	conn     *grpc.ClientConn
	client   pb.PushServiceClient
	timeout  time.Duration
	duration metric.Float64Histogram
}

func NewGRPC(addr string, timeout time.Duration) (*GRPCClient, error) {
	return newGRPC(addr, timeout)
}

func newGRPC(addr string, timeout time.Duration, opts ...grpc.DialOption) (*GRPCClient, error) {
	if strings.TrimSpace(addr) == "" || timeout <= 0 {
		return nil, fmt.Errorf("invalid push gRPC address or timeout")
	}
	duration, err := otel.Meter("trip-service.gateway.push").Float64Histogram("rpc.client.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create push duration metric: %w", err)
	}
	options := append([]grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}, opts...)
	conn, err := grpc.NewClient(addr, options...)
	if err != nil {
		return nil, fmt.Errorf("create push gRPC client: %w", err)
	}
	return &GRPCClient{conn: conn, client: pb.NewPushServiceClient(conn), timeout: timeout, duration: duration}, nil
}

func (c *GRPCClient) RequestPosition(ctx context.Context, item trip.StaleTrip) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	method := pb.PushService_SendPush_FullMethodName
	ctx, span := otel.Tracer("trip-service.gateway.push").Start(ctx, method,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("rpc.system", "grpc"), attribute.String("rpc.method", method)))
	defer span.End()

	md, _ := metadata.FromOutgoingContext(ctx)
	md = md.Copy()
	otel.GetTextMapPropagator().Inject(ctx, outgoingCarrier(md))
	ctx = metadata.NewOutgoingContext(ctx, md)

	started := time.Now()
	_, err := c.client.SendPush(ctx, &pb.SendPushRequest{
		RequestId:   uuid.NewString(),
		RecipientId: item.DriverID.String(),
		Kind:        pb.PushKind_PUSH_KIND_REQUEST_POSITION,
		Data:        map[string]string{"trip_id": item.ID.String()},
	})
	code := status.Code(err)
	attrs := []attribute.KeyValue{
		attribute.String("rpc.method", method),
		attribute.Int("rpc.grpc.status_code", int(code)),
	}
	c.duration.Record(ctx, time.Since(started).Seconds(), metric.WithAttributes(attrs...))
	span.SetAttributes(attrs...)
	if err == nil {
		return nil
	}
	span.SetStatus(otelcodes.Error, code.String())
	span.RecordError(err)
	if code == codes.Canceled || code == codes.DeadlineExceeded {
		if cause := ctx.Err(); cause != nil {
			return fmt.Errorf("send push gRPC: %w: %w", err, cause)
		}
	}
	return fmt.Errorf("send push gRPC: %w", err)
}

func (c *GRPCClient) Close() {
	_ = c.conn.Close()
}

type outgoingCarrier metadata.MD

func (c outgoingCarrier) Get(key string) string {
	values := metadata.MD(c).Get(key)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func (c outgoingCarrier) Set(key, value string) { metadata.MD(c).Set(key, value) }

func (c outgoingCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for key := range c {
		keys = append(keys, key)
	}
	return keys
}
