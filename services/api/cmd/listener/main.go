package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"btc-gateway/api/internal/blockchain"
	"btc-gateway/api/internal/config"
	"btc-gateway/api/internal/invoice"
	"btc-gateway/api/internal/observability"
	"btc-gateway/api/internal/provider"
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

	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		logger.Error("pg_parse_config_failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
	maxConns := cfg.PGMaxConns
	if maxConns <= 0 || maxConns > 15 {
		maxConns = 15
	}
	poolCfg.MaxConns = maxConns
	minConns := cfg.PGMinConns
	if minConns <= 0 {
		minConns = 2
	}
	if minConns > maxConns {
		minConns = maxConns
	}
	poolCfg.MinConns = minConns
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

	var reconciler *blockchain.Reconciler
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
			if reconciler != nil {
				reconciler.Trigger("failover")
			}
		}
	})
	if err != nil {
		logger.Error("provider_manager_init_failed", slog.String("error", err.Error()))
		os.Exit(1)
	}

	webhookWorker := webhook.NewWorker(repo, cfg.WebhookEncKey, cfg.Network, logger)

	var wg sync.WaitGroup
	wg.Add(4)

	if cfg.ProviderMode == "bitcoind" && localRPC != nil {
		scanner := blockchain.NewScanner(
			cfg.Network,
			localRPC,
			repo,
			cfg.ZmqRawTxAddr,
			cfg.ZmqHashBlockAddr,
			time.Duration(cfg.ScannerPollSeconds)*time.Second,
			logger,
		)
		logger.Info("listener_started",
			slog.String("provider_mode", "bitcoind"),
			slog.String("zmq_rawtx", cfg.ZmqRawTxAddr),
			slog.String("zmq_hashblock", cfg.ZmqHashBlockAddr),
			slog.Int("poll_seconds", cfg.ScannerPollSeconds),
		)
		go func() {
			defer wg.Done()
			providerMgr.RunHealthLoop(ctx)
		}()
		go func() {
			defer wg.Done()
			scanner.Run(ctx)
		}()
	} else {
		wsMonitor := provider.NewWSMonitor(providerMgr, cfg.ProviderQueueSize, cfg.ProviderWSMaxAddresses, logger)
		reconciler = blockchain.NewReconciler(blockchain.ReconcilerConfig{
			Network:      cfg.Network,
			WorkerCount:  cfg.ProviderWorkerCount,
			QueueSize:    cfg.ProviderQueueSize,
			PollInterval: time.Duration(cfg.ScannerPollSeconds) * time.Second,
			Logger:       logger,
		}, providerMgr, wsMonitor, repo)
		logger.Info("listener_started",
			slog.String("provider_mode", "multi"),
			slog.Int("provider_count", len(providerMgr.Providers())),
			slog.Int("workers", cfg.ProviderWorkerCount),
			slog.Int("poll_seconds", cfg.ScannerPollSeconds),
		)
		go func() {
			defer wg.Done()
			providerMgr.RunHealthLoop(ctx)
		}()
		go func() {
			defer wg.Done()
			reconciler.Run(ctx)
		}()
	}

	go func() {
		defer wg.Done()
		invoice.RunExpirationWorker(ctx, repo, cfg.Network, logger)
	}()
	go func() {
		defer wg.Done()
		webhookWorker.Run(ctx)
	}()

	// Independent Solana provider health loop + WS monitor + reconciler
	// (isolated so a Solana outage never affects Bitcoin and vice versa).
	var solReconciler *blockchain.SolanaReconciler
	solMgr, solErr := provider.BuildSolanaManagerFromConfig(cfg, logger, func(sc *provider.SolanaManagerConfig) {
		sc.OnHealthUpdate = func(cbCtx context.Context, snap provider.SolanaManagerSnapshot) {
			for _, p := range snap.Providers {
				_ = repo.PersistChainProviderHealth(cbCtx, "solana", snap.Network, p.Name, p.Kind, p.EndpointLabel, p.Priority, p.WSConnected, string(p.Status), p.Score, int64(p.ConfirmedSlot), int(p.LatencyMS))
			}
		}
		sc.OnFailover = func(cbCtx context.Context, evt provider.FailoverEvent) {
			if solReconciler != nil {
				solReconciler.Trigger("failover")
			}
		}
	})
	if solErr != nil {
		logger.Error("solana_listener_init_failed", slog.String("error", solErr.Error()))
	} else if solMgr.Mode() != "disabled" {
		solWS := provider.NewSolanaWSMonitor(solMgr, cfg.ChainEventQueueSize, cfg.ProviderWSMaxAddresses, logger)
		solReconciler = blockchain.NewSolanaReconciler(blockchain.SolanaReconcilerConfig{
			Network:      cfg.SolNetwork,
			WorkerCount:  cfg.ChainEventWorkers,
			PollInterval: time.Duration(cfg.ChainReconcileSec) * time.Second,
			Logger:       logger,
		}, solMgr, solWS, repo)
		wg.Add(2)
		go func() {
			defer wg.Done()
			solMgr.RunHealthLoop(ctx)
		}()
		go func() {
			defer wg.Done()
			solReconciler.Run(ctx)
		}()
		logger.Info("solana_listener_started", slog.String("sol_network", cfg.SolNetwork), slog.Int("providers", len(solMgr.Providers())))
	}

	// Independent HyperEVM (HYPE) provider health loop + block reconciler.
	hypeMgr, hypeErr := provider.BuildHyperEVMManagerFromConfig(cfg, logger)
	if hypeErr != nil {
		logger.Error("hyperevm_listener_init_failed", slog.String("error", hypeErr.Error()))
	} else if hypeMgr.Mode() != "disabled" {
		hypeRec := blockchain.NewHyperEVMReconciler(blockchain.HyperEVMReconcilerConfig{
			Network:      cfg.HypeNetwork,
			PollInterval: time.Duration(cfg.ChainReconcileSec) * time.Second,
			Logger:       logger,
		}, hypeMgr, repo)
		wg.Add(2)
		go func() {
			defer wg.Done()
			hypeMgr.RunHealthLoop(ctx)
		}()
		go func() {
			defer wg.Done()
			hypeRec.Run(ctx)
		}()
		logger.Info("hyperevm_listener_started", slog.String("hype_network", cfg.HypeNetwork), slog.Int64("chain_id", hypeMgr.ChainID()))
	}

	<-ctx.Done()
	logger.Info("listener_shutting_down")
	wg.Wait()
}
