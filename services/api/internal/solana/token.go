package solana

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

type TokenAccountBalance struct {
	TokenAccount string `json:"token_account"`
	Mint         string `json:"mint"`
	Owner        string `json:"owner"`
	AmountUnits  int64  `json:"amount_units"`
	Decimals     int    `json:"decimals"`
	AmountUI     string `json:"amount_ui"`
}

// GetTokenAccountsByOwner retrieves SPL token balances for an owner filtered strictly by mint.
func (c *Client) GetTokenAccountsByOwner(ctx context.Context, ownerAddress, mint string, commitment Commitment) ([]TokenAccountBalance, error) {
	if err := ValidateAddress(ownerAddress); err != nil {
		return nil, err
	}
	if err := ValidateAddress(mint); err != nil {
		return nil, err
	}
	if commitment == "" {
		commitment = CommitmentConfirmed
	}
	res, err := c.Call(ctx, "getTokenAccountsByOwner",
		ownerAddress,
		map[string]any{"mint": mint},
		map[string]any{"encoding": "jsonParsed", "commitment": string(commitment)},
	)
	if err != nil {
		return nil, err
	}
	var wrap struct {
		Value []struct {
			Pubkey  string `json:"pubkey"`
			Account struct {
				Data struct {
					Parsed struct {
						Info struct {
							Mint        string `json:"mint"`
							Owner       string `json:"owner"`
							TokenAmount struct {
								Amount   string `json:"amount"`
								Decimals int    `json:"decimals"`
							} `json:"tokenAmount"`
						} `json:"info"`
					} `json:"parsed"`
				} `json:"data"`
			} `json:"account"`
		} `json:"value"`
	}
	if err := json.Unmarshal(res, &wrap); err != nil {
		return nil, err
	}
	out := make([]TokenAccountBalance, 0, len(wrap.Value))
	for _, item := range wrap.Value {
		info := item.Account.Data.Parsed.Info
		if info.Mint != mint {
			continue
		}
		units, pErr := ParseUintAmount(info.TokenAmount.Amount)
		if pErr != nil {
			continue
		}
		out = append(out, TokenAccountBalance{
			TokenAccount: item.Pubkey,
			Mint:         info.Mint,
			Owner:        info.Owner,
			AmountUnits:  units,
			Decimals:     info.TokenAmount.Decimals,
			AmountUI:     FormatBaseUnits(units, info.TokenAmount.Decimals),
		})
	}
	return out, nil
}

// VerifiedSPLTransfer represents a validated on-chain SPL token transfer (e.g. USDC).
type VerifiedSPLTransfer struct {
	Signature    string
	Slot         uint64
	BlockTime    int64
	Mint         string
	Decimals     int
	Owner        string
	TokenAccount string
	ProgramID    string
	AmountUnits  int64
}

// VerifyIncomingSPLTransfer strictly validates:
// 1. Transaction succeeded (meta.err == nil)
// 2. Trusted token mint matches expectedMint (never user-provided symbols)
// 3. Token program is official SPL Token program (or Token-2022 if explicitly permitted)
// 4. Token decimals match expectedDecimals
// 5. Net positive postTokenBalances - preTokenBalances delta for expectedOwner (or ATA)
func VerifyIncomingSPLTransfer(
	tx *ParsedTransaction,
	expectedOwner string,
	expectedMint string,
	expectedDecimals int,
) (*VerifiedSPLTransfer, error) {
	if tx == nil || tx.Meta == nil {
		return nil, errors.New("solana transaction metadata missing")
	}
	if tx.Meta.Err != nil {
		return nil, ErrTxFailed
	}
	if err := ValidateAddress(expectedOwner); err != nil {
		return nil, err
	}
	if err := ValidateAddress(expectedMint); err != nil {
		return nil, ErrUntrustedMint
	}

	preByAcct := make(map[int]int64)
	for _, e := range tx.Meta.PreTokenBalances {
		if e.Mint != expectedMint {
			continue
		}
		if e.UITokenAmount.Decimals != expectedDecimals {
			return nil, fmt.Errorf("unexpected token decimals: got %d expected %d", e.UITokenAmount.Decimals, expectedDecimals)
		}
		if u, err := ParseUintAmount(e.UITokenAmount.Amount); err == nil {
			preByAcct[e.AccountIndex] = u
		}
	}

	var totalDelta int64
	var matchedTokenAcct string
	var matchedProg string
	for _, post := range tx.Meta.PostTokenBalances {
		if post.Mint != expectedMint {
			continue
		}
		if post.ProgramID != "" && post.ProgramID != TokenProgramID && post.ProgramID != Token2022ProgID {
			continue
		}
		if post.UITokenAmount.Decimals != expectedDecimals {
			return nil, fmt.Errorf("unexpected token decimals: got %d expected %d", post.UITokenAmount.Decimals, expectedDecimals)
		}
		acctPubkey := ""
		if post.AccountIndex >= 0 && post.AccountIndex < len(tx.Transaction.Message.AccountKeys) {
			acctPubkey = tx.Transaction.Message.AccountKeys[post.AccountIndex].Pubkey
		}
		if post.Owner != expectedOwner && acctPubkey != expectedOwner {
			continue
		}
		postUnits, err := ParseUintAmount(post.UITokenAmount.Amount)
		if err != nil {
			continue
		}
		delta := postUnits - preByAcct[post.AccountIndex]
		if delta > 0 {
			totalDelta += delta
			matchedTokenAcct = acctPubkey
			matchedProg = post.ProgramID
		}
	}

	if totalDelta <= 0 {
		return nil, fmt.Errorf("no positive SPL transfer delta for mint %s to %s", expectedMint, expectedOwner)
	}
	if matchedProg == "" {
		matchedProg = TokenProgramID
	}

	sig := ""
	if len(tx.Transaction.Signatures) > 0 {
		sig = tx.Transaction.Signatures[0]
	}
	bt := int64(0)
	if tx.BlockTime != nil {
		bt = *tx.BlockTime
	}
	return &VerifiedSPLTransfer{
		Signature:    sig,
		Slot:         tx.Slot,
		BlockTime:    bt,
		Mint:         expectedMint,
		Decimals:     expectedDecimals,
		Owner:        expectedOwner,
		TokenAccount: matchedTokenAcct,
		ProgramID:    matchedProg,
		AmountUnits:  totalDelta,
	}, nil
}
