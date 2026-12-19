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
	Signature    string
	Slot         uint64
	BlockTime    int64
	Recipient    string
	Lamports     int64
	FeeLamports  uint64
	BalanceDelta int64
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
			instrLamports += int64(p.Info.Lamports)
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
		Signature:    sig,
		Slot:         tx.Slot,
		BlockTime:    bt,
		Recipient:    expectedRecipient,
		Lamports:     credited,
		FeeLamports:  tx.Meta.Fee,
		BalanceDelta: balanceDelta,
	}, nil
}

// ParseUintAmount safely parses a base-10 integer string returned by Solana SPL APIs.
func ParseUintAmount(s string) (int64, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("invalid token integer amount %q", s)
	}
	return v, nil
}
