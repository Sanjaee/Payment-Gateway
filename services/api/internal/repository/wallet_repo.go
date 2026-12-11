package repository

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"btc-gateway/api/internal/address"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type WalletAccountInput struct {
	Purpose            string `json:"purpose"` // "bip84" | "bip86"
	AccountIndex       int    `json:"account_index"`
	DerivationPath     string `json:"derivation_path"`
	AccountXpub        string `json:"account_xpub"`
	ExternalDescriptor string `json:"external_descriptor"`
	InternalDescriptor string `json:"internal_descriptor"`
}

type RegisterWalletInput struct {
	UserID             uuid.UUID
	MerchantID         uuid.UUID
	Network            string
	Label              string
	MasterFingerprint  string
	MnemonicWordCount  int
	HasBip39Passphrase bool
	Accounts           []WalletAccountInput
	IPAddress          string
	UserAgent          string
}

type WalletAccountRecord struct {
	ID                 uuid.UUID `json:"id"`
	Purpose            string    `json:"purpose"`
	AccountIndex       int       `json:"account_index"`
	DerivationPath     string    `json:"derivation_path"`
	AccountXpub        string    `json:"account_xpub"`
	ExternalDescriptor string    `json:"external_descriptor"`
	InternalDescriptor string    `json:"internal_descriptor"`
	NextExternalIndex  int       `json:"next_external_index"`
	NextInternalIndex  int       `json:"next_internal_index"`
	GapLimit           int       `json:"gap_limit"`
	PrimaryAddress     string    `json:"primary_address"`
}

type WalletSummary struct {
	ID                 uuid.UUID             `json:"id"`
	MerchantID         uuid.UUID             `json:"merchant_id"`
	Network            string                `json:"network"`
	Label              string                `json:"label"`
	MasterFingerprint  string                `json:"master_fingerprint"`
	MnemonicWordCount  int                   `json:"mnemonic_word_count"`
	HasBip39Passphrase bool                  `json:"has_bip39_passphrase"`
	CreatedAt          time.Time             `json:"created_at"`
	Accounts           []WalletAccountRecord `json:"accounts"`
}

type WalletAddressRecord struct {
	ID              uuid.UUID `json:"id"`
	Purpose         string    `json:"purpose"`
	Chain           string    `json:"chain"`
	DerivationIndex int       `json:"derivation_index"`
	DerivationPath  string    `json:"derivation_path"`
	Address         string    `json:"address"`
	AddressRole     string    `json:"address_role"`
	IsUsed          bool      `json:"is_used"`
	CreatedAt       time.Time `json:"created_at"`
}

type UTXORecord struct {
	ID              uuid.UUID `json:"id"`
	TxID            string    `json:"txid"`
	Vout            int       `json:"vout"`
	AmountSats      int64     `json:"amount_sats"`
	Address         string    `json:"address"`
	Purpose         string    `json:"purpose"`
	Chain           string    `json:"chain"`
	DerivationIndex int       `json:"derivation_index"`
	Confirmations   int       `json:"confirmations"`
	BlockHeight     *int      `json:"block_height"`
	IsSpent         bool      `json:"is_spent"`
}

type WalletBalances struct {
	ConfirmedSats       int64 `json:"confirmed_sats"`
	UnconfirmedSats     int64 `json:"unconfirmed_sats"`
	TotalSats           int64 `json:"total_sats"`
	SpendableSats       int64 `json:"spendable_sats"`
	TotalReceivedSats   int64 `json:"total_received_sats"`
	TotalWithdrawnSats  int64 `json:"total_withdrawn_sats"`
	UTXOCount           int   `json:"utxo_count"`
}

var ErrWalletImmutable = errors.New("wallet master fingerprint and account xpub are immutable once registered")

func (r *Repository) RegisterWallet(ctx context.Context, in RegisterWalletInput) (WalletSummary, error) {
	if in.MnemonicWordCount != 12 && in.MnemonicWordCount != 24 {
		in.MnemonicWordCount = 12
	}
	if strings.TrimSpace(in.Label) == "" {
		in.Label = "Primary Merchant Wallet"
	}

	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return WalletSummary{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var existingWalletID uuid.UUID
	var existingFP string
	err = tx.QueryRow(ctx, `
		SELECT id, master_fingerprint
		FROM wallets
		WHERE user_id = $1 AND network = $2
		FOR UPDATE
	`, in.UserID, in.Network).Scan(&existingWalletID, &existingFP)
	if err == nil {
		if !strings.EqualFold(strings.TrimSpace(existingFP), strings.TrimSpace(in.MasterFingerprint)) {
			return WalletSummary{}, ErrWalletImmutable
		}
		for _, acct := range in.Accounts {
			var existingXpub string
			aErr := tx.QueryRow(ctx, `
				SELECT account_xpub
				FROM wallet_accounts
				WHERE wallet_id = $1 AND purpose = $2 AND account_index = $3
			`, existingWalletID, acct.Purpose, acct.AccountIndex).Scan(&existingXpub)
			if aErr == nil && strings.TrimSpace(existingXpub) != strings.TrimSpace(acct.AccountXpub) {
				return WalletSummary{}, ErrWalletImmutable
			} else if aErr != nil && !errors.Is(aErr, pgx.ErrNoRows) {
				return WalletSummary{}, aErr
			}
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return WalletSummary{}, err
	}

	var walletID uuid.UUID
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO wallets (user_id, merchant_id, network, label, master_fingerprint, mnemonic_word_count, has_bip39_passphrase)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (user_id, network) DO UPDATE SET
			label = EXCLUDED.label,
			master_fingerprint = EXCLUDED.master_fingerprint,
			mnemonic_word_count = EXCLUDED.mnemonic_word_count,
			has_bip39_passphrase = EXCLUDED.has_bip39_passphrase,
			updated_at = NOW()
		RETURNING id, created_at
	`, in.UserID, in.MerchantID, in.Network, strings.TrimSpace(in.Label), strings.ToLower(in.MasterFingerprint), in.MnemonicWordCount, in.HasBip39Passphrase).Scan(&walletID, &createdAt)
	if err != nil {
		return WalletSummary{}, fmt.Errorf("upsert wallet: %w", err)
	}

	const defaultGap = 20
	for _, acct := range in.Accounts {
		var acctID uuid.UUID
		err := tx.QueryRow(ctx, `
			INSERT INTO wallet_accounts (
				wallet_id, network, purpose, account_index, derivation_path,
				account_xpub, external_descriptor, internal_descriptor, gap_limit
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (wallet_id, purpose, account_index) DO UPDATE SET
				derivation_path = EXCLUDED.derivation_path,
				account_xpub = EXCLUDED.account_xpub,
				external_descriptor = EXCLUDED.external_descriptor,
				internal_descriptor = EXCLUDED.internal_descriptor
			RETURNING id
		`, walletID, in.Network, acct.Purpose, acct.AccountIndex, acct.DerivationPath,
			acct.AccountXpub, acct.ExternalDescriptor, acct.InternalDescriptor, defaultGap).Scan(&acctID)
		if err != nil {
			return WalletSummary{}, fmt.Errorf("upsert wallet account %s: %w", acct.Purpose, err)
		}

		for _, chain := range []string{"external", "internal"} {
			if err := ensureAccountAddressRangeTx(ctx, tx, walletID, acctID, in.Network, acct.Purpose, acct.AccountXpub, chain, 0, defaultGap-1); err != nil {
				return WalletSummary{}, err
			}
		}
	}

	_ = InsertAuditTx(ctx, tx, AuditLogInput{
		UserID:       &in.UserID,
		MerchantID:   &in.MerchantID,
		Network:      in.Network,
		ActorType:    "user",
		ActorID:      in.UserID.String(),
		Action:       "wallet.registered",
		ResourceType: "wallet",
		ResourceID:   walletID.String(),
		IPAddress:    in.IPAddress,
		UserAgent:    in.UserAgent,
		Metadata:     map[string]any{"fingerprint": strings.ToLower(in.MasterFingerprint)},
	})

	if err := tx.Commit(ctx); err != nil {
		return WalletSummary{}, err
	}

	return r.GetWalletByUserAndNetwork(ctx, in.UserID, in.Network)
}

func ensureAccountAddressRangeTx(
	ctx context.Context,
	tx pgx.Tx,
	walletID, accountID uuid.UUID,
	network, purpose, accountXpub, chain string,
	startIdx, endIdx int,
) error {
	role := "general"
	if chain == "internal" {
		role = "change"
	}
	for i := startIdx; i <= endIdx; i++ {
		safeIdx, idxErr := address.SafeBIP32Index(i)
		if idxErr != nil {
			return idxErr
		}
		derived, err := address.DeriveAddress(purpose, accountXpub, network, chain, safeIdx)
		if err != nil {
			return err
		}
		pubHex := hex.EncodeToString(derived.CompressedPubKey)
		if _, err := tx.Exec(ctx, `
			INSERT INTO wallet_addresses (
				wallet_id, wallet_account_id, network, purpose, chain,
				derivation_index, derivation_path, address, script_pubkey, pubkey_hex, address_role
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
			ON CONFLICT (wallet_account_id, chain, derivation_index) DO NOTHING
		`, walletID, accountID, network, purpose, chain, i, derived.Path, derived.Address, derived.ScriptPubKey, pubHex, role); err != nil {
			return fmt.Errorf("insert wallet address %s/%s/%d: %w", purpose, chain, i, err)
		}
	}
	return nil
}

func (r *Repository) GetWalletByUserAndNetwork(ctx context.Context, userID uuid.UUID, network string) (WalletSummary, error) {
	var w WalletSummary
	err := r.pool.QueryRow(ctx, `
		SELECT id, merchant_id, network, label, master_fingerprint, mnemonic_word_count, has_bip39_passphrase, created_at
		FROM wallets
		WHERE user_id = $1 AND network = $2
	`, userID, network).Scan(
		&w.ID, &w.MerchantID, &w.Network, &w.Label, &w.MasterFingerprint, &w.MnemonicWordCount, &w.HasBip39Passphrase, &w.CreatedAt,
	)
	if err != nil {
		return WalletSummary{}, err
	}

	rows, err := r.pool.Query(ctx, `
		SELECT wa.id, wa.purpose, wa.account_index, wa.derivation_path, wa.account_xpub,
		       wa.external_descriptor, wa.internal_descriptor, wa.next_external_index, wa.next_internal_index, wa.gap_limit,
		       COALESCE((
		           SELECT addr.address FROM wallet_addresses addr
		           WHERE addr.wallet_account_id = wa.id AND addr.chain = 'external' AND addr.derivation_index = 0
		           LIMIT 1
		       ), '')
		FROM wallet_accounts wa
		WHERE wa.wallet_id = $1 AND wa.network = $2
		ORDER BY wa.purpose ASC, wa.account_index ASC
	`, w.ID, network)
	if err != nil {
		return WalletSummary{}, err
	}
	defer rows.Close()

	for rows.Next() {
		var a WalletAccountRecord
		if err := rows.Scan(
			&a.ID, &a.Purpose, &a.AccountIndex, &a.DerivationPath, &a.AccountXpub,
			&a.ExternalDescriptor, &a.InternalDescriptor, &a.NextExternalIndex, &a.NextInternalIndex, &a.GapLimit, &a.PrimaryAddress,
		); err != nil {
			return WalletSummary{}, err
		}
		w.Accounts = append(w.Accounts, a)
	}
	return w, rows.Err()
}

func (r *Repository) DeriveNextReceiveAddress(ctx context.Context, userID uuid.UUID, network, purpose string) (WalletAddressRecord, error) {
	if purpose == "" {
		purpose = "bip84"
	}
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return WalletAddressRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var walletID, accountID uuid.UUID
	var accountXpub string
	var nextIdx, gapLimit int
	err = tx.QueryRow(ctx, `
		SELECT wa.wallet_id, wa.id, wa.account_xpub, wa.next_external_index, wa.gap_limit
		FROM wallet_accounts wa
		JOIN wallets w ON w.id = wa.wallet_id
		WHERE w.user_id = $1 AND wa.network = $2 AND wa.purpose = $3 AND wa.account_index = 0
		FOR UPDATE
	`, userID, network, purpose).Scan(&walletID, &accountID, &accountXpub, &nextIdx, &gapLimit)
	if err != nil {
		return WalletAddressRecord{}, err
	}

	if err := ensureAccountAddressRangeTx(ctx, tx, walletID, accountID, network, purpose, accountXpub, "external", nextIdx, nextIdx+gapLimit); err != nil {
		return WalletAddressRecord{}, err
	}

	if _, err := tx.Exec(ctx, `
		UPDATE wallet_accounts SET next_external_index = $2 WHERE id = $1
	`, accountID, nextIdx+1); err != nil {
		return WalletAddressRecord{}, err
	}

	var rec WalletAddressRecord
	err = tx.QueryRow(ctx, `
		SELECT id, purpose, chain, derivation_index, derivation_path, address, address_role, is_used, created_at
		FROM wallet_addresses
		WHERE wallet_account_id = $1 AND chain = 'external' AND derivation_index = $2
	`, accountID, nextIdx).Scan(&rec.ID, &rec.Purpose, &rec.Chain, &rec.DerivationIndex, &rec.DerivationPath, &rec.Address, &rec.AddressRole, &rec.IsUsed, &rec.CreatedAt)
	if err != nil {
		return WalletAddressRecord{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return WalletAddressRecord{}, err
	}
	return rec, nil
}

func (r *Repository) ListWalletAddresses(ctx context.Context, walletID uuid.UUID, network string, limit int) ([]WalletAddressRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, purpose, chain, derivation_index, derivation_path, address, address_role, is_used, created_at
		FROM wallet_addresses
		WHERE wallet_id = $1 AND network = $2
		ORDER BY purpose ASC, chain ASC, derivation_index ASC
		LIMIT $3
	`, walletID, network, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []WalletAddressRecord
	for rows.Next() {
		var rec WalletAddressRecord
		if err := rows.Scan(&rec.ID, &rec.Purpose, &rec.Chain, &rec.DerivationIndex, &rec.DerivationPath, &rec.Address, &rec.AddressRole, &rec.IsUsed, &rec.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *Repository) GetWalletBalances(ctx context.Context, walletID uuid.UUID, network string) (WalletBalances, error) {
	var b WalletBalances
	err := r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN is_spent = FALSE AND confirmations >= 1 THEN amount_sats ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN is_spent = FALSE AND confirmations = 0 THEN amount_sats ELSE 0 END), 0),
			COALESCE(COUNT(*) FILTER (WHERE is_spent = FALSE), 0)
		FROM utxos
		WHERE wallet_id = $1 AND network = $2
	`, walletID, network).Scan(&b.ConfirmedSats, &b.UnconfirmedSats, &b.UTXOCount)
	if err != nil {
		return WalletBalances{}, err
	}
	b.TotalSats = b.ConfirmedSats + b.UnconfirmedSats
	b.SpendableSats = b.ConfirmedSats

	err = r.pool.QueryRow(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN entry_type IN ('invoice_payment_confirmed', 'direct_deposit_confirmed') THEN amount_sats ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN entry_type = 'withdrawal_confirmed' THEN ABS(amount_sats) ELSE 0 END), 0)
		FROM ledger_entries
		WHERE wallet_id = $1 AND network = $2
	`, walletID, network).Scan(&b.TotalReceivedSats, &b.TotalWithdrawnSats)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return WalletBalances{}, err
	}
	return b, nil
}

func (r *Repository) ListUTXOs(ctx context.Context, walletID uuid.UUID, network string) ([]UTXORecord, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, txid, vout, amount_sats, address, purpose, chain, derivation_index, confirmations, block_height, is_spent
		FROM utxos
		WHERE wallet_id = $1 AND network = $2 AND is_spent = FALSE
		ORDER BY confirmations DESC, amount_sats DESC
	`, walletID, network)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []UTXORecord
	for rows.Next() {
		var u UTXORecord
		if err := rows.Scan(&u.ID, &u.TxID, &u.Vout, &u.AmountSats, &u.Address, &u.Purpose, &u.Chain, &u.DerivationIndex, &u.Confirmations, &u.BlockHeight, &u.IsSpent); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}
