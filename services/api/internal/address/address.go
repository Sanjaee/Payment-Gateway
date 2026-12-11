package address

import (
	"fmt"
	"math"
	"regexp"
	"strings"

	btcaddr "github.com/btcsuite/btcd/address/v2"
	"github.com/btcsuite/btcd/btcec/v2/schnorr"
	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/txscript/v2"
)

type DerivedAddress struct {
	Network          string
	Purpose          string // "bip84" | "bip86"
	Chain            string // "external" | "internal"
	Index            uint32
	Path             string
	Address          string
	ScriptPubKey     []byte
	CompressedPubKey []byte
	TaprootInternal  []byte
}

var (
	bip84DescriptorRegex = regexp.MustCompile(`^wpkh\(\[([0-9a-fA-F]{8})/84'/([01])'/(\d+)'\]([xt]pub[1-9A-HJ-NP-Za-km-z]+)/(0|1)/\*\)(?:#[0-9a-z]{8})?$`)
	bip86DescriptorRegex = regexp.MustCompile(`^tr\(\[([0-9a-fA-F]{8})/86'/([01])'/(\d+)'\]([xt]pub[1-9A-HJ-NP-Za-km-z]+)/(0|1)/\*\)(?:#[0-9a-z]{8})?$`)
)

const MaxNonHardenedBIP32Index = 0x7fffffff

// SafeBIP32Index validates and converts a non-hardened BIP32 derivation index into uint32.
func SafeBIP32Index(idx int) (uint32, error) {
	if idx < 0 || idx > MaxNonHardenedBIP32Index {
		return 0, fmt.Errorf("BIP32 derivation index %d out of range [0, %d]", idx, MaxNonHardenedBIP32Index)
	}
	return uint32(idx), nil
}

// SafeUint32 validates and converts a non-negative int into uint32 without integer overflow.
func SafeUint32(n int) (uint32, error) {
	if n < 0 || uint64(n) > math.MaxUint32 {
		return 0, fmt.Errorf("integer %d out of uint32 range", n)
	}
	return uint32(n), nil
}

func NetworkParams(network string) (*chaincfg.Params, uint32, error) {
	switch network {
	case "mainnet":
		return &chaincfg.MainNetParams, 0, nil
	case "signet":
		return &chaincfg.SigNetParams, 1, nil
	case "regtest":
		return &chaincfg.RegressionNetParams, 1, nil
	default:
		return nil, 0, fmt.Errorf("unsupported network: %s", network)
	}
}

// ValidateAccountDescriptor verifies a watch-only BIP84 or BIP86 descriptor and strictly rejects private keys.
func ValidateAccountDescriptor(purpose, descriptor, accountXpub, network, expectedChain string) error {
	params, expectedCoin, err := NetworkParams(network)
	if err != nil {
		return err
	}

	extKey, err := hdkeychain.NewKeyFromString(strings.TrimSpace(accountXpub))
	if err != nil {
		return fmt.Errorf("invalid account extended public key: %w", err)
	}
	if extKey.IsPrivate() {
		return fmt.Errorf("custody violation: private extended keys are forbidden")
	}
	if !extKey.IsForNet(params) {
		return fmt.Errorf("account xpub does not match network %s", network)
	}

	var re *regexp.Regexp
	switch purpose {
	case "bip84":
		re = bip84DescriptorRegex
	case "bip86":
		re = bip86DescriptorRegex
	default:
		return fmt.Errorf("unsupported purpose %q: must be bip84 or bip86", purpose)
	}

	matches := re.FindStringSubmatch(strings.TrimSpace(descriptor))
	if matches == nil {
		return fmt.Errorf("invalid %s descriptor format", purpose)
	}

	coinStr := matches[2]
	descXpub := matches[4]
	chainNum := matches[5]

	if (expectedCoin == 0 && coinStr != "0") || (expectedCoin == 1 && coinStr != "1") {
		return fmt.Errorf("descriptor coin type %s does not match network %s", coinStr, network)
	}
	if descXpub != strings.TrimSpace(accountXpub) {
		return fmt.Errorf("descriptor xpub mismatch with account_xpub")
	}
	if expectedChain == "external" && chainNum != "0" {
		return fmt.Errorf("external descriptor must use chain /0/*")
	}
	if expectedChain == "internal" && chainNum != "1" {
		return fmt.Errorf("internal descriptor must use chain /1/*")
	}
	return nil
}

// DeriveAddress derives a watch-only BIP84 (P2WPKH) or BIP86 (Taproot P2TR) address from an account xpub/tpub.
func DeriveAddress(purpose, accountXpub, network, chain string, index uint32) (DerivedAddress, error) {
	switch purpose {
	case "bip84":
		return DeriveBIP84Address(accountXpub, network, chain, index)
	case "bip86":
		return DeriveBIP86Address(accountXpub, network, chain, index)
	default:
		return DerivedAddress{}, fmt.Errorf("unsupported purpose %q", purpose)
	}
}

func deriveLeafPubKey(accountXpub, network, chain string, index uint32) (*chaincfg.Params, uint32, uint32, *hdkeychain.ExtendedKey, error) {
	params, coinType, err := NetworkParams(network)
	if err != nil {
		return nil, 0, 0, nil, err
	}

	var chainIndex uint32
	switch chain {
	case "external":
		chainIndex = 0
	case "internal":
		chainIndex = 1
	default:
		return nil, 0, 0, nil, fmt.Errorf("invalid chain %q", chain)
	}

	acctKey, err := hdkeychain.NewKeyFromString(strings.TrimSpace(accountXpub))
	if err != nil {
		return nil, 0, 0, nil, fmt.Errorf("parse account xpub: %w", err)
	}
	if acctKey.IsPrivate() {
		return nil, 0, 0, nil, fmt.Errorf("custody violation: private key refused")
	}
	if !acctKey.IsForNet(params) {
		return nil, 0, 0, nil, fmt.Errorf("xpub network mismatch for %s", network)
	}

	chainKey, err := acctKey.Derive(chainIndex)
	if err != nil {
		return nil, 0, 0, nil, fmt.Errorf("derive chain key: %w", err)
	}
	leafKey, err := chainKey.Derive(index)
	if err != nil {
		return nil, 0, 0, nil, fmt.Errorf("derive leaf key: %w", err)
	}
	return params, coinType, chainIndex, leafKey, nil
}

// DeriveBIP84Address derives a Native SegWit P2WPKH address and scriptPubKey from a watch-only account xpub/tpub.
func DeriveBIP84Address(accountXpub, network, chain string, index uint32) (DerivedAddress, error) {
	params, coinType, chainIndex, leafKey, err := deriveLeafPubKey(accountXpub, network, chain, index)
	if err != nil {
		return DerivedAddress{}, err
	}

	ecPub, err := leafKey.ECPubKey()
	if err != nil {
		return DerivedAddress{}, fmt.Errorf("extract ec pubkey: %w", err)
	}
	pubBytes := ecPub.SerializeCompressed()
	pkhAddr, err := leafKey.Address(params)
	if err != nil {
		return DerivedAddress{}, fmt.Errorf("compute pubkey hash: %w", err)
	}

	segwitAddr, err := btcaddr.NewAddressWitnessPubKeyHash(pkhAddr.Hash160()[:], params)
	if err != nil {
		return DerivedAddress{}, fmt.Errorf("encode p2wpkh address: %w", err)
	}
	scriptPubKey, err := txscript.PayToAddrScript(segwitAddr)
	if err != nil {
		return DerivedAddress{}, fmt.Errorf("build scriptPubKey: %w", err)
	}

	return DerivedAddress{
		Network:          network,
		Purpose:          "bip84",
		Chain:            chain,
		Index:            index,
		Path:             fmt.Sprintf("m/84'/%d'/0'/%d/%d", coinType, chainIndex, index),
		Address:          segwitAddr.EncodeAddress(),
		ScriptPubKey:     scriptPubKey,
		CompressedPubKey: pubBytes,
	}, nil
}

// DeriveBIP86Address derives a Taproot (P2TR, key-path no script) address from a watch-only BIP86 account xpub/tpub.
func DeriveBIP86Address(accountXpub, network, chain string, index uint32) (DerivedAddress, error) {
	params, coinType, chainIndex, leafKey, err := deriveLeafPubKey(accountXpub, network, chain, index)
	if err != nil {
		return DerivedAddress{}, err
	}

	internalPub, err := leafKey.ECPubKey()
	if err != nil {
		return DerivedAddress{}, fmt.Errorf("extract ec pubkey: %w", err)
	}
	internalXOnly := schnorr.SerializePubKey(internalPub)
	outputKey := txscript.ComputeTaprootKeyNoScript(internalPub)
	witnessProg := schnorr.SerializePubKey(outputKey)

	trAddr, err := btcaddr.NewAddressTaproot(witnessProg, params)
	if err != nil {
		return DerivedAddress{}, fmt.Errorf("encode p2tr address: %w", err)
	}
	scriptPubKey, err := txscript.PayToAddrScript(trAddr)
	if err != nil {
		return DerivedAddress{}, fmt.Errorf("build p2tr scriptPubKey: %w", err)
	}

	return DerivedAddress{
		Network:          network,
		Purpose:          "bip86",
		Chain:            chain,
		Index:            index,
		Path:             fmt.Sprintf("m/86'/%d'/0'/%d/%d", coinType, chainIndex, index),
		Address:          trAddr.EncodeAddress(),
		ScriptPubKey:     scriptPubKey,
		CompressedPubKey: internalPub.SerializeCompressed(),
		TaprootInternal:  internalXOnly,
	}, nil
}

func ValidateAddressForNetwork(addrStr, network string) error {
	params, _, err := NetworkParams(network)
	if err != nil {
		return err
	}
	addr, err := btcaddr.DecodeAddress(strings.TrimSpace(addrStr), params)
	if err != nil {
		return fmt.Errorf("invalid address for %s: %w", network, err)
	}
	if !addr.IsForNet(params) {
		return fmt.Errorf("address %s is not valid on %s", addrStr, network)
	}
	return nil
}

func ScriptPubKeyForAddress(addrStr, network string) ([]byte, string, error) {
	params, _, err := NetworkParams(network)
	if err != nil {
		return nil, "", err
	}
	addr, err := btcaddr.DecodeAddress(strings.TrimSpace(addrStr), params)
	if err != nil {
		return nil, "", fmt.Errorf("invalid address for %s: %w", network, err)
	}
	if !addr.IsForNet(params) {
		return nil, "", fmt.Errorf("address %s is not valid on %s", addrStr, network)
	}
	pkScript, err := txscript.PayToAddrScript(addr)
	if err != nil {
		return nil, "", err
	}
	addrType := "unknown"
	switch addr.(type) {
	case *btcaddr.AddressWitnessPubKeyHash:
		addrType = "p2wpkh"
	case *btcaddr.AddressTaproot:
		addrType = "p2tr"
	case *btcaddr.AddressScriptHash:
		addrType = "p2sh"
	case *btcaddr.AddressPubKeyHash:
		addrType = "p2pkh"
	case *btcaddr.AddressWitnessScriptHash:
		addrType = "p2wsh"
	}
	return pkScript, addrType, nil
}
