package provider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"btc-gateway/api/internal/bitcoin"
)

var (
	ErrNoHealthyProvider  = errors.New("no healthy bitcoin provider available")
	ErrRateLimited        = errors.New("bitcoin provider rate limited")
	ErrNotSupported       = errors.New("operation not supported by provider")
	ErrInconsistentChain  = errors.New("bitcoin provider reported inconsistent block hash")
	ErrStaleProvider      = errors.New("bitcoin provider block height is stale")
	ErrMempoolRejected    = errors.New("transaction rejected by mempool")
)

type ProviderStatus string

const (
	StatusHealthy      ProviderStatus = "healthy"
	StatusDegraded     ProviderStatus = "degraded"
	StatusInconsistent ProviderStatus = "inconsistent"
	StatusRateLimited  ProviderStatus = "rate_limited"
	StatusUnhealthy    ProviderStatus = "unhealthy"
)

type CircuitState string

const (
	CircuitClosed   CircuitState = "closed"
	CircuitOpen     CircuitState = "open"
	CircuitHalfOpen CircuitState = "half_open"
)

type ProviderCapabilities struct {
	SupportsWebSocket     bool `json:"supports_ws"`
	SupportsAddressIndex  bool `json:"supports_address_index"`
	SupportsMempoolAccept bool `json:"supports_mempool_accept"`
	SupportsBlockScan     bool `json:"supports_block_scan"`
	SupportsZMQ           bool `json:"supports_zmq"`
	SupportsFeeEstimate   bool `json:"supports_fee_estimate"`
}

type BlockchainInfo struct {
	Chain                string  `json:"chain"`
	Blocks               int64   `json:"blocks"`
	Headers              int64   `json:"headers"`
	BestBlockHash        string  `json:"best_block_hash"`
	VerificationProgress float64 `json:"verification_progress"`
	InitialBlockDownload bool    `json:"initial_block_download"`
	Pruned               bool    `json:"pruned"`
	PruneHeight          int64   `json:"prune_height"`
	SizeOnDisk           int64   `json:"size_on_disk_bytes"`
	MedianTime           int64   `json:"median_time"`
	MempoolTxs           int     `json:"mempool_txs"`
	MempoolBytes         int64   `json:"mempool_bytes"`
	MempoolUsageBytes    int64   `json:"mempool_usage_bytes"`
	MempoolMaxBytes      int64   `json:"mempool_max_bytes"`
	PeersTotal           int     `json:"peers_total"`
	PeersIn              int     `json:"peers_in"`
	PeersOut             int     `json:"peers_out"`
	Subversion           string  `json:"subversion"`
	ProviderName         string  `json:"provider_name"`
}

type Balance struct {
	Address       string `json:"address"`
	ConfirmedSats int64  `json:"confirmed_sats"`
	UnconfirmedSats int64 `json:"unconfirmed_sats"`
	TotalSats     int64  `json:"total_sats"`
}

type UTXO struct {
	TxID        string `json:"txid"`
	Vout        uint32 `json:"vout"`
	AmountSats  int64  `json:"amount_sats"`
	Confirmed   bool   `json:"confirmed"`
	BlockHeight int64  `json:"block_height,omitempty"`
	BlockHash   string `json:"block_hash,omitempty"`
}

type TxInput struct {
	Vin       int    `json:"vin"`
	PrevTxID  string `json:"prev_txid"`
	PrevVout  uint32 `json:"prev_vout"`
	Address   string `json:"address,omitempty"`
	ValueSats int64  `json:"value_sats,omitempty"`
}

type TxOutput struct {
	Vout            uint32 `json:"vout"`
	ValueSats       int64  `json:"value_sats"`
	ScriptPubKeyHex string `json:"script_pubkey_hex"`
	Address         string `json:"address,omitempty"`
}

type Transaction struct {
	TxID          string     `json:"txid"`
	RawHex        string     `json:"raw_hex,omitempty"`
	VSize         int        `json:"vsize"`
	FeeSats       int64      `json:"fee_sats"`
	Confirmed     bool       `json:"confirmed"`
	Confirmations int64      `json:"confirmations"`
	BlockHeight   int64      `json:"block_height,omitempty"`
	BlockHash     string     `json:"block_hash,omitempty"`
	BlockTime     int64      `json:"block_time,omitempty"`
	Inputs        []TxInput  `json:"inputs"`
	Outputs       []TxOutput `json:"outputs"`
}

type ProviderHealth struct {
	Name           string               `json:"name"`
	Kind           string               `json:"kind"`
	EndpointLabel  string               `json:"endpoint_label"`
	Status         ProviderStatus       `json:"status"`
	Score          int                  `json:"score"`
	Priority       int                  `json:"priority"`
	IsActive       bool                 `json:"is_active"`
	BlockHeight    int64                `json:"block_height"`
	TipHash        string               `json:"tip_hash"`
	LagBlocks      int64                `json:"lag_blocks"`
	LatencyMS      int64                `json:"latency_ms"`
	WSConnected    bool                 `json:"ws_connected"`
	HashConsistent bool                 `json:"hash_consistent"`
	CircuitState   CircuitState         `json:"circuit_state"`
	SuccessRate    float64              `json:"success_rate"`
	RequestsTotal  int64                `json:"requests_total"`
	RequestsFailed int64                `json:"requests_failed"`
	RateLimitHits  int64                `json:"rate_limit_hits"`
	Capabilities   ProviderCapabilities `json:"capabilities"`
	LastError      string               `json:"last_error,omitempty"`
	LastCheckedAt  time.Time            `json:"last_checked_at"`
}

type FailoverEvent struct {
	Network        string    `json:"network"`
	FromProvider   string    `json:"from_provider"`
	ToProvider     string    `json:"to_provider"`
	Reason         string    `json:"reason"`
	FromScore      int       `json:"from_score"`
	ToScore        int       `json:"to_score"`
	VerifiedHeight int64     `json:"verified_height"`
	CreatedAt      time.Time `json:"created_at"`
}

type ManagerSnapshot struct {
	Network           string           `json:"network"`
	Mode              string           `json:"mode"`
	ActiveProvider    string           `json:"active_provider"`
	VerifiedHeight    int64            `json:"verified_height"`
	VerifiedBlockHash string           `json:"verified_block_hash"`
	HealthyCount      int              `json:"healthy_count"`
	TotalCount        int              `json:"total_count"`
	FailoverCount     int64            `json:"failover_count"`
	WSConnected       bool             `json:"ws_connected"`
	Providers         []ProviderHealth `json:"providers"`
	UpdatedAt         time.Time        `json:"updated_at"`
}

// BitcoinProvider defines the unified provider-independent abstraction for all
// Bitcoin infrastructure backends (QuickNode, NOWNodes, Mempool.space, Esplora, Bitcoin Core).
type BitcoinProvider interface {
	Name() string
	Kind() string
	EndpointLabel() string
	Priority() int
	Capabilities() ProviderCapabilities

	GetBlockchainInfo(ctx context.Context) (*BlockchainInfo, error)
	GetBlockHeight(ctx context.Context) (int64, error)
	GetBlockHash(ctx context.Context, height int64) (string, error)
	GetBalance(ctx context.Context, address string) (*Balance, error)
	GetUTXOs(ctx context.Context, address string) ([]UTXO, error)
	GetTransaction(ctx context.Context, txid string) (*Transaction, error)
	BroadcastTransaction(ctx context.Context, txHex string) (string, error)
	SubscribeAddress(ctx context.Context, address string) error
	HealthCheck(ctx context.Context) (*ProviderHealth, error)

	// Extended capabilities used gracefully by gateway services when supported.
	GetAddressTxs(ctx context.Context, address string) ([]Transaction, error)
	GetBlockVerbose(ctx context.Context, blockHash string) (*bitcoin.BlockVerbose, error)
	TestMempoolAccept(ctx context.Context, txHex string) (bool, string, error)
	EstimateSmartFeeSatPerVB(ctx context.Context, confTarget int) (int, error)
}

// RedactEndpointURL returns a safe public label (scheme://host) stripping paths,
// query strings, embedded credentials, and API tokens.
func RedactEndpointURL(rawURL string) string {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return "configured-endpoint"
	}
	return fmt.Sprintf("%s://%s", strings.ToLower(u.Scheme), u.Host)
}

// SanitizeProviderError strips potential API tokens or full URLs from error strings.
func SanitizeProviderError(err error, secrets ...string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	for _, s := range secrets {
		if len(s) >= 6 {
			msg = strings.ReplaceAll(msg, s, "[REDACTED]")
		}
	}
	if len(msg) > 220 {
		msg = msg[:220]
	}
	return msg
}

type ProviderEvent struct {
	Type         string
	ProviderName string
	BlockHeight  int64
	BlockHash    string
	Address      string
	TxID         string
	ReceivedAt   time.Time
}

type ProviderFactory func(cfg ProviderEntryConfig) (BitcoinProvider, error)

type ProviderEntryConfig struct {
	Name         string
	Kind         string
	Network      string
	EndpointURL  string
	BlockbookURL string
	WSURL        string
	APIKey       string
	RPCUser      string
	RPCPass      string
	Priority     int
	AllowPrivate bool
	Timeout      time.Duration
}
