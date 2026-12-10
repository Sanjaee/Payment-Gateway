package address

import (
	"encoding/hex"
	"testing"

	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
)

func TestPhantomCompatibleBIP84AndBIP86Vectors(t *testing.T) {
	// Official BIP39 seed for "abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon abandon about" (no passphrase)
	seed, err := hex.DecodeString("5eb00bbddcf069084889a8ab9155568165f5c453ccb85e70811aaed6f6da5fc19a5ac40b389cd370d086206dec8aa6c43daea6690f20ad3d8d48b2d2ce9e38e4")
	if err != nil {
		t.Fatal(err)
	}
	master, err := hdkeychain.NewMaster(seed, &chaincfg.MainNetParams)
	if err != nil {
		t.Fatal(err)
	}

	// BIP84: m/84'/0'/0'
	p84, _ := master.Derive(hdkeychain.HardenedKeyStart + 84)
	c84, _ := p84.Derive(hdkeychain.HardenedKeyStart + 0)
	a84, _ := c84.Derive(hdkeychain.HardenedKeyStart + 0)
	xpub84, _ := a84.Neuter()

	d84, err := DeriveBIP84Address(xpub84.String(), "mainnet", "external", 0)
	if err != nil {
		t.Fatalf("DeriveBIP84Address failed: %v", err)
	}
	if d84.Address != "bc1qcr8te4kr609gcawutmrza0j4xv80jy8z306fyu" {
		t.Fatalf("unexpected BIP84 address: %s", d84.Address)
	}

	// BIP86: m/86'/0'/0'
	p86, _ := master.Derive(hdkeychain.HardenedKeyStart + 86)
	c86, _ := p86.Derive(hdkeychain.HardenedKeyStart + 0)
	a86, _ := c86.Derive(hdkeychain.HardenedKeyStart + 0)
	xpub86, _ := a86.Neuter()

	d86, err := DeriveBIP86Address(xpub86.String(), "mainnet", "external", 0)
	if err != nil {
		t.Fatalf("DeriveBIP86Address failed: %v", err)
	}
	if d86.Address != "bc1p5cyxnuxmeuwuvkwfem96lqzszd02n6xdcjrs20cac6yqjjwudpxqkedrcr" {
		t.Fatalf("unexpected BIP86 address: %s", d86.Address)
	}
}

func TestRegtestDerivationAndCustodyGuards(t *testing.T) {
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	master, err := hdkeychain.NewMaster(seed, &chaincfg.RegressionNetParams)
	if err != nil {
		t.Fatalf("NewMaster failed: %v", err)
	}

	p84, _ := master.Derive(hdkeychain.HardenedKeyStart + 84)
	c84, _ := p84.Derive(hdkeychain.HardenedKeyStart + 1)
	a84, _ := c84.Derive(hdkeychain.HardenedKeyStart + 0)
	tpub84, _ := a84.Neuter()

	d84, err := DeriveBIP84Address(tpub84.String(), "regtest", "external", 0)
	if err != nil {
		t.Fatalf("regtest BIP84 derive failed: %v", err)
	}
	if err := ValidateAddressForNetwork(d84.Address, "regtest"); err != nil {
		t.Fatalf("regtest BIP84 address should validate: %v", err)
	}
	if err := ValidateAddressForNetwork(d84.Address, "mainnet"); err == nil {
		t.Fatal("regtest address must be rejected on mainnet")
	}

	d86, err := DeriveBIP86Address(tpub84.String(), "regtest", "external", 0)
	if err != nil {
		t.Fatalf("regtest BIP86 derive failed: %v", err)
	}
	if err := ValidateAddressForNetwork(d86.Address, "regtest"); err != nil {
		t.Fatalf("regtest BIP86 address should validate: %v", err)
	}

	// Reject private key (tprv)
	if err := ValidateAccountDescriptor("bip84", "wpkh([00000000/84'/1'/0']"+a84.String()+"/0/*)", a84.String(), "regtest", "external"); err == nil {
		t.Fatal("expected custody rejection for private extended key")
	}
}
