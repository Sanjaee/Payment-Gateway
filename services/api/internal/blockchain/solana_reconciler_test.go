package blockchain

import (
	"testing"
	"time"

	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/solana"

	"github.com/google/uuid"
)

func TestSolanaReconcilerTriggerBounded(t *testing.T) {
	r := NewSolanaReconciler(SolanaReconcilerConfig{Network: "devnet", WorkerCount: 2}, nil, nil, nil)
	for i := 0; i < 50; i++ {
		r.Trigger("slot")
	}
	if len(r.triggerCh) == 0 || len(r.triggerCh) > 8 {
		t.Fatalf("expected bounded solana trigger queue (1..8), got %d", len(r.triggerCh))
	}
}

func makeParsedTxWithKeys(blockTime int64, keys ...string) *solana.ParsedTransaction {
	tx := &solana.ParsedTransaction{}
	bt := blockTime
	tx.BlockTime = &bt
	for _, k := range keys {
		tx.Transaction.Message.AccountKeys = append(tx.Transaction.Message.AccountKeys, struct {
			Pubkey   string `json:"pubkey"`
			Signer   bool   `json:"signer"`
			Writable bool   `json:"writable"`
		}{Pubkey: k})
	}
	return tx
}

func TestMatchSolanaTxToInvoice(t *testing.T) {
	now := time.Unix(1766643241, 0).UTC() // 2026-12-25 06:14:01Z
	invA := repository.PaymentInvoiceRecord{
		ID:                  uuid.New(),
		PublicID:            "inv_sol_a",
		Asset:               "SOL",
		ReceivingAddress:    "9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV",
		ReferencePubkey:     "RefAAA1111111111111111111111111111111111111",
		BaselineSlot:        535000000,
		BaselineSignature:   "BaseSig111",
		ExpectedAmountUnits: 405_186_386,
		CreatedAt:           now,
		ExpiresAt:           now.Add(30 * time.Minute),
	}
	invB := repository.PaymentInvoiceRecord{
		ID:                  uuid.New(),
		PublicID:            "inv_sol_b",
		Asset:               "SOL",
		ReceivingAddress:    "9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV",
		ReferencePubkey:     "RefBBB2222222222222222222222222222222222222",
		BaselineSlot:        535000000,
		BaselineSignature:   "BaseSig111",
		ExpectedAmountUnits: 405_500_000,
		CreatedAt:           now,
		ExpiresAt:           now.Add(30 * time.Minute),
	}
	active := []repository.PaymentInvoiceRecord{invA, invB}

	// 1. Historical tx with slot <= baselineSlot MUST be rejected.
	if ok, _ := matchSolanaTxToInvoice(
		invA, active,
		solana.SignatureInfo{Signature: "OldSig", Slot: 534837436},
		makeParsedTxWithKeys(now.Add(10*time.Second).Unix(), invA.ReceivingAddress, invA.ReferencePubkey),
		invA.ExpectedAmountUnits, nil,
	); ok {
		t.Fatal("expected historical slot <= baselineSlot to be rejected")
	}

	// 2. When BaselineSlot == 0, historical blockTime < createdAt MUST be rejected.
	invNoSlot := invA
	invNoSlot.BaselineSlot = 0
	if ok, _ := matchSolanaTxToInvoice(
		invNoSlot, active,
		solana.SignatureInfo{Signature: "OldTimeSig", Slot: 535000100},
		makeParsedTxWithKeys(now.Add(-6*24*time.Hour).Unix(), invA.ReceivingAddress, invA.ReferencePubkey),
		invA.ExpectedAmountUnits, nil,
	); ok {
		t.Fatal("expected historical blockTime < createdAt (no baseline slot) to be rejected")
	}

	// 3. Baseline signature itself MUST be rejected.
	if ok, _ := matchSolanaTxToInvoice(
		invA, active,
		solana.SignatureInfo{Signature: "BaseSig111", Slot: 535000100},
		makeParsedTxWithKeys(now.Add(10*time.Second).Unix(), invA.ReceivingAddress),
		invA.ExpectedAmountUnits, nil,
	); ok {
		t.Fatal("expected baseline signature to be rejected")
	}

	// 4. Unrelated 10 SOL deposit without matching reference_pubkey MUST be rejected for 0.405 SOL invoice.
	if ok, _ := matchSolanaTxToInvoice(
		invA, active,
		solana.SignatureInfo{Signature: "FaucetSig", Slot: 535000200},
		makeParsedTxWithKeys(now.Add(20*time.Second).Unix(), invA.ReceivingAddress),
		9_999_990_000, []int64{9_999_990_000},
	); ok {
		t.Fatal("expected unrelated 10 SOL deposit to be rejected")
	}

	// 5. Solana Pay tx with matching reference_pubkey MUST be accepted even if overpaid/underpaid.
	if ok, units := matchSolanaTxToInvoice(
		invA, active,
		solana.SignatureInfo{Signature: "RefPayOver", Slot: 535000200},
		makeParsedTxWithKeys(now.Add(20*time.Second).Unix(), invA.ReceivingAddress, invA.ReferencePubkey),
		9_999_990_000, nil,
	); !ok || units != 9_999_990_000 {
		t.Fatalf("expected matching reference_pubkey tx (overpaid) to be accepted, got ok=%v units=%d", ok, units)
	}
	if ok, units := matchSolanaTxToInvoice(
		invA, active,
		solana.SignatureInfo{Signature: "RefPayUnder", Slot: 535000200},
		makeParsedTxWithKeys(now.Add(20*time.Second).Unix(), invA.ReceivingAddress, invA.ReferencePubkey),
		100_000, nil,
	); !ok || units != 100_000 {
		t.Fatalf("expected matching reference_pubkey tx (underpaid) to be accepted, got ok=%v units=%d", ok, units)
	}

	// 6. Solana Pay tx containing Invoice B's reference_pubkey MUST be rejected for Invoice A.
	if ok, _ := matchSolanaTxToInvoice(
		invA, active,
		solana.SignatureInfo{Signature: "OtherRefSig", Slot: 535000200},
		makeParsedTxWithKeys(now.Add(20*time.Second).Unix(), invA.ReceivingAddress, invB.ReferencePubkey),
		invA.ExpectedAmountUnits, nil,
	); ok {
		t.Fatal("expected tx referencing Invoice B to be rejected for Invoice A")
	}

	// 7. Manual copy-paste exact amount after baseline_slot MUST be accepted.
	if ok, units := matchSolanaTxToInvoice(
		invA, active,
		solana.SignatureInfo{Signature: "ExactSig", Slot: 535000200},
		makeParsedTxWithKeys(now.Add(20*time.Second).Unix(), invA.ReceivingAddress),
		invA.ExpectedAmountUnits, []int64{invA.ExpectedAmountUnits},
	); !ok || units != invA.ExpectedAmountUnits {
		t.Fatalf("expected manual exact amount tx to be accepted, got ok=%v units=%d", ok, units)
	}

	// 8. Multi-instruction tx (payment + 2% platform fee to same treasury/merchant address):
	// MUST match exact instruction amount and credit ONLY the invoice amount (not fee+amount).
	invReal := repository.PaymentInvoiceRecord{
		ID:                  uuid.New(),
		PublicID:            "inv_sol_real",
		Asset:               "SOL",
		ReceivingAddress:    "9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV",
		ReferencePubkey:     "RefREAL111111111111111111111111111111111111",
		BaselineSlot:        536861017,
		BaselineSignature:   "56HAQBr",
		ExpectedAmountUnits: 405_383_493,
		CreatedAt:           now,
		ExpiresAt:           now.Add(30 * time.Minute),
	}
	if ok, units := matchSolanaTxToInvoice(
		invReal, []repository.PaymentInvoiceRecord{invReal},
		solana.SignatureInfo{Signature: "cacqwss7", Slot: 536861098},
		makeParsedTxWithKeys(now.Add(546*time.Second).Unix(), invReal.ReceivingAddress),
		413_491_162, []int64{405_383_493, 8_107_669},
	); !ok || units != 405_383_493 {
		t.Fatalf("expected multi-instruction exact match (405383493), got ok=%v units=%d", ok, units)
	}

	// 9. Small upward rounding (+0.1%) accepted when no other invoice has exact match;
	// rejected when another active invoice matches that exact amount.
	smallRound := invA.ExpectedAmountUnits + (invA.ExpectedAmountUnits / 1000)
	if ok, units := matchSolanaTxToInvoice(
		invA, active,
		solana.SignatureInfo{Signature: "RoundSig", Slot: 535000200},
		makeParsedTxWithKeys(now.Add(20*time.Second).Unix(), invA.ReceivingAddress),
		smallRound, nil,
	); !ok || units != smallRound {
		t.Fatalf("expected small rounding tx without exact collision to be accepted, got ok=%v units=%d", ok, units)
	}
	if ok, _ := matchSolanaTxToInvoice(
		invA, active,
		solana.SignatureInfo{Signature: "ExactBSig", Slot: 535000200},
		makeParsedTxWithKeys(now.Add(20*time.Second).Unix(), invA.ReceivingAddress),
		invB.ExpectedAmountUnits, nil,
	); ok {
		t.Fatal("expected tx matching Invoice B exact amount to be rejected for Invoice A")
	}
}
