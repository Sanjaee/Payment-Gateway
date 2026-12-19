package solana

import (
	"encoding/json"
	"errors"
	"testing"
)

func TestVerifyIncomingSOLTransfer(t *testing.T) {
	recipient := USDCMainnetMint
	tx := &ParsedTransaction{Slot: 300000123}
	tx.Transaction.Signatures = []string{"5j7s6NiJS3JAkvgkoc18WVAsiSaci2pxB2A6ueCJP4tprA2TFg9wSyTLeYouxPBJEMzJinENTkpA52YStRW5Dia7"}
	tx.Transaction.Message.AccountKeys = []struct {
		Pubkey   string `json:"pubkey"`
		Signer   bool   `json:"signer"`
		Writable bool   `json:"writable"`
	}{
		{Pubkey: SystemProgramID},
		{Pubkey: recipient},
	}
	tx.Transaction.Message.Instructions = []ParsedInstruction{
		{
			Program:   "system",
			ProgramID: SystemProgramID,
			Parsed:    json.RawMessage(`{"type":"transfer","info":{"destination":"` + recipient + `","lamports":1500000000}}`),
		},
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
		Fee:          5000,
		PreBalances:  []uint64{2_000_000_000, 100_000},
		PostBalances: []uint64{499_995_000, 1_500_100_000},
	}

	res, err := VerifyIncomingSOLTransfer(tx, recipient)
	if err != nil {
		t.Fatalf("expected valid SOL transfer, got %v", err)
	}
	if res.Lamports != 1_500_000_000 {
		t.Fatalf("expected 1500000000 lamports, got %d", res.Lamports)
	}

	// Failed tx must be rejected.
	tx.Meta.Err = map[string]any{"InstructionError": []any{0, "Custom"}}
	if _, err := VerifyIncomingSOLTransfer(tx, recipient); !errors.Is(err, ErrTxFailed) {
		t.Fatalf("expected ErrTxFailed, got %v", err)
	}
}
