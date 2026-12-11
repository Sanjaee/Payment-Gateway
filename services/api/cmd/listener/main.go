package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/blockchain"
	"btc-gateway/api/internal/config"
	"btc-gateway/api/internal/invoice"
	"btc-gateway/api/internal/observability"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/webhook"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	logger := observability.NewLogger("btc-gateway-listener", cfg.Network)
	shutdownTracer, err := observability.InitTracer("btc-gateway-listener", cfg.OtelEndpoint)
	if err != nil {
		logger.Error("init_tracer_failed", slog.String("error", err.Error()))
	} else {
		defer func() { _ = shutdownTracer(context.Background()) }()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("pg_connect_failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	defer pool.Close()

	repo := repository.New(pool)
	if err := repo.ApplyMigrations(ctx, cfg.MigrationsDir); err != nil {
		logger.Error("migrations_failed", slog.String("error", err.Error()))
		os.Exit(1)
	}

	rpc := bitcoin.NewRPCClient(cfg.BitcoinRPCURL, cfg.BitcoinRPCUser, cfg.BitcoinRPCPass)
	scanner := blockchain.NewScanner(
		cfg.Network,
		rpc,
		repo,
		cfg.ZmqRawTxAddr,
		cfg.ZmqHashBlockAddr,
		time.Duration(cfg.ScannerPollSeconds)*time.Second,
		logger,
	)
	webhookWorker := webhook.NewWorker(repo, cfg.WebhookEncKey, cfg.Network, logger)

	logger.Info("listener_started",
		slog.String("zmq_rawtx", cfg.ZmqRawTxAddr),
		slog.String("zmq_hashblock", cfg.ZmqHashBlockAddr),
		slog.Int("poll_seconds", cfg.ScannerPollSeconds),
	)

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		scanner.Run(ctx)
	}()
	go func() {
		defer wg.Done()
		invoice.RunExpirationWorker(ctx, repo, cfg.Network, logger)
	}()
	go func() {
		defer wg.Done()
		webhookWorker.Run(ctx)
	}()

	<-ctx.Done()
	logger.Info("listener_shutting_down")
	wg.Wait()
}
