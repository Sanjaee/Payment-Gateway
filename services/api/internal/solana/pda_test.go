package solana

import "testing"

func TestDeriveAssociatedTokenAddress(t *testing.T) {
	owner := "9Cr8imaw1Nb8s9KEzNTbhonPwhAVjdcVEJtaCTWqeSeV"

	ownerBytes, err := DecodeBase58(owner)
	if err != nil {
		t.Fatalf("decode owner: %v", err)
	}
	tokenProgBytes, err := DecodeBase58(TokenProgramID)
	if err != nil {
		t.Fatalf("decode token program: %v", err)
	}
	usdcMainBytes, err := DecodeBase58(USDCMainnetMint)
	if err != nil {
		t.Fatalf("decode usdc mainnet: %v", err)
	}
	usdtMainBytes, err := DecodeBase58(USDTMainnetMint)
	if err != nil {
		t.Fatalf("decode usdt mainnet: %v", err)
	}

	usdcATA, usdcBump, err := FindProgramAddress([][]byte{ownerBytes, tokenProgBytes, usdcMainBytes}, AssocTokenProgID)
	if err != nil {
		t.Fatalf("derive USDC ATA failed: %v", err)
	}
	if usdcATA != "91EFbqup68gPi1g2vgVmNUTDTXrd1tq2XhvQoGBarfjJ" || usdcBump != 254 {
		t.Fatalf("USDC ATA mismatch: got (%s, bump=%d), want (91EFbqup68gPi1g2vgVmNUTDTXrd1tq2XhvQoGBarfjJ, 254)", usdcATA, usdcBump)
	}

	usdtATA, usdtBump, err := FindProgramAddress([][]byte{ownerBytes, tokenProgBytes, usdtMainBytes}, AssocTokenProgID)
	if err != nil {
		t.Fatalf("derive USDT ATA failed: %v", err)
	}
	if usdtATA != "CnJHcHcWZvRKJXEvcji5BwifhVkvwZJVEc6BN1F7CTyH" || usdtBump != 254 {
		t.Fatalf("USDT ATA mismatch: got (%s, bump=%d), want (CnJHcHcWZvRKJXEvcji5BwifhVkvwZJVEc6BN1F7CTyH, 254)", usdtATA, usdtBump)
	}

	if usdcATA == usdtATA {
		t.Fatal("USDC and USDT ATAs must be distinct")
	}

	usdcDevATA, err := DeriveAssociatedTokenAddress(owner, USDCDevnetMint)
	if err != nil {
		t.Fatalf("derive devnet USDC ATA: %v", err)
	}
	if usdcDevATA == usdcATA {
		t.Fatal("devnet and mainnet USDC ATAs must differ")
	}
	usdtDevATA, err := DeriveAssociatedTokenAddress(owner, USDTDevnetMint)
	if err != nil {
		t.Fatalf("derive devnet USDT ATA: %v", err)
	}
	if usdtDevATA == usdtATA || usdtDevATA == usdcDevATA {
		t.Fatal("devnet USDT ATA must differ from mainnet USDT and devnet USDC ATAs")
	}
}
