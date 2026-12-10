package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Network            string
	MainnetEnabled     bool
	DatabaseURL        string
	RedisURL           string
	BitcoinRPCURL      string
	BitcoinRPCUser     string
	BitcoinRPCPass     string
	RegtestMinerWallet string
	ZmqRawTxAddr       string
	ZmqHashBlockAddr   string
	APIListenAddr      string
	AllowedOrigin      string
	PublicBaseURL      string
	GoogleClientID     string
	GoogleClientSecret string
	GoogleRedirectURL  string
	OAuthRegtestStub   bool
	SessionSecret      string
	WebhookEncKey      string
	TrustedProxyCIDRs  []*net.IPNet
	ExchangeRateMode   string
	OtelEndpoint       string
	ScannerPollSeconds int
	MigrationsDir      string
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

	pollSeconds, err := strconv.Atoi(getEnv("SCANNER_POLL_INTERVAL_SECONDS", "3"))
	if err != nil || pollSeconds < 1 {
		pollSeconds = 3
	}

	rateMode := strings.ToLower(getEnv("EXCHANGE_RATE_MODE", "hybrid"))
	if rateMode != "live" && rateMode != "hybrid" && rateMode != "static" {
		rateMode = "hybrid"
	}

	cfg := Config{
		Network:            network,
		MainnetEnabled:     mainnetEnabled,
		DatabaseURL:        getEnv("DATABASE_URL", "postgres://btcgateway:regtest-pg-pass@localhost:5432/btcgateway_regtest?sslmode=disable"),
		RedisURL:           getEnv("REDIS_URL", "redis://localhost:6379/0"),
		BitcoinRPCURL:      strings.TrimRight(getEnv("BITCOIN_RPC_URL", "http://127.0.0.1:18443"), "/"),
		BitcoinRPCUser:     getEnv("BITCOIN_RPC_USER", "btcwallet"),
		BitcoinRPCPass:     getEnv("BITCOIN_RPC_PASS", "regtest-local-dev-pass"),
		RegtestMinerWallet: getEnv("BITCOIN_REGTEST_WALLET", "regtest_miner"),
		ZmqRawTxAddr:       getEnv("ZMQ_RAWTX_ADDR", "tcp://127.0.0.1:28332"),
		ZmqHashBlockAddr:   getEnv("ZMQ_HASHBLOCK_ADDR", "tcp://127.0.0.1:28333"),
		APIListenAddr:      getEnv("API_LISTEN_ADDR", ":8081"),
		AllowedOrigin:      getEnv("ALLOWED_ORIGIN", "http://localhost:3000"),
		PublicBaseURL:      strings.TrimRight(getEnv("PUBLIC_BASE_URL", "http://localhost:3000"), "/"),
		GoogleClientID:     getEnv("GOOGLE_CLIENT_ID", ""),
		GoogleClientSecret: getEnv("GOOGLE_CLIENT_SECRET", ""),
		GoogleRedirectURL:  getEnv("GOOGLE_REDIRECT_URL", "http://localhost:3000/api/v1/auth/google/callback"),
		OAuthRegtestStub:   oauthStub,
		SessionSecret:      sessionSecret,
		WebhookEncKey:      webhookEncKey,
		TrustedProxyCIDRs:  trustedCIDRs,
		ExchangeRateMode:   rateMode,
		OtelEndpoint:       getEnv("OTEL_EXPORTER_OTLP_ENDPOINT", ""),
		ScannerPollSeconds: pollSeconds,
		MigrationsDir:      getEnv("MIGRATIONS_DIR", "migrations"),
	}

	return cfg, nil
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
