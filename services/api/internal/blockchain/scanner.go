package blockchain

import (
	"context"
	"encoding/hex"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/rates"
	"btc-gateway/api/internal/repository"

	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/go-zeromq/zmq4"
)

type Scanner struct {
	network          string
	rpc              *bitcoin.RPCClient
	repo             *repository.Repository
	zmqRawTxAddr     string
	zmqHashBlockAddr string
	pollInterval     time.Duration
	logger           *slog.Logger
	syncMu           sync.Mutex
	inIBD            atomic.Bool
}

func NewScanner(
	network string,
	rpc *bitcoin.RPCClient,
	repo *repository.Repository,
	zmqRawTxAddr string,
	zmqHashBlockAddr string,
	pollInterval time.Duration,
	logger *slog.Logger,
) *Scanner {
	if pollInterval <= 0 {
		pollInterval = 3 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	s := &Scanner{
		network:          network,
		rpc:              rpc,
		repo:             repo,
		zmqRawTxAddr:     zmqRawTxAddr,
		zmqHashBlockAddr: zmqHashBlockAddr,
		pollInterval:     pollInterval,
		logger:           logger,
	}
	if network != "regtest" {
		s.inIBD.Store(true)
	}
	return s
}

func (s *Scanner) Run(ctx context.Context) {
	if err := s.SyncToTip(ctx); err != nil {
		s.logger.Error("initial_sync_error", slog.String("error", err.Error()))
	}

	blockTrigger := make(chan struct{}, 16)
	go s.runZmqRawTxLoop(ctx)
	go s.runZmqHashBlockLoop(ctx, blockTrigger)

	ticker := time.NewTicker(s.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-blockTrigger:
			if s.inIBD.Load() {
				continue
			}
			if err := s.SyncToTip(ctx); err != nil {
				s.logger.Error("zmq_sync_error", slog.String("error", err.Error()))
			}
		case <-ticker.C:
			if err := s.SyncToTip(ctx); err != nil {
				s.logger.Error("periodic_sync_error", slog.String("error", err.Error()))
			}
		}
	}
}

func (s *Scanner) SyncToTip(ctx context.Context) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	lockConn, lockErr := s.repo.Pool().Acquire(ctx)
	if lockErr == nil {
		const syncLockID int64 = 84002001
		if _, err := lockConn.Exec(ctx, `SELECT pg_advisory_lock($1)`, syncLockID); err == nil {
			defer func() {
				_, _ = lockConn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, syncLockID)
				lockConn.Release()
			}()
		} else {
			lockConn.Release()
		}
	}

	info, err := s.rpc.GetBlockchainInfo(ctx)
	if err != nil {
		return fmt.Errorf("getblockchaininfo: %w", err)
	}

	cp, err := s.repo.GetCheckpoint(ctx, s.network)
	if err != nil {
		return fmt.Errorf("getcheckpoint: %w", err)
	}

	isIBD := s.network != "regtest" && (info.InitialBlockDownload || (cp.LastHeight < 0 && info.Headers > 0 && info.Blocks < info.Headers))
	s.inIBD.Store(isIBD)

	startHeight := cp.LastHeight + 1
	if cp.LastHeight < 0 {
		if isIBD {
			return nil
		}
		if s.network == "regtest" {
			startHeight = 0
		} else if info.Blocks > 144 {
			startHeight = info.Blocks - 144
		} else {
			startHeight = 0
		}
	}

	if cp.LastHeight >= 0 && cp.LastBlockHash != "" {
		nodeHash, err := s.rpc.GetBlockHash(ctx, cp.LastHeight)
		if err != nil || nodeHash != cp.LastBlockHash {
			ancestorHeight, ancestorHash, err := s.findCommonAncestor(ctx, cp.LastHeight-1)
			if err != nil {
				return fmt.Errorf("find common ancestor during reorg: %w", err)
			}
			impactedWallets, rolledBackTxids, err := s.repo.RollbackToAncestorAtomic(ctx, s.network, ancestorHeight, ancestorHash)
			if err != nil {
				return fmt.Errorf("rollback to ancestor %d: %w", ancestorHeight, err)
			}
			s.logger.Warn("reorg_reconciled",
				slog.Int("ancestor_height", ancestorHeight),
				slog.Int("rolled_back_txs", len(rolledBackTxids)),
			)
			for _, wid := range impactedWallets {
				s.emitReorgAndBalance(ctx, wid.String(), rolledBackTxids, ancestorHeight, info.Blocks)
			}
			startHeight = ancestorHeight + 1
			cp.LastHeight = ancestorHeight
			cp.LastBlockHash = ancestorHash
		}
	}

	if startHeight > info.Blocks {
		return nil
	}

	for height := startHeight; height <= info.Blocks; height++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		blockHash, err := s.rpc.GetBlockHash(ctx, height)
		if err != nil {
			return fmt.Errorf("getblockhash(%d): %w", height, err)
		}
		blkVerbose, err := s.rpc.GetBlockVerbose2(ctx, blockHash)
		if err != nil {
			return fmt.Errorf("getblock(%s): %w", blockHash, err)
		}

		if height > 0 && cp.LastHeight == height-1 && cp.LastBlockHash != "" && blkVerbose.PreviousBlockHash != cp.LastBlockHash {
			ancestorHeight, ancestorHash, err := s.findCommonAncestor(ctx, height-1)
			if err != nil {
				return err
			}
			impactedWallets, rolledBackTxids, err := s.repo.RollbackToAncestorAtomic(ctx, s.network, ancestorHeight, ancestorHash)
			if err != nil {
				return err
			}
			for _, wid := range impactedWallets {
				s.emitReorgAndBalance(ctx, wid.String(), rolledBackTxids, ancestorHeight, info.Blocks)
			}
			height = ancestorHeight
			cp.LastHeight = ancestorHeight
			cp.LastBlockHash = ancestorHash
			continue
		}

		indexedBlk, err := convertVerboseBlock(s.network, blkVerbose)
		if err != nil {
			return err
		}

		impacts, err := s.repo.ConnectBlockAtomic(ctx, indexedBlk)
		if err != nil {
			return err
		}

		cp.LastHeight = height
		cp.LastBlockHash = blkVerbose.Hash

		notifiedWallets := make(map[string]struct{})
		notifiedInvoices := make(map[string]struct{})
		for _, imp := range impacts {
			wid := imp.WalletID.String()
			if imp.TxID != "" {
				_ = s.repo.NotifyEvent(ctx, map[string]any{
					"event":       "wallet.transaction." + imp.Status,
					"network":     s.network,
					"merchant_id": imp.MerchantID.String(),
					"wallet_id":   wid,
					"timestamp":   time.Now().UTC().Format(time.RFC3339),
					"data": map[string]any{
						"txid":         imp.TxID,
						"block_height": height,
						"block_hash":   blkVerbose.Hash,
						"status":       imp.Status,
						"direction":    imp.Direction,
						"amount_sats":  imp.AmountSats,
					},
				})
			}
			if imp.InvoicePublicID != "" {
				if _, seen := notifiedInvoices[imp.InvoicePublicID]; !seen {
					notifiedInvoices[imp.InvoicePublicID] = struct{}{}
					_ = s.repo.NotifyEvent(ctx, map[string]any{
						"event":       "invoice.updated",
						"network":     s.network,
						"merchant_id": imp.MerchantID.String(),
						"wallet_id":   wid,
						"invoice_id":  imp.InvoicePublicID,
						"timestamp":   time.Now().UTC().Format(time.RFC3339),
						"data": map[string]any{
							"invoice_id":     imp.InvoicePublicID,
							"status":         imp.InvoiceStatus,
							"block_height":   height,
							"required_sats":  imp.RequiredSats,
							"received_sats":  imp.ReceivedSats,
							"confirmed_sats": imp.ConfirmedSats,
							"remaining_sats": imp.RemainingSats,
							"overpaid_sats":  imp.OverpaidSats,
							"received_btc":   rates.SatoshisToBTCString(imp.ReceivedSats),
							"remaining_btc":  rates.SatoshisToBTCString(imp.RemainingSats),
							"overpaid_btc":   rates.SatoshisToBTCString(imp.OverpaidSats),
						},
					})
				}
			}
			notifiedWallets[wid] = struct{}{}
		}
		for wid := range notifiedWallets {
			s.emitBalanceEvent(ctx, wid)
		}
	}

	_ = s.repo.NotifyEvent(ctx, map[string]any{
		"event":     "wallet.sync.updated",
		"network":   s.network,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"indexed_height": info.Blocks,
			"node_height":    info.Blocks,
			"is_syncing":     false,
		},
	})
	return nil
}

func (s *Scanner) findCommonAncestor(ctx context.Context, startCheckHeight int) (int, string, error) {
	for h := startCheckHeight; h >= 0; h-- {
		storedHash, exists, err := s.repo.GetCanonicalBlockHashAtHeight(ctx, s.network, h)
		if err != nil {
			return -1, "", err
		}
		if !exists {
			continue
		}
		nodeHash, err := s.rpc.GetBlockHash(ctx, h)
		if err == nil && nodeHash == storedHash {
			return h, storedHash, nil
		}
	}
	return -1, "", nil
}

func convertVerboseBlock(network string, blk bitcoin.BlockVerbose) (repository.IndexedBlock, error) {
	out := repository.IndexedBlock{
		Network:   network,
		Hash:      blk.Hash,
		Height:    blk.Height,
		PrevHash:  blk.PreviousBlockHash,
		BlockTime: time.Unix(blk.Time, 0).UTC(),
		Txs:       make([]repository.IndexedTx, 0, len(blk.Tx)),
	}
	for _, tx := range blk.Tx {
		var feeSats int64
		if tx.Fee > 0 {
			feeSats = bitcoin.BtcFloatToSats(tx.Fee)
		}
		itx := repository.IndexedTx{
			TxID:    tx.TxID,
			RawHex:  tx.Hex,
			FeeSats: feeSats,
			VSize:   tx.VSize,
			Inputs:  make([]repository.IndexedInput, 0, len(tx.Vin)),
			Outputs: make([]repository.IndexedOutput, 0, len(tx.Vout)),
		}
		for vinIdx, vin := range tx.Vin {
			if vin.Coinbase != "" || vin.TxID == "" {
				continue
			}
			var valSats int64
			var prevAddr string
			if vin.PrevOut != nil {
				valSats = bitcoin.BtcFloatToSats(vin.PrevOut.Value)
				prevAddr = vin.PrevOut.ScriptPubKey.Address
			}
			itx.Inputs = append(itx.Inputs, repository.IndexedInput{
				Vin:       vinIdx,
				PrevTxID:  vin.TxID,
				PrevVout:  int(vin.Vout),
				Address:   prevAddr,
				ValueSats: valSats,
			})
		}
		for _, vout := range tx.Vout {
			spk, err := hex.DecodeString(vout.ScriptPubKey.Hex)
			if err != nil {
				spk = nil
			}
			itx.Outputs = append(itx.Outputs, repository.IndexedOutput{
				Vout:         int(vout.N),
				ValueSats:    bitcoin.BtcFloatToSats(vout.Value),
				ScriptPubKey: spk,
				Address:      vout.ScriptPubKey.Address,
			})
		}
		out.Txs = append(out.Txs, itx)
	}
	return out, nil
}

func (s *Scanner) ProcessRawTxBytes(ctx context.Context, rawBytes []byte) error {
	msgTx, err := bitcoin.DecodeWireTx(rawBytes)
	if err != nil {
		return err
	}
	params, _, err := address.NetworkParams(s.network)
	if err != nil {
		return err
	}

	txid := msgTx.TxHash().String()
	itx := repository.IndexedTx{
		TxID:    txid,
		RawHex:  hex.EncodeToString(rawBytes),
		VSize:   msgTx.SerializeSize(),
		Inputs:  make([]repository.IndexedInput, 0, len(msgTx.TxIn)),
		Outputs: make([]repository.IndexedOutput, 0, len(msgTx.TxOut)),
	}
	for idx, in := range msgTx.TxIn {
		if in.PreviousOutPoint.Hash.String() == "0000000000000000000000000000000000000000000000000000000000000000" {
			continue
		}
		itx.Inputs = append(itx.Inputs, repository.IndexedInput{
			Vin:      idx,
			PrevTxID: in.PreviousOutPoint.Hash.String(),
			PrevVout: int(in.PreviousOutPoint.Index),
		})
	}
	for idx, out := range msgTx.TxOut {
		addrStr := ""
		_, addrs, _, extractErr := txscript.ExtractPkScriptAddrs(out.PkScript, params)
		if extractErr == nil && len(addrs) > 0 {
			addrStr = addrs[0].EncodeAddress()
		}
		itx.Outputs = append(itx.Outputs, repository.IndexedOutput{
			Vout:         idx,
			ValueSats:    out.Value,
			ScriptPubKey: out.PkScript,
			Address:      addrStr,
		})
	}

	_, _ = s.repo.HandleTxConflictsAtomic(ctx, s.network, itx)

	impacts, err := s.repo.RecordMempoolTxAtomic(ctx, s.network, itx)
	if err != nil {
		return err
	}
	notifiedWallets := make(map[string]struct{})
	for _, imp := range impacts {
		wid := imp.WalletID.String()
		_ = s.repo.NotifyEvent(ctx, map[string]any{
			"event":       "wallet.transaction.detected",
			"network":     s.network,
			"merchant_id": imp.MerchantID.String(),
			"wallet_id":   wid,
			"timestamp":   time.Now().UTC().Format(time.RFC3339),
			"data": map[string]any{
				"txid":          txid,
				"status":        "mempool",
				"confirmations": 0,
				"direction":     imp.Direction,
				"amount_sats":   imp.AmountSats,
			},
		})
		if imp.InvoicePublicID != "" {
			_ = s.repo.NotifyEvent(ctx, map[string]any{
				"event":       "invoice.updated",
				"network":     s.network,
				"merchant_id": imp.MerchantID.String(),
				"wallet_id":   wid,
				"invoice_id":  imp.InvoicePublicID,
				"timestamp":   time.Now().UTC().Format(time.RFC3339),
				"data": map[string]any{
					"invoice_id":     imp.InvoicePublicID,
					"status":         imp.InvoiceStatus,
					"txid":           txid,
					"required_sats":  imp.RequiredSats,
					"received_sats":  imp.ReceivedSats,
					"confirmed_sats": imp.ConfirmedSats,
					"remaining_sats": imp.RemainingSats,
					"overpaid_sats":  imp.OverpaidSats,
					"received_btc":   rates.SatoshisToBTCString(imp.ReceivedSats),
					"remaining_btc":  rates.SatoshisToBTCString(imp.RemainingSats),
					"overpaid_btc":   rates.SatoshisToBTCString(imp.OverpaidSats),
				},
			})
		}
		notifiedWallets[wid] = struct{}{}
	}
	for wid := range notifiedWallets {
		s.emitBalanceEvent(ctx, wid)
	}
	return nil
}

func (s *Scanner) runZmqRawTxLoop(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		if s.inIBD.Load() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}
		sub := zmq4.NewSub(ctx)
		if err := sub.Dial(s.zmqRawTxAddr); err != nil {
			_ = sub.Close()
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
				continue
			}
		}
		if err := sub.SetOption(zmq4.OptionSubscribe, "rawtx"); err != nil {
			_ = sub.Close()
			continue
		}
		s.logger.Info("zmq_subscribed_rawtx", slog.String("addr", s.zmqRawTxAddr))

		for {
			if s.inIBD.Load() {
				_ = sub.Close()
				break
			}
			msg, err := sub.Recv()
			if err != nil {
				_ = sub.Close()
				break
			}
			if len(msg.Frames) >= 2 && !s.inIBD.Load() {
				if procErr := s.ProcessRawTxBytes(ctx, msg.Frames[1]); procErr != nil {
					s.logger.Error("zmq_rawtx_process_error", slog.String("error", procErr.Error()))
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *Scanner) runZmqHashBlockLoop(ctx context.Context, trigger chan<- struct{}) {
	for {
		if ctx.Err() != nil {
			return
		}
		if s.inIBD.Load() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
				continue
			}
		}
		sub := zmq4.NewSub(ctx)
		if err := sub.Dial(s.zmqHashBlockAddr); err != nil {
			_ = sub.Close()
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
				continue
			}
		}
		if err := sub.SetOption(zmq4.OptionSubscribe, "hashblock"); err != nil {
			_ = sub.Close()
			continue
		}
		s.logger.Info("zmq_subscribed_hashblock", slog.String("addr", s.zmqHashBlockAddr))

		for {
			if s.inIBD.Load() {
				_ = sub.Close()
				break
			}
			_, err := sub.Recv()
			if err != nil {
				_ = sub.Close()
				break
			}
			select {
			case trigger <- struct{}{}:
			default:
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (s *Scanner) emitBalanceEvent(ctx context.Context, walletIDStr string) {
	var avail, pend int64
	err := s.repo.Pool().QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN is_spent = FALSE AND confirmations >= 1 THEN amount_sats ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN is_spent = FALSE AND confirmations = 0 THEN amount_sats ELSE 0 END), 0)
		FROM utxos WHERE wallet_id = $1::uuid AND network = $2
	`, walletIDStr, s.network).Scan(&avail, &pend)
	if err != nil {
		return
	}
	_ = s.repo.NotifyEvent(ctx, map[string]any{
		"event":     "wallet.balance.updated",
		"network":   s.network,
		"wallet_id": walletIDStr,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"total_sats":     avail + pend,
			"available_sats": avail,
			"pending_sats":   pend,
		},
	})
}

func (s *Scanner) emitReorgAndBalance(ctx context.Context, walletIDStr string, affectedTxids []string, rollbackHeight, newTip int) {
	_ = s.repo.NotifyEvent(ctx, map[string]any{
		"event":     "wallet.transaction.reorged",
		"network":   s.network,
		"wallet_id": walletIDStr,
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"affected_txids":  affectedTxids,
			"rollback_height": rollbackHeight,
			"new_tip_height":  newTip,
		},
	})
	s.emitBalanceEvent(ctx, walletIDStr)
}
