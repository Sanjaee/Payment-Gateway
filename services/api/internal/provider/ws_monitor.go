package provider

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"btc-gateway/api/internal/security"

	"github.com/gorilla/websocket"
)

// WSMonitor maintains a single shared WebSocket connection per capable provider
// (never one connection per user) and emits lightweight events into a bounded channel
// for centralized worker processing and reconciliation.
type WSMonitor struct {
	manager    *Manager
	logger     *slog.Logger
	events     chan ProviderEvent
	maxAddrs   int
	mu         sync.RWMutex
	subscribed map[string]struct{}
	dialer     *websocket.Dialer
}

func NewWSMonitor(manager *Manager, queueSize, maxAddrs int, logger *slog.Logger) *WSMonitor {
	if queueSize <= 0 {
		queueSize = 512
	}
	if maxAddrs <= 0 {
		maxAddrs = 5000
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &WSMonitor{
		manager:    manager,
		logger:     logger,
		events:     make(chan ProviderEvent, queueSize),
		maxAddrs:   maxAddrs,
		subscribed: make(map[string]struct{}),
		dialer: &websocket.Dialer{
			HandshakeTimeout: 10 * time.Second,
			TLSClientConfig:  &tls.Config{MinVersion: tls.VersionTLS12},
			NetDialContext:   security.SafeDialContext(manager != nil && manager.Network() == "regtest"),
		},
	}
}

func (w *WSMonitor) Events() <-chan ProviderEvent {
	return w.events
}

func (w *WSMonitor) SetAddresses(addrs []string) {
	w.mu.Lock()
	next := make(map[string]struct{}, min(len(addrs), w.maxAddrs))
	for _, a := range addrs {
		if len(next) >= w.maxAddrs {
			break
		}
		if a != "" {
			next[a] = struct{}{}
		}
	}
	w.subscribed = next
	w.mu.Unlock()
}

func (w *WSMonitor) AddAddress(addr string) bool {
	if addr == "" {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, ok := w.subscribed[addr]; ok {
		return true
	}
	if len(w.subscribed) >= w.maxAddrs {
		return false
	}
	w.subscribed[addr] = struct{}{}
	return true
}

func (w *WSMonitor) snapshotAddresses() []string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := make([]string, 0, len(w.subscribed))
	for a := range w.subscribed {
		out = append(out, a)
	}
	return out
}

func (w *WSMonitor) emit(evt ProviderEvent) {
	select {
	case w.events <- evt:
	default:
		// Bounded backpressure: drop event safely; periodic reconciliation recovers missed state.
		w.logger.Warn("provider_ws_event_queue_full", slog.String("type", evt.Type), slog.String("provider", evt.ProviderName))
	}
}

func (w *WSMonitor) Run(ctx context.Context) {
	var adapters []*EsploraAdapter
	for _, p := range w.manager.Providers() {
		if ea, ok := p.(*EsploraAdapter); ok && ea.WSURL() != "" {
			adapters = append(adapters, ea)
		}
	}
	if len(adapters) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, ea := range adapters {
		wg.Add(1)
		go func(adapter *EsploraAdapter) {
			defer wg.Done()
			w.runSingleProvider(ctx, adapter)
		}(ea)
	}
	wg.Wait()
}

func (w *WSMonitor) runSingleProvider(ctx context.Context, adapter *EsploraAdapter) {
	attempt := 0
	for {
		if ctx.Err() != nil {
			adapter.SetWSConnected(false)
			w.refreshGlobalWS()
			return
		}

		headers := http.Header{}
		if adapter.apiKey != "" {
			headers.Set("Authorization", "Bearer "+adapter.apiKey)
		}

		conn, _, err := w.dialer.DialContext(ctx, adapter.WSURL(), headers)
		if err != nil {
			adapter.SetWSConnected(false)
			w.refreshGlobalWS()
			backoff := ExponentialBackoff(attempt, 2*time.Second, 60*time.Second)
			attempt++
			w.logger.Warn("provider_ws_dial_failed",
				slog.String("provider", adapter.Name()),
				slog.Duration("retry_in", backoff),
			)
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				continue
			}
		}

		attempt = 0
		adapter.SetWSConnected(true)
		w.refreshGlobalWS()
		w.logger.Info("provider_ws_connected", slog.String("provider", adapter.Name()))

		// Subscribe to new blocks + mempool stats over the single shared connection.
		_ = conn.WriteJSON(map[string]any{"action": "want", "data": []string{"blocks"}})

		// Track active addresses in bounded batches (Mempool.space accepts track-address).
		for _, addr := range w.snapshotAddresses() {
			if ctx.Err() != nil {
				break
			}
			_ = conn.WriteJSON(map[string]any{"track-address": addr})
		}

		// Trigger immediate reconciliation upon reconnect to catch any missed events.
		w.emit(ProviderEvent{
			Type:         "reconnect",
			ProviderName: adapter.Name(),
			ReceivedAt:   time.Now().UTC(),
		})

		_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		conn.SetPongHandler(func(string) error {
			return conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		})

		pingDone := make(chan struct{})
		go func() {
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-pingDone:
					return
				case <-ctx.Done():
					_ = conn.Close()
					return
				case <-t.C:
					_ = conn.WriteControl(websocket.PingMessage, []byte("ping"), time.Now().Add(5*time.Second))
				}
			}
		}()

		for {
			_, msg, err := conn.ReadMessage()
			if err != nil {
				break
			}
			_ = conn.SetReadDeadline(time.Now().Add(90 * time.Second))
			w.parseMessage(adapter.Name(), msg)
		}

		close(pingDone)
		_ = conn.Close()
		adapter.SetWSConnected(false)
		w.refreshGlobalWS()
		w.logger.Warn("provider_ws_disconnected", slog.String("provider", adapter.Name()))

		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (w *WSMonitor) refreshGlobalWS() {
	any := false
	for _, p := range w.manager.Providers() {
		if ea, ok := p.(*EsploraAdapter); ok && ea.IsWSConnected() {
			any = true
			break
		}
	}
	w.manager.SetWSConnected(any)
}

func (w *WSMonitor) parseMessage(providerName string, raw []byte) {
	var msg map[string]json.RawMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return
	}
	if blkRaw, ok := msg["block"]; ok && len(blkRaw) > 2 {
		var blk struct {
			Height int64  `json:"height"`
			ID     string `json:"id"`
		}
		if json.Unmarshal(blkRaw, &blk) == nil && blk.Height > 0 {
			w.emit(ProviderEvent{
				Type:         "block",
				ProviderName: providerName,
				BlockHeight:  blk.Height,
				BlockHash:    blk.ID,
				ReceivedAt:   time.Now().UTC(),
			})
		}
	}
	if addrTxRaw, ok := msg["address-transactions"]; ok && len(addrTxRaw) > 2 {
		w.emit(ProviderEvent{
			Type:         "address_tx",
			ProviderName: providerName,
			ReceivedAt:   time.Now().UTC(),
		})
	}
	if mpTxRaw, ok := msg["multi-address-transactions"]; ok && len(mpTxRaw) > 2 {
		w.emit(ProviderEvent{
			Type:         "address_tx",
			ProviderName: providerName,
			ReceivedAt:   time.Now().UTC(),
		})
	}
}
