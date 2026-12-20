package rates

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestParseExchangeMessages(t *testing.T) {
	// Binance Vision combined miniTicker stream
	binanceMsg := []byte(`{"stream":"btcusdt@miniTicker","data":{"e":"24hrMiniTicker","s":"BTCUSDT","c":"95000.50","o":"90000.00"}}`)
	bt, ok := parseBinanceMiniTicker(binanceMsg)
	if !ok || bt.Symbol != "BTC" || bt.USD != 95000.50 {
		t.Fatalf("unexpected binance BTC tick: %+v ok=%v", bt, ok)
	}
	expectedPct := math.Round((((95000.50-90000.00)/90000.00)*100)*100) / 100
	if bt.Change24hPct != expectedPct {
		t.Fatalf("expected change %.2f, got %.2f", expectedPct, bt.Change24hPct)
	}

	binanceSol := []byte(`{"stream":"solusdt@miniTicker","data":{"s":"SOLUSDT","c":"185.25","o":"180.00"}}`)
	st, ok := parseBinanceMiniTicker(binanceSol)
	if !ok || st.Symbol != "SOL" || st.USD != 185.25 {
		t.Fatalf("unexpected binance SOL tick: %+v ok=%v", st, ok)
	}

	// Coinbase ticker
	cbMsg := []byte(`{"type":"ticker","product_id":"BTC-USD","price":"94123.45","open_24h":"92000.00"}`)
	cbt, ok := parseCoinbaseTicker(cbMsg)
	if !ok || cbt.Symbol != "BTC" || cbt.USD != 94123.45 || cbt.Change24hPct <= 0 {
		t.Fatalf("unexpected coinbase tick: %+v ok=%v", cbt, ok)
	}

	// Non-ticker Coinbase frame must be ignored
	if _, ok := parseCoinbaseTicker([]byte(`{"type":"subscriptions"}`)); ok {
		t.Fatal("expected coinbase subscriptions frame to be ignored")
	}

	// Kraken v2 ticker
	krMsg := []byte(`{"channel":"ticker","type":"update","data":[{"symbol":"SOL/USD","last":192.4,"change_pct":3.12}]}`)
	krt := parseKrakenV2Ticker(krMsg)
	if len(krt) != 1 || krt[0].Symbol != "SOL" || krt[0].USD != 192.4 || krt[0].Change24hPct != 3.12 {
		t.Fatalf("unexpected kraken ticks: %+v", krt)
	}

	// Invalid / zero / negative prices must be rejected
	if _, ok := parseBinanceMiniTicker([]byte(`{"data":{"s":"BTCUSDT","c":"0","o":"100"}}`)); ok {
		t.Fatal("expected zero price to be rejected")
	}
	if _, ok := parseCoinbaseTicker([]byte(`{"type":"ticker","product_id":"BTC-USD","price":"-5"}`)); ok {
		t.Fatal("expected negative price to be rejected")
	}
}

func TestPriceFeedFailoverAndSubscription(t *testing.T) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	// Primary mock server sends 1 BTC tick then abruptly closes to trigger failover.
	primarySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"stream":"btcusdt@miniTicker","data":{"s":"BTCUSDT","c":"95000.00","o":"94000.00"}}`))
		time.Sleep(150 * time.Millisecond)
	}))
	defer primarySrv.Close()

	// Backup mock server handles Coinbase subscribe and emits SOL + BTC ticks.
	backupSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_, _, err = conn.ReadMessage() // subscribe frame
		if err != nil {
			return
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"ticker","product_id":"SOL-USD","price":"190.50","open_24h":"185.00"}`))
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"ticker","product_id":"BTC-USD","price":"95120.00","open_24h":"94000.00"}`))
		time.Sleep(5 * time.Second)
	}))
	defer backupSrv.Close()

	primaryWS := "ws" + strings.TrimPrefix(primarySrv.URL, "http")
	backupWS := "ws" + strings.TrimPrefix(backupSrv.URL, "http")

	pf := NewPriceFeed("live", nil, nil)
	pf.SetSources([]ExchangeSource{
		{Name: "primary_binance", WSURL: primaryWS, Kind: "binance_vision"},
		{Name: "backup_coinbase", WSURL: backupWS, Kind: "coinbase"},
	})
	pf.SetTimings(3*time.Second, 2*time.Second)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sub, unsub := pf.Subscribe()
	defer unsub()

	go pf.Run(ctx)

	deadline := time.After(6 * time.Second)
	var latest MarketSnapshot
	for {
		select {
		case snap := <-sub:
			latest = snap
			if latest.FailoverCount >= 1 && latest.ActiveSource == "backup_coinbase" && latest.Assets["BTC"].USD == 95120 && latest.Assets["SOL"].USD == 190.50 {
				if latest.Assets["USDC"].USD != 1.0 {
					t.Fatalf("unexpected USDC price: %+v", latest.Assets["USDC"])
				}
				return
			}
		case <-deadline:
			t.Fatalf("timed out waiting for failover; latest snapshot: %+v", latest)
		}
	}
}
