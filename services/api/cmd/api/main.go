package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"btc-gateway/api/internal/config"
	"btc-gateway/api/internal/invoice"
	"btc-gateway/api/internal/observability"
	"btc-gateway/api/internal/provider"
	"btc-gateway/api/internal/rates"
	"btc-gateway/api/internal/redisclient"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/websocket"
	"btc-gateway/api/internal/withdrawal"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		panic(err)
	}

	logger := observability.NewLogger("btc-gateway-api", cfg.Network)
	shutdownTracer, err := observability.InitTracer("btc-gateway-api", cfg.OtelEndpoint)
	if err != nil {
		logger.Error("init_tracer_failed", slog.String("error", err.Error()))
	} else {
		defer func() { _ = shutdownTracer(context.Background()) }()
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		logger.Error("pg_parse_config_failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	poolCfg.MaxConns = cfg.PGMaxConns
	if poolCfg.MaxConns <= 0 {
		poolCfg.MaxConns = 25
	}
	poolCfg.MinConns = cfg.PGMinConns
	if poolCfg.MinConns <= 0 {
		poolCfg.MinConns = 4
	}
	if poolCfg.MinConns > poolCfg.MaxConns {
		poolCfg.MinConns = poolCfg.MaxConns
	}
	poolCfg.MaxConnLifetime = 30 * time.Minute
	poolCfg.MaxConnIdleTime = 5 * time.Minute
	poolCfg.HealthCheckPeriod = 30 * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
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

	redisClient, err := redisclient.New(cfg.RedisURL)
	if err != nil {
		logger.Error("redis_init_failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	defer redisClient.Close()

	providerMgr, localRPC, err := provider.BuildManagerFromConfig(cfg, logger, func(mc *provider.ManagerConfig) {
		mc.OnHealthUpdate = func(cbCtx context.Context, snap provider.ManagerSnapshot) {
			for _, p := range snap.Providers {
				_ = repo.PersistProviderHealth(cbCtx, repository.ProviderHealthInput{
					Network:        snap.Network,
					Name:           p.Name,
					Kind:           p.Kind,
					EndpointLabel:  p.EndpointLabel,
					Priority:       p.Priority,
					SupportsWS:     p.Capabilities.SupportsWebSocket,
					SupportsScan:   p.Capabilities.SupportsBlockScan,
					Status:         string(p.Status),
					Score:          p.Score,
					BlockHeight:    p.BlockHeight,
					TipHash:        p.TipHash,
					LagBlocks:      p.LagBlocks,
					LatencyMS:      int(p.LatencyMS),
					WSConnected:    p.WSConnected,
					HashConsistent: p.HashConsistent,
					CircuitState:   string(p.CircuitState),
					RequestsTotal:  p.RequestsTotal,
					RequestsFailed: p.RequestsFailed,
					RateLimitHits:  p.RateLimitHits,
					ErrorMessage:   p.LastError,
				})
			}
		}
		mc.OnFailover = func(cbCtx context.Context, evt provider.FailoverEvent) {
			_ = repo.RecordProviderFailover(cbCtx, evt.Network, evt.FromProvider, evt.ToProvider, evt.Reason, evt.FromScore, evt.ToScore, evt.VerifiedHeight)
		}
	})
	if err != nil {
		logger.Error("provider_manager_init_failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	go providerMgr.RunHealthLoop(ctx)

	logger.Info("api_provider_mode_ready",
		slog.String("provider_mode", cfg.ProviderMode),
		slog.Int("provider_count", len(providerMgr.Providers())),
	)

	solMgr, err := provider.BuildSolanaManagerFromConfig(cfg, logger, func(sc *provider.SolanaManagerConfig) {
		sc.OnHealthUpdate = func(cbCtx context.Context, snap provider.SolanaManagerSnapshot) {
			for _, p := range snap.Providers {
				_ = repo.PersistChainProviderHealth(cbCtx, "solana", snap.Network, p.Name, p.Kind, p.EndpointLabel, p.Priority, p.WSConnected, string(p.Status), p.Score, int64(p.ConfirmedSlot), int(p.LatencyMS))
			}
		}
		sc.OnFailover = func(cbCtx context.Context, evt provider.FailoverEvent) {
			logger.Warn("solana_failover_event", slog.String("from", evt.FromProvider), slog.String("to", evt.ToProvider), slog.String("reason", evt.Reason))
		}
	})
	if err != nil {
		logger.Error("solana_provider_manager_init_failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	go solMgr.RunHealthLoop(ctx)

	ratesSvc := rates.NewService(cfg.ExchangeRateMode, redisClient)
	priceFeed := rates.NewPriceFeed(cfg.ExchangeRateMode, redisClient, logger)
	go priceFeed.Run(ctx)
	invoiceSvc := invoice.NewService(repo, ratesSvc, cfg.Network, cfg.PublicBaseURL)
	withdrawSvc := withdrawal.NewServiceWithProvider(repo, providerMgr, cfg.Network, withdrawal.PlatformFeeConfig{
		FeeBPS:                  cfg.PlatformFeeBPS,
		TreasuryXpub:            cfg.PlatformTreasuryXpub,
		TreasuryAddress:         cfg.PlatformTreasuryAddress,
		MinSats:                 cfg.PlatformFeeMinSats,
		MaxSingleWithdrawalSats: cfg.MaxSingleWithdrawalSats,
	})
	hub := websocket.NewHub(cfg.AllowedOrigin)

	go listenPostgresEvents(ctx, cfg.DatabaseURL, hub, logger)

	if cfg.Network == "regtest" && localRPC != nil {
		go func() {
			bgCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			if _, err := localRPC.EnsureRegtestMinerWallet(bgCtx, cfg.RegtestMinerWallet); err != nil {
				logger.Warn("regtest_miner_init_pending", slog.String("error", err.Error()))
			}
		}()
	}

	hypeMgr, err := provider.BuildHyperEVMManagerFromConfig(cfg, logger)
	if err != nil {
		logger.Error("hyperevm_provider_manager_init_failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	go hypeMgr.RunHealthLoop(ctx)

	srv := NewServer(cfg, repo, redisClient, localRPC, providerMgr, solMgr, ratesSvc, priceFeed, invoiceSvc, withdrawSvc, hub, logger)
	srv.hypeMgr = hypeMgr
	handler := observability.HTTPMiddleware(logger)(srv.Router())

	httpServer := &http.Server{
		Addr:              cfg.APIListenAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      0, // Required for long-lived SSE / WebSocket connections
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		logger.Info("api_listening", slog.String("addr", cfg.APIListenAddr))
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("http_server_failed", slog.String("error", err.Error()))
			os.Exit(1)
		}
	}()

	<-ctx.Done()
	logger.Info("api_shutting_down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutCtx)
}

func listenPostgresEvents(ctx context.Context, dbURL string, hub *websocket.Hub, logger *slog.Logger) {
	for {
		if ctx.Err() != nil {
			return
		}
		conn, err := pgx.Connect(ctx, dbURL)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			continue
		}
		if _, err := conn.Exec(ctx, "LISTEN "+repository.NotifyChannel); err != nil {
			_ = conn.Close(context.Background())
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
			continue
		}

		for {
			notif, err := conn.WaitForNotification(ctx)
			if err != nil {
				logger.Warn("pg_notify_reconnect", slog.String("error", err.Error()))
				break
			}
			var env websocket.EventEnvelope
			if json.Unmarshal([]byte(notif.Payload), &env) == nil {
				hub.Broadcast(env)
			}
		}
		_ = conn.Close(context.Background())
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
