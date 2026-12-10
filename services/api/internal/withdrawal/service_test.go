package withdrawal

import (
	"encoding/hex"
	"strings"
	"testing"

	"btc-gateway/api/internal/address"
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
