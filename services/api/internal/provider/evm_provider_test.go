package provider

import (
	"testing"

	"btc-gateway/api/internal/config"
)

func TestBuildHyperEVMManagerDisabled(t *testing.T) {
	mgr, err := BuildHyperEVMManagerFromConfig(config.Config{
		HypeProviderMode: "disabled",
		HypeNetwork:      "testnet",
	}, nil)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if mgr.Mode() != "disabled" || mgr.ChainID() != 998 {
		t.Fatalf("unexpected manager: mode=%s chainID=%d", mgr.Mode(), mgr.ChainID())
	}
}

func TestBuildHyperEVMManagerConfigured(t *testing.T) {
	mgr, err := BuildHyperEVMManagerFromConfig(config.Config{
		HypeProviderMode:  "multi",
		HypeNetwork:       "testnet",
		HypePrimaryRPCURL: "https://rpc.hyperliquid-testnet.xyz/evm",
		HypeBackupRPCURL:  "https://hyperliquid-testnet.drpc.org",
	}, nil)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	snap := mgr.Snapshot()
	if snap.TotalCount != 2 || snap.ChainID != 998 || snap.ActiveProvider != "hyperliquid-rpc" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
}
