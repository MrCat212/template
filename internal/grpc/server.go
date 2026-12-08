package grpcserver

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/status"

	pb "github.com/MrCat212/template/internal/generated/trip/v1"
	"github.com/MrCat212/template/internal/grpc/interceptor"
	"github.com/MrCat212/template/internal/grpc/trip/addposition"
	"github.com/MrCat212/template/internal/grpc/trip/create"
	"github.com/MrCat212/template/internal/grpc/trip/finish"
	"github.com/MrCat212/template/internal/grpc/trip/get"
	"github.com/MrCat212/template/internal/grpc/trip/listpositions"
	"github.com/MrCat212/template/internal/grpc/trip/watchpositions"
)

type Events interface {
	Created(context.Context, uuid.UUID)
	Completed(context.Context, uuid.UUID)
}

type Service struct {
	pb.UnimplementedTripServiceServer
	create        *create.Handler
	get           *get.Handler
	finish        *finish.Handler
	addPosition   *addposition.Handler
	listPositions *listpositions.Handler
	events        Events
	watch         *watchpositions.Handler
}

func New(create *create.Handler, get *get.Handler, finish *finish.Handler, addPosition *addposition.Handler, listPositions *listpositions.Handler, events Events) *Service {
	return &Service{create: create, get: get, finish: finish, addPosition: addPosition, listPositions: listPositions, events: events}
}

func (s *Service) WithWatch(handler *watchpositions.Handler) *Service {
	s.watch = handler
	return s
}

func (s *Service) WatchTripPositions(req *pb.WatchTripPositionsRequest, stream grpc.ServerStreamingServer[pb.Position]) error {
	if s.watch == nil {
		return status.Error(codes.Unimplemented, "position subscriptions are not configured")
	}
	return s.watch.Handle(req, stream)
}

func (s *Service) CreateTrip(ctx context.Context, req *pb.CreateTripRequest) (*pb.Trip, error) {
	result, err := s.create.Handle(ctx, req)
	if err == nil && s.events != nil {
		s.events.Created(ctx, uuid.MustParse(result.GetId()))
	}
	return result, err
}

func (s *Service) GetTrip(ctx context.Context, req *pb.GetTripRequest) (*pb.Trip, error) {
	return s.get.Handle(ctx, req)
}

func (s *Service) FinishTrip(ctx context.Context, req *pb.FinishTripRequest) (*pb.Trip, error) {
	result, err := s.finish.Handle(ctx, req)
	if err == nil && s.events != nil {
		s.events.Completed(ctx, uuid.MustParse(result.GetId()))
	}
	return result, err
}

func (s *Service) AddPosition(ctx context.Context, req *pb.AddPositionRequest) (*pb.Position, error) {
	return s.addPosition.Handle(ctx, req)
}

func (s *Service) ListPositions(ctx context.Context, req *pb.ListPositionsRequest) (*pb.ListPositionsResponse, error) {
	return s.listPositions.Handle(ctx, req)
}

func NewServer(service *Service, logger *slog.Logger) (*grpc.Server, error) {
	observer, err := interceptor.New(logger, otel.Meter("trip-service.grpc"), otel.Tracer("trip-service.grpc"))
	if err != nil {
		return nil, err
	}
	server := grpc.NewServer(
		grpc.ChainUnaryInterceptor(observer.Unary, interceptor.RecoverUnary(logger)),
		grpc.ChainStreamInterceptor(observer.Stream, interceptor.RecoverStream(logger)),
	)
	pb.RegisterTripServiceServer(server, service)
	healthServer := health.NewServer()
	healthServer.SetServingStatus(pb.TripService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(server, healthServer)
	reflection.Register(server)
	return server, nil
}
