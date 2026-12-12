package withdrawal

import (
	"bytes"
	"encoding/hex"
	"strings"
	"testing"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/repository"

	"github.com/btcsuite/btcd/btcutil/psbt"
	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
)

func TestSelectUTXOsAndBuildUnsignedPSBT(t *testing.T) {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i + 7)
	}
	master, err := hdkeychain.NewMaster(seed, &chaincfg.RegressionNetParams)
	if err != nil {
		t.Fatal(err)
	}

	// Derive BIP84 and BIP86 account xpubs for regtest
	p84, _ := master.Derive(hdkeychain.HardenedKeyStart + 84)
	c84, _ := p84.Derive(hdkeychain.HardenedKeyStart + 1)
	a84, _ := c84.Derive(hdkeychain.HardenedKeyStart + 0)
	tpub84, _ := a84.Neuter()
	d84, err := address.DeriveBIP84Address(tpub84.String(), "regtest", "external", 0)
	if err != nil {
		t.Fatal(err)
	}

	p86, _ := master.Derive(hdkeychain.HardenedKeyStart + 86)
	c86, _ := p86.Derive(hdkeychain.HardenedKeyStart + 1)
	a86, _ := c86.Derive(hdkeychain.HardenedKeyStart + 0)
	tpub86, _ := a86.Neuter()
	d86, err := address.DeriveBIP86Address(tpub86.String(), "regtest", "external", 0)
	if err != nil {
		t.Fatal(err)
	}

	change84, err := address.DeriveBIP84Address(tpub84.String(), "regtest", "internal", 0)
	if err != nil {
		t.Fatal(err)
	}

	utxos := []repository.SelectedUTXORef{
		{
			TxID:            "1111111111111111111111111111111111111111111111111111111111111111",
			Vout:            0,
			AmountSats:      50_000,
			Address:         d84.Address,
			Purpose:         "bip84",
			Chain:           "external",
			DerivationIndex: 0,
			ScriptPubKeyHex: hex.EncodeToString(d84.ScriptPubKey),
			PubKeyHex:       hex.EncodeToString(d84.CompressedPubKey),
			MasterFP:        "12345678",
		},
		{
			TxID:            "2222222222222222222222222222222222222222222222222222222222222222",
			Vout:            1,
			AmountSats:      40_000,
			Address:         d86.Address,
			Purpose:         "bip86",
			Chain:           "external",
			DerivationIndex: 0,
			ScriptPubKeyHex: hex.EncodeToString(d86.ScriptPubKey),
			PubKeyHex:       hex.EncodeToString(d86.CompressedPubKey),
			MasterFP:        "12345678",
		},
	}

	// Select both UTXOs to send 75,000 sats
	selected, sendAmt, feeSats, changeSats, err := SelectUTXOsAndComputeFees(utxos, 75_000, 2, "p2wpkh", false)
	if err != nil {
		t.Fatalf("SelectUTXOsAndComputeFees failed: %v", err)
	}
	if len(selected) != 2 || sendAmt != 75_000 || feeSats <= 0 || changeSats < DustThresholdSats {
		t.Fatalf("unexpected selection: len=%d send=%d fee=%d change=%d", len(selected), sendAmt, feeSats, changeSats)
	}

	b64, err := BuildUnsignedPSBTBase64("regtest", selected, d84.ScriptPubKey, sendAmt, change84.ScriptPubKey, changeSats)
	if err != nil {
		t.Fatalf("BuildUnsignedPSBTBase64 failed: %v", err)
	}

	pkt, err := psbt.NewFromRawBytes(strings.NewReader(b64), true)
	if err != nil {
		t.Fatalf("decode built PSBT failed: %v", err)
	}
	if len(pkt.Inputs) != 2 || len(pkt.Outputs) != 2 {
		t.Fatalf("expected 2 inputs and 2 outputs, got %d / %d", len(pkt.Inputs), len(pkt.Outputs))
	}
	if len(pkt.Inputs[0].Bip32Derivation) != 1 {
		t.Fatal("expected BIP32 derivation on P2WPKH input")
	}
	if len(pkt.Inputs[1].TaprootInternalKey) != 32 || len(pkt.Inputs[1].TaprootBip32Derivation) != 1 {
		t.Fatal("expected Taproot internal key and derivation on P2TR input")
	}

	// Insufficient funds check
	_, _, _, _, err = SelectUTXOsAndComputeFees(utxos, 200_000, 2, "p2wpkh", false)
	if err != ErrInsufficientFunds {
		t.Fatalf("expected ErrInsufficientFunds, got %v", err)
	}
}

func TestPlatformFeeCalculationAnd3OutputPSBT(t *testing.T) {
	if got := ComputePlatformFeeSats(100_000, 200, DustThresholdSats, true); got != 2_000 {
		t.Fatalf("expected 2000 sats (2%% of 100000), got %d", got)
	}
	if got := ComputePlatformFeeSats(10_000, 200, DustThresholdSats, true); got != 0 {
		t.Fatalf("expected 0 when fee (200) < dust floor (546), got %d", got)
	}
	if got := ComputePlatformFeeSats(100_000, 200, DustThresholdSats, false); got != 0 {
		t.Fatalf("expected 0 when platform fee disabled, got %d", got)
	}

	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i + 11)
	}
	master, err := hdkeychain.NewMaster(seed, &chaincfg.RegressionNetParams)
	if err != nil {
		t.Fatal(err)
	}
	p84, _ := master.Derive(hdkeychain.HardenedKeyStart + 84)
	c84, _ := p84.Derive(hdkeychain.HardenedKeyStart + 1)
	a84, _ := c84.Derive(hdkeychain.HardenedKeyStart + 0)
	tpub84, _ := a84.Neuter()

	dDest, _ := address.DeriveBIP84Address(tpub84.String(), "regtest", "external", 0)
	dTreasury, _ := address.DeriveBIP84Address(tpub84.String(), "regtest", "external", 1)
	dChange, _ := address.DeriveBIP84Address(tpub84.String(), "regtest", "internal", 0)

	utxos := []repository.SelectedUTXORef{
		{
			TxID:            "3333333333333333333333333333333333333333333333333333333333333333",
			Vout:            0,
			AmountSats:      200_000,
			Address:         dDest.Address,
			Purpose:         "bip84",
			Chain:           "external",
			DerivationIndex: 0,
			ScriptPubKeyHex: hex.EncodeToString(dDest.ScriptPubKey),
			PubKeyHex:       hex.EncodeToString(dDest.CompressedPubKey),
			MasterFP:        "aabbccdd",
		},
	}

	sel, sendAmt, minerFee, pfFee, chg, err := SelectUTXOsAndComputeFeesWithPlatformFee(
		utxos, 100_000, 2, "p2wpkh", false, 200, DustThresholdSats, true,
	)
	if err != nil {
		t.Fatalf("regular select failed: %v", err)
	}
	if sendAmt != 100_000 || pfFee != 2_000 || chg < DustThresholdSats || sendAmt+minerFee+pfFee+chg != 200_000 {
		t.Fatalf("conservation mismatch: send=%d miner=%d pf=%d chg=%d", sendAmt, minerFee, pfFee, chg)
	}

	b64, err := BuildUnsignedPSBTWithPlatformFeeBase64(
		"regtest", sel, dDest.ScriptPubKey, sendAmt, dTreasury.ScriptPubKey, pfFee, dChange.ScriptPubKey, chg,
	)
	if err != nil {
		t.Fatalf("BuildUnsignedPSBTWithPlatformFeeBase64 failed: %v", err)
	}
	pkt, err := psbt.NewFromRawBytes(strings.NewReader(b64), true)
	if err != nil {
		t.Fatalf("decode PSBT failed: %v", err)
	}
	if len(pkt.Outputs) != 3 {
		t.Fatalf("expected 3 PSBT outputs [dest, platformFee, change], got %d", len(pkt.Outputs))
	}
	if pkt.UnsignedTx.TxOut[0].Value != sendAmt || pkt.UnsignedTx.TxOut[1].Value != pfFee || pkt.UnsignedTx.TxOut[2].Value != chg {
		t.Fatalf("unexpected PSBT output values: %d, %d, %d",
			pkt.UnsignedTx.TxOut[0].Value, pkt.UnsignedTx.TxOut[1].Value, pkt.UnsignedTx.TxOut[2].Value)
	}

	// SendMax conservation with platform fee
	_, maxSend, maxMiner, maxPF, maxChg, err := SelectUTXOsAndComputeFeesWithPlatformFee(
		utxos, 0, 2, "p2wpkh", true, 200, DustThresholdSats, true,
	)
	if err != nil {
		t.Fatalf("sendMax select failed: %v", err)
	}
	if maxChg != 0 || maxPF < DustThresholdSats || maxSend+maxMiner+maxPF != 200_000 {
		t.Fatalf("sendMax conservation mismatch: send=%d miner=%d pf=%d chg=%d", maxSend, maxMiner, maxPF, maxChg)
	}
}

func TestVerifySignedTxInputsRejectsSubstitution(t *testing.T) {
	utxo1 := repository.SelectedUTXORef{
		TxID: "1111111111111111111111111111111111111111111111111111111111111111",
		Vout: 0,
	}
	utxo2 := repository.SelectedUTXORef{
		TxID: "2222222222222222222222222222222222222222222222222222222222222222",
		Vout: 1,
	}
	seed := make([]byte, 32)
	master, _ := hdkeychain.NewMaster(seed, &chaincfg.RegressionNetParams)
	tpub, _ := master.Neuter()
	d, _ := address.DeriveBIP84Address(tpub.String(), "regtest", "external", 0)
	u1 := utxo1
	u1.AmountSats = 50_000
	u1.Address = d.Address
	u1.Purpose = "bip84"
	u1.Chain = "external"
	u1.ScriptPubKeyHex = hex.EncodeToString(d.ScriptPubKey)
	u1.PubKeyHex = hex.EncodeToString(d.CompressedPubKey)

	b64, err := BuildUnsignedPSBTBase64("regtest", []repository.SelectedUTXORef{u1}, d.ScriptPubKey, 30_000, d.ScriptPubKey, 18_000)
	if err != nil {
		t.Fatalf("build psbt: %v", err)
	}
	pkt, err := psbt.NewFromRawBytes(strings.NewReader(b64), true)
	if err != nil {
		t.Fatalf("parse psbt: %v", err)
	}
	tx := pkt.UnsignedTx
	var rawBuf bytes.Buffer
	if err := tx.Serialize(&rawBuf); err != nil {
		t.Fatalf("serialize unsigned tx: %v", err)
	}
	wireNoWit, err := bitcoin.DecodeWireTxHex(hex.EncodeToString(rawBuf.Bytes()))
	if err != nil {
		t.Fatalf("decode unsigned wire tx: %v", err)
	}
	// Without witness -> rejected
	if err := VerifySignedTxInputs(wireNoWit, []repository.SelectedUTXORef{u1}); err == nil {
		t.Fatal("expected missing witness to be rejected")
	}

	tx.TxIn[0].Witness = [][]byte{{0x01}, {0x02}}
	rawBuf.Reset()
	if err := tx.Serialize(&rawBuf); err != nil {
		t.Fatalf("serialize witnessed tx: %v", err)
	}
	wireWit, err := bitcoin.DecodeWireTxHex(hex.EncodeToString(rawBuf.Bytes()))
	if err != nil {
		t.Fatalf("decode witnessed wire tx: %v", err)
	}
	// Exact match with witness -> accepted
	if err := VerifySignedTxInputs(wireWit, []repository.SelectedUTXORef{u1}); err != nil {
		t.Fatalf("expected matching witnessed input to pass, got %v", err)
	}
	// Substituted UTXO expectation -> rejected
	if err := VerifySignedTxInputs(wireWit, []repository.SelectedUTXORef{utxo2}); err == nil {
		t.Fatal("expected substituted TxIn to be rejected")
	}
}

func TestSafeBIP32BoundsAndWithdrawalHardening(t *testing.T) {
	if idx, err := address.SafeBIP32Index(0); err != nil || idx != 0 {
		t.Fatalf("expected index 0 to succeed, got %d, %v", idx, err)
	}
	if _, err := address.SafeBIP32Index(-1); err == nil {
		t.Fatal("expected negative BIP32 index to fail")
	}
	if _, err := address.SafeBIP32Index(address.MaxNonHardenedBIP32Index + 1); err == nil {
		t.Fatal("expected hardened boundary BIP32 index to fail")
	}
	if _, err := address.SafeUint32(-1); err == nil {
		t.Fatal("expected negative vout to fail")
	}

	// BuildUnsignedPSBTBase64 rejects negative derivation index or vout safely
	seed := make([]byte, 32)
	master, _ := hdkeychain.NewMaster(seed, &chaincfg.RegressionNetParams)
	tpub, _ := master.Neuter()
	d, _ := address.DeriveBIP84Address(tpub.String(), "regtest", "external", 0)
	badUTXO := repository.SelectedUTXORef{
		TxID:            "1111111111111111111111111111111111111111111111111111111111111111",
		Vout:            -1,
		AmountSats:      50_000,
		Purpose:         "bip84",
		Chain:           "external",
		DerivationIndex: 0,
		ScriptPubKeyHex: hex.EncodeToString(d.ScriptPubKey),
		PubKeyHex:       hex.EncodeToString(d.CompressedPubKey),
	}
	if _, err := BuildUnsignedPSBTBase64("regtest", []repository.SelectedUTXORef{badUTXO}, d.ScriptPubKey, 40_000, nil, 0); err == nil {
		t.Fatal("expected negative vout UTXO to be rejected")
	}

	badUTXO.Vout = 0
	badUTXO.DerivationIndex = address.MaxNonHardenedBIP32Index + 1
	if _, err := BuildUnsignedPSBTBase64("regtest", []repository.SelectedUTXORef{badUTXO}, d.ScriptPubKey, 40_000, nil, 0); err == nil {
		t.Fatal("expected overflow derivation index UTXO to be rejected")
	}

	if MaxPendingWithdrawalsPerWallet != 3 {
		t.Fatalf("expected MaxPendingWithdrawalsPerWallet=3, got %d", MaxPendingWithdrawalsPerWallet)
	}
	if PendingWithdrawalTTL.Minutes() != 15 {
		t.Fatalf("expected PendingWithdrawalTTL=15m, got %v", PendingWithdrawalTTL)
	}
	if got := MinWithdrawalSats(200, DustThresholdSats, true); got != 27_300 {
		t.Fatalf("expected MinWithdrawalSats(200, 546, true)=27300, got %d", got)
	}
	if got := ComputePlatformFeeSats(27_300, 200, DustThresholdSats, true); got != 546 {
		t.Fatalf("expected ComputePlatformFeeSats(27300, 200, 546, true)=546, got %d", got)
	}
	if got := MinWithdrawalSats(0, DustThresholdSats, false); got != DustThresholdSats {
		t.Fatalf("expected MinWithdrawalSats disabled=%d, got %d", DustThresholdSats, got)
	}
}
