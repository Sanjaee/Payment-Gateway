package websocket

import (
	"testing"
)

func TestHubBroadcastFiltersByNetworkMerchantWalletAndInvoice(t *testing.T) {
	hub := NewHub("http://localhost:8080")

	subRegA := &clientSub{network: "regtest", merchantID: "m-a", walletID: "wallet-a", send: make(chan []byte, 4)}
	subRegB := &clientSub{network: "regtest", merchantID: "m-b", walletID: "wallet-b", send: make(chan []byte, 4)}
	subSigA := &clientSub{network: "signet", merchantID: "m-a", walletID: "wallet-a", send: make(chan []byte, 4)}
	sseInv := &sseSub{network: "regtest", invoiceID: "inv_123", ch: make(chan []byte, 4)}

	hub.mu.Lock()
	hub.clients[subRegA] = struct{}{}
	hub.clients[subRegB] = struct{}{}
	hub.clients[subSigA] = struct{}{}
	hub.sseSubs[sseInv] = struct{}{}
	hub.mu.Unlock()

	hub.Broadcast(EventEnvelope{
		Event:      "invoice.updated",
		Network:    "regtest",
		MerchantID: "m-a",
		WalletID:   "wallet-a",
		InvoiceID:  "inv_123",
		Data:       map[string]any{"status": "confirmed"},
	})

	if len(subRegA.send) != 1 {
		t.Fatalf("expected subRegA to receive 1 event, got %d", len(subRegA.send))
	}
	if len(subRegB.send) != 0 {
		t.Fatalf("expected subRegB to receive 0 events, got %d", len(subRegB.send))
	}
	if len(subSigA.send) != 0 {
		t.Fatalf("expected subSigA to receive 0 cross-network events, got %d", len(subSigA.send))
	}
	if len(sseInv.ch) != 1 {
		t.Fatalf("expected sseInv to receive 1 invoice event, got %d", len(sseInv.ch))
	}
}

func TestHubBroadcastMultiChainNetworkPairingAndIsolation(t *testing.T) {
	hub := NewHub("http://localhost:8080")

	subSignetA := &clientSub{network: "signet", merchantID: "m-a", walletID: "w-btc-a", send: make(chan []byte, 4)}
	subSignetB := &clientSub{network: "signet", merchantID: "m-b", walletID: "w-btc-b", send: make(chan []byte, 4)}
	subMainnetA := &clientSub{network: "mainnet", merchantID: "m-a", walletID: "w-btc-a", send: make(chan []byte, 4)}

	hub.mu.Lock()
	hub.clients[subSignetA] = struct{}{}
	hub.clients[subSignetB] = struct{}{}
	hub.clients[subMainnetA] = struct{}{}
	hub.mu.Unlock()

	// Devnet Solana event should reach signet merchant A only, never merchant B or mainnet.
	hub.Broadcast(EventEnvelope{
		Event:      "wallet.solana.balance_changed",
		Chain:      "solana",
		Network:    "devnet",
		MerchantID: "m-a",
		Data:       map[string]any{"asset": "SOL", "direction": "incoming"},
	})
	if len(subSignetA.send) != 1 {
		t.Fatalf("expected subSignetA to receive 1 devnet event, got %d", len(subSignetA.send))
	}
	if len(subSignetB.send) != 0 {
		t.Fatalf("expected subSignetB to receive 0 events for merchant A, got %d", len(subSignetB.send))
	}
	if len(subMainnetA.send) != 0 {
		t.Fatalf("expected subMainnetA to reject devnet event, got %d", len(subMainnetA.send))
	}

	// Mainnet-beta Solana event should reach mainnet merchant A only, never signet.
	hub.Broadcast(EventEnvelope{
		Event:      "wallet.solana.balance_changed",
		Chain:      "solana",
		Network:    "mainnet-beta",
		MerchantID: "m-a",
		Data:       map[string]any{"asset": "SOL", "direction": "incoming"},
	})
	if len(subMainnetA.send) != 1 {
		t.Fatalf("expected subMainnetA to receive 1 mainnet-beta event, got %d", len(subMainnetA.send))
	}
	if len(subSignetA.send) != 1 {
		t.Fatalf("expected subSignetA to reject mainnet-beta event (still 1), got %d", len(subSignetA.send))
	}
}
