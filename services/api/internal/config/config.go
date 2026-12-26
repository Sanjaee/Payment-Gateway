package config

import (
	"fmt"
	"math/big"
	"net"
	"os"
	"strconv"
	"strings"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/evm"
	"btc-gateway/api/internal/solana"
)

type Config struct {
	Network            string
	MainnetEnabled     bool
	ProviderMode       string // "bitcoind" | "multi"
	DatabaseURL        string
	RedisURL           string
	BitcoinRPCURL      string
	BitcoinRPCUser     string
	BitcoinRPCPass     string
	RegtestMinerWallet string
	ZmqRawTxAddr       string
	ZmqHashBlockAddr   string

	// Multi-provider hosted Bitcoin infrastructure settings
	QuickNodeRPCURL      string
	QuickNodePriority    int
	NOWNodesAPIKey       string
	NOWNodesRPCURL       string
	NOWNodesBlockbookURL string
	NOWNodesPriority     int
	MempoolAPIURL        string
	MempoolWSURL         string
	MempoolPriority      int
	BlockstreamAPIURL    string
	BlockstreamPriority  int

	// Multi-provider Solana infrastructure settings (NO local validator)
	SolProviderMode      string // "multi" | "disabled"
	SolNetwork           string // "mainnet-beta" | "devnet"
	SolPrimaryProvider   string
	SolHeliusRPCURL      string
	SolHeliusWSURL       string
	SolHeliusAPIKey      string
	SolQuickNodeRPCURL   string
	SolQuickNodeWSURL    string
	SolTritonRPCURL      string
	SolTritonWSURL       string
	SolMaxSlotLag        uint64
	SolWebhookSecret     string

	// Multi-provider HyperEVM (HYPE) infrastructure settings (NO local validator)
	HypeProviderMode  string // "multi" | "disabled"
	HypeNetwork       string // "mainnet" | "testnet"
	HypePrimaryRPCURL string
	HypeBackupRPCURL  string
	HypeMaxBlockLag   uint64

	ChainEventWorkers    int
	ChainEventQueueSize  int
	ChainReconcileEnable bool
	ChainReconcileSec    int
	MetricsEnabled       bool

	ProviderMaxLagBlocks      int64
	ProviderHealthIntervalSec int
	ProviderSwitchCooldownSec int
	ProviderHysteresisMargin  int
	ProviderMaxRetries        int
	ProviderWorkerCount       int
	ProviderQueueSize         int
	ProviderWSMaxAddresses    int

	APIListenAddr           string
	APIKeyRateLimitPerMin   int
	PGMaxConns              int32
	PGMinConns              int32
	AllowedOrigin           string
	PublicBaseURL           string
	GoogleClientID          string
	GoogleClientSecret      string
	GoogleRedirectURL       string
	OAuthRegtestStub        bool
	SessionSecret           string
	WebhookEncKey           string
	TrustedProxyCIDRs       []*net.IPNet
	ExchangeRateMode        string
	OtelEndpoint            string
	ScannerPollSeconds      int
	MigrationsDir           string
	PlatformFeeBPS              int
	PlatformTreasuryXpub        string
	PlatformTreasuryAddress     string
	PlatformFeeMinSats          int64
	SolPlatformFeeBPS           int
	SolPlatformTreasuryAddress  string
	SolPlatformFeeMinLamports   int64
	SolSPLPlatformFeeBPS        int
	SolSPLPlatformFeeMinUnits   int64
	HypePlatformFeeBPS          int
	HypePlatformTreasuryAddress string
	HypePlatformFeeMinWei       string
	MaxSingleWithdrawalSats     int64
	AdminEmails                 []string

	// Optional Cloudflare R2 storage for serving chain logos without external CDN dependency
	R2Endpoint          string
	R2Bucket            string
	R2AccessKeyID       string
	R2SecretAccessKey   string
	CurrencyIconBaseURL string
}

func Load() (Config, error) {
	network := strings.ToLower(strings.TrimSpace(getEnv("APP_ENV_NETWORK", "regtest")))
	if network != "regtest" && network != "signet" && network != "mainnet" {
		return Config{}, fmt.Errorf("invalid APP_ENV_NETWORK %q: must be regtest, signet, or mainnet", network)
	}

	mainnetEnabled := strings.EqualFold(getEnv("MAINNET_ENABLED", "false"), "true")
	if network == "mainnet" && !mainnetEnabled {
		return Config{}, fmt.Errorf("mainnet safety gate: MAINNET_ENABLED must be explicitly set to true for mainnet")
	}

	oauthStub := strings.EqualFold(getEnv("OAUTH_REGTEST_STUB_ENABLED", "false"), "true")
	if oauthStub && network != "regtest" {
		return Config{}, fmt.Errorf("security violation: OAUTH_REGTEST_STUB_ENABLED is forbidden on %s", network)
	}

	// Determine provider mode cleanly per environment:
	// - regtest: defaults to local bitcoind (preserves mining/simulation)
	// - signet: defaults to local bitcoind unless BTC_PROVIDER_MODE=multi
	// - mainnet: defaults to multi-provider (NO local bitcoind required)
	rawMode := strings.ToLower(strings.TrimSpace(getEnv("BTC_PROVIDER_MODE", "auto")))
	providerMode := rawMode
	switch rawMode {
	case "auto", "":
		if network == "mainnet" {
			providerMode = "multi"
		} else {
			providerMode = "bitcoind"
		}
	case "bitcoind", "multi":
		providerMode = rawMode
	default:
		return Config{}, fmt.Errorf("invalid BTC_PROVIDER_MODE %q: must be auto, bitcoind, or multi", rawMode)
	}

	sessionSecret := getEnv("SESSION_SECRET", "regtest-dev-session-secret-change-in-prod-32bytes")
	webhookEncKey := getEnv("WEBHOOK_ENC_KEY", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")

	if network != "regtest" {
		if strings.Contains(sessionSecret, "regtest-dev") || len(sessionSecret) < 32 {
			return Config{}, fmt.Errorf("security violation: strong SESSION_SECRET (>=32 chars) required on %s", network)
		}
		if strings.HasPrefix(webhookEncKey, "0123456789abcdef") || len(webhookEncKey) != 64 {
			return Config{}, fmt.Errorf("security violation: unique 64-hex WEBHOOK_ENC_KEY required on %s", network)
		}
	}

	cidrsRaw := getEnv("TRUSTED_PROXY_CIDRS", "127.0.0.1/32,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16")
	trustedCIDRs, err := parseCIDRList(cidrsRaw)
	if err != nil {
		return Config{}, fmt.Errorf("invalid TRUSTED_PROXY_CIDRS: %w", err)
	}

	pollSeconds := getEnvInt("SCANNER_POLL_INTERVAL_SECONDS", 10, 1)
	if network == "regtest" {
		pollSeconds = getEnvInt("SCANNER_POLL_INTERVAL_SECONDS", 3, 1)
	}

	rateMode := strings.ToLower(getEnv("EXCHANGE_RATE_MODE", "hybrid"))
	if rateMode != "live" && rateMode != "hybrid" && rateMode != "static" {
		rateMode = "hybrid"
	}

	platformFeeBPS, err := strconv.Atoi(getEnv("PLATFORM_FEE_BPS", "0"))
	if err != nil || platformFeeBPS < 0 || platformFeeBPS > 1000 {
		return Config{}, fmt.Errorf("invalid PLATFORM_FEE_BPS %q: must be integer 0..1000", getEnv("PLATFORM_FEE_BPS", "0"))
	}
	platformTreasuryXpub := strings.TrimSpace(getEnv("PLATFORM_TREASURY_XPUB", ""))
	platformTreasuryAddress := strings.TrimSpace(getEnv("PLATFORM_TREASURY_ADDRESS", ""))
	if platformTreasuryAddress != "" {
		if _, _, err := address.ScriptPubKeyForAddress(platformTreasuryAddress, network); err != nil {
			return Config{}, fmt.Errorf("invalid PLATFORM_TREASURY_ADDRESS for %s: %w", network, err)
		}
	}
	if platformFeeBPS > 0 && platformTreasuryAddress == "" && platformTreasuryXpub == "" {
		return Config{}, fmt.Errorf("PLATFORM_TREASURY_ADDRESS or PLATFORM_TREASURY_XPUB is required when PLATFORM_FEE_BPS > 0")
	}
	if platformTreasuryXpub != "" {
		if _, err := address.DeriveBIP84Address(platformTreasuryXpub, network, "external", 0); err != nil {
			return Config{}, fmt.Errorf("invalid PLATFORM_TREASURY_XPUB for %s (watch-only BIP84 xpub/tpub required): %w", network, err)
		}
	}

	platformFeeMinSats, err := strconv.ParseInt(getEnv("PLATFORM_FEE_MIN_SATS", "546"), 10, 64)
	if err != nil || platformFeeMinSats < 546 {
		platformFeeMinSats = 546
	}

	solPlatformFeeBPSStr := getEnv("SOL_PLATFORM_FEE_BPS", "")
	solPlatformFeeBPS := platformFeeBPS
	if solPlatformFeeBPSStr != "" {
		solPlatformFeeBPS, err = strconv.Atoi(solPlatformFeeBPSStr)
		if err != nil || solPlatformFeeBPS < 0 || solPlatformFeeBPS > 1000 {
			return Config{}, fmt.Errorf("invalid SOL_PLATFORM_FEE_BPS %q: must be integer 0..1000", solPlatformFeeBPSStr)
		}
	}
	solPlatformTreasury := strings.TrimSpace(getEnv("SOL_PLATFORM_TREASURY_ADDRESS", ""))
	if solPlatformTreasury != "" {
		if err := solana.ValidateAddress(solPlatformTreasury); err != nil {
			return Config{}, fmt.Errorf("invalid SOL_PLATFORM_TREASURY_ADDRESS: %w", err)
		}
	}
	solPlatformFeeMinLamports, err := strconv.ParseInt(getEnv("SOL_PLATFORM_FEE_MIN_LAMPORTS", "1000"), 10, 64)
	if err != nil || solPlatformFeeMinLamports < 1000 {
		solPlatformFeeMinLamports = 1000
	}

	solSPLPlatformFeeBPSStr := getEnv("SOL_SPL_PLATFORM_FEE_BPS", "")
	solSPLPlatformFeeBPS := solPlatformFeeBPS
	if solSPLPlatformFeeBPSStr != "" {
		solSPLPlatformFeeBPS, err = strconv.Atoi(solSPLPlatformFeeBPSStr)
		if err != nil || solSPLPlatformFeeBPS < 0 || solSPLPlatformFeeBPS > 1000 {
			return Config{}, fmt.Errorf("invalid SOL_SPL_PLATFORM_FEE_BPS %q: must be integer 0..1000", solSPLPlatformFeeBPSStr)
		}
	}
	solSPLPlatformFeeMinUnits, err := strconv.ParseInt(getEnv("SOL_SPL_PLATFORM_FEE_MIN_UNITS", "50000"), 10, 64)
	if err != nil || solSPLPlatformFeeMinUnits < 1000 {
		solSPLPlatformFeeMinUnits = 50000
	}

	hypePlatformFeeBPS, err := strconv.Atoi(getEnv("HYPE_PLATFORM_FEE_BPS", "0"))
	if err != nil || hypePlatformFeeBPS < 0 || hypePlatformFeeBPS > 1000 {
		return Config{}, fmt.Errorf("invalid HYPE_PLATFORM_FEE_BPS %q: must be integer 0..1000", getEnv("HYPE_PLATFORM_FEE_BPS", "0"))
	}
	hypePlatformTreasury := strings.TrimSpace(getEnv("HYPE_PLATFORM_TREASURY_ADDRESS", ""))
	if hypePlatformTreasury != "" {
		if err := evm.ValidateAddress(hypePlatformTreasury); err != nil {
			return Config{}, fmt.Errorf("invalid HYPE_PLATFORM_TREASURY_ADDRESS: %w", err)
		}
		hypePlatformTreasury = evm.ToChecksumAddress(hypePlatformTreasury)
	}
	hypePlatformFeeMinWei := strings.TrimSpace(getEnv("HYPE_PLATFORM_FEE_MIN_WEI", "100000000000000"))
	if parsedMinWei, ok := new(big.Int).SetString(hypePlatformFeeMinWei, 10); !ok || parsedMinWei.Sign() <= 0 {
		return Config{}, fmt.Errorf("invalid HYPE_PLATFORM_FEE_MIN_WEI %q: must be positive integer wei", hypePlatformFeeMinWei)
	}

	maxSingleWithdrawalSats, err := strconv.ParseInt(getEnv("MAX_SINGLE_WITHDRAWAL_SATS", "0"), 10, 64)
	if err != nil || maxSingleWithdrawalSats < 0 {
		return Config{}, fmt.Errorf("invalid MAX_SINGLE_WITHDRAWAL_SATS %q: must be >= 0", getEnv("MAX_SINGLE_WITHDRAWAL_SATS", "0"))
	}

	var adminEmails []string
	for _, rawEmail := range strings.Split(getEnv("ADMIN_EMAILS", ""), ",") {
		em := strings.ToLower(strings.TrimSpace(rawEmail))
		if em != "" {
			adminEmails = append(adminEmails, em)
		}
	}

	// Never hardcode Mainnet endpoints into Regtest or Signet.
	defaultRPCURL := "http://127.0.0.1:18443"
	if network == "mainnet" && providerMode == "multi" {
		defaultRPCURL = ""
	}
	defaultRPCUser := "btcwallet"
	defaultRPCPass := "regtest-local-dev-pass"
	if network == "mainnet" && providerMode == "multi" {
		defaultRPCUser = ""
		defaultRPCPass = ""
	}

	cfg := Config{
		Network:            network,
		MainnetEnabled:     mainnetEnabled,
		ProviderMode:       providerMode,
		DatabaseURL:        getEnv("DATABASE_URL", "postgres://btcgateway:regtest-pg-pass@localhost:5432/btcgateway_regtest?sslmode=disable"),
		RedisURL:           getEnv("REDIS_URL", "redis://localhost:6379/0"),
		BitcoinRPCURL:      strings.TrimRight(getEnv("BITCOIN_RPC_URL", defaultRPCURL), "/"),
		BitcoinRPCUser:     getEnv("BITCOIN_RPC_USER", defaultRPCUser),
		BitcoinRPCPass:     getEnv("BITCOIN_RPC_PASS", defaultRPCPass),
		RegtestMinerWallet: getEnv("BITCOIN_REGTEST_WALLET", "regtest_miner"),
		ZmqRawTxAddr:       getEnv("ZMQ_RAWTX_ADDR", "tcp://127.0.0.1:28332"),
		ZmqHashBlockAddr:   getEnv("ZMQ_HASHBLOCK_ADDR", "tcp://127.0.0.1:28333"),

		QuickNodeRPCURL:      strings.TrimRight(getEnv("QUICKNODE_BTC_RPC_URL", ""), "/"),
		QuickNodePriority:    getEnvInt("QUICKNODE_BTC_PRIORITY", 100, 1),
		NOWNodesAPIKey:       getEnv("NOWNODES_API_KEY", ""),
		NOWNodesRPCURL:       strings.TrimRight(getEnv("NOWNODES_BTC_RPC_URL", ""), "/"),
		NOWNodesBlockbookURL: strings.TrimRight(getEnv("NOWNODES_BLOCKBOOK_URL", ""), "/"),
		NOWNodesPriority:     getEnvInt("NOWNODES_BTC_PRIORITY", 80, 1),
		MempoolAPIURL:        strings.TrimRight(getEnv("MEMPOOL_API_URL", ""), "/"),
		MempoolWSURL:         getEnv("MEMPOOL_WS_URL", ""),
		MempoolPriority:      getEnvInt("MEMPOOL_PRIORITY", 60, 1),
		BlockstreamAPIURL:    strings.TrimRight(getEnv("BLOCKSTREAM_API_URL", ""), "/"),
		BlockstreamPriority:  getEnvInt("BLOCKSTREAM_PRIORITY", 50, 1),

		SolProviderMode:      strings.ToLower(strings.TrimSpace(getEnv("SOL_PROVIDER_MODE", "multi"))),
		SolNetwork:           normalizeSolNetworkConfig(getEnv("SOL_NETWORK", defaultSolNetwork(network))),
		SolPrimaryProvider:   strings.ToLower(strings.TrimSpace(getEnv("SOL_PRIMARY_PROVIDER", "helius"))),
		SolHeliusRPCURL:      strings.TrimRight(getEnv("SOL_HELIUS_RPC_URL", ""), "/"),
		SolHeliusWSURL:       strings.TrimSpace(getEnv("SOL_HELIUS_WS_URL", "")),
		SolHeliusAPIKey:      strings.TrimSpace(getEnv("SOL_HELIUS_API_KEY", "")),
		SolQuickNodeRPCURL:   strings.TrimRight(getEnv("SOL_QUICKNODE_RPC_URL", ""), "/"),
		SolQuickNodeWSURL:    strings.TrimSpace(getEnv("SOL_QUICKNODE_WS_URL", "")),
		SolTritonRPCURL:      strings.TrimRight(getEnv("SOL_TRITON_RPC_URL", ""), "/"),
		SolTritonWSURL:       strings.TrimSpace(getEnv("SOL_TRITON_WS_URL", "")),
		SolMaxSlotLag:        uint64(getEnvInt("SOL_MAX_SLOT_LAG", 150, 1)),
		SolWebhookSecret:     strings.TrimSpace(getEnv("SOL_WEBHOOK_SECRET", "")),

		HypeProviderMode:  strings.ToLower(strings.TrimSpace(getEnv("HYPE_PROVIDER_MODE", defaultHypeMode(network)))),
		HypeNetwork:       normalizeHypeNetworkConfig(getEnv("HYPE_NETWORK", defaultHypeNetwork(network))),
		HypePrimaryRPCURL: strings.TrimRight(getEnv("HYPE_PRIMARY_RPC_URL", ""), "/"),
		HypeBackupRPCURL:  strings.TrimRight(getEnv("HYPE_BACKUP_RPC_URL", ""), "/"),
		HypeMaxBlockLag:   uint64(getEnvInt("HYPE_MAX_BLOCK_LAG", 50, 1)),

		ChainEventWorkers:    getEnvInt("CHAIN_EVENT_WORKERS", 4, 1),
		ChainEventQueueSize:  getEnvInt("CHAIN_EVENT_QUEUE_SIZE", 512, 16),
		ChainReconcileEnable: !strings.EqualFold(getEnv("CHAIN_RECONCILIATION_ENABLED", "true"), "false"),
		ChainReconcileSec:    getEnvInt("CHAIN_RECONCILIATION_INTERVAL_SECONDS", 20, 5),
		MetricsEnabled:       !strings.EqualFold(getEnv("METRICS_ENABLED", "true"), "false"),

		ProviderMaxLagBlocks:      int64(getEnvInt("PROVIDER_MAX_LAG_BLOCKS", 2, 0)),
		ProviderHealthIntervalSec: getEnvInt("PROVIDER_HEALTH_INTERVAL_SECONDS", 15, 5),
		ProviderSwitchCooldownSec: getEnvInt("PROVIDER_SWITCH_COOLDOWN_SECONDS", 30, 5),
		ProviderHysteresisMargin:  getEnvInt("PROVIDER_HYSTERESIS_MARGIN", 10, 1),
		ProviderMaxRetries:        getEnvInt("PROVIDER_MAX_RETRIES", 2, 0),
		ProviderWorkerCount:       getEnvInt("PROVIDER_WORKER_COUNT", 4, 1),
		ProviderQueueSize:         getEnvInt("PROVIDER_QUEUE_SIZE", 512, 16),
		ProviderWSMaxAddresses:    getEnvInt("PROVIDER_WS_MAX_ADDRESSES", 5000, 50),

		APIListenAddr:           getEnv("API_LISTEN_ADDR", ":8081"),
		APIKeyRateLimitPerMin:   clampInt(getEnvInt("API_KEY_RATE_LIMIT_PER_MIN", 300, 30), 30, 6000),
		PGMaxConns:              int32(clampInt(getEnvInt("PG_MAX_CONNS", 25, 4), 4, 60)),
		PGMinConns:              int32(clampInt(getEnvInt("PG_MIN_CONNS", 4, 1), 1, 20)),
		AllowedOrigin:           getEnv("ALLOWED_ORIGIN", "http://localhost:3000"),
		PublicBaseURL:           strings.TrimRight(getEnv("PUBLIC_BASE_URL", "http://localhost:3000"), "/"),
		GoogleClientID:          getEnv("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret:      getEnv("GOOGLE_CLIENT_SECRET", ""),
		GoogleRedirectURL:       getEnv("GOOGLE_REDIRECT_URL", "http://localhost:3000/api/v1/auth/google/callback"),
		OAuthRegtestStub:        oauthStub,
		SessionSecret:           sessionSecret,
		WebhookEncKey:           webhookEncKey,
		TrustedProxyCIDRs:       trustedCIDRs,
		ExchangeRateMode:        rateMode,
		OtelEndpoint:            getEnv("OTEL_EXPORTER_OTLP_ENDPOINT", ""),
		ScannerPollSeconds:      pollSeconds,
		MigrationsDir:           getEnv("MIGRATIONS_DIR", "migrations"),
		PlatformFeeBPS:              platformFeeBPS,
		PlatformTreasuryXpub:        platformTreasuryXpub,
		PlatformTreasuryAddress:     platformTreasuryAddress,
		PlatformFeeMinSats:          platformFeeMinSats,
		SolPlatformFeeBPS:           solPlatformFeeBPS,
		SolPlatformTreasuryAddress:  solPlatformTreasury,
		SolPlatformFeeMinLamports:   solPlatformFeeMinLamports,
		SolSPLPlatformFeeBPS:        solSPLPlatformFeeBPS,
		SolSPLPlatformFeeMinUnits:   solSPLPlatformFeeMinUnits,
		HypePlatformFeeBPS:          hypePlatformFeeBPS,
		HypePlatformTreasuryAddress: hypePlatformTreasury,
		HypePlatformFeeMinWei:       hypePlatformFeeMinWei,
		MaxSingleWithdrawalSats:     maxSingleWithdrawalSats,
		R2Endpoint:                  strings.TrimRight(getEnv("R2_ENDPOINT", ""), "/"),
		R2Bucket:                    getEnv("R2_BUCKET", ""),
		R2AccessKeyID:               getEnv("R2_ACCESS_KEY_ID", ""),
		R2SecretAccessKey:           getEnv("R2_SECRET_ACCESS_KEY", ""),
		CurrencyIconBaseURL:         strings.TrimRight(getEnv("CURRENCY_ICON_BASE_URL", ""), "/"),
		AdminEmails:                 adminEmails,
	}

	// Default hosted endpoints ONLY when explicitly in multi-provider mode on mainnet/signet.
	if cfg.ProviderMode == "multi" {
		if cfg.Network == "mainnet" {
			if cfg.MempoolAPIURL == "" {
				cfg.MempoolAPIURL = "https://mempool.space/api"
			}
			if cfg.MempoolWSURL == "" {
				cfg.MempoolWSURL = "wss://mempool.space/api/v1/ws"
			}
			if cfg.BlockstreamAPIURL == "" {
				cfg.BlockstreamAPIURL = "https://blockstream.info/api"
			}
			if cfg.NOWNodesAPIKey != "" && cfg.NOWNodesRPCURL == "" {
				cfg.NOWNodesRPCURL = "https://btc.nownodes.io"
			}
			if cfg.NOWNodesAPIKey != "" && cfg.NOWNodesBlockbookURL == "" {
				cfg.NOWNodesBlockbookURL = "https://btcbook.nownodes.io"
			}
		} else if cfg.Network == "signet" {
			if cfg.MempoolAPIURL == "" {
				cfg.MempoolAPIURL = "https://mempool.space/signet/api"
			}
			if cfg.MempoolWSURL == "" {
				cfg.MempoolWSURL = "wss://mempool.space/signet/api/v1/ws"
			}
			if cfg.BlockstreamAPIURL == "" {
				cfg.BlockstreamAPIURL = "https://blockstream.info/signet/api"
			}
		}
		if cfg.QuickNodeRPCURL == "" && cfg.NOWNodesRPCURL == "" && cfg.NOWNodesBlockbookURL == "" && cfg.MempoolAPIURL == "" && cfg.BlockstreamAPIURL == "" {
			return Config{}, fmt.Errorf("BTC_PROVIDER_MODE=multi requires at least one configured external provider")
		}
	}

	// Populate safe public default RPCs for HyperEVM when enabled without explicit overrides.
	if cfg.HypeProviderMode == "multi" {
		if cfg.HypeNetwork == "mainnet" {
			if cfg.HypePrimaryRPCURL == "" {
				cfg.HypePrimaryRPCURL = "https://rpc.hyperliquid.xyz/evm"
			}
			if cfg.HypeBackupRPCURL == "" {
				cfg.HypeBackupRPCURL = "https://hyperliquid.drpc.org"
			}
		} else {
			if cfg.HypePrimaryRPCURL == "" {
				cfg.HypePrimaryRPCURL = "https://rpc.hyperliquid-testnet.xyz/evm"
			}
			if cfg.HypeBackupRPCURL == "" {
				cfg.HypeBackupRPCURL = "https://hyperliquid-testnet.drpc.org"
			}
		}
	}

	if network != "regtest" {
		isLocalSignet := network == "signet" && (strings.HasPrefix(cfg.AllowedOrigin, "http://localhost") || strings.HasPrefix(cfg.AllowedOrigin, "http://127.0.0.1"))
		if cfg.AllowedOrigin == "" || cfg.AllowedOrigin == "*" || (!strings.HasPrefix(cfg.AllowedOrigin, "https://") && !isLocalSignet) {
			return Config{}, fmt.Errorf("security violation: ALLOWED_ORIGIN must be an explicit https:// origin on %s", network)
		}
		if !strings.HasPrefix(cfg.PublicBaseURL, "https://") && !(network == "signet" && (strings.HasPrefix(cfg.PublicBaseURL, "http://localhost") || strings.HasPrefix(cfg.PublicBaseURL, "http://127.0.0.1"))) {
			return Config{}, fmt.Errorf("security violation: PUBLIC_BASE_URL must use https:// on %s", network)
		}
		for _, bad := range []string{"regtest-pg-pass", "regtest-local-dev-pass", "REPLACE_WITH_"} {
			if strings.Contains(cfg.DatabaseURL, bad) || strings.Contains(cfg.RedisURL, bad) {
				return Config{}, fmt.Errorf("security violation: default or placeholder credentials forbidden on %s", network)
			}
			if cfg.ProviderMode == "bitcoind" && strings.Contains(cfg.BitcoinRPCPass, bad) {
				return Config{}, fmt.Errorf("security violation: default or placeholder Bitcoin RPC credentials forbidden on %s", network)
			}
		}
		if network == "mainnet" && strings.Contains(strings.ToLower(cfg.DatabaseURL), "sslmode=disable") {
			return Config{}, fmt.Errorf("security violation: PostgreSQL sslmode=disable is forbidden on mainnet")
		}
	}

	return cfg, nil
}

func (c Config) BTCPlatformFeeEnabled() bool {
	return c.PlatformFeeBPS > 0 && (c.PlatformTreasuryAddress != "" || c.PlatformTreasuryXpub != "")
}

func (c Config) SolPlatformFeeEnabled() bool {
	return c.SolPlatformFeeBPS > 0 && c.SolPlatformTreasuryAddress != ""
}

func (c Config) SolSPLPlatformFeeEnabled() bool {
	return c.SolSPLPlatformFeeBPS > 0 && c.SolPlatformTreasuryAddress != ""
}

func (c Config) HypePlatformFeeEnabled() bool {
	return c.HypePlatformFeeBPS > 0 && c.HypePlatformTreasuryAddress != ""
}

func (c Config) IsAdminEmail(email string) bool {
	target := strings.ToLower(strings.TrimSpace(email))
	if target == "" {
		return false
	}
	for _, a := range c.AdminEmails {
		if a == target {
			return true
		}
	}
	return false
}

func defaultSolNetwork(btcNetwork string) string {
	if btcNetwork == "mainnet" {
		return "mainnet-beta"
	}
	return "devnet"
}

func normalizeSolNetworkConfig(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mainnet", "mainnet-beta", "main":
		return "mainnet-beta"
	default:
		return "devnet"
	}
}

func defaultHypeMode(btcNetwork string) string {
	if btcNetwork == "regtest" {
		return "disabled"
	}
	return "multi"
}

func defaultHypeNetwork(btcNetwork string) string {
	if btcNetwork == "mainnet" {
		return "mainnet"
	}
	return "testnet"
}

func normalizeHypeNetworkConfig(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mainnet", "main":
		return "mainnet"
	default:
		return "testnet"
	}
}

func parseCIDRList(raw string) ([]*net.IPNet, error) {
	var out []*net.IPNet
	for _, part := range strings.Split(raw, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		if !strings.Contains(p, "/") {
			ip := net.ParseIP(p)
			if ip == nil {
				return nil, fmt.Errorf("invalid IP %q", p)
			}
			if ip.To4() != nil {
				p += "/32"
			} else {
				p += "/128"
			}
		}
		_, ipNet, err := net.ParseCIDR(p)
		if err != nil {
			return nil, fmt.Errorf("invalid CIDR %q: %w", p, err)
		}
		out = append(out, ipNet)
	}
	return out, nil
}

func getEnv(key, fallback string) string {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return fallback
	}
	return val
}

func getEnvInt(key string, fallback, minVal int) int {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return fallback
	}
	n, err := strconv.Atoi(val)
	if err != nil || n < minVal {
		return fallback
	}
	return n
}

func clampInt(val, minVal, maxVal int) int {
	if val < minVal {
		return minVal
	}
	if val > maxVal {
		return maxVal
	}
	return val
}
