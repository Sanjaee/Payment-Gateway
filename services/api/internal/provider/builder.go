package provider

import (
	"fmt"
	"log/slog"
	"time"

	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/config"
)

// BuildManagerFromConfig constructs the environment-appropriate Bitcoin Provider Manager:
// - bitcoind mode (Regtest, default Signet): wraps the local Bitcoin Core RPCClient.
// - multi mode (Mainnet, optional hosted Signet): wires QuickNode, NOWNodes, and Mempool.space
//   adapters with zero local bitcoind dependency.
func BuildManagerFromConfig(cfg config.Config, logger *slog.Logger, opts ...func(*ManagerConfig)) (*Manager, *bitcoin.RPCClient, error) {
	if logger == nil {
		logger = slog.Default()
	}

	var providers []BitcoinProvider
	var localRPC *bitcoin.RPCClient

	if cfg.ProviderMode == "bitcoind" {
		localRPC = bitcoin.NewRPCClient(cfg.BitcoinRPCURL, cfg.BitcoinRPCUser, cfg.BitcoinRPCPass)
		providers = append(providers, NewBitcoindAdapter("bitcoind-"+cfg.Network, cfg.Network, cfg.BitcoinRPCURL, 100, localRPC))
	} else {
		reg := NewDefaultRegistry()
		allowPrivate := cfg.Network == "regtest"

		if cfg.QuickNodeRPCURL != "" {
			p, err := reg.Build(ProviderEntryConfig{
				Name:         "quicknode",
				Kind:         "quicknode",
				Network:      cfg.Network,
				EndpointURL:  cfg.QuickNodeRPCURL,
				Priority:     cfg.QuickNodePriority,
				AllowPrivate: allowPrivate,
				Timeout:      12 * time.Second,
			})
			if err != nil {
				return nil, nil, fmt.Errorf("init quicknode provider: %w", err)
			}
			providers = append(providers, p)
		}

		if cfg.NOWNodesRPCURL != "" {
			p, err := reg.Build(ProviderEntryConfig{
				Name:         "nownodes",
				Kind:         "nownodes",
				Network:      cfg.Network,
				EndpointURL:  cfg.NOWNodesRPCURL,
				BlockbookURL: cfg.NOWNodesBlockbookURL,
				APIKey:       cfg.NOWNodesAPIKey,
				Priority:     cfg.NOWNodesPriority,
				AllowPrivate: allowPrivate,
				Timeout:      12 * time.Second,
			})
			if err != nil {
				return nil, nil, fmt.Errorf("init nownodes provider: %w", err)
			}
			providers = append(providers, p)
		}

		if cfg.MempoolAPIURL != "" {
			p, err := reg.Build(ProviderEntryConfig{
				Name:         "mempool",
				Kind:         "mempool",
				Network:      cfg.Network,
				EndpointURL:  cfg.MempoolAPIURL,
				WSURL:        cfg.MempoolWSURL,
				Priority:     cfg.MempoolPriority,
				AllowPrivate: allowPrivate,
				Timeout:      12 * time.Second,
			})
			if err != nil {
				return nil, nil, fmt.Errorf("init mempool provider: %w", err)
			}
			providers = append(providers, p)
		}

		if cfg.BlockstreamAPIURL != "" {
			p, err := reg.Build(ProviderEntryConfig{
				Name:         "blockstream",
				Kind:         "esplora",
				Network:      cfg.Network,
				EndpointURL:  cfg.BlockstreamAPIURL,
				Priority:     cfg.BlockstreamPriority,
				AllowPrivate: allowPrivate,
				Timeout:      12 * time.Second,
			})
			if err != nil {
				return nil, nil, fmt.Errorf("init blockstream provider: %w", err)
			}
			providers = append(providers, p)
		}

		if len(providers) == 0 {
			return nil, nil, fmt.Errorf("no external bitcoin providers configured for %s in multi mode", cfg.Network)
		}
	}

	mCfg := ManagerConfig{
		Network:          cfg.Network,
		Mode:             cfg.ProviderMode,
		MaxLagBlocks:     cfg.ProviderMaxLagBlocks,
		HealthInterval:   time.Duration(cfg.ProviderHealthIntervalSec) * time.Second,
		SwitchCooldown:   time.Duration(cfg.ProviderSwitchCooldownSec) * time.Second,
		HysteresisMargin: cfg.ProviderHysteresisMargin,
		MaxRetries:       cfg.ProviderMaxRetries,
		FailureThreshold: 3,
		CircuitCooldown:  30 * time.Second,
		Logger:           logger,
	}
	for _, fn := range opts {
		if fn != nil {
			fn(&mCfg)
		}
	}

	return NewManager(mCfg, providers), localRPC, nil
}

// BuildSolanaManagerFromConfig creates an independent SolanaManager with Helius, QuickNode,
// and Triton adapters (zero local Solana validator required).
func BuildSolanaManagerFromConfig(cfg config.Config, logger *slog.Logger, opts ...func(*SolanaManagerConfig)) (*SolanaManager, error) {
	if logger == nil {
		logger = slog.Default()
	}
	var providers []SolanaProvider
	if cfg.SolProviderMode != "disabled" {
		allowPrivate := cfg.Network == "regtest"

		heliusPrio := 100
		qnPrio := 80
		tritonPrio := 60
		if cfg.SolPrimaryProvider == "quicknode" {
			qnPrio = 100
			heliusPrio = 80
		} else if cfg.SolPrimaryProvider == "triton" {
			tritonPrio = 100
			heliusPrio = 80
		}

		if cfg.SolHeliusRPCURL != "" {
			p, err := NewHeliusAdapter("helius", cfg.SolHeliusRPCURL, cfg.SolHeliusWSURL, cfg.SolHeliusAPIKey, heliusPrio, allowPrivate)
			if err != nil {
				return nil, fmt.Errorf("init helius solana provider: %w", err)
			}
			providers = append(providers, p)
		}
		if cfg.SolQuickNodeRPCURL != "" {
			p, err := NewQuickNodeSolanaAdapter("quicknode", "quicknode", cfg.SolQuickNodeRPCURL, cfg.SolQuickNodeWSURL, "", "", qnPrio, allowPrivate)
			if err != nil {
				return nil, fmt.Errorf("init quicknode solana provider: %w", err)
			}
			providers = append(providers, p)
		}
		if cfg.SolTritonRPCURL != "" {
			p, err := NewQuickNodeSolanaAdapter("triton", "triton", cfg.SolTritonRPCURL, cfg.SolTritonWSURL, "", "", tritonPrio, allowPrivate)
			if err != nil {
				return nil, fmt.Errorf("init triton solana provider: %w", err)
			}
			providers = append(providers, p)
		}
	}

	mode := cfg.SolProviderMode
	if len(providers) == 0 {
		mode = "disabled"
	}
	sCfg := SolanaManagerConfig{
		Network:          cfg.SolNetwork,
		Mode:             mode,
		MaxSlotLag:       cfg.SolMaxSlotLag,
		HealthInterval:   time.Duration(cfg.ProviderHealthIntervalSec) * time.Second,
		SwitchCooldown:   time.Duration(cfg.ProviderSwitchCooldownSec) * time.Second,
		HysteresisMargin: cfg.ProviderHysteresisMargin,
		FailureThreshold: 3,
		CircuitCooldown:  30 * time.Second,
		Logger:           logger,
	}
	for _, fn := range opts {
		if fn != nil {
			fn(&sCfg)
		}
	}
	return NewSolanaManager(sCfg, providers), nil
}
