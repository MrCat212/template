package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"github.com/MrCat212/template/internal/config"
	"github.com/MrCat212/template/internal/container"
)

func main() {
	if err := run(); err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "trip-service").Error(
			"service stopped with error", "error", err,
		)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	listener, err := net.Listen("tcp", cfg.GRPCAddr)
	if err != nil {
		return fmt.Errorf("listen gRPC: %w", err)
	}
	defer listener.Close()

	app, err := container.New(context.Background(), cfg)
	if err != nil {
		return fmt.Errorf("start application: %w", err)
	}

	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	listenErr := serve(stopCtx, app, listener)

	watchdog := time.AfterFunc(cfg.ShutdownTimeout, func() {
		app.Logger.Error("shutdown timeout exceeded; forcing process exit")
		os.Exit(1)
	})
	defer watchdog.Stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	shutdownErr := shutdownServers(shutdownCtx, app)
	closeErr := app.Close(shutdownCtx)
	if closeErr != nil {
		app.Logger.ErrorContext(shutdownCtx, "resource shutdown failed", "error", closeErr)
	}
	app.Logger.Info("server stopped")

	return errors.Join(listenErr, shutdownErr, closeErr)
}

func serve(ctx context.Context, app *container.App, listener net.Listener) error {
	serverErr := make(chan error, 2)
	go func() {
		err := app.Server.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		if err != nil {
			err = fmt.Errorf("HTTP server: %w", err)
		}
		serverErr <- err
	}()
	go func() {
		err := app.GRPCServer.Serve(listener)
		if errors.Is(err, grpc.ErrServerStopped) {
			err = nil
		}
		if err != nil {
			err = fmt.Errorf("gRPC server: %w", err)
		}
		serverErr <- err
	}()
	app.Logger.InfoContext(ctx, "servers started", "http_addr", app.Server.Addr, "grpc_addr", listener.Addr().String())
	select {
	case <-ctx.Done():
		app.Logger.Info("servers stopping")
		return nil
	case err := <-serverErr:
		return err
	}
}

func shutdownServers(ctx context.Context, app *container.App) error {
	app.CloseSubscriptions()
	grpcDone := make(chan struct{})
	go func() {
		app.GRPCServer.GracefulStop()
		close(grpcDone)
	}()

	httpErr := app.Server.Shutdown(ctx)
	if httpErr != nil {
		app.Logger.ErrorContext(ctx, "HTTP shutdown failed", "error", httpErr)
		_ = app.Server.Close()
	}

	select {
	case <-grpcDone:
		return httpErr
	case <-ctx.Done():
		app.Logger.ErrorContext(ctx, "gRPC shutdown deadline exceeded", "error", ctx.Err())
		app.GRPCServer.Stop()
		<-grpcDone
		return errors.Join(httpErr, ctx.Err())
	}
}
