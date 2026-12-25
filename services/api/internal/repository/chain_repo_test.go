package repository

import "testing"

func TestBuildSolanaPayURI(t *testing.T) {
	addr := "9Cr8111111111111111111111111111111111111eSeV"
	usdcMint := "EPjFWdd5AufqSSqeM2qN1xzybapC8G4wEGGkZwyTDt1v"

	solURI := BuildSolanaPayURI(addr, "SOL", "1.500000000", "")
	wantSOL := "solana:" + addr + "?amount=1.500000000"
	if solURI != wantSOL {
		t.Fatalf("SOL URI mismatch: got %q want %q", solURI, wantSOL)
	}

	usdcURI := BuildSolanaPayURI(addr, "USDC", "25.000000", usdcMint)
	wantUSDC := "solana:" + addr + "?amount=25.000000&spl-token=" + usdcMint
	if usdcURI != wantUSDC {
		t.Fatalf("USDC URI mismatch: got %q want %q", usdcURI, wantUSDC)
	}

	usdtMint := "Es9vMFrzaCERmJfrF4H2FYD4KCoNkY11McCe8BenwNYB"
	usdtURI := BuildSolanaPayURI(addr, "USDT", "10.000000", usdtMint)
	wantUSDT := "solana:" + addr + "?amount=10.000000&spl-token=" + usdtMint
	if usdtURI != wantUSDT {
		t.Fatalf("USDT URI mismatch: got %q want %q", usdtURI, wantUSDT)
	}

	ref := "Ref1111111111111111111111111111111111111111"
	refURI := BuildSolanaPayURI(addr, "SOL", "0.250000000", "", ref)
	wantRef := "solana:" + addr + "?amount=0.250000000&reference=" + ref
	if refURI != wantRef {
		t.Fatalf("SOL ref URI mismatch: got %q want %q", refURI, wantRef)
	}

	if got := BuildSolanaPayURI("", "SOL", "1.0", ""); got != "" {
		t.Fatalf("expected empty URI for empty address, got %q", got)
	}
}
