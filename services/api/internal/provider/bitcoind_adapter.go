package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"btc-gateway/api/internal/bitcoin"
)

// BitcoindAdapter wraps a local Bitcoin Core RPCClient (used for Regtest and optional local Signet).
type BitcoindAdapter struct {
	name          string
	network       string
	endpointLabel string
	priority      int
	rpc           *bitcoin.RPCClient
}

func NewBitcoindAdapter(name, network, endpointURL string, priority int, rpc *bitcoin.RPCClient) *BitcoindAdapter {
	if name == "" {
		name = "bitcoind"
	}
	if priority <= 0 {
		priority = 100
	}
	return &BitcoindAdapter{
		name:          name,
		network:       network,
		endpointLabel: RedactEndpointURL(endpointURL),
		priority:      priority,
		rpc:           rpc,
	}
}

func (a *BitcoindAdapter) RPC() *bitcoin.RPCClient { return a.rpc }
func (a *BitcoindAdapter) Name() string            { return a.name }
func (a *BitcoindAdapter) Kind() string            { return "bitcoind" }
func (a *BitcoindAdapter) EndpointLabel() string   { return a.endpointLabel }
func (a *BitcoindAdapter) Priority() int           { return a.priority }

func (a *BitcoindAdapter) Capabilities() ProviderCapabilities {
	return ProviderCapabilities{
		SupportsWebSocket:     false,
		SupportsAddressIndex:  false,
		SupportsMempoolAccept: true,
		SupportsBlockScan:     true,
		SupportsZMQ:           true,
		SupportsFeeEstimate:   true,
	}
}

func (a *BitcoindAdapter) GetBlockchainInfo(ctx context.Context) (*BlockchainInfo, error) {
	info, err := a.rpc.GetBlockchainInfo(ctx)
	if err != nil {
		return nil, err
	}
	netInfo, _ := a.rpc.GetNetworkInfo(ctx)
	mpInfo, _ := a.rpc.GetMempoolInfo(ctx)
	return &BlockchainInfo{
		Chain:                info.Chain,
		Blocks:               int64(info.Blocks),
		Headers:              int64(info.Headers),
		BestBlockHash:        info.BestBlockHash,
		VerificationProgress: info.VerificationProgress,
		InitialBlockDownload: info.InitialBlockDownload,
		Pruned:               info.Pruned,
		PruneHeight:          int64(info.PruneHeight),
		SizeOnDisk:           info.SizeOnDisk,
		MedianTime:           info.MedianTime,
		MempoolTxs:           mpInfo.Size,
		MempoolBytes:         mpInfo.Bytes,
		MempoolUsageBytes:    mpInfo.Usage,
		MempoolMaxBytes:      mpInfo.MaxMempool,
		PeersTotal:           netInfo.Connections,
		PeersIn:              netInfo.ConnectionsIn,
		PeersOut:             netInfo.ConnectionsOut,
		Subversion:           netInfo.Subversion,
		ProviderName:         a.name,
	}, nil
}

func (a *BitcoindAdapter) GetBlockHeight(ctx context.Context) (int64, error) {
	info, err := a.rpc.GetBlockchainInfo(ctx)
	if err != nil {
		return 0, err
	}
	return int64(info.Blocks), nil
}

func (a *BitcoindAdapter) GetBlockHash(ctx context.Context, height int64) (string, error) {
	return a.rpc.GetBlockHash(ctx, int(height))
}

func (a *BitcoindAdapter) GetBalance(ctx context.Context, address string) (*Balance, error) {
	return nil, ErrNotSupported
}

func (a *BitcoindAdapter) GetUTXOs(ctx context.Context, address string) ([]UTXO, error) {
	return nil, ErrNotSupported
}

func (a *BitcoindAdapter) GetAddressTxs(ctx context.Context, address string) ([]Transaction, error) {
	return nil, ErrNotSupported
}

func (a *BitcoindAdapter) GetTransaction(ctx context.Context, txid string) (*Transaction, error) {
	raw, err := a.rpc.GetRawTransactionVerbose(ctx, txid)
	if err != nil {
		return nil, err
	}
	out := &Transaction{
		TxID:    raw.TxID,
		RawHex:  raw.Hex,
		VSize:   raw.VSize,
		FeeSats: bitcoin.BtcFloatToSats(raw.Fee),
		Inputs:  make([]TxInput, 0, len(raw.Vin)),
		Outputs: make([]TxOutput, 0, len(raw.Vout)),
	}
	for idx, vin := range raw.Vin {
		if vin.Coinbase != "" || vin.TxID == "" {
			continue
		}
		var val int64
		var addr string
		if vin.PrevOut != nil {
			val = bitcoin.BtcFloatToSats(vin.PrevOut.Value)
			addr = vin.PrevOut.ScriptPubKey.Address
		}
		out.Inputs = append(out.Inputs, TxInput{
			Vin:       idx,
			PrevTxID:  vin.TxID,
			PrevVout:  vin.Vout,
			Address:   addr,
			ValueSats: val,
		})
	}
	for _, vout := range raw.Vout {
		out.Outputs = append(out.Outputs, TxOutput{
			Vout:            vout.N,
			ValueSats:       bitcoin.BtcFloatToSats(vout.Value),
			ScriptPubKeyHex: vout.ScriptPubKey.Hex,
			Address:         vout.ScriptPubKey.Address,
		})
	}

	// Best-effort confirmation check via getrawtransaction verbose JSON fields.
	if fullRaw, err2 := a.rpc.Call(ctx, "", "getrawtransaction", txid, true); err2 == nil {
		var meta struct {
			Confirmations int64  `json:"confirmations"`
			BlockHash     string `json:"blockhash"`
			BlockTime     int64  `json:"blocktime"`
		}
		if json.Unmarshal(fullRaw, &meta) == nil {
			out.Confirmations = meta.Confirmations
			out.Confirmed = meta.Confirmations > 0
			out.BlockHash = meta.BlockHash
			out.BlockTime = meta.BlockTime
		}
	}
	return out, nil
}

func (a *BitcoindAdapter) GetBlockVerbose(ctx context.Context, blockHash string) (*bitcoin.BlockVerbose, error) {
	blk, err := a.rpc.GetBlockVerbose2(ctx, blockHash)
	if err != nil {
		return nil, err
	}
	return &blk, nil
}

func (a *BitcoindAdapter) TestMempoolAccept(ctx context.Context, txHex string) (bool, string, error) {
	res, err := a.rpc.TestMempoolAccept(ctx, txHex)
	if err != nil {
		return false, "", err
	}
	return res.Allowed, res.RejectReason, nil
}

func (a *BitcoindAdapter) BroadcastTransaction(ctx context.Context, txHex string) (string, error) {
	return a.rpc.SendRawTransaction(ctx, txHex)
}

func (a *BitcoindAdapter) EstimateSmartFeeSatPerVB(ctx context.Context, confTarget int) (int, error) {
	return a.rpc.EstimateSmartFeeSatPerVB(ctx, confTarget)
}

func (a *BitcoindAdapter) SubscribeAddress(_ context.Context, _ string) error {
	return ErrNotSupported
}

func (a *BitcoindAdapter) HealthCheck(ctx context.Context) (*ProviderHealth, error) {
	start := time.Now()
	info, err := a.GetBlockchainInfo(ctx)
	latency := time.Since(start).Milliseconds()
	h := &ProviderHealth{
		Name:          a.name,
		Kind:          a.Kind(),
		EndpointLabel: a.endpointLabel,
		Priority:      a.priority,
		LatencyMS:     latency,
		Capabilities:  a.Capabilities(),
		LastCheckedAt: time.Now().UTC(),
	}
	if err != nil {
		h.Status = StatusUnhealthy
		h.LastError = SanitizeProviderError(err)
		return h, fmt.Errorf("bitcoind health check failed: %w", err)
	}
	h.Status = StatusHealthy
	h.BlockHeight = info.Blocks
	h.TipHash = info.BestBlockHash
	h.HashConsistent = true
	return h, nil
}
