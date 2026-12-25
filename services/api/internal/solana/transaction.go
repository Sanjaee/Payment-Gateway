package solana

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

type TokenBalanceEntry struct {
	AccountIndex  int    `json:"accountIndex"`
	Mint          string `json:"mint"`
	Owner         string `json:"owner"`
	ProgramID     string `json:"programId"`
	UITokenAmount struct {
		Amount   string `json:"amount"`
		Decimals int    `json:"decimals"`
	} `json:"uiTokenAmount"`
}

type ParsedInstruction struct {
	Program   string          `json:"program"`
	ProgramID string          `json:"programId"`
	Parsed    json.RawMessage `json:"parsed"`
}

type ParsedTransaction struct {
	Slot        uint64 `json:"slot"`
	BlockTime   *int64 `json:"blockTime"`
	Transaction struct {
		Signatures []string `json:"signatures"`
		Message    struct {
			AccountKeys []struct {
				Pubkey   string `json:"pubkey"`
				Signer   bool   `json:"signer"`
				Writable bool   `json:"writable"`
			} `json:"accountKeys"`
			Instructions []ParsedInstruction `json:"instructions"`
		} `json:"message"`
	} `json:"transaction"`
	Meta *struct {
		Err               any                 `json:"err"`
		Fee               uint64              `json:"fee"`
		PreBalances       []uint64            `json:"preBalances"`
		PostBalances      []uint64            `json:"postBalances"`
		PreTokenBalances  []TokenBalanceEntry `json:"preTokenBalances"`
		PostTokenBalances []TokenBalanceEntry `json:"postTokenBalances"`
		InnerInstructions []struct {
			Index        int                 `json:"index"`
			Instructions []ParsedInstruction `json:"instructions"`
		} `json:"innerInstructions"`
	} `json:"meta"`
}

// GetParsedTransaction fetches a jsonParsed transaction including versioned (v0) transactions.
func (c *Client) GetParsedTransaction(ctx context.Context, sig string, commitment Commitment) (*ParsedTransaction, error) {
	if err := ValidateSignature(sig); err != nil {
		return nil, err
	}
	if commitment == "" {
		commitment = CommitmentConfirmed
	}
	res, err := c.Call(ctx, "getTransaction", sig, map[string]any{
		"encoding":                       "jsonParsed",
		"commitment":                     string(commitment),
		"maxSupportedTransactionVersion": 0,
	})
	if err != nil {
		return nil, err
	}
	if len(res) == 0 || string(res) == "null" {
		return nil, nil
	}
	var tx ParsedTransaction
	if err := json.Unmarshal(res, &tx); err != nil {
		return nil, err
	}
	return &tx, nil
}

// VerifiedSOLTransfer represents a validated on-chain native SOL credit to a recipient.
type VerifiedSOLTransfer struct {
	Signature       string
	Slot            uint64
	BlockTime       int64
	Recipient       string
	Lamports        int64
	FeeLamports     uint64
	BalanceDelta    int64
	TransferAmounts []int64
}

// VerifyIncomingSOLTransfer strictly verifies that tx succeeded on-chain (meta.err == nil)
// and credited lamports to expectedRecipient via SystemProgram transfer or balance delta.
func VerifyIncomingSOLTransfer(tx *ParsedTransaction, expectedRecipient string) (*VerifiedSOLTransfer, error) {
	if tx == nil || tx.Meta == nil {
		return nil, errors.New("solana transaction metadata missing")
	}
	if tx.Meta.Err != nil {
		return nil, ErrTxFailed
	}
	if err := ValidateAddress(expectedRecipient); err != nil {
		return nil, err
	}
	sig := ""
	if len(tx.Transaction.Signatures) > 0 {
		sig = tx.Transaction.Signatures[0]
	}

	// Compute authoritative account balance delta.
	var balanceDelta int64
	foundAcct := false
	for i, ak := range tx.Transaction.Message.AccountKeys {
		if ak.Pubkey == expectedRecipient && i < len(tx.Meta.PreBalances) && i < len(tx.Meta.PostBalances) {
			pre := int64(tx.Meta.PreBalances[i])
			post := int64(tx.Meta.PostBalances[i])
			balanceDelta = post - pre
			foundAcct = true
			break
		}
	}
	if !foundAcct || balanceDelta <= 0 {
		return nil, fmt.Errorf("recipient %s received no positive SOL balance delta", expectedRecipient)
	}

	// Cross-check parsed SystemProgram transfer instructions (top-level + inner).
	var instrLamports int64
	var transferAmounts []int64
	all := make([]ParsedInstruction, 0, len(tx.Transaction.Message.Instructions))
	all = append(all, tx.Transaction.Message.Instructions...)
	for _, inner := range tx.Meta.InnerInstructions {
		all = append(all, inner.Instructions...)
	}
	for _, ix := range all {
		if ix.ProgramID != SystemProgramID && ix.Program != "system" {
			continue
		}
		var p struct {
			Type string `json:"type"`
			Info struct {
				Destination string `json:"destination"`
				Lamports    uint64 `json:"lamports"`
			} `json:"info"`
		}
		if json.Unmarshal(ix.Parsed, &p) == nil && p.Type == "transfer" && p.Info.Destination == expectedRecipient {
			amt := int64(p.Info.Lamports)
			instrLamports += amt
			if amt > 0 && amt <= balanceDelta {
				transferAmounts = append(transferAmounts, amt)
			}
		}
	}

	// Use the lower bound when an explicit transfer instruction exists to prevent spoofed credits.
	credited := balanceDelta
	if instrLamports > 0 && instrLamports < credited {
		credited = instrLamports
	}
	if credited <= 0 {
		return nil, errors.New("zero credited lamports")
	}

	bt := int64(0)
	if tx.BlockTime != nil {
		bt = *tx.BlockTime
	}
	return &VerifiedSOLTransfer{
		Signature:       sig,
		Slot:            tx.Slot,
		BlockTime:       bt,
		Recipient:       expectedRecipient,
		Lamports:        credited,
		FeeLamports:     tx.Meta.Fee,
		BalanceDelta:    balanceDelta,
		TransferAmounts: transferAmounts,
	}, nil
}

// WalletTransferSummary describes a verified incoming or outgoing SOL/SPL balance transfer
// observed for a specific watch-only Solana wallet address.
type WalletTransferSummary struct {
	Signature    string
	Asset        string
	TokenMint    string
	Direction    string // "incoming" | "outgoing"
	Address      string
	Counterparty string
	AmountUnits  int64
	Decimals     int
	Slot         uint64
	FeeLamports  uint64
	BlockTime    int64
}

// ExtractWalletTransfers extracts net incoming or outgoing native SOL and a single trusted SPL token
// transfer affecting walletAddr from a parsed Solana transaction.
func ExtractWalletTransfers(tx *ParsedTransaction, walletAddr, usdcMint string, usdcDecimals int) []WalletTransferSummary {
	var tokens []TrustedTokenSpec
	if usdcMint != "" {
		tokens = []TrustedTokenSpec{{Asset: "USDC", Mint: usdcMint, Decimals: usdcDecimals}}
	}
	return ExtractWalletTransfersForTokens(tx, walletAddr, tokens)
}

// ExtractWalletTransfersForTokens extracts net incoming or outgoing native SOL and any trusted SPL
// token transfers affecting walletAddr from a parsed Solana transaction.
func ExtractWalletTransfersForTokens(tx *ParsedTransaction, walletAddr string, tokens []TrustedTokenSpec) []WalletTransferSummary {
	if tx == nil || tx.Meta == nil || tx.Meta.Err != nil || walletAddr == "" {
		return nil
	}
	sig := ""
	if len(tx.Transaction.Signatures) > 0 {
		sig = tx.Transaction.Signatures[0]
	}
	if sig == "" {
		return nil
	}
	bt := int64(0)
	if tx.BlockTime != nil {
		bt = *tx.BlockTime
	}

	var out []WalletTransferSummary

	// Collect top-level + inner instructions once for SystemProgram transfer inspection.
	allIx := make([]ParsedInstruction, 0, len(tx.Transaction.Message.Instructions))
	allIx = append(allIx, tx.Transaction.Message.Instructions...)
	for _, inner := range tx.Meta.InnerInstructions {
		allIx = append(allIx, inner.Instructions...)
	}

	var inSource, outDest string
	var outInstrLamports int64
	for _, ix := range allIx {
		if ix.ProgramID != SystemProgramID && ix.Program != "system" {
			continue
		}
		var p struct {
			Type string `json:"type"`
			Info struct {
				Source      string `json:"source"`
				Destination string `json:"destination"`
				Lamports    uint64 `json:"lamports"`
			} `json:"info"`
		}
		if json.Unmarshal(ix.Parsed, &p) != nil || p.Type != "transfer" {
			continue
		}
		if p.Info.Destination == walletAddr && inSource == "" && p.Info.Source != "" {
			inSource = p.Info.Source
		}
		if p.Info.Source == walletAddr {
			outInstrLamports += int64(p.Info.Lamports)
			if outDest == "" && p.Info.Destination != "" {
				outDest = p.Info.Destination
			}
		}
	}

	// Trusted SPL balance deltas (computed before SOL fee-only decision).
	var hasSPLTransfer bool
	for _, tok := range tokens {
		if tok.Mint == "" {
			continue
		}
		var preSum, postSum int64
		for _, tb := range tx.Meta.PreTokenBalances {
			if tb.Owner == walletAddr && tb.Mint == tok.Mint {
				if u, err := ParseUintAmount(tb.UITokenAmount.Amount); err == nil {
					preSum += u
				}
			}
		}
		for _, tb := range tx.Meta.PostTokenBalances {
			if tb.Owner == walletAddr && tb.Mint == tok.Mint {
				if u, err := ParseUintAmount(tb.UITokenAmount.Amount); err == nil {
					postSum += u
				}
			}
		}
		delta := postSum - preSum
		if delta != 0 {
			hasSPLTransfer = true
			dir := "incoming"
			amt := delta
			addr := walletAddr
			cp := ""
			if delta < 0 {
				dir = "outgoing"
				amt = -delta
				cp = walletAddr
			}
			out = append(out, WalletTransferSummary{
				Signature:    sig,
				Asset:        strings.ToUpper(strings.TrimSpace(tok.Asset)),
				TokenMint:    tok.Mint,
				Direction:    dir,
				Address:      addr,
				Counterparty: cp,
				AmountUnits:  amt,
				Decimals:     tok.Decimals,
				Slot:         tx.Slot,
				FeeLamports:  tx.Meta.Fee,
				BlockTime:    bt,
			})
		}
	}
	hasUSDCTransfer := hasSPLTransfer

	// Native SOL balance delta.
	var solDelta int64
	foundAcct := false
	for i, ak := range tx.Transaction.Message.AccountKeys {
		if ak.Pubkey == walletAddr && i < len(tx.Meta.PreBalances) && i < len(tx.Meta.PostBalances) {
			solDelta = int64(tx.Meta.PostBalances[i]) - int64(tx.Meta.PreBalances[i])
			foundAcct = true
			break
		}
	}
	if foundAcct && solDelta > 0 {
		cp := inSource
		if cp == "" {
			for _, ak := range tx.Transaction.Message.AccountKeys {
				if ak.Signer && ak.Pubkey != walletAddr {
					cp = ak.Pubkey
					break
				}
			}
		}
		out = append([]WalletTransferSummary{{
			Signature:    sig,
			Asset:        "SOL",
			Direction:    "incoming",
			Address:      walletAddr,
			Counterparty: cp,
			AmountUnits:  solDelta,
			Decimals:     9,
			Slot:         tx.Slot,
			FeeLamports:  tx.Meta.Fee,
			BlockTime:    bt,
		}}, out...)
	} else if foundAcct && solDelta < 0 {
		amt := outInstrLamports
		if amt <= 0 {
			amt = -solDelta - int64(tx.Meta.Fee)
			if amt <= 0 {
				if hasUSDCTransfer {
					amt = 0
				} else {
					amt = -solDelta
				}
			}
		}
		if amt > 0 {
			destAddr := outDest
			if destAddr == "" {
				destAddr = walletAddr
			}
			out = append([]WalletTransferSummary{{
				Signature:    sig,
				Asset:        "SOL",
				Direction:    "outgoing",
				Address:      destAddr,
				Counterparty: walletAddr,
				AmountUnits:  amt,
				Decimals:     9,
				Slot:         tx.Slot,
				FeeLamports:  tx.Meta.Fee,
				BlockTime:    bt,
			}}, out...)
		}
	}

	return out
}

// TransactionHasAccountKey reports whether pubkey appears in the transaction's accountKeys.
func TransactionHasAccountKey(tx *ParsedTransaction, pubkey string) bool {
	if tx == nil || pubkey == "" {
		return false
	}
	for _, ak := range tx.Transaction.Message.AccountKeys {
		if ak.Pubkey == pubkey {
			return true
		}
	}
	return false
}

// ParseUintAmount safely parses a base-10 integer string returned by Solana SPL APIs.
func ParseUintAmount(s string) (int64, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("invalid token integer amount %q", s)
	}
	return v, nil
}
