package bitcoin

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/btcsuite/btcd/wire/v2"
)

type RPCClient struct {
	baseURL    string
	user       string
	pass       string
	httpClient *http.Client
	reqID      atomic.Int64
}

func NewRPCClient(baseURL, user, pass string) *RPCClient {
	return &RPCClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		user:    user,
		pass:    pass,
		httpClient: &http.Client{
			Timeout: 20 * time.Second,
		},
	}
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  []any  `json:"params"`
}

type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("bitcoin rpc error (%d): %s", e.Code, e.Message)
}

type rpcResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
	ID     int64           `json:"id"`
}

func (c *RPCClient) Call(ctx context.Context, walletName string, method string, params ...any) (json.RawMessage, error) {
	if params == nil {
		params = []any{}
	}
	payload := rpcRequest{
		JSONRPC: "1.0",
		ID:      c.reqID.Add(1),
		Method:  method,
		Params:  params,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	endpoint := c.baseURL
	if walletName != "" {
		endpoint = fmt.Sprintf("%s/wallet/%s", c.baseURL, walletName)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.user, c.pass)
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}

	var parsed rpcResponse
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("http %d decode rpc response: %w", resp.StatusCode, err)
	}
	if parsed.Error != nil {
		return nil, parsed.Error
	}
	return parsed.Result, nil
}

type BlockchainInfo struct {
	Chain                string  `json:"chain"`
	Blocks               int     `json:"blocks"`
	Headers              int     `json:"headers"`
	BestBlockHash        string  `json:"bestblockhash"`
	VerificationProgress float64 `json:"verificationprogress"`
	InitialBlockDownload bool    `json:"initialblockdownload"`
	Pruned               bool    `json:"pruned"`
	PruneHeight          int     `json:"pruneheight"`
	SizeOnDisk           int64   `json:"size_on_disk"`
	MedianTime           int64   `json:"mediantime"`
}

func (c *RPCClient) GetBlockchainInfo(ctx context.Context) (BlockchainInfo, error) {
	raw, err := c.Call(ctx, "", "getblockchaininfo")
	if err != nil {
		return BlockchainInfo{}, err
	}
	var out BlockchainInfo
	return out, json.Unmarshal(raw, &out)
}

type NetworkInfo struct {
	Version        int    `json:"version"`
	Subversion     string `json:"subversion"`
	Connections    int    `json:"connections"`
	ConnectionsIn  int    `json:"connections_in"`
	ConnectionsOut int    `json:"connections_out"`
}

func (c *RPCClient) GetNetworkInfo(ctx context.Context) (NetworkInfo, error) {
	raw, err := c.Call(ctx, "", "getnetworkinfo")
	if err != nil {
		return NetworkInfo{}, err
	}
	var out NetworkInfo
	return out, json.Unmarshal(raw, &out)
}

type MempoolInfo struct {
	Loaded     bool  `json:"loaded"`
	Size       int   `json:"size"`
	Bytes      int64 `json:"bytes"`
	Usage      int64 `json:"usage"`
	MaxMempool int64 `json:"maxmempool"`
}

func (c *RPCClient) GetMempoolInfo(ctx context.Context) (MempoolInfo, error) {
	raw, err := c.Call(ctx, "", "getmempoolinfo")
	if err != nil {
		return MempoolInfo{}, err
	}
	var out MempoolInfo
	return out, json.Unmarshal(raw, &out)
}

func (c *RPCClient) GetBlockHash(ctx context.Context, height int) (string, error) {
	raw, err := c.Call(ctx, "", "getblockhash", height)
	if err != nil {
		return "", err
	}
	var hash string
	return hash, json.Unmarshal(raw, &hash)
}

type BlockVerbose struct {
	Hash              string           `json:"hash"`
	Confirmations     int              `json:"confirmations"`
	Height            int              `json:"height"`
	Time              int64            `json:"time"`
	PreviousBlockHash string           `json:"previousblockhash"`
	Tx                []VerboseTxEntry `json:"tx"`
}

type VerboseTxEntry struct {
	TxID  string        `json:"txid"`
	Hash  string        `json:"hash"`
	VSize int           `json:"vsize"`
	Hex   string        `json:"hex"`
	Fee   float64       `json:"fee"`
	Vin   []VerboseVin  `json:"vin"`
	Vout  []VerboseVout `json:"vout"`
}

type VerboseVin struct {
	Coinbase string       `json:"coinbase,omitempty"`
	TxID     string       `json:"txid,omitempty"`
	Vout     uint32       `json:"vout"`
	PrevOut  *VerboseVout `json:"prevout,omitempty"`
}

type VerboseVout struct {
	Value        float64      `json:"value"`
	N            uint32       `json:"n"`
	ScriptPubKey ScriptPubKey `json:"scriptPubKey"`
}

type ScriptPubKey struct {
	Hex     string `json:"hex"`
	Address string `json:"address"`
	Type    string `json:"type"`
}

func (c *RPCClient) GetBlockVerbose2(ctx context.Context, blockHash string) (BlockVerbose, error) {
	raw, err := c.Call(ctx, "", "getblock", blockHash, 2)
	if err != nil {
		return BlockVerbose{}, err
	}
	var out BlockVerbose
	return out, json.Unmarshal(raw, &out)
}

func (c *RPCClient) GetRawTransactionVerbose(ctx context.Context, txid string) (VerboseTxEntry, error) {
	raw, err := c.Call(ctx, "", "getrawtransaction", txid, true)
	if err != nil {
		return VerboseTxEntry{}, err
	}
	var out VerboseTxEntry
	return out, json.Unmarshal(raw, &out)
}

type MempoolAcceptResult struct {
	TxID         string `json:"txid"`
	Allowed      bool   `json:"allowed"`
	RejectReason string `json:"reject-reason"`
}

func (c *RPCClient) TestMempoolAccept(ctx context.Context, rawTxHex string) (MempoolAcceptResult, error) {
	raw, err := c.Call(ctx, "", "testmempoolaccept", []string{rawTxHex})
	if err != nil {
		return MempoolAcceptResult{}, err
	}
	var arr []MempoolAcceptResult
	if err := json.Unmarshal(raw, &arr); err != nil {
		return MempoolAcceptResult{}, err
	}
	if len(arr) == 0 {
		return MempoolAcceptResult{}, fmt.Errorf("empty testmempoolaccept result")
	}
	return arr[0], nil
}

func (c *RPCClient) SendRawTransaction(ctx context.Context, rawTxHex string) (string, error) {
	raw, err := c.Call(ctx, "", "sendrawtransaction", rawTxHex)
	if err != nil {
		return "", err
	}
	var txid string
	return txid, json.Unmarshal(raw, &txid)
}

type SmartFeeResult struct {
	FeeRate float64  `json:"feerate"` // BTC/kvB
	Errors  []string `json:"errors"`
}

func (c *RPCClient) EstimateSmartFeeSatPerVB(ctx context.Context, confTarget int) (int, error) {
	raw, err := c.Call(ctx, "", "estimatesmartfee", confTarget)
	if err != nil {
		return 0, err
	}
	var res SmartFeeResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return 0, err
	}
	if res.FeeRate <= 0 {
		return 0, fmt.Errorf("insufficient fee estimation data")
	}
	satsPerKvB := int64(math.Round(res.FeeRate * 1e8))
	satPerVB := int((satsPerKvB + 999) / 1000)
	if satPerVB < 1 {
		satPerVB = 1
	}
	return satPerVB, nil
}

// Regtest miner & reorg test helpers (used exclusively when APP_ENV_NETWORK == "regtest").
func (c *RPCClient) EnsureRegtestMinerWallet(ctx context.Context, walletName string) (string, error) {
	_, err := c.Call(ctx, "", "loadwallet", walletName)
	if err != nil {
		_, createErr := c.Call(ctx, "", "createwallet", walletName)
		if createErr != nil && !strings.Contains(createErr.Error(), "already exists") && !strings.Contains(createErr.Error(), "already loaded") {
			return "", createErr
		}
	}

	addrRaw, err := c.Call(ctx, walletName, "getnewaddress", "miner", "bech32")
	if err != nil {
		return "", err
	}
	var minerAddr string
	if err := json.Unmarshal(addrRaw, &minerAddr); err != nil {
		return "", err
	}

	balRaw, err := c.Call(ctx, walletName, "getbalance")
	if err == nil {
		var bal float64
		if json.Unmarshal(balRaw, &bal) == nil && bal < 1.0 {
			_, _ = c.GenerateToAddress(ctx, 101, minerAddr)
		}
	}
	return minerAddr, nil
}

func (c *RPCClient) GenerateToAddress(ctx context.Context, blocks int, addr string) ([]string, error) {
	raw, err := c.Call(ctx, "", "generatetoaddress", blocks, addr)
	if err != nil {
		return nil, err
	}
	var hashes []string
	return hashes, json.Unmarshal(raw, &hashes)
}

func (c *RPCClient) SendToAddress(ctx context.Context, walletName, targetAddr, amountBTC string) (string, error) {
	raw, err := c.Call(ctx, walletName, "sendtoaddress", targetAddr, amountBTC)
	if err != nil {
		return "", err
	}
	var txid string
	return txid, json.Unmarshal(raw, &txid)
}

func (c *RPCClient) InvalidateBlock(ctx context.Context, blockHash string) error {
	_, err := c.Call(ctx, "", "invalidateblock", blockHash)
	return err
}

func (c *RPCClient) ReconsiderBlock(ctx context.Context, blockHash string) error {
	_, err := c.Call(ctx, "", "reconsiderblock", blockHash)
	return err
}

func BtcFloatToSats(btc float64) int64 {
	return int64(math.Round(btc * 1e8))
}

func DecodeWireTx(rawBytes []byte) (*wire.MsgTx, error) {
	var tx wire.MsgTx
	if err := tx.Deserialize(bytes.NewReader(rawBytes)); err != nil {
		return nil, err
	}
	return &tx, nil
}

func DecodeWireTxHex(rawHex string) (*wire.MsgTx, error) {
	b, err := hex.DecodeString(strings.TrimSpace(rawHex))
	if err != nil {
		return nil, err
	}
	return DecodeWireTx(b)
}
