package withdrawal

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/provider"
	"btc-gateway/api/internal/repository"

	"github.com/btcsuite/btcd/btcutil/psbt"
	"github.com/btcsuite/btcd/chaincfg/chainhash"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/btcsuite/btcd/wire"
	wirev2 "github.com/btcsuite/btcd/wire/v2"
	"github.com/google/uuid"
)

const (
	DustThresholdSats            int64  = 546
	HardenedBit                  uint32 = 0x80000000
	MaxFeeRateSatVB              int    = 1000
	MaxPendingWithdrawalsPerWallet      = 3
	PendingWithdrawalTTL                = 15 * time.Minute
)

var (
	ErrInsufficientFunds         = errors.New("insufficient confirmed funds")
	ErrInvalidWithdrawal         = errors.New("invalid withdrawal request")
	ErrInvalidSignedTx           = errors.New("invalid signed transaction")
	ErrMempoolRejected              = errors.New("transaction rejected by Bitcoin Core mempool")
	ErrBroadcastProviderUnavailable = errors.New("Bitcoin broadcast providers are temporarily unreachable or rate-limited. Please retry in a few seconds.")
	ErrTooManyPendingWithdrawals    = errors.New("too many pending unsigned withdrawals; sign or cancel existing requests first")
	ErrWithdrawalExpired         = errors.New("prepared withdrawal PSBT expired; please prepare a fresh withdrawal")
)

type FeeEstimate struct {
	Network            string `json:"network"`
	SlowSatVB          int    `json:"slow_sat_vb"`
	NormalSatVB        int    `json:"normal_sat_vb"`
	FastSatVB          int    `json:"fast_sat_vb"`
	MinRelaySatVB      int    `json:"min_relay_sat_vb"`
	MinWithdrawalSats  int64  `json:"min_withdrawal_sats"`
	PlatformFeeBPS     int    `json:"platform_fee_bps"`
	PlatformFeeMinSats int64  `json:"platform_fee_min_sats"`
	PlatformFeeEnabled bool   `json:"platform_fee_enabled"`
}

type PlatformFeeConfig struct {
	FeeBPS                  int
	TreasuryXpub            string
	TreasuryAddress         string
	MinSats                 int64
	MaxSingleWithdrawalSats int64
}

func (c PlatformFeeConfig) Enabled() bool {
	return c.FeeBPS > 0 && (strings.TrimSpace(c.TreasuryAddress) != "" || strings.TrimSpace(c.TreasuryXpub) != "")
}

// ChainClient abstracts fee estimation, mempool preflight, and broadcast so withdrawals
// work identically over multi-provider infrastructure (Mainnet/hosted Signet) and local bitcoind (Regtest/Signet).
type ChainClient interface {
	EstimateSmartFeeSatPerVB(ctx context.Context, confTarget int) (int, error)
	TestMempoolAccept(ctx context.Context, txHex string) (bool, string, error)
	BroadcastTransaction(ctx context.Context, txHex string) (string, error)
}

type rpcChainAdapter struct {
	rpc *bitcoin.RPCClient
}

func (a rpcChainAdapter) EstimateSmartFeeSatPerVB(ctx context.Context, confTarget int) (int, error) {
	return a.rpc.EstimateSmartFeeSatPerVB(ctx, confTarget)
}

func (a rpcChainAdapter) TestMempoolAccept(ctx context.Context, txHex string) (bool, string, error) {
	res, err := a.rpc.TestMempoolAccept(ctx, txHex)
	if err != nil {
		return false, "", err
	}
	return res.Allowed, res.RejectReason, nil
}

func (a rpcChainAdapter) BroadcastTransaction(ctx context.Context, txHex string) (string, error) {
	return a.rpc.SendRawTransaction(ctx, txHex)
}

type Service struct {
	repo                *repository.Repository
	chain               ChainClient
	network             string
	pfCfg               PlatformFeeConfig
	platformFeeAddrType string
	broadcastLocks      sync.Map

	feeCacheMu  sync.RWMutex
	feeCache    FeeEstimate
	feeCacheAt  time.Time
	feeCacheTTL time.Duration
}

func NewService(repo *repository.Repository, rpc *bitcoin.RPCClient, network string, pfCfg PlatformFeeConfig) *Service {
	var client ChainClient
	if rpc != nil {
		client = rpcChainAdapter{rpc: rpc}
	}
	return NewServiceWithProvider(repo, client, network, pfCfg)
}

func NewServiceWithProvider(repo *repository.Repository, chain ChainClient, network string, pfCfg PlatformFeeConfig) *Service {
	if pfCfg.MinSats < DustThresholdSats {
		pfCfg.MinSats = DustThresholdSats
	}
	pfAddrType := "p2wpkh"
	if staticAddr := strings.TrimSpace(pfCfg.TreasuryAddress); staticAddr != "" {
		if _, t, err := address.ScriptPubKeyForAddress(staticAddr, network); err == nil && t != "" {
			pfAddrType = t
		}
	}
	return &Service{
		repo:                repo,
		chain:               chain,
		network:             network,
		pfCfg:               pfCfg,
		platformFeeAddrType: pfAddrType,
	}
}

// MinWithdrawalSats returns the minimum withdrawal amount in satoshis required
// so that the platform fee output meets the dust floor when platform fees are enabled.
func MinWithdrawalSats(feeBPS int, minSats int64, enabled bool) int64 {
	if !enabled || feeBPS <= 0 {
		return DustThresholdSats
	}
	if minSats < DustThresholdSats {
		minSats = DustThresholdSats
	}
	minAmt := (minSats*10000 + int64(feeBPS) - 1) / int64(feeBPS)
	if minAmt < DustThresholdSats {
		return DustThresholdSats
	}
	return minAmt
}

// ComputePlatformFeeSats calculates the platform fee in integer satoshis, skipping fees below the dust floor.
func ComputePlatformFeeSats(amountSats int64, feeBPS int, minSats int64, enabled bool) int64 {
	if !enabled || feeBPS <= 0 || amountSats <= 0 {
		return 0
	}
	if minSats < DustThresholdSats {
		minSats = DustThresholdSats
	}
	fee := (amountSats * int64(feeBPS)) / 10000
	if fee < minSats {
		return 0
	}
	return fee
}

func (s *Service) EstimateFees(ctx context.Context) FeeEstimate {
	s.feeCacheMu.RLock()
	if !s.feeCacheAt.IsZero() && s.feeCache.Network == s.network && time.Since(s.feeCacheAt) < s.feeCacheTTL {
		cached := s.feeCache
		s.feeCacheMu.RUnlock()
		return cached
	}
	s.feeCacheMu.RUnlock()

	var (
		slow, normal, fast        int
		errSlow, errNorm, errFast error
		providerOK                bool
	)
	if s.chain != nil {
		fCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		slow, errSlow = s.chain.EstimateSmartFeeSatPerVB(fCtx, 12)
		if errSlow == nil && fCtx.Err() == nil {
			providerOK = true
			normal, errNorm = s.chain.EstimateSmartFeeSatPerVB(fCtx, 6)
			if errNorm == nil && fCtx.Err() == nil {
				fast, errFast = s.chain.EstimateSmartFeeSatPerVB(fCtx, 2)
			}
		}
	}

	if errSlow != nil || slow < 1 {
		slow = 1
	}
	if errNorm != nil || normal < slow {
		normal = max(2, slow)
	}
	if errFast != nil || fast < normal {
		fast = max(5, normal)
	}

	est := FeeEstimate{
		Network:            s.network,
		SlowSatVB:          slow,
		NormalSatVB:        normal,
		FastSatVB:          fast,
		MinRelaySatVB:      1,
		MinWithdrawalSats:  MinWithdrawalSats(s.pfCfg.FeeBPS, s.pfCfg.MinSats, s.pfCfg.Enabled()),
		PlatformFeeBPS:     s.pfCfg.FeeBPS,
		PlatformFeeMinSats: s.pfCfg.MinSats,
		PlatformFeeEnabled: s.pfCfg.Enabled(),
	}
	ttl := 15 * time.Second
	if providerOK {
		ttl = 60 * time.Second
	}
	s.feeCacheMu.Lock()
	s.feeCache = est
	s.feeCacheAt = time.Now()
	s.feeCacheTTL = ttl
	s.feeCacheMu.Unlock()
	return est
}

func (s *Service) MaxSpendableSats(ctx context.Context, walletID uuid.UUID, destAddress string, feeRateSatVB int) (int64, int64, int64, error) {
	if feeRateSatVB < 1 {
		feeRateSatVB = 1
	}
	if feeRateSatVB > MaxFeeRateSatVB {
		return 0, 0, 0, fmt.Errorf("%w: fee_rate_sat_vb exceeds maximum (%d)", ErrInvalidWithdrawal, MaxFeeRateSatVB)
	}
	_, destType, err := address.ScriptPubKeyForAddress(destAddress, s.network)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("%w: %v", ErrInvalidWithdrawal, err)
	}
	_ = s.repo.ExpireStalePendingWithdrawals(ctx, walletID, s.network, PendingWithdrawalTTL)
	utxos, err := s.repo.ListSpendableUTXOsForMaxSpend(ctx, walletID, s.network)
	if err != nil {
		return 0, 0, 0, err
	}
	if len(utxos) == 0 {
		return 0, 0, 0, ErrInsufficientFunds
	}
	pfEnabled := s.pfCfg.Enabled() && (s.pfCfg.TreasuryAddress == "" || !strings.EqualFold(strings.TrimSpace(destAddress), strings.TrimSpace(s.pfCfg.TreasuryAddress)))
	_, sendAmt, minerFee, platformFee, _, err := SelectUTXOsAndComputeFeesWithPlatformFeeAndType(
		utxos, 0, feeRateSatVB, destType, s.platformFeeAddrType, true, s.pfCfg.FeeBPS, s.pfCfg.MinSats, pfEnabled,
	)
	if err != nil {
		return 0, 0, 0, err
	}
	minWithdraw := MinWithdrawalSats(s.pfCfg.FeeBPS, s.pfCfg.MinSats, pfEnabled)
	if sendAmt < minWithdraw {
		return 0, 0, 0, fmt.Errorf("%w: minimum withdrawal is %d sats", ErrInvalidWithdrawal, minWithdraw)
	}
	return sendAmt, minerFee, platformFee, nil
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
	if req.FeeRateSatVB > MaxFeeRateSatVB {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: fee_rate_sat_vb exceeds maximum (%d)", ErrInvalidWithdrawal, MaxFeeRateSatVB)
	}
	pfEnabled := s.pfCfg.Enabled() && (s.pfCfg.TreasuryAddress == "" || !strings.EqualFold(strings.TrimSpace(req.DestinationAddress), strings.TrimSpace(s.pfCfg.TreasuryAddress)))
	minWithdraw := MinWithdrawalSats(s.pfCfg.FeeBPS, s.pfCfg.MinSats, pfEnabled)
	if !req.SendMax && req.AmountSats < minWithdraw {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: minimum withdrawal is %d sats", ErrInvalidWithdrawal, minWithdraw)
	}

	_ = s.repo.ExpireStalePendingWithdrawals(ctx, req.WalletID, s.network, PendingWithdrawalTTL)
	if req.RequestedByAPIKey == nil {
		_ = s.repo.CancelPendingDashboardWithdrawals(ctx, req.WalletID, s.network)
	}
	activePending, err := s.repo.CountActivePendingWithdrawals(ctx, req.WalletID, s.network)
	if err != nil {
		return repository.WithdrawalRecord{}, err
	}
	if activePending >= MaxPendingWithdrawalsPerWallet {
		return repository.WithdrawalRecord{}, ErrTooManyPendingWithdrawals
	}

	utxos, err := s.repo.ListSpendableUTXOs(ctx, req.WalletID, s.network)
	if err != nil {
		return repository.WithdrawalRecord{}, err
	}
	if len(utxos) == 0 {
		return repository.WithdrawalRecord{}, ErrInsufficientFunds
	}

	selected, sendAmt, feeSats, platformFeeSats, changeSats, err := SelectUTXOsAndComputeFeesWithPlatformFeeAndType(
		utxos, req.AmountSats, req.FeeRateSatVB, destType, s.platformFeeAddrType, req.SendMax, s.pfCfg.FeeBPS, s.pfCfg.MinSats, pfEnabled,
	)
	if err != nil {
		return repository.WithdrawalRecord{}, err
	}
	if sendAmt < minWithdraw {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: minimum withdrawal is %d sats", ErrInvalidWithdrawal, minWithdraw)
	}
	if s.pfCfg.MaxSingleWithdrawalSats > 0 && sendAmt > s.pfCfg.MaxSingleWithdrawalSats {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: amount exceeds max single withdrawal limit (%d sats)", ErrInvalidWithdrawal, s.pfCfg.MaxSingleWithdrawalSats)
	}

	var platformFeeAddr string
	var platformFeeIdxPtr *int
	var platformFeeScript []byte
	var appliedBPS int
	if platformFeeSats >= DustThresholdSats && pfEnabled {
		var addrStr string
		if staticAddr := strings.TrimSpace(s.pfCfg.TreasuryAddress); staticAddr != "" {
			addrStr = staticAddr
			platformFeeIdxPtr = nil
		} else {
			derivedAddr, idx, err := s.repo.AllocatePlatformTreasuryAddress(ctx, s.network, s.pfCfg.TreasuryXpub)
			if err != nil {
				return repository.WithdrawalRecord{}, fmt.Errorf("allocate platform treasury address: %w", err)
			}
			addrStr = derivedAddr
			platformFeeIdxPtr = &idx
		}
		pfs, _, err := address.ScriptPubKeyForAddress(addrStr, s.network)
		if err != nil {
			return repository.WithdrawalRecord{}, err
		}
		platformFeeAddr = addrStr
		platformFeeScript = pfs
		appliedBPS = s.pfCfg.FeeBPS
	} else {
		platformFeeSats = 0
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

	psbtB64, err := BuildUnsignedPSBTWithPlatformFeeBase64(s.network, selected, destScript, sendAmt, platformFeeScript, platformFeeSats, changeScript, changeSats)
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
		PlatformFeeSats:    platformFeeSats,
		PlatformFeeAddress: platformFeeAddr,
		PlatformFeeIndex:   platformFeeIdxPtr,
		PlatformFeeBPS:     appliedBPS,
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
	sel, send, fee, _, chg, err := SelectUTXOsAndComputeFeesWithPlatformFee(utxos, requestedSats, feeRateSatVB, destType, sendMax, 0, DustThresholdSats, false)
	return sel, send, fee, chg, err
}

func SelectUTXOsAndComputeFeesWithPlatformFee(
	utxos []repository.SelectedUTXORef,
	requestedSats int64,
	feeRateSatVB int,
	destType string,
	sendMax bool,
	feeBPS int,
	minPlatformSats int64,
	platformEnabled bool,
) (selected []repository.SelectedUTXORef, sendAmt int64, feeSats int64, platformFeeSats int64, changeSats int64, err error) {
	return SelectUTXOsAndComputeFeesWithPlatformFeeAndType(
		utxos, requestedSats, feeRateSatVB, destType, "p2wpkh", sendMax, feeBPS, minPlatformSats, platformEnabled,
	)
}

func SelectUTXOsAndComputeFeesWithPlatformFeeAndType(
	utxos []repository.SelectedUTXORef,
	requestedSats int64,
	feeRateSatVB int,
	destType string,
	platformFeeAddrType string,
	sendMax bool,
	feeBPS int,
	minPlatformSats int64,
	platformEnabled bool,
) (selected []repository.SelectedUTXORef, sendAmt int64, feeSats int64, platformFeeSats int64, changeSats int64, err error) {
	if sendMax {
		var total int64
		for _, u := range utxos {
			total += u.AmountSats
		}
		if platformEnabled && feeBPS > 0 {
			feeWithPF := int64(estimateVSizeWithType(utxos, destType, platformFeeAddrType, true, false)) * int64(feeRateSatVB)
			avail := total - feeWithPF
			if avail >= DustThresholdSats {
				candSend := (avail * 10000) / (10000 + int64(feeBPS))
				pf := ComputePlatformFeeSats(candSend, feeBPS, minPlatformSats, true)
				if pf >= DustThresholdSats && avail-pf >= DustThresholdSats {
					return utxos, avail - pf, feeWithPF, pf, 0, nil
				}
			}
		}
		vsize := estimateVSizeWithType(utxos, destType, platformFeeAddrType, false, false)
		fee := int64(vsize) * int64(feeRateSatVB)
		send := total - fee
		if send < DustThresholdSats {
			return nil, 0, 0, 0, 0, ErrInsufficientFunds
		}
		return utxos, send, fee, 0, 0, nil
	}

	pf := ComputePlatformFeeSats(requestedSats, feeBPS, minPlatformSats, platformEnabled)
	hasPF := pf >= DustThresholdSats

	var acc int64
	for _, u := range utxos {
		selected = append(selected, u)
		acc += u.AmountSats

		feeNoChange := int64(estimateVSizeWithType(selected, destType, platformFeeAddrType, hasPF, false)) * int64(feeRateSatVB)
		if acc < requestedSats+pf+feeNoChange {
			continue
		}

		// Try with change output first
		feeWithChange := int64(estimateVSizeWithType(selected, destType, platformFeeAddrType, hasPF, true)) * int64(feeRateSatVB)
		rem := acc - requestedSats - pf - feeWithChange
		if rem >= DustThresholdSats {
			return selected, requestedSats, feeWithChange, pf, rem, nil
		}

		// Remainder below dust: absorb into miner fee cleanly (no dust output)
		return selected, requestedSats, acc - requestedSats - pf, pf, 0, nil
	}

	return nil, 0, 0, 0, 0, ErrInsufficientFunds
}

func estimateVSize(inputs []repository.SelectedUTXORef, destType string, hasPlatformFee bool, hasChange bool) int {
	return estimateVSizeWithType(inputs, destType, "p2wpkh", hasPlatformFee, hasChange)
}

func estimateVSizeWithType(inputs []repository.SelectedUTXORef, destType string, platformFeeAddrType string, hasPlatformFee bool, hasChange bool) int {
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
	if hasPlatformFee {
		wu += outputWeightUnits(platformFeeAddrType)
	}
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
	return BuildUnsignedPSBTWithPlatformFeeBase64(network, selected, destScript, sendSats, nil, 0, changeScript, changeSats)
}

func BuildUnsignedPSBTWithPlatformFeeBase64(
	network string,
	selected []repository.SelectedUTXORef,
	destScript []byte,
	sendSats int64,
	platformFeeScript []byte,
	platformFeeSats int64,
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
		vout32, err := address.SafeUint32(u.Vout)
		if err != nil {
			return "", fmt.Errorf("invalid input vout %d: %w", u.Vout, err)
		}
		outpoints = append(outpoints, wire.NewOutPoint(h, vout32))
		// Enable opt-in RBF (sequence 0xfffffffd)
		nSeqs = append(nSeqs, 0xfffffffd)
	}

	outputs := []*wire.TxOut{
		wire.NewTxOut(sendSats, destScript),
	}
	if platformFeeSats >= DustThresholdSats && len(platformFeeScript) > 0 {
		outputs = append(outputs, wire.NewTxOut(platformFeeSats, platformFeeScript))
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
			derivIdx, idxErr := address.SafeBIP32Index(u.DerivationIndex)
			if idxErr != nil {
				return "", fmt.Errorf("invalid input derivation index %d: %w", u.DerivationIndex, idxErr)
			}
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
							derivIdx,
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
							derivIdx,
						},
					},
				}
			}
		}
	}

	return pkt.B64Encode()
}

// VerifySignedTxInputs enforces that the signed transaction spends the exact prepared UTXOs
// with non-empty witness data on every input.
func VerifySignedTxInputs(msgTx *wirev2.MsgTx, expected []repository.SelectedUTXORef) error {
	if len(expected) == 0 {
		return fmt.Errorf("%w: prepared withdrawal has no selected inputs", ErrInvalidSignedTx)
	}
	if len(msgTx.TxIn) != len(expected) {
		return fmt.Errorf("%w: input count mismatch (got %d, expected %d)", ErrInvalidSignedTx, len(msgTx.TxIn), len(expected))
	}
	expectedCounts := make(map[string]int, len(expected))
	for _, u := range expected {
		key := fmt.Sprintf("%s:%d", strings.ToLower(u.TxID), u.Vout)
		expectedCounts[key]++
	}
	for _, in := range msgTx.TxIn {
		if len(in.Witness) == 0 {
			return fmt.Errorf("%w: transaction input lacks SegWit/Taproot witness", ErrInvalidSignedTx)
		}
		key := fmt.Sprintf("%s:%d", strings.ToLower(in.PreviousOutPoint.Hash.String()), in.PreviousOutPoint.Index)
		if expectedCounts[key] <= 0 {
			return fmt.Errorf("%w: unexpected transaction input %s", ErrInvalidSignedTx, key)
		}
		expectedCounts[key]--
	}
	return nil
}

// BroadcastSignedWithdrawal verifies that a locally signed raw transaction matches the prepared withdrawal,
// passes Bitcoin Core's testmempoolaccept, broadcasts via sendrawtransaction, and records the broadcast.
func (s *Service) BroadcastSignedWithdrawal(
	ctx context.Context,
	userID, merchantID uuid.UUID,
	publicID, rawTxHex, ipAddress, userAgent string,
) (repository.WithdrawalRecord, error) {
	muIface, _ := s.broadcastLocks.LoadOrStore(publicID, &sync.Mutex{})
	mu := muIface.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()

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
	if time.Since(wd.CreatedAt) > PendingWithdrawalTTL {
		_ = s.repo.CancelWithdrawal(ctx, merchantID, publicID)
		return repository.WithdrawalRecord{}, ErrWithdrawalExpired
	}

	cleanedHex := strings.TrimSpace(rawTxHex)
	msgTx, err := bitcoin.DecodeWireTxHex(cleanedHex)
	if err != nil {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: %v", ErrInvalidSignedTx, err)
	}
	if len(msgTx.TxIn) == 0 || len(msgTx.TxOut) == 0 {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: missing inputs or outputs", ErrInvalidSignedTx)
	}
	if err := VerifySignedTxInputs(msgTx, wd.SelectedUTXOs); err != nil {
		return repository.WithdrawalRecord{}, err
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

	nextOutIdx := 1
	// Verify optional platform fee output matches prepared treasury address & sats
	if wd.PlatformFeeSats >= DustThresholdSats && wd.PlatformFeeAddress != "" {
		if len(msgTx.TxOut) <= nextOutIdx || msgTx.TxOut[nextOutIdx].Value != wd.PlatformFeeSats {
			return repository.WithdrawalRecord{}, fmt.Errorf("%w: platform fee output amount mismatch", ErrInvalidSignedTx)
		}
		_, addrsPF, _, err := txscript.ExtractPkScriptAddrs(msgTx.TxOut[nextOutIdx].PkScript, params)
		if err != nil || len(addrsPF) == 0 || addrsPF[0].EncodeAddress() != wd.PlatformFeeAddress {
			return repository.WithdrawalRecord{}, fmt.Errorf("%w: platform fee output address mismatch", ErrInvalidSignedTx)
		}
		nextOutIdx++
	}

	// Verify optional change output matches prepared change address & sats
	if wd.ChangeSats >= DustThresholdSats && wd.ChangeAddress != "" {
		if len(msgTx.TxOut) <= nextOutIdx || msgTx.TxOut[nextOutIdx].Value != wd.ChangeSats {
			return repository.WithdrawalRecord{}, fmt.Errorf("%w: change output amount mismatch", ErrInvalidSignedTx)
		}
		_, addrs1, _, err := txscript.ExtractPkScriptAddrs(msgTx.TxOut[nextOutIdx].PkScript, params)
		if err != nil || len(addrs1) == 0 || addrs1[0].EncodeAddress() != wd.ChangeAddress {
			return repository.WithdrawalRecord{}, fmt.Errorf("%w: change output address mismatch", ErrInvalidSignedTx)
		}
		nextOutIdx++
	}

	if len(msgTx.TxOut) != nextOutIdx {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: unexpected extra transaction output", ErrInvalidSignedTx)
	}

	if s.chain == nil {
		return repository.WithdrawalRecord{}, errors.New("bitcoin chain provider is not configured")
	}
	allowed, rejectReason, err := s.chain.TestMempoolAccept(ctx, cleanedHex)
	if err != nil {
		if errors.Is(err, provider.ErrMempoolRejected) {
			return repository.WithdrawalRecord{}, fmt.Errorf("%w: %s", ErrMempoolRejected, err.Error())
		}
		return repository.WithdrawalRecord{}, ErrBroadcastProviderUnavailable
	}
	if !allowed {
		return repository.WithdrawalRecord{}, fmt.Errorf("%w: %s", ErrMempoolRejected, rejectReason)
	}

	txid, err := s.chain.BroadcastTransaction(ctx, cleanedHex)
	if err != nil {
		if errors.Is(err, provider.ErrMempoolRejected) {
			return repository.WithdrawalRecord{}, fmt.Errorf("%w: %s", ErrMempoolRejected, err.Error())
		}
		return repository.WithdrawalRecord{}, ErrBroadcastProviderUnavailable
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
		"chain":       "bitcoin",
		"network":     s.network,
		"merchant_id": merchantID.String(),
		"wallet_id":   wd.WalletID.String(),
		"timestamp":   time.Now().UTC().Format(time.RFC3339),
		"data": map[string]any{
			"withdrawal_id": publicID,
			"txid":          txid,
			"direction":     "outgoing",
			"amount_sats":   wd.AmountSats,
			"status":        "broadcast",
		},
	})
	return updated, nil
}
