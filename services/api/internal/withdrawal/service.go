package withdrawal

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/repository"

	"github.com/btcsuite/btcd/btcutil/psbt"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/btcsuite/btcd/wire"
	"github.com/google/uuid"
)

const (
	DustThresholdSats int64 = 546
	HardenedBit       uint32 = 0x80000000
)

var (
	ErrInsufficientFunds  = errors.New("insufficient confirmed funds")
	ErrInvalidWithdrawal  = errors.New("invalid withdrawal request")
	ErrInvalidSignedTx    = errors.New("invalid signed transaction")
	ErrMempoolRejected    = errors.New("transaction rejected by Bitcoin Core mempool")
)

type FeeEstimate struct {
	Network       string `json:"network"`
	SlowSatVB     int    `json:"slow_sat_vb"`
	NormalSatVB   int    `json:"normal_sat_vb"`
	FastSatVB     int    `json:"fast_sat_vb"`
	MinRelaySatVB int    `json:"min_relay_sat_vb"`
}

type Service struct {
	repo    *repository.Repository
	rpc     *bitcoin.RPCClient
	network string
}

func NewService(repo *repository.Repository, rpc *bitcoin.RPCClient, network string) *Service {
	return &Service{repo: repo, rpc: rpc, network: network}
}

func (s *Service) EstimateFees(ctx context.Context) FeeEstimate {
	slow, errSlow := s.rpc.EstimateSmartFeeSatPerVB(ctx, 12)
	normal, errNorm := s.rpc.EstimateSmartFeeSatPerVB(ctx, 6)
	fast, errFast := s.rpc.EstimateSmartFeeSatPerVB(ctx, 2)

	if errSlow != nil || slow < 1 {
		slow = 1
	}
	if errNorm != nil || normal < slow {
		normal = max(2, slow)
	}
	if errFast != nil || fast < normal {
		fast = max(5, normal)
	}

	return FeeEstimate{
		Network:       s.network,
		SlowSatVB:     slow,
		NormalSatVB:   normal,
		FastSatVB:     fast,
		MinRelaySatVB: 1,
	}
}

func (s *Service) MaxSpendableSats(ctx context.Context, walletID uuid.UUID, destAddress string, feeRateSatVB int) (int64, int64, error) {
	if feeRateSatVB < 1 {
		feeRateSatVB = 1
	}
	_, destType, err := address.ScriptPubKeyForAddress(destAddress, s.network)
	if err != nil {
		return 0, 0, fmt.Errorf("%w: %v", ErrInvalidWithdrawal, err)
	}
	utxos, err := s.repo.ListSpendableUTXOs(ctx, walletID, s.network)
	if err != nil {
		return 0, 0, err
	}
	if len(utxos) == 0 {
		return 0, 0, ErrInsufficientFunds
	}
	var total int64
	for _, u := range utxos {
		total += u.AmountSats
	}
	vsize := estimateVSize(utxos, destType, false)
	fee := int64(vsize) * int64(feeRateSatVB)
	maxSend := total - fee
	if maxSend < DustThresholdSats {
		return 0, fee, ErrInsufficientFunds
	}
	return maxSend, fee, nil
}

type PrepareRequest struct {
	MerchantID         uuid.UUID
	WalletID           uuid.UUID
	DestinationAddress string
	AmountSats         int64
	FeeRateSatVB       int
	SendMax            bool
	RequestedByAPIKey  *uuid.UUID
}

// PreparePSBT selects confirmed UTXOs, allocates a fresh internal change address if needed,
// constructs a real BIP174/BIP371 unsigned PSBT, and persists a pending_signature withdrawal record.
func (s *Service) PreparePSBT(ctx context.Context, req PrepareRequest) (repository.WithdrawalRecord, error) {
	destScript, destType, err := address.ScriptPubKeyForAddress(req.DestinationAddress, s.network)
	if err != nil {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: %v", ErrInvalidWithdrawal, err)
	}
	if req.FeeRateSatVB < 1 {
		req.FeeRateSatVB = 1
	}
	if !req.SendMax && req.AmountSats < DustThresholdSats {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: amount must be at least %d sats", ErrInvalidWithdrawal, DustThresholdSats)
	}

	utxos, err := s.repo.ListSpendableUTXOs(ctx, req.WalletID, s.network)
	if err != nil {
		return repository.WithdrawalRecord{}, err
	}
	if len(utxos) == 0 {
		return repository.WithdrawalRecord{}, ErrInsufficientFunds
	}

	selected, sendAmt, feeSats, changeSats, err := SelectUTXOsAndComputeFees(utxos, req.AmountSats, req.FeeRateSatVB, destType, req.SendMax)
	if err != nil {
		return repository.WithdrawalRecord{}, err
	}

	var changeAddr string
	var changeIdxPtr *int
	var changeScript []byte
	if changeSats >= DustThresholdSats {
		addrStr, idx, err := s.repo.AllocateChangeAddress(ctx, req.WalletID, s.network, "bip84")
		if err != nil {
			return repository.WithdrawalRecord{}, fmt.Errorf("allocate change address: %w", err)
		}
		cs, _, err := address.ScriptPubKeyForAddress(addrStr, s.network)
		if err != nil {
			return repository.WithdrawalRecord{}, err
		}
		changeAddr = addrStr
		changeIdxPtr = &idx
		changeScript = cs
	}

	psbtB64, err := BuildUnsignedPSBTBase64(s.network, selected, destScript, sendAmt, changeScript, changeSats)
	if err != nil {
		return repository.WithdrawalRecord{}, err
	}

	rec := repository.WithdrawalRecord{
		MerchantID:         req.MerchantID,
		WalletID:           req.WalletID,
		Network:            s.network,
		DestinationAddress: strings.TrimSpace(req.DestinationAddress),
		AmountSats:         sendAmt,
		FeeSats:            feeSats,
		FeeRateSatVB:       req.FeeRateSatVB,
		ChangeAddress:      changeAddr,
		ChangeIndex:        changeIdxPtr,
		ChangeSats:         changeSats,
		UnsignedPSBTBase64: psbtB64,
		SelectedUTXOs:      selected,
		Status:             "pending_signature",
	}
	return s.repo.CreateWithdrawalRecord(ctx, rec, req.RequestedByAPIKey)
}

func SelectUTXOsAndComputeFees(
	utxos []repository.SelectedUTXORef,
	requestedSats int64,
	feeRateSatVB int,
	destType string,
	sendMax bool,
) (selected []repository.SelectedUTXORef, sendAmt int64, feeSats int64, changeSats int64, err error) {
	if sendMax {
		var total int64
		for _, u := range utxos {
			total += u.AmountSats
		}
		vsize := estimateVSize(utxos, destType, false)
		fee := int64(vsize) * int64(feeRateSatVB)
		send := total - fee
		if send < DustThresholdSats {
			return nil, 0, 0, 0, ErrInsufficientFunds
		}
		return utxos, send, fee, 0, nil
	}

	var acc int64
	for _, u := range utxos {
		selected = append(selected, u)
		acc += u.AmountSats

		feeNoChange := int64(estimateVSize(selected, destType, false)) * int64(feeRateSatVB)
		if acc < requestedSats+feeNoChange {
			continue
		}

		// Try with change output first
		feeWithChange := int64(estimateVSize(selected, destType, true)) * int64(feeRateSatVB)
		rem := acc - requestedSats - feeWithChange
		if rem >= DustThresholdSats {
			return selected, requestedSats, feeWithChange, rem, nil
		}

		// Remainder below dust: absorb into miner fee cleanly (no dust output)
		return selected, requestedSats, acc - requestedSats, 0, nil
	}

	return nil, 0, 0, 0, ErrInsufficientFunds
}

func estimateVSize(inputs []repository.SelectedUTXORef, destType string, hasChange bool) int {
	// Weight units / 4 rounded up: overhead 42 WU + inputs + outputs
	wu := 42
	for _, in := range inputs {
		if in.Purpose == "bip86" {
			wu += 230 // ~57.5 vB per P2TR keypath input
		} else {
			wu += 272 // ~68 vB per P2WPKH input
		}
	}
	wu += outputWeightUnits(destType)
	if hasChange {
		wu += 124 // P2WPKH change output (31 vB)
	}
	return (wu + 3) / 4
}

func outputWeightUnits(addrType string) int {
	switch addrType {
	case "p2tr", "p2wsh":
		return 172 // 43 vB
	case "p2sh":
		return 128 // 32 vB
	case "p2pkh":
		return 136 // 34 vB
	default:
		return 124 // 31 vB (p2wpkh)
	}
}

func BuildUnsignedPSBTBase64(
	network string,
	selected []repository.SelectedUTXORef,
	destScript []byte,
	sendSats int64,
	changeScript []byte,
	changeSats int64,
) (string, error) {
	_, coinType, err := address.NetworkParams(network)
	if err != nil {
		return "", err
	}

	outpoints := make([]*wire.OutPoint, 0, len(selected))
	nSeqs := make([]uint32, 0, len(selected))
	for _, u := range selected {
		h, err := chainhash.NewHashFromStr(u.TxID)
		if err != nil {
			return "", fmt.Errorf("invalid input txid %s: %w", u.TxID, err)
		}
		outpoints = append(outpoints, wire.NewOutPoint(h, uint32(u.Vout)))
		// Enable opt-in RBF (sequence 0xfffffffd)
		nSeqs = append(nSeqs, 0xfffffffd)
	}

	outputs := []*wire.TxOut{
		wire.NewTxOut(sendSats, destScript),
	}
	if changeSats >= DustThresholdSats && len(changeScript) > 0 {
		outputs = append(outputs, wire.NewTxOut(changeSats, changeScript))
	}

	pkt, err := psbt.New(outpoints, outputs, 2, 0, nSeqs)
	if err != nil {
		return "", fmt.Errorf("create psbt packet: %w", err)
	}

	for i, u := range selected {
		spk, err := hex.DecodeString(u.ScriptPubKeyHex)
		if err != nil {
			return "", err
		}
		pkt.Inputs[i].WitnessUtxo = wire.NewTxOut(u.AmountSats, spk)

		fpBytes, err := hex.DecodeString(u.MasterFP)
		var fp uint32
		if err == nil && len(fpBytes) == 4 {
			fp = binary.BigEndian.Uint32(fpBytes)
		}

		chainNum := uint32(0)
		if u.Chain == "internal" {
			chainNum = 1
		}

		pubBytes, err := hex.DecodeString(u.PubKeyHex)
		if err == nil && len(pubBytes) == 33 {
			if u.Purpose == "bip86" {
				xOnly := pubBytes[1:]
				pkt.Inputs[i].TaprootInternalKey = xOnly
				pkt.Inputs[i].TaprootBip32Derivation = []*psbt.TaprootBip32Derivation{
					{
						XOnlyPubKey:          xOnly,
						MasterKeyFingerprint: fp,
						Bip32Path: []uint32{
							86 | HardenedBit,
							coinType | HardenedBit,
							0 | HardenedBit,
							chainNum,
							uint32(u.DerivationIndex),
						},
					},
				}
			} else {
				pkt.Inputs[i].Bip32Derivation = []*psbt.Bip32Derivation{
					{
						PubKey:               pubBytes,
						MasterKeyFingerprint: fp,
						Bip32Path: []uint32{
							84 | HardenedBit,
							coinType | HardenedBit,
							0 | HardenedBit,
							chainNum,
							uint32(u.DerivationIndex),
						},
					},
				}
			}
		}
	}

	return pkt.B64Encode()
}

// BroadcastSignedWithdrawal verifies that a locally signed raw transaction matches the prepared withdrawal,
// passes Bitcoin Core's testmempoolaccept, broadcasts via sendrawtransaction, and records the broadcast.
func (s *Service) BroadcastSignedWithdrawal(
	ctx context.Context,
	userID, merchantID uuid.UUID,
	publicID, rawTxHex, ipAddress, userAgent string,
) (repository.WithdrawalRecord, error) {
	wd, err := s.repo.GetWithdrawalByPublicID(ctx, merchantID, publicID)
	if err != nil {
		return repository.WithdrawalRecord{}, err
	}
	if wd.Status != "pending_signature" {
		if wd.Status == "broadcast" || wd.Status == "confirming" || wd.Status == "confirmed" {
			return wd, nil
		}
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: withdrawal status is %s", ErrInvalidSignedTx, wd.Status)
	}

	cleanedHex := strings.TrimSpace(rawTxHex)
	msgTx, err := bitcoin.DecodeWireTxHex(cleanedHex)
	if err != nil {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: %v", ErrInvalidSignedTx, err)
	}
	if len(msgTx.TxIn) == 0 || len(msgTx.TxOut) == 0 {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: missing inputs or outputs", ErrInvalidSignedTx)
	}

	hasWitness := false
	for _, in := range msgTx.TxIn {
		if len(in.Witness) > 0 {
			hasWitness = true
			break
		}
	}
	if !hasWitness {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: transaction lacks SegWit/Taproot witness", ErrInvalidSignedTx)
	}

	params, _, err := address.NetworkParams(s.network)
	if err != nil {
		return repository.WithdrawalRecord{}, err
	}

	// Verify destination output matches exact prepared withdrawal
	if len(msgTx.TxOut) < 1 || msgTx.TxOut[0].Value != wd.AmountSats {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: destination output amount mismatch", ErrInvalidSignedTx)
	}
	_, addrs0, _, err := txscript.ExtractPkScriptAddrs(msgTx.TxOut[0].PkScript, params)
	if err != nil || len(addrs0) == 0 || addrs0[0].EncodeAddress() != wd.DestinationAddress {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: destination output address mismatch", ErrInvalidSignedTx)
	}

	// Verify optional change output matches prepared change address & sats
	if wd.ChangeSats >= DustThresholdSats && wd.ChangeAddress != "" {
		if len(msgTx.TxOut) < 2 || msgTx.TxOut[1].Value != wd.ChangeSats {
			return repository.WithdrawalRecord{}, fmt.Errorf("%w: change output amount mismatch", ErrInvalidSignedTx)
		}
		_, addrs1, _, err := txscript.ExtractPkScriptAddrs(msgTx.TxOut[1].PkScript, params)
		if err != nil || len(addrs1) == 0 || addrs1[0].EncodeAddress() != wd.ChangeAddress {
			return repository.WithdrawalRecord{}, fmt.Errorf("%w: change output address mismatch", ErrInvalidSignedTx)
		}
	}

	accept, err := s.rpc.TestMempoolAccept(ctx, cleanedHex)
	if err != nil {
		return repository.WithdrawalRecord{}, fmt.Errorf("testmempoolaccept failed: %w", err)
	}
	if !accept.Allowed {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: %s", ErrMempoolRejected, accept.RejectReason)
	}

	txid, err := s.rpc.SendRawTransaction(ctx, cleanedHex)
	if err != nil {
		return repository.WithdrawalRecord{}, fmt.Errorf("sendrawtransaction failed: %w", err)
	}

	// Record mempool tx immediately so balance/UTXO/transactions reflect pending spend before next block
	itx := repository.IndexedTx{
		TxID:    txid,
		RawHex:  cleanedHex,
		FeeSats: wd.FeeSats,
		VSize:   len(cleanedHex) / 2,
		Inputs:  make([]repository.IndexedInput, 0, len(msgTx.TxIn)),
		Outputs: make([]repository.IndexedOutput, 0, len(msgTx.TxOut)),
	}
	for idx, in := range msgTx.TxIn {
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
	_, _ = s.repo.RecordMempoolTxAtomic(ctx, s.network, itx)

	updated, err := s.repo.MarkWithdrawalBroadcast(ctx, userID, merchantID, publicID, s.network, txid, cleanedHex, ipAddress, userAgent)
	if err != nil {
		return repository.WithdrawalRecord{}, err
	}

	_ = s.repo.NotifyEvent(ctx, map[string]any{
		"event":       "withdrawal.broadcast",
		"network":     s.network,
		"merchant_id": merchantID.String(),
		"wallet_id":   wd.WalletID.String(),
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"withdrawal_id": publicID,
			"txid":          txid,
			"status":        "broadcast",
		},
	})
	return updated, nil
}
