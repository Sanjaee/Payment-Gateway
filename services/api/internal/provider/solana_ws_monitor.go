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

type wsConnectable interface {
	SolanaProvider
	SetWSConnected(bool)
	IsWSConnected() bool
}

// SolanaWSMonitor maintains a single shared WebSocket per Solana provider (never 1 per user),
// subscribing to slot updates & relevant addresses with bounded backpressure and SSRF protection.
type SolanaWSMonitor struct {
	manager    *SolanaManager
	logger     *slog.Logger
	events     chan ProviderEvent
	maxAddrs   int
	mu         sync.RWMutex
	subscribed map[string]struct{}
	subNotify  chan struct{}
	dialer     *websocket.Dialer
}

func NewSolanaWSMonitor(manager *SolanaManager, queueSize, maxAddrs int, logger *slog.Logger) *SolanaWSMonitor {
	if queueSize <= 0 {
		queueSize = 512
	}
	if maxAddrs <= 0 {
		maxAddrs = 5000
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &SolanaWSMonitor{
		manager:    manager,
		logger:     logger,
		events:     make(chan ProviderEvent, queueSize),
		maxAddrs:   maxAddrs,
		subscribed: make(map[string]struct{}),
		subNotify:  make(chan struct{}, 1),
		dialer: &websocket.Dialer{
			HandshakeTimeout: 10 * time.Second,
			TLSClientConfig:  &tls.Config{MinVersion: tls.VersionTLS12},
			NetDialContext:   security.SafeDialContext(false),
		},
	}
}

func (w *SolanaWSMonitor) Events() <-chan ProviderEvent { return w.events }

func (w *SolanaWSMonitor) SetAddresses(addrs []string) {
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
	select {
	case w.subNotify <- struct{}{}:
	default:
	}
}

func (w *SolanaWSMonitor) snapshotAddresses() []string {
	w.mu.RLock()
	defer w.mu.RUnlock()
	out := make([]string, 0, len(w.subscribed))
	for a := range w.subscribed {
		out = append(out, a)
	}
	return out
}

func (w *SolanaWSMonitor) emit(evt ProviderEvent) {
	select {
	case w.events <- evt:
	default:
		w.logger.Warn("solana_ws_event_queue_full", slog.String("type", evt.Type), slog.String("provider", evt.ProviderName))
	}
}

func (w *SolanaWSMonitor) Run(ctx context.Context) {
	if w.manager == nil {
		return
	}
	var targets []wsConnectable
	for _, p := range w.manager.Providers() {
		if wc, ok := p.(wsConnectable); ok && wc.WSURL() != "" {
			targets = append(targets, wc)
		}
	}
	if len(targets) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, t := range targets {
		wg.Add(1)
		go func(prov wsConnectable) {
			defer wg.Done()
			w.runSingle(ctx, prov)
		}(t)
	}
	wg.Wait()
}

func (w *SolanaWSMonitor) runSingle(ctx context.Context, prov wsConnectable) {
	attempt := 0
	for {
		if ctx.Err() != nil {
			prov.SetWSConnected(false)
			w.refreshGlobalWS()
			return
		}
		conn, _, err := w.dialer.DialContext(ctx, prov.WSURL(), http.Header{})
		if err != nil {
			prov.SetWSConnected(false)
			w.refreshGlobalWS()
			backoff := ExponentialBackoff(attempt, 2*time.Second, 60*time.Second)
			attempt++
			w.logger.Warn("solana_ws_dial_failed", slog.String("provider", prov.Name()), slog.Duration("retry_in", backoff))
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
				continue
			}
		}

		attempt = 0
		prov.SetWSConnected(true)
		w.refreshGlobalWS()
		w.logger.Info("solana_ws_connected", slog.String("provider", prov.Name()))

		var writeMu sync.Mutex
		sentAddrs := make(map[string]struct{})
		writeMu.Lock()
		_ = conn.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "slotSubscribe"})
		reqID := 2
		for _, addr := range w.snapshotAddresses() {
			if ctx.Err() != nil {
				break
			}
			if _, ok := sentAddrs[addr]; ok {
				continue
			}
			_ = conn.WriteJSON(map[string]any{
				"jsonrpc": "2.0",
				"id":      reqID,
				"method":  "logsSubscribe",
				"params": []any{
					map[string]any{"mentions": []string{addr}},
					map[string]any{"commitment": "confirmed"},
				},
			})
			sentAddrs[addr] = struct{}{}
			reqID++
		}
		writeMu.Unlock()

		w.emit(ProviderEvent{Type: "reconnect", ProviderName: prov.Name(), ReceivedAt: time.Now().UTC()})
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
				case <-w.subNotify:
					writeMu.Lock()
					for _, addr := range w.snapshotAddresses() {
						if _, ok := sentAddrs[addr]; ok {
							continue
						}
						_ = conn.WriteJSON(map[string]any{
							"jsonrpc": "2.0",
							"id":      reqID,
							"method":  "logsSubscribe",
							"params": []any{
								map[string]any{"mentions": []string{addr}},
								map[string]any{"commitment": "confirmed"},
							},
						})
						sentAddrs[addr] = struct{}{}
						reqID++
					}
					writeMu.Unlock()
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
			w.parseMessage(prov.Name(), msg)
		}

		close(pingDone)
		_ = conn.Close()
		prov.SetWSConnected(false)
		w.refreshGlobalWS()
		w.logger.Warn("solana_ws_disconnected", slog.String("provider", prov.Name()))
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (w *SolanaWSMonitor) refreshGlobalWS() {
	any := false
	for _, p := range w.manager.Providers() {
		if wc, ok := p.(wsConnectable); ok && wc.IsWSConnected() {
			any = true
			break
		}
	}
	w.manager.SetWSConnected(any)
}

func (w *SolanaWSMonitor) parseMessage(providerName string, raw []byte) {
	var msg struct {
		Method string `json:"method"`
		Params struct {
			Result struct {
				Context struct {
					Slot uint64 `json:"slot"`
				} `json:"context"`
				Value struct {
					Slot      uint64 `json:"slot"`
					Signature string `json:"signature"`
				} `json:"value"`
			} `json:"result"`
		} `json:"params"`
	}
	if json.Unmarshal(raw, &msg) != nil {
		return
	}
	switch msg.Method {
	case "slotNotification":
		w.emit(ProviderEvent{
			Type:         "slot",
			ProviderName: providerName,
			BlockHeight:  int64(msg.Params.Result.Value.Slot),
			ReceivedAt:   time.Now().UTC(),
		})
	case "logsNotification":
		w.emit(ProviderEvent{
			Type:         "address_tx",
			ProviderName: providerName,
			TxID:         msg.Params.Result.Value.Signature,
			BlockHeight:  int64(msg.Params.Result.Context.Slot),
			ReceivedAt:   time.Now().UTC(),
		})
	}
}
