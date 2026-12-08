package interceptor

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestUnaryRecoveryAndMetrics(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() {
		if err := provider.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	observer, err := New(logger, provider.Meter("test"), noop.NewTracerProvider().Tracer("test"))
	if err != nil {
		t.Fatal(err)
	}
	info := &grpc.UnaryServerInfo{FullMethod: "/tripgo.trip.v1.TripService/GetTrip"}
	recovery := RecoverUnary(logger)
	call := func(next grpc.UnaryHandler) (any, error) {
		return observer.Unary(ctx, nil, info, func(ctx context.Context, req any) (any, error) {
			return recovery(ctx, req, info, next)
		})
	}
	_, err = call(func(context.Context, any) (any, error) { panic("private information") })
	if status.Code(err) != codes.Internal || status.Convert(err).Message() != "internal server error" {
		t.Fatalf("unexpected panic response: %v", err)
	}
	result, err := call(func(context.Context, any) (any, error) { return "ok", nil })
	if err != nil || result != "ok" {
		t.Fatalf("next request failed: %v, %v", result, err)
	}
	var data metricdata.ResourceMetrics
	if err := reader.Collect(ctx, &data); err != nil {
		t.Fatal(err)
	}
	assertDuration(t, data)
}

func assertDuration(t *testing.T, data metricdata.ResourceMetrics) {
	t.Helper()
	counts := make(map[int64]uint64)
	for _, scope := range data.ScopeMetrics {
		for _, item := range scope.Metrics {
			if item.Name != "rpc.server.duration" {
				continue
			}
			histogram, ok := item.Data.(metricdata.Histogram[float64])
			if !ok {
				t.Fatalf("unexpected metric: %T", item.Data)
			}
			for _, point := range histogram.DataPoints {
				for _, attr := range point.Attributes.ToSlice() {
					if attr.Key == "rpc.grpc.status_code" {
						counts[attr.Value.AsInt64()] += point.Count
					}
				}
			}
		}
	}
	if counts[int64(codes.OK)] != 1 || counts[int64(codes.Internal)] != 1 {
		t.Fatalf("unexpected observations: %v", counts)
	}
}

func TestMetadataCarrier(t *testing.T) {
	carrier := metadataCarrier{}
	otel.GetTextMapPropagator().Inject(context.Background(), carrier)
	carrier.Set("traceparent", "test-value")
	if carrier.Get("traceparent") != "test-value" || carrier.Get("absent") != "" || len(carrier.Keys()) != 1 {
		t.Fatal("invalid metadata carrier")
	}
}

func TestTraceContextPropagation(t *testing.T) {
	previous := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() { otel.SetTextMapPropagator(previous) })
	provider := sdktrace.NewTracerProvider()
	ctx := context.Background()
	t.Cleanup(func() {
		if err := provider.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	})
	tracer := provider.Tracer("trace-test")
	parentCtx, parent := tracer.Start(ctx, "client")
	defer parent.End()
	md := metadata.MD{}
	otel.GetTextMapPropagator().Inject(parentCtx, metadataCarrier(md))
	incoming := metadata.NewIncomingContext(ctx, md)
	observer, err := New(slog.New(slog.NewTextHandler(io.Discard, nil)), otel.Meter("trace-test"), tracer)
	if err != nil {
		t.Fatal(err)
	}
	_, err = observer.Unary(incoming, nil, &grpc.UnaryServerInfo{FullMethod: "/test/Method"}, func(ctx context.Context, _ any) (any, error) {
		child := trace.SpanContextFromContext(ctx)
		if child.TraceID() != parent.SpanContext().TraceID() || child.SpanID() == parent.SpanContext().SpanID() {
			t.Error("gRPC interceptor did not continue incoming trace")
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
