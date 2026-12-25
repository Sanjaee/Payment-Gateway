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

func TestExtractWalletTransfers(t *testing.T) {
	wallet := USDCDevnetMint
	other := USDCMainnetMint
	sig := "5j7s6NiJS3JAkvgkoc18WVAsiSaci2pxB2A6ueCJP4tprA2TFg9wSyTLeYouxPBJEMzJinENTkpA52YStRW5Dia7"
	bt := int64(1766150000)

	// Incoming SOL
	inTx := &ParsedTransaction{Slot: 400, BlockTime: &bt}
	inTx.Transaction.Signatures = []string{sig}
	inTx.Transaction.Message.AccountKeys = []struct {
		Pubkey   string `json:"pubkey"`
		Signer   bool   `json:"signer"`
		Writable bool   `json:"writable"`
	}{
		{Pubkey: other, Signer: true, Writable: true},
		{Pubkey: wallet, Writable: true},
	}
	inTx.Transaction.Message.Instructions = []ParsedInstruction{{
		Program:   "system",
		ProgramID: SystemProgramID,
		Parsed:    json.RawMessage(`{"type":"transfer","info":{"source":"` + other + `","destination":"` + wallet + `","lamports":1000000000}}`),
	}}
	inTx.Meta = &struct {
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
		PreBalances:  []uint64{2_000_000_000, 0},
		PostBalances: []uint64{999_995_000, 1_000_000_000},
	}
	gotIn := ExtractWalletTransfers(inTx, wallet, USDCDevnetMint, 6)
	if len(gotIn) != 1 || gotIn[0].Asset != "SOL" || gotIn[0].Direction != "incoming" || gotIn[0].AmountUnits != 1_000_000_000 || gotIn[0].Counterparty != other {
		t.Fatalf("unexpected incoming transfer: %+v", gotIn)
	}

	// Outgoing SOL
	outTx := &ParsedTransaction{Slot: 401, BlockTime: &bt}
	outTx.Transaction.Signatures = []string{sig}
	outTx.Transaction.Message.AccountKeys = []struct {
		Pubkey   string `json:"pubkey"`
		Signer   bool   `json:"signer"`
		Writable bool   `json:"writable"`
	}{
		{Pubkey: wallet, Signer: true, Writable: true},
		{Pubkey: other, Writable: true},
	}
	outTx.Transaction.Message.Instructions = []ParsedInstruction{{
		Program:   "system",
		ProgramID: SystemProgramID,
		Parsed:    json.RawMessage(`{"type":"transfer","info":{"source":"` + wallet + `","destination":"` + other + `","lamports":250000000}}`),
	}}
	outTx.Meta = &struct {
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
		PreBalances:  []uint64{1_000_000_000, 0},
		PostBalances: []uint64{749_995_000, 250_000_000},
	}
	gotOut := ExtractWalletTransfers(outTx, wallet, USDCDevnetMint, 6)
	if len(gotOut) != 1 || gotOut[0].Asset != "SOL" || gotOut[0].Direction != "outgoing" || gotOut[0].AmountUnits != 250_000_000 || gotOut[0].Address != other {
		t.Fatalf("unexpected outgoing transfer: %+v", gotOut)
	}

	// Incoming USDC SPL (with pure fee-only SOL delta skipped)
	usdcTx := &ParsedTransaction{Slot: 402, BlockTime: &bt}
	usdcTx.Transaction.Signatures = []string{sig}
	usdcTx.Transaction.Message.AccountKeys = []struct {
		Pubkey   string `json:"pubkey"`
		Signer   bool   `json:"signer"`
		Writable bool   `json:"writable"`
	}{
		{Pubkey: wallet, Signer: true, Writable: true},
	}
	usdcTx.Meta = &struct {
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
		PreBalances:  []uint64{500_000_000},
		PostBalances: []uint64{499_995_000},
		PreTokenBalances: []TokenBalanceEntry{{
			Mint:  USDCDevnetMint,
			Owner: wallet,
			UITokenAmount: struct {
				Amount   string `json:"amount"`
				Decimals int    `json:"decimals"`
			}{Amount: "1000000", Decimals: 6},
		}},
		PostTokenBalances: []TokenBalanceEntry{{
			Mint:  USDCDevnetMint,
			Owner: wallet,
			UITokenAmount: struct {
				Amount   string `json:"amount"`
				Decimals int    `json:"decimals"`
			}{Amount: "26000000", Decimals: 6},
		}},
	}
	gotUSDC := ExtractWalletTransfers(usdcTx, wallet, USDCDevnetMint, 6)
	if len(gotUSDC) != 1 || gotUSDC[0].Asset != "USDC" || gotUSDC[0].Direction != "incoming" || gotUSDC[0].AmountUnits != 25_000_000 {
		t.Fatalf("unexpected USDC transfer: %+v", gotUSDC)
	}

	// Incoming & outgoing USDT SPL via ExtractWalletTransfersForTokens (fee-only SOL delta suppressed)
	usdtInTx := &ParsedTransaction{Slot: 403, BlockTime: &bt}
	usdtInTx.Transaction.Signatures = []string{sig}
	usdtInTx.Transaction.Message.AccountKeys = []struct {
		Pubkey   string `json:"pubkey"`
		Signer   bool   `json:"signer"`
		Writable bool   `json:"writable"`
	}{
		{Pubkey: wallet, Signer: true, Writable: true},
	}
	usdtInTx.Meta = &struct {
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
		PreBalances:  []uint64{500_000_000},
		PostBalances: []uint64{499_995_000},
		PreTokenBalances: []TokenBalanceEntry{{
			Mint:  USDTDevnetMint,
			Owner: wallet,
			UITokenAmount: struct {
				Amount   string `json:"amount"`
				Decimals int    `json:"decimals"`
			}{Amount: "5000000", Decimals: 6},
		}},
		PostTokenBalances: []TokenBalanceEntry{{
			Mint:  USDTDevnetMint,
			Owner: wallet,
			UITokenAmount: struct {
				Amount   string `json:"amount"`
				Decimals int    `json:"decimals"`
			}{Amount: "15500000", Decimals: 6},
		}},
	}
	gotUSDT := ExtractWalletTransfersForTokens(usdtInTx, wallet, TrustedSPLTokens("devnet"))
	if len(gotUSDT) != 1 || gotUSDT[0].Asset != "USDT" || gotUSDT[0].TokenMint != USDTDevnetMint || gotUSDT[0].Direction != "incoming" || gotUSDT[0].AmountUnits != 10_500_000 {
		t.Fatalf("unexpected incoming USDT transfer: %+v", gotUSDT)
	}

	usdtOutTx := &ParsedTransaction{Slot: 404, BlockTime: &bt}
	usdtOutTx.Transaction.Signatures = []string{sig}
	usdtOutTx.Transaction.Message.AccountKeys = usdtInTx.Transaction.Message.AccountKeys
	usdtOutTx.Meta = &struct {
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
		Fee:               5000,
		PreBalances:       []uint64{500_000_000},
		PostBalances:      []uint64{499_995_000},
		PreTokenBalances:  usdtInTx.Meta.PostTokenBalances,
		PostTokenBalances: usdtInTx.Meta.PreTokenBalances,
	}
	gotUSDTOut := ExtractWalletTransfersForTokens(usdtOutTx, wallet, TrustedSPLTokens("devnet"))
	if len(gotUSDTOut) != 1 || gotUSDTOut[0].Asset != "USDT" || gotUSDTOut[0].Direction != "outgoing" || gotUSDTOut[0].AmountUnits != 10_500_000 {
		t.Fatalf("unexpected outgoing USDT transfer: %+v", gotUSDTOut)
	}
}
