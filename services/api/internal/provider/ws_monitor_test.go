package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestWSMonitorConnectParseAndShutdown(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"block": map[string]any{"height": 880300, "id": "00000000ws"}})
		_ = conn.WriteJSON(map[string]any{"address-transactions": []any{map[string]any{"txid": "tx-ws-1"}}})
		time.Sleep(300 * time.Millisecond)
	}))
	defer wsSrv.Close()

	wsURL := "ws" + strings.TrimPrefix(wsSrv.URL, "http")
	ea, err := NewEsploraAdapter(ProviderEntryConfig{
		Name:         "mempool-ws-test",
		Kind:         "mempool",
		Network:      "mainnet",
		EndpointURL:  wsSrv.URL,
		WSURL:        wsURL,
		AllowPrivate: true,
		Priority:     60,
	})
	if err != nil {
		t.Fatalf("NewEsploraAdapter failed: %v", err)
	}
	mgr := NewManager(ManagerConfig{Network: "mainnet", Mode: "multi"}, []BitcoinProvider{ea})
	mon := NewWSMonitor(mgr, 16, 100, nil)
	// Loopback test server override only inside unit test.
	mon.dialer.NetDialContext = nil
	mon.SetAddresses([]string{"bc1qaddr1"})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		mon.Run(ctx)
	}()

	var gotReconnect, gotBlock, gotAddrTx bool
	deadline := time.After(2 * time.Second)
loop:
	for !(gotReconnect && gotBlock && gotAddrTx) {
		select {
		case evt := <-mon.Events():
			switch evt.Type {
			case "reconnect":
				gotReconnect = true
			case "block":
				if evt.BlockHeight == 880300 && evt.BlockHash == "00000000ws" {
					gotBlock = true
				}
			case "address_tx":
				gotAddrTx = true
			}
		case <-deadline:
			break loop
		}
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("WSMonitor did not shut down cleanly on context cancel")
	}

	if !gotReconnect || !gotBlock || !gotAddrTx {
		t.Fatalf("expected reconnect=%v block=%v address_tx=%v", gotReconnect, gotBlock, gotAddrTx)
	}
}
