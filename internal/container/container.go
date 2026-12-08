package container

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"

	"github.com/MrCat212/template/internal/config"
	"github.com/MrCat212/template/internal/consumer/tripcommands"
	domain "github.com/MrCat212/template/internal/domain/trip"
	"github.com/MrCat212/template/internal/gateway/push"
	api "github.com/MrCat212/template/internal/generated"
	grpcserver "github.com/MrCat212/template/internal/grpc"
	grpcaddposition "github.com/MrCat212/template/internal/grpc/trip/addposition"
	grpccreate "github.com/MrCat212/template/internal/grpc/trip/create"
	grpcfinish "github.com/MrCat212/template/internal/grpc/trip/finish"
	grpcget "github.com/MrCat212/template/internal/grpc/trip/get"
	grpclistpositions "github.com/MrCat212/template/internal/grpc/trip/listpositions"
	"github.com/MrCat212/template/internal/grpc/trip/watchpositions"
	httpserver "github.com/MrCat212/template/internal/http"
	"github.com/MrCat212/template/internal/http/domainerror"
	"github.com/MrCat212/template/internal/http/middleware"
	createhandler "github.com/MrCat212/template/internal/http/trip/create"
	finishhandler "github.com/MrCat212/template/internal/http/trip/finish"
	gethandler "github.com/MrCat212/template/internal/http/trip/get"
	positioncreatehandler "github.com/MrCat212/template/internal/http/trip/positions/create"
	positionlisthandler "github.com/MrCat212/template/internal/http/trip/positions/list"
	"github.com/MrCat212/template/internal/infra/kafka"
	"github.com/MrCat212/template/internal/infra/postgres"
	"github.com/MrCat212/template/internal/infra/telemetry"
	triprepo "github.com/MrCat212/template/internal/repository/trip"
	createuc "github.com/MrCat212/template/internal/usecase/trip/create"
	finishuc "github.com/MrCat212/template/internal/usecase/trip/finish"
	getuc "github.com/MrCat212/template/internal/usecase/trip/get"
	positioncreateuc "github.com/MrCat212/template/internal/usecase/trip/positions/create"
	positionlistuc "github.com/MrCat212/template/internal/usecase/trip/positions/list"
	"github.com/MrCat212/template/internal/usecase/trip/positions/watch"
	workerpositions "github.com/MrCat212/template/internal/worker/positions"
)

type pushGateway interface {
	RequestPosition(context.Context, domain.StaleTrip) error
	Close()
}

const positionStreamBuffer = 32

type App struct {
	subscriptions   *watch.Hub
	consumer        *kafka.Consumer
	producer        *kafka.Producer
	Server          *http.Server
	GRPCServer      *grpc.Server
	Logger          *slog.Logger
	pool            *pgxpool.Pool
	telemetry       *telemetry.Telemetry
	positionWorkers *workerpositions.Pool
	pushClient      pushGateway
}

func New(ctx context.Context, cfg config.Config) (*App, error) {
	signals, err := telemetry.New(ctx, cfg.LogLevel)
	if err != nil {
		return nil, fmt.Errorf("initialize telemetry: %w", err)
	}

	pool, err := postgres.NewPool(ctx, cfg)
	if err != nil {
		_ = signals.Shutdown(ctx)
		return nil, fmt.Errorf("initialize postgres: %w", err)
	}

	repo := triprepo.NewRepository(pool, cfg.DatabaseQueryTimeout)
	tx := postgres.NewTxManager(pool, cfg.DatabaseQueryTimeout)

	pushClient, err := newPushGateway(cfg)
	if err != nil {
		pool.Close()
		_ = signals.Shutdown(ctx)
		return nil, fmt.Errorf("initialize push gateway: %w", err)
	}

	positionWorkers, err := workerpositions.New(
		repo,
		pushClient,
		signals.Logger,
		workerpositions.Config{
			CheckInterval:  cfg.PositionCheckInterval,
			StaleAfter:     cfg.PositionStaleAfter,
			Workers:        cfg.PositionWorkers,
			QueueSize:      cfg.PositionQueueSize,
			ScanBatchSize:  cfg.PositionScanBatchSize,
			RequestTimeout: cfg.PushRequestTimeout,
		},
		nil,
	)
	if err != nil {
		pushClient.Close()
		pool.Close()
		_ = signals.Shutdown(ctx)
		return nil, fmt.Errorf("initialize position workers: %w", err)
	}

	createUsecase := createuc.New(repo, tx).WithInbox(repo)
	getUsecase := getuc.New(repo)
	producer, err := kafka.NewProducer(cfg.BrokerBrokers, cfg.TripEventsTopic, cfg.BrokerRequestTimeout, signals.Logger)
	if err != nil {
		pushClient.Close()
		pool.Close()
		_ = signals.Shutdown(ctx)
		return nil, fmt.Errorf("initialize Kafka producer: %w", err)
	}
	subscriptions := watch.New(positionStreamBuffer)
	finishUsecase := finishuc.New(repo, tx).WithPublisher(producer).WithSubscriptions(subscriptions)
	positionCreateUsecase := positioncreateuc.New(repo, tx, positionWorkers).WithMetrics(signals).WithPublisher(subscriptions)
	positionListUsecase := positionlistuc.New(repo)

	create := createhandler.New(createUsecase, signals)
	get := gethandler.New(getUsecase)
	finish := finishhandler.New(finishUsecase, signals)
	positionCreate := positioncreatehandler.New(positionCreateUsecase)
	positionList := positionlisthandler.New(positionListUsecase)

	grpcService := grpcserver.New(
		grpccreate.New(createUsecase), grpcget.New(getUsecase), grpcfinish.New(finishUsecase),
		grpcaddposition.New(positionCreateUsecase), grpclistpositions.New(positionListUsecase), signals,
	).WithWatch(watchpositions.New(getUsecase, subscriptions))
	grpcServer, err := grpcserver.NewServer(grpcService, signals.Logger)
	if err != nil {
		producer.Close()
		pushClient.Close()
		pool.Close()
		_ = signals.Shutdown(ctx)
		return nil, fmt.Errorf("initialize gRPC server: %w", err)
	}

	apiServer := httpserver.New(create, get, finish, positionCreate, positionList, pool, cfg.DatabaseQueryTimeout)
	router := chi.NewRouter()
	router.Use(middleware.Recover(signals.Logger))
	router.Use(middleware.Tracing())
	router.Use(middleware.Logging(signals.Logger))
	router.Use(middleware.Metrics(signals))

	handler := api.HandlerWithOptions(apiServer, api.ChiServerOptions{
		BaseRouter:       router,
		ErrorHandlerFunc: domainerror.HandleAPIError,
	})

	commandHandler, err := tripcommands.New(createUsecase, producer, signals, signals.Logger, cfg.TripCommandsDLQTopic)
	if err != nil {
		producer.Close()
		pushClient.Close()
		pool.Close()
		_ = signals.Shutdown(ctx)
		return nil, fmt.Errorf("initialize command handler: %w", err)
	}
	consumer, err := kafka.NewConsumer(kafka.ConsumerConfig{
		Brokers: cfg.BrokerBrokers, Topic: cfg.TripCommandsTopic,
		Group: cfg.ConsumerGroup, Timeout: cfg.BrokerRequestTimeout, BatchSize: cfg.ConsumerBatchSize, LagInterval: cfg.ConsumerLagInterval,
	}, commandHandler, signals.Logger)
	if err != nil {
		producer.Close()
		pushClient.Close()
		pool.Close()
		_ = signals.Shutdown(ctx)
		return nil, fmt.Errorf("initialize Kafka consumer: %w", err)
	}
	consumer.Start(ctx)
	positionWorkers.Start()

	return &App{
		subscriptions:   subscriptions,
		consumer:        consumer,
		producer:        producer,
		Logger:          signals.Logger,
		GRPCServer:      grpcServer,
		pool:            pool,
		telemetry:       signals,
		positionWorkers: positionWorkers,
		pushClient:      pushClient,
		Server: &http.Server{
			Addr:              cfg.HTTPAddr,
			Handler:           handler,
			ReadTimeout:       cfg.HTTPReadTimeout,
			ReadHeaderTimeout: cfg.HTTPReadHeaderTimeout,
			WriteTimeout:      cfg.HTTPWriteTimeout,
			IdleTimeout:       cfg.HTTPIdleTimeout,
		},
	}, nil
}

func (a *App) CloseSubscriptions() {
	a.subscriptions.Close()
}

func (a *App) Close(ctx context.Context) error {
	a.CloseSubscriptions()
	consumerErr := a.consumer.Close(ctx)
	stopErr := a.positionWorkers.Stop(ctx)
	a.pushClient.Close()
	a.producer.Close()
	a.pool.Close()
	return errors.Join(consumerErr, stopErr, a.telemetry.Shutdown(ctx))
}

func newPushGateway(cfg config.Config) (pushGateway, error) {
	if cfg.PushTransport == "http" {
		return push.New(cfg.PushHTTPURL, cfg.PushRequestTimeout)
	}
	return push.NewGRPC(cfg.PushGRPCAddr, cfg.PushRequestTimeout)
}
