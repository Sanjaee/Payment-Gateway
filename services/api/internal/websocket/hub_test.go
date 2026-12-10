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
