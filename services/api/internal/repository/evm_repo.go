package repository

import (
	"context"
	"math/big"
	"strings"
	"time"

	"btc-gateway/api/internal/evm"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type EVMWalletRecord struct {
	ID                uuid.UUID  `json:"id"`
	UserID            uuid.UUID  `json:"user_id"`
	MerchantID        uuid.UUID  `json:"merchant_id"`
	WalletID          *uuid.UUID `json:"wallet_id,omitempty"`
	MasterFingerprint string     `json:"master_fingerprint,omitempty"`
	Chain             string     `json:"chain"`
	Network           string     `json:"network"`
	Label             string     `json:"label"`
	PublicAddress     string     `json:"public_address"`
	DerivationPath    string     `json:"derivation_path"`
	IsActive          bool       `json:"is_active"`
	BalanceWei        string     `json:"balance_wei"`
	LastCheckedBlock  uint64     `json:"last_checked_block"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

func (r *Repository) RegisterEVMWallet(ctx context.Context, userID, merchantID uuid.UUID, linkedWalletID *uuid.UUID, masterFingerprint, chainCode, network, label, addr, derivPath string) (EVMWalletRecord, error) {
	if strings.TrimSpace(chainCode) == "" {
		chainCode = "hyperevm"
	}
	if strings.TrimSpace(label) == "" {
		label = "HyperEVM Wallet"
	}
	if strings.TrimSpace(derivPath) == "" {
		derivPath = "m/44'/60'/0'/0/0"
	}
	normAddr := evm.NormalizeAddress(addr)
	var rec EVMWalletRecord
	var lcb int64
	err := r.pool.QueryRow(ctx, `
		INSERT INTO evm_wallets (user_id, merchant_id, wallet_id, master_fingerprint, chain_code, network_code, label, public_address, derivation_path, is_active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, TRUE)
		ON CONFLICT (chain_code, network_code, public_address) DO UPDATE
			SET label = EXCLUDED.label,
			    wallet_id = COALESCE(EXCLUDED.wallet_id, evm_wallets.wallet_id),
			    master_fingerprint = CASE WHEN EXCLUDED.master_fingerprint <> '' THEN EXCLUDED.master_fingerprint ELSE evm_wallets.master_fingerprint END,
			    is_active = TRUE,
			    updated_at = NOW()
		WHERE evm_wallets.user_id = $1
		RETURNING id, user_id, merchant_id, wallet_id, master_fingerprint, chain_code, network_code, label, public_address, derivation_path, is_active, balance_wei::text, last_checked_block, created_at, updated_at
	`, userID, merchantID, linkedWalletID, strings.ToLower(strings.TrimSpace(masterFingerprint)), chainCode, network, label, normAddr, derivPath).Scan(
		&rec.ID, &rec.UserID, &rec.MerchantID, &rec.WalletID, &rec.MasterFingerprint,
		&rec.Chain, &rec.Network, &rec.Label, &rec.PublicAddress, &rec.DerivationPath,
		&rec.IsActive, &rec.BalanceWei, &lcb, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err != nil {
		return EVMWalletRecord{}, err
	}
	rec.PublicAddress = evm.ToChecksumAddress(rec.PublicAddress)
	if lcb > 0 {
		rec.LastCheckedBlock = uint64(lcb)
	}
	return rec, nil
}

func (r *Repository) SyncActiveEVMWalletForMaster(ctx context.Context, userID, activeWalletID uuid.UUID, activeFingerprint string) error {
	fp := strings.ToLower(strings.TrimSpace(activeFingerprint))
	_, err := r.pool.Exec(ctx, `
		UPDATE evm_wallets
		SET is_active = CASE
			WHEN wallet_id = $2 OR ($3 <> '' AND LOWER(master_fingerprint) = $3) THEN TRUE
			ELSE FALSE
		END,
		updated_at = NOW()
		WHERE user_id = $1
		  AND EXISTS (
			SELECT 1 FROM evm_wallets ew2
			WHERE ew2.user_id = $1
			  AND (ew2.wallet_id = $2 OR ($3 <> '' AND LOWER(ew2.master_fingerprint) = $3))
		  )
	`, userID, activeWalletID, fp)
	return err
}

func (r *Repository) ListEVMWallets(ctx context.Context, userID uuid.UUID, chainCode, network string) ([]EVMWalletRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, merchant_id, wallet_id, master_fingerprint, chain_code, network_code, label, public_address, derivation_path, is_active, balance_wei::text, last_checked_block, created_at, updated_at
		FROM evm_wallets
		WHERE user_id = $1 AND chain_code = $2 AND network_code = $3
		ORDER BY is_active DESC, created_at ASC
	`, userID, chainCode, network)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]EVMWalletRecord, 0)
	for rows.Next() {
		var rec EVMWalletRecord
		var lcb int64
		if err := rows.Scan(
			&rec.ID, &rec.UserID, &rec.MerchantID, &rec.WalletID, &rec.MasterFingerprint,
			&rec.Chain, &rec.Network, &rec.Label, &rec.PublicAddress, &rec.DerivationPath,
			&rec.IsActive, &rec.BalanceWei, &lcb, &rec.CreatedAt, &rec.UpdatedAt,
		); err != nil {
			return nil, err
		}
		rec.PublicAddress = evm.ToChecksumAddress(rec.PublicAddress)
		if lcb > 0 {
			rec.LastCheckedBlock = uint64(lcb)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) GetActiveEVMWalletForMerchant(ctx context.Context, merchantID uuid.UUID, chainCode, network string) (EVMWalletRecord, error) {
	var rec EVMWalletRecord
	var lcb int64
	err := r.pool.QueryRow(ctx, `
		SELECT id, user_id, merchant_id, wallet_id, master_fingerprint, chain_code, network_code, label, public_address, derivation_path, is_active, balance_wei::text, last_checked_block, created_at, updated_at
		FROM evm_wallets
		WHERE merchant_id = $1 AND chain_code = $2 AND network_code = $3 AND is_active = TRUE
		ORDER BY updated_at DESC
		LIMIT 1
	`, merchantID, chainCode, network).Scan(
		&rec.ID, &rec.UserID, &rec.MerchantID, &rec.WalletID, &rec.MasterFingerprint,
		&rec.Chain, &rec.Network, &rec.Label, &rec.PublicAddress, &rec.DerivationPath,
		&rec.IsActive, &rec.BalanceWei, &lcb, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err == nil {
		rec.PublicAddress = evm.ToChecksumAddress(rec.PublicAddress)
		if lcb > 0 {
			rec.LastCheckedBlock = uint64(lcb)
		}
		return rec, nil
	}
	if err != pgx.ErrNoRows {
		return EVMWalletRecord{}, err
	}
	// Fallback to any registered wallet for this merchant/network.
	err = r.pool.QueryRow(ctx, `
		SELECT id, user_id, merchant_id, wallet_id, master_fingerprint, chain_code, network_code, label, public_address, derivation_path, is_active, balance_wei::text, last_checked_block, created_at, updated_at
		FROM evm_wallets
		WHERE merchant_id = $1 AND chain_code = $2 AND network_code = $3
		ORDER BY created_at DESC
		LIMIT 1
	`, merchantID, chainCode, network).Scan(
		&rec.ID, &rec.UserID, &rec.MerchantID, &rec.WalletID, &rec.MasterFingerprint,
		&rec.Chain, &rec.Network, &rec.Label, &rec.PublicAddress, &rec.DerivationPath,
		&rec.IsActive, &rec.BalanceWei, &lcb, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err == nil {
		rec.PublicAddress = evm.ToChecksumAddress(rec.PublicAddress)
		if lcb > 0 {
			rec.LastCheckedBlock = uint64(lcb)
		}
	}
	return rec, err
}

func (r *Repository) ListAllActiveEVMWallets(ctx context.Context, chainCode, network string) ([]EVMWalletRecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, user_id, merchant_id, wallet_id, master_fingerprint, chain_code, network_code, label, public_address, derivation_path, is_active, balance_wei::text, last_checked_block, created_at, updated_at
		FROM evm_wallets
		WHERE chain_code = $1 AND network_code = $2
		ORDER BY created_at ASC
	`, chainCode, network)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]EVMWalletRecord, 0)
	for rows.Next() {
		var rec EVMWalletRecord
		var lcb int64
		if err := rows.Scan(
			&rec.ID, &rec.UserID, &rec.MerchantID, &rec.WalletID, &rec.MasterFingerprint,
			&rec.Chain, &rec.Network, &rec.Label, &rec.PublicAddress, &rec.DerivationPath,
			&rec.IsActive, &rec.BalanceWei, &lcb, &rec.CreatedAt, &rec.UpdatedAt,
		); err != nil {
			return nil, err
		}
		rec.PublicAddress = evm.ToChecksumAddress(rec.PublicAddress)
		if lcb > 0 {
			rec.LastCheckedBlock = uint64(lcb)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) UpdateEVMWalletBalance(ctx context.Context, walletID uuid.UUID, balanceWei *big.Int, blockNum uint64) error {
	if balanceWei == nil {
		balanceWei = big.NewInt(0)
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE evm_wallets
		SET balance_wei = $2::numeric,
		    last_checked_block = GREATEST(last_checked_block, $3),
		    updated_at = NOW()
		WHERE id = $1
	`, walletID, balanceWei.String(), int64(blockNum))
	return err
}

type EVMWalletTxInput struct {
	MerchantID          uuid.UUID
	WalletID            uuid.UUID
	Chain               string
	Network             string
	TxID                string
	Asset               string
	Decimals            int
	Direction           string
	AmountWei           string
	AmountDisplay       string
	Address             string
	CounterpartyAddress string
	InvoicePublicID     string
	Status              string
	BlockNumber         uint64
	FeeWei              string
	ProviderName        string
	BlockTime           time.Time
}

type EVMWalletTxRecord struct {
	ID                  uuid.UUID `json:"id"`
	Chain               string    `json:"chain"`
	Network             string    `json:"network"`
	Asset               string    `json:"asset"`
	Decimals            int       `json:"decimals"`
	TxID                string    `json:"txid"`
	Direction           string    `json:"direction"`
	AmountWei           string    `json:"amount_wei"`
	AmountDisplay       string    `json:"amount_display"`
	Address             string    `json:"address"`
	CounterpartyAddress string    `json:"sender_address,omitempty"`
	InvoicePublicID     string    `json:"invoice_id,omitempty"`
	Status              string    `json:"status"`
	BlockNumber         uint64    `json:"slot_or_height"`
	FeeWei              string    `json:"fee_wei"`
	ProviderName        string    `json:"provider_name,omitempty"`
	BlockTime           time.Time `json:"timestamp"`
}

func (r *Repository) UpsertEVMWalletTransaction(ctx context.Context, in EVMWalletTxInput) error {
	if in.Chain == "" {
		in.Chain = "hyperevm"
	}
	if in.Asset == "" {
		in.Asset = "HYPE"
	}
	if in.Decimals <= 0 {
		in.Decimals = 18
	}
	if in.AmountWei == "" {
		in.AmountWei = "0"
	}
	if in.FeeWei == "" {
		in.FeeWei = "0"
	}
	if in.BlockTime.IsZero() {
		in.BlockTime = time.Now().UTC()
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO evm_wallet_transactions (
			merchant_id, wallet_id, chain_code, network_code, tx_id, asset, decimals,
			direction, amount_wei, amount_display, address, counterparty_address,
			invoice_public_id, status, block_number, fee_wei, provider_name, block_time
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::numeric,$10,$11,$12,$13,$14,$15,$16::numeric,$17,$18)
		ON CONFLICT (chain_code, network_code, wallet_id, tx_id, asset) DO UPDATE
		SET status = CASE
				WHEN evm_wallet_transactions.status = 'confirmed' THEN 'confirmed'
				ELSE EXCLUDED.status
			END,
			block_number = GREATEST(evm_wallet_transactions.block_number, EXCLUDED.block_number),
			fee_wei = CASE WHEN EXCLUDED.fee_wei > 0 THEN EXCLUDED.fee_wei ELSE evm_wallet_transactions.fee_wei END,
			provider_name = CASE WHEN EXCLUDED.provider_name <> '' THEN EXCLUDED.provider_name ELSE evm_wallet_transactions.provider_name END,
			updated_at = NOW()
	`, in.MerchantID, in.WalletID, in.Chain, in.Network, in.TxID, in.Asset, in.Decimals,
		in.Direction, in.AmountWei, in.AmountDisplay, evm.ToChecksumAddress(in.Address),
		evm.ToChecksumAddress(in.CounterpartyAddress), in.InvoicePublicID, in.Status,
		int64(in.BlockNumber), in.FeeWei, in.ProviderName, in.BlockTime,
	)
	return err
}

func (r *Repository) ListEVMWalletTransactions(ctx context.Context, merchantID uuid.UUID, chainCode, network string, limit int) ([]EVMWalletTxRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, chain_code, network_code, asset, decimals, tx_id, direction, amount_wei::text, amount_display,
		       address, counterparty_address, invoice_public_id, status, block_number, fee_wei::text, provider_name, block_time
		FROM evm_wallet_transactions
		WHERE merchant_id = $1 AND chain_code = $2 AND network_code = $3
		ORDER BY block_time DESC, created_at DESC
		LIMIT $4
	`, merchantID, chainCode, network, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]EVMWalletTxRecord, 0)
	for rows.Next() {
		var rec EVMWalletTxRecord
		var bn int64
		if err := rows.Scan(
			&rec.ID, &rec.Chain, &rec.Network, &rec.Asset, &rec.Decimals, &rec.TxID,
			&rec.Direction, &rec.AmountWei, &rec.AmountDisplay, &rec.Address,
			&rec.CounterpartyAddress, &rec.InvoicePublicID, &rec.Status, &bn,
			&rec.FeeWei, &rec.ProviderName, &rec.BlockTime,
		); err != nil {
			return nil, err
		}
		if bn > 0 {
			rec.BlockNumber = uint64(bn)
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}
