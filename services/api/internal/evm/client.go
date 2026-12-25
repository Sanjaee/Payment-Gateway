package evm

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"btc-gateway/api/internal/security"

	"golang.org/x/crypto/sha3"
)

const (
	HyperEVMMainnetChainID int64 = 999
	HyperEVMTestnetChainID int64 = 998

	HYPEDecimalsGwei int   = 9
	HYPEDecimalsWei  int   = 18
	MinHYPEGwei      int64 = 100_000 // 0.000100000 HYPE

	DefaultMainnetRPCURL       = "https://rpc.hyperliquid.xyz/evm"
	DefaultTestnetRPCURL       = "https://rpc.hyperliquid-testnet.xyz/evm"
	DefaultTestnetBackupRPCURL = "https://hyperliquid-testnet.drpc.org"
)

var (
	WeiPerGwei = big.NewInt(1_000_000_000)
	WeiPerHYPE = new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)

	ErrInvalidAddress = errors.New("invalid EVM address")
	ErrRateLimited    = errors.New("evm provider rate limited")
	ErrTxFailed       = errors.New("evm transaction reverted on-chain")
)

func NormalizeNetwork(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "mainnet", "main":
		return "mainnet"
	case "testnet", "test":
		return "testnet"
	default:
		return ""
	}
}

func ChainIDForNetwork(network string) (int64, bool) {
	switch NormalizeNetwork(network) {
	case "mainnet":
		return HyperEVMMainnetChainID, true
	case "testnet":
		return HyperEVMTestnetChainID, true
	default:
		return 0, false
	}
}

func ExplorerTxURL(txHash, network string) string {
	if NormalizeNetwork(network) == "mainnet" {
		return "https://purrsec.com/tx/" + txHash
	}
	return "https://testnet.purrsec.com/tx/" + txHash
}

// LegacyKeccak256 computes Ethereum's original Keccak-256 hash.
func LegacyKeccak256(data []byte) [32]byte {
	h := sha3.NewLegacyKeccak256()
	_, _ = h.Write(data)
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func ValidateAddress(addr string) error {
	s := strings.TrimSpace(addr)
	if len(s) != 42 || (!strings.HasPrefix(s, "0x") && !strings.HasPrefix(s, "0X")) {
		return ErrInvalidAddress
	}
	if _, err := hex.DecodeString(s[2:]); err != nil {
		return ErrInvalidAddress
	}
	return nil
}

func NormalizeAddress(addr string) string {
	if err := ValidateAddress(addr); err != nil {
		return ""
	}
	return "0x" + strings.ToLower(strings.TrimSpace(addr)[2:])
}

func DecodeAddressBytes(addr string) ([]byte, error) {
	if err := ValidateAddress(addr); err != nil {
		return nil, err
	}
	return hex.DecodeString(strings.TrimSpace(addr)[2:])
}

// ToChecksumAddress applies EIP-55 mixed-case checksumming.
func ToChecksumAddress(addr string) string {
	norm := NormalizeAddress(addr)
	if norm == "" {
		return ""
	}
	lowerHex := norm[2:]
	hash := LegacyKeccak256([]byte(lowerHex))
	hashHex := hex.EncodeToString(hash[:])

	var b strings.Builder
	b.Grow(42)
	b.WriteString("0x")
	for i := 0; i < 40; i++ {
		c := lowerHex[i]
		if c >= 'a' && c <= 'f' && hashHex[i] >= '8' {
			b.WriteByte(c - 32)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// AmountToWei converts a positive decimal HYPE string into exact integer wei using math/big.Rat.
func AmountToWei(amountStr string) (*big.Int, error) {
	trimmed := strings.TrimSpace(amountStr)
	if trimmed == "" {
		return nil, errors.New("amount is required")
	}
	rat, ok := new(big.Rat).SetString(trimmed)
	if !ok || rat.Sign() <= 0 {
		return nil, errors.New("amount must be a positive decimal number")
	}
	if dot := strings.IndexByte(trimmed, '.'); dot >= 0 && len(trimmed)-dot-1 > HYPEDecimalsWei {
		return nil, fmt.Errorf("amount exceeds maximum precision of %d decimals", HYPEDecimalsWei)
	}
	scaled := new(big.Rat).Mul(rat, new(big.Rat).SetInt(WeiPerHYPE))
	if !scaled.IsInt() {
		return nil, errors.New("amount has sub-wei precision")
	}
	wei := new(big.Int).Set(scaled.Num())
	if wei.Sign() <= 0 {
		return nil, errors.New("amount must be greater than zero")
	}
	return wei, nil
}

// AmountToGwei converts a positive decimal HYPE string (up to 9 decimals) into exact integer gwei.
func AmountToGwei(amountStr string) (int64, error) {
	trimmed := strings.TrimSpace(amountStr)
	if trimmed == "" {
		return 0, errors.New("amount is required")
	}
	if dot := strings.IndexByte(trimmed, '.'); dot >= 0 && len(trimmed)-dot-1 > HYPEDecimalsGwei {
		return 0, fmt.Errorf("amount exceeds maximum invoice precision of %d decimals", HYPEDecimalsGwei)
	}
	rat, ok := new(big.Rat).SetString(trimmed)
	if !ok || rat.Sign() <= 0 {
		return 0, errors.New("amount must be a positive decimal number")
	}
	scaled := new(big.Rat).Mul(rat, new(big.Rat).SetInt(WeiPerGwei))
	if !scaled.IsInt() || !scaled.Num().IsInt64() {
		return 0, errors.New("gwei amount out of bounds")
	}
	v := scaled.Num().Int64()
	if v <= 0 {
		return 0, errors.New("amount must be greater than zero")
	}
	return v, nil
}

func GweiToWei(gwei int64) *big.Int {
	return new(big.Int).Mul(big.NewInt(gwei), WeiPerGwei)
}

func FormatGwei(gwei int64) string {
	neg := gwei < 0
	if neg {
		gwei = -gwei
	}
	whole := gwei / 1_000_000_000
	frac := gwei % 1_000_000_000
	out := fmt.Sprintf("%d.%09d", whole, frac)
	if neg {
		return "-" + out
	}
	return out
}

func FormatWei(wei *big.Int, fracDigits int) string {
	if wei == nil {
		return "0." + strings.Repeat("0", max(0, fracDigits))
	}
	neg := wei.Sign() < 0
	abs := new(big.Int).Abs(wei)
	whole := new(big.Int).Quo(abs, WeiPerHYPE)
	rem := new(big.Int).Rem(abs, WeiPerHYPE)
	fracFull := fmt.Sprintf("%018s", rem.String())
	if fracDigits <= 0 {
		if neg {
			return "-" + whole.String()
		}
		return whole.String()
	}
	if fracDigits > 18 {
		fracDigits = 18
	}
	out := whole.String() + "." + fracFull[:fracDigits]
	if neg {
		return "-" + out
	}
	return out
}

// BuildHyperEVMPayURI constructs an EIP-681 payment URI for HyperEVM native HYPE.
func BuildHyperEVMPayURI(address, network, amountDisplay string) string {
	cs := ToChecksumAddress(address)
	if cs == "" {
		return ""
	}
	chainID, ok := ChainIDForNetwork(network)
	if !ok {
		chainID = HyperEVMTestnetChainID
	}
	base := fmt.Sprintf("ethereum:%s@%d", cs, chainID)
	if strings.TrimSpace(amountDisplay) != "" {
		if wei, err := AmountToWei(amountDisplay); err == nil {
			return base + "?value=" + wei.String()
		}
	}
	return base
}

func ParseHexBigInt(raw string) (*big.Int, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X")
	if s == "" {
		return big.NewInt(0), nil
	}
	v, ok := new(big.Int).SetString(s, 16)
	if !ok {
		return nil, fmt.Errorf("invalid hex integer %q", raw)
	}
	return v, nil
}

func ParseHexUint64(raw string) (uint64, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X")
	if s == "" {
		return 0, nil
	}
	return strconv.ParseUint(s, 16, 64)
}

// Client is a minimal, TLS-enforced, SSRF-guarded JSON-RPC client for HyperEVM.
type Client struct {
	name       string
	rpcURL     string
	httpClient *http.Client
	reqID      atomic.Uint64
}

func NewClient(name, rpcURL string, timeout time.Duration) (*Client, error) {
	trimmed := strings.TrimSpace(rpcURL)
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("invalid https EVM RPC URL for provider %q", name)
	}
	if timeout <= 0 {
		timeout = 12 * time.Second
	}
	tr := &http.Transport{
		DialContext:         security.SafeDialContext(false),
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		MaxIdleConns:        16,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     60 * time.Second,
	}
	return &Client{
		name:       name,
		rpcURL:     trimmed,
		httpClient: &http.Client{Timeout: timeout, Transport: tr},
	}, nil
}

func (c *Client) Name() string { return c.name }

func (c *Client) EndpointLabel() string {
	u, err := url.Parse(c.rpcURL)
	if err != nil {
		return c.name
	}
	return u.Scheme + "://" + u.Host
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      uint64 `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) Call(ctx context.Context, method string, params any, out any) error {
	id := c.reqID.Add(1)
	if params == nil {
		params = []any{}
	}
	body, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.rpcURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests {
		return ErrRateLimited
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("evm rpc http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var rpcResp rpcResponse
	if err := json.Unmarshal(raw, &rpcResp); err != nil {
		return fmt.Errorf("evm rpc invalid json: %w", err)
	}
	if rpcResp.Error != nil {
		msg := strings.ToLower(rpcResp.Error.Message)
		if rpcResp.Error.Code == -32005 || strings.Contains(msg, "rate limit") || strings.Contains(msg, "too many requests") {
			return ErrRateLimited
		}
		return fmt.Errorf("evm rpc error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if out != nil && len(rpcResp.Result) > 0 {
		return json.Unmarshal(rpcResp.Result, out)
	}
	return nil
}

func (c *Client) ChainID(ctx context.Context) (int64, error) {
	var res string
	if err := c.Call(ctx, "eth_chainId", []any{}, &res); err != nil {
		return 0, err
	}
	v, err := ParseHexUint64(res)
	if err != nil {
		return 0, err
	}
	return int64(v), nil
}

func (c *Client) BlockNumber(ctx context.Context) (uint64, error) {
	var res string
	if err := c.Call(ctx, "eth_blockNumber", []any{}, &res); err != nil {
		return 0, err
	}
	return ParseHexUint64(res)
}

func (c *Client) GetBalance(ctx context.Context, addr string) (*big.Int, error) {
	norm := NormalizeAddress(addr)
	if norm == "" {
		return nil, ErrInvalidAddress
	}
	var res string
	if err := c.Call(ctx, "eth_getBalance", []any{norm, "latest"}, &res); err != nil {
		return nil, err
	}
	return ParseHexBigInt(res)
}

func (c *Client) GetTransactionCount(ctx context.Context, addr string, tag string) (uint64, error) {
	norm := NormalizeAddress(addr)
	if norm == "" {
		return 0, ErrInvalidAddress
	}
	if tag == "" {
		tag = "pending"
	}
	var res string
	if err := c.Call(ctx, "eth_getTransactionCount", []any{norm, tag}, &res); err != nil {
		return 0, err
	}
	return ParseHexUint64(res)
}

func (c *Client) GasPrice(ctx context.Context) (*big.Int, error) {
	var res string
	if err := c.Call(ctx, "eth_gasPrice", []any{}, &res); err != nil {
		return nil, err
	}
	return ParseHexBigInt(res)
}

func (c *Client) MaxPriorityFeePerGas(ctx context.Context) (*big.Int, error) {
	var res string
	if err := c.Call(ctx, "eth_maxPriorityFeePerGas", []any{}, &res); err != nil {
		return nil, err
	}
	return ParseHexBigInt(res)
}

type BlockTx struct {
	Hash  string `json:"hash"`
	From  string `json:"from"`
	To    string `json:"to"`
	Value string `json:"value"`
	Input string `json:"input"`
}

type Block struct {
	Number       string    `json:"number"`
	Hash         string    `json:"hash"`
	Timestamp    string    `json:"timestamp"`
	Transactions []BlockTx `json:"transactions"`
}

func (c *Client) GetBlockByNumber(ctx context.Context, blockNum uint64) (*Block, error) {
	var blk *Block
	hexNum := "0x" + strconv.FormatUint(blockNum, 16)
	if err := c.Call(ctx, "eth_getBlockByNumber", []any{hexNum, true}, &blk); err != nil {
		return nil, err
	}
	return blk, nil
}

type TxReceipt struct {
	TransactionHash   string `json:"transactionHash"`
	BlockNumber       string `json:"blockNumber"`
	Status            string `json:"status"`
	GasUsed           string `json:"gasUsed"`
	EffectiveGasPrice string `json:"effectiveGasPrice"`
}

func (c *Client) GetTransactionReceipt(ctx context.Context, txHash string) (*TxReceipt, error) {
	var rcpt *TxReceipt
	if err := c.Call(ctx, "eth_getTransactionReceipt", []any{txHash}, &rcpt); err != nil {
		return nil, err
	}
	return rcpt, nil
}

func (c *Client) SendRawTransaction(ctx context.Context, rawHex string) (string, error) {
	h := strings.TrimSpace(rawHex)
	if !strings.HasPrefix(h, "0x") && !strings.HasPrefix(h, "0X") {
		h = "0x" + h
	}
	var txHash string
	if err := c.Call(ctx, "eth_sendRawTransaction", []any{h}, &txHash); err != nil {
		return "", err
	}
	return txHash, nil
}
