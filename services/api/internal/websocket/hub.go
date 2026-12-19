package websocket

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type EventEnvelope struct {
	Event      string         `json:"event"`
	Chain      string         `json:"chain,omitempty"`
	Network    string         `json:"network"`
	MerchantID string         `json:"merchant_id,omitempty"`
	WalletID   string         `json:"wallet_id,omitempty"`
	InvoiceID  string         `json:"invoice_id,omitempty"`
	Seq        int64          `json:"seq"`
	Timestamp  string         `json:"timestamp"`
	Data       map[string]any `json:"data"`
}

// merchantNetworkMatches pairs each Bitcoin network with its corresponding Solana cluster
// so merchant dashboard WebSockets receive both BTC and SOL/USDC events while keeping
// mainnet strictly isolated from test networks.
func merchantNetworkMatches(subNet, evtNet string) bool {
	if subNet == evtNet {
		return true
	}
	switch subNet {
	case "mainnet":
		return evtNet == "mainnet-beta"
	case "signet", "regtest":
		return evtNet == "devnet"
	case "mainnet-beta":
		return evtNet == "mainnet"
	case "devnet":
		return evtNet == "signet" || evtNet == "regtest"
	default:
		return false
	}
}

type clientSub struct {
	conn       *websocket.Conn
	merchantID string
	walletID   string
	invoiceID  string
	network    string
	send       chan []byte
}

type sseSub struct {
	invoiceID string
	network   string
	ch        chan []byte
}

type Hub struct {
	mu       sync.RWMutex
	clients  map[*clientSub]struct{}
	sseSubs  map[*sseSub]struct{}
	upgrader websocket.Upgrader
	seq      atomic.Int64
}

func NewHub(allowedOrigin string) *Hub {
	return &Hub{
		clients: make(map[*clientSub]struct{}),
		sseSubs: make(map[*sseSub]struct{}),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				origin := r.Header.Get("Origin")
				if allowedOrigin == "*" {
					return true
				}
				if allowedOrigin == "" {
					return false
				}
				return origin != "" && origin == allowedOrigin
			},
		},
	}
}

func (h *Hub) ServeMerchantWS(w http.ResponseWriter, r *http.Request, merchantID, walletID, network string) {
	if network == "" {
		network = "regtest"
	}
	conn, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	sub := &clientSub{
		conn:       conn,
		merchantID: merchantID,
		walletID:   walletID,
		network:    network,
		send:       make(chan []byte, 64),
	}

	h.mu.Lock()
	h.clients[sub] = struct{}{}
	h.mu.Unlock()

	go h.writePump(sub)
	go h.readPump(sub)
}

// ServeCheckoutSSE streams public invoice-scoped updates over Server-Sent Events (no merchant secrets).
func (h *Hub) ServeCheckoutSSE(w http.ResponseWriter, r *http.Request, invoiceID, network string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	sub := &sseSub{
		invoiceID: invoiceID,
		network:   network,
		ch:        make(chan []byte, 32),
	}
	h.mu.Lock()
	h.sseSubs[sub] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.sseSubs, sub)
		close(sub.ch)
		h.mu.Unlock()
	}()

	_, _ = fmt.Fprintf(w, "event: connected\ndata: {\"invoice_id\":%q}\n\n", invoiceID)
	flusher.Flush()

	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case payload := <-sub.ch:
			_, _ = fmt.Fprintf(w, "event: invoice.updated\ndata: %s\n\n", string(payload))
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": heartbeat\n\n")
			flusher.Flush()
		}
	}
}

func (h *Hub) Broadcast(evt EventEnvelope) {
	evt.Seq = h.seq.Add(1)
	if evt.Timestamp == "" {
		evt.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	payload, err := json.Marshal(evt)
	if err != nil {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()

	for sub := range h.clients {
		if !merchantNetworkMatches(sub.network, evt.Network) {
			continue
		}
		if evt.MerchantID != "" && sub.merchantID != "" && sub.merchantID != evt.MerchantID {
			continue
		}
		if evt.WalletID != "" && sub.walletID != "" && sub.walletID != evt.WalletID {
			continue
		}
		select {
		case sub.send <- payload:
		default:
		}
	}

	if evt.InvoiceID != "" {
		publicEvt := EventEnvelope{
			Event:     evt.Event,
			Chain:     evt.Chain,
			Network:   evt.Network,
			InvoiceID: evt.InvoiceID,
			Seq:       evt.Seq,
			Timestamp: evt.Timestamp,
			Data:      evt.Data,
		}
		publicPayload, pErr := json.Marshal(publicEvt)
		if pErr == nil {
			for sub := range h.sseSubs {
				if sub.network != evt.Network || sub.invoiceID != evt.InvoiceID {
					continue
				}
				select {
				case sub.ch <- publicPayload:
				default:
				}
			}
		}
	}
}

func (h *Hub) removeClient(sub *clientSub) {
	h.mu.Lock()
	if _, exists := h.clients[sub]; exists {
		delete(h.clients, sub)
		close(sub.send)
	}
	h.mu.Unlock()
	_ = sub.conn.Close()
}

func (h *Hub) readPump(sub *clientSub) {
	defer h.removeClient(sub)
	sub.conn.SetReadLimit(4096)
	_ = sub.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	sub.conn.SetPongHandler(func(string) error {
		return sub.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	})

	for {
		_, msg, err := sub.conn.ReadMessage()
		if err != nil {
			return
		}
		_ = sub.conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		var ping struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(msg, &ping) == nil && ping.Type == "ping" {
			select {
			case sub.send <- []byte(`{"type":"pong"}`):
			default:
			}
		}
	}
}

func (h *Hub) writePump(sub *clientSub) {
	ticker := time.NewTicker(25 * time.Second)
	defer func() {
		ticker.Stop()
		h.removeClient(sub)
	}()

	for {
		select {
		case msg, ok := <-sub.send:
			_ = sub.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if !ok {
				_ = sub.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := sub.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = sub.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := sub.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
