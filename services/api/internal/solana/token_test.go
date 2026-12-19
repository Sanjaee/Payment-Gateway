package solana

import "testing"

func TestVerifyIncomingSPLTransferValidAndWrongMint(t *testing.T) {
	owner := TokenProgramID
	ata := SystemProgramID
	tx := &ParsedTransaction{Slot: 300000456}
	tx.Transaction.Message.AccountKeys = []struct {
		Pubkey   string `json:"pubkey"`
		Signer   bool   `json:"signer"`
		Writable bool   `json:"writable"`
	}{
		{Pubkey: ata},
	}
	tx.Meta = &struct {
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
	}{
		PreTokenBalances: []TokenBalanceEntry{
			{AccountIndex: 0, Mint: USDCMainnetMint, Owner: owner, ProgramID: TokenProgramID, UITokenAmount: struct {
				Amount   string `json:"amount"`
				Decimals int    `json:"decimals"`
			}{Amount: "5000000", Decimals: 6}},
		},
		PostTokenBalances: []TokenBalanceEntry{
			{AccountIndex: 0, Mint: USDCMainnetMint, Owner: owner, ProgramID: TokenProgramID, UITokenAmount: struct {
				Amount   string `json:"amount"`
				Decimals int    `json:"decimals"`
			}{Amount: "30000000", Decimals: 6}},
		},
	}

	res, err := VerifyIncomingSPLTransfer(tx, owner, USDCMainnetMint, 6)
	if err != nil {
		t.Fatalf("expected valid USDC SPL transfer, got %v", err)
	}
	if res.AmountUnits != 25_000_000 {
		t.Fatalf("expected 25000000 units, got %d", res.AmountUnits)
	}

	// Reject spoofed/wrong mint (e.g. devnet mint on mainnet).
	if _, err := VerifyIncomingSPLTransfer(tx, owner, USDCDevnetMint, 6); err == nil {
		t.Fatal("expected mismatch mint to be rejected")
	}

	// Reject wrong decimals.
	if _, err := VerifyIncomingSPLTransfer(tx, owner, USDCMainnetMint, 9); err == nil {
		t.Fatal("expected wrong decimals to be rejected")
	}
}
