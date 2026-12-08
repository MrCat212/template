package interceptor

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

type Observer struct {
	logger   *slog.Logger
	tracer   trace.Tracer
	duration metric.Float64Histogram
}

func New(logger *slog.Logger, meter metric.Meter, tracer trace.Tracer) (*Observer, error) {
	duration, err := meter.Float64Histogram("rpc.server.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create gRPC duration histogram: %w", err)
	}
	return &Observer{logger: logger, tracer: tracer, duration: duration}, nil
}

func (o *Observer) start(ctx context.Context, method string) (context.Context, func(error)) {
	md, _ := metadata.FromIncomingContext(ctx)
	ctx = otel.GetTextMapPropagator().Extract(ctx, metadataCarrier(md))
	ctx, span := o.tracer.Start(ctx, method, trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(attribute.String("rpc.system", "grpc"), attribute.String("rpc.method", method)))
	started := time.Now()
	return ctx, func(err error) {
		code := status.Code(err)
		elapsed := time.Since(started)
		attrs := []attribute.KeyValue{
			attribute.String("rpc.method", method),
			attribute.Int("rpc.grpc.status_code", int(code)),
		}
		o.duration.Record(ctx, elapsed.Seconds(), metric.WithAttributes(attrs...))
		span.SetAttributes(attrs...)
		if code != codes.OK {
			span.SetStatus(otelcodes.Error, code.String())
		}
		o.logger.InfoContext(ctx, "gRPC request handled", "method", method, "status", code.String(), "duration", elapsed)
		span.End()
	}
}

func (o *Observer) Unary(ctx context.Context, req any, info *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
	ctx, finish := o.start(ctx, info.FullMethod)
	response, err := next(ctx, req)
	finish(err)
	return response, err
}

func (o *Observer) Stream(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, next grpc.StreamHandler) error {
	ctx, finish := o.start(stream.Context(), info.FullMethod)
	err := next(srv, &contextStream{ServerStream: stream, ctx: ctx})
	finish(err)
	return err
}

func RecoverUnary(logger *slog.Logger) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (response any, err error) {
		defer recoverPanic(ctx, logger, &err)
		return next(ctx, req)
	}
}

func RecoverStream(logger *slog.Logger) grpc.StreamServerInterceptor {
	return func(srv any, stream grpc.ServerStream, _ *grpc.StreamServerInfo, next grpc.StreamHandler) (err error) {
		defer recoverPanic(stream.Context(), logger, &err)
		return next(srv, stream)
	}
}

func recoverPanic(ctx context.Context, logger *slog.Logger, err *error) {
	if value := recover(); value != nil {
		logger.ErrorContext(ctx, "gRPC panic recovered", "panic", fmt.Sprint(value), "stack", string(debug.Stack()))
		*err = status.Error(codes.Internal, "internal server error")
	}
}

type contextStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (s *contextStream) Context() context.Context { return s.ctx }

type metadataCarrier metadata.MD

func (c metadataCarrier) Get(key string) string {
	values := metadata.MD(c).Get(key)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func (c metadataCarrier) Set(key, value string) { metadata.MD(c).Set(key, value) }

func (c metadataCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for key := range c {
		keys = append(keys, key)
	}
	return keys
}
