package observability

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(io.Discard, nil))
}

func TestHTTPMiddlewarePreservesFlusherHijackerUnwrap(t *testing.T) {
	logger := testLogger()

	var (
		hasFlusher  bool
		hasHijacker bool
		unwrapped   bool
	)

	mw := HTTPMiddleware(logger)
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, hasFlusher = w.(http.Flusher)
		_, hasHijacker = w.(http.Hijacker)
		if u, ok := w.(interface{ Unwrap() http.ResponseWriter }); ok && u.Unwrap() != nil {
			unwrapped = true
		}
		w.WriteHeader(http.StatusOK)
	}))

	srv := httptest.NewServer(handler)
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatalf("http get failed: %v", err)
	}
	_ = resp.Body.Close()

	if !hasFlusher {
		t.Fatal("expected wrapped ResponseWriter to implement http.Flusher")
	}
	if !hasHijacker {
		t.Fatal("expected wrapped ResponseWriter to implement http.Hijacker")
	}
	if !unwrapped {
		t.Fatal("expected wrapped ResponseWriter to implement Unwrap()")
	}
}

func TestHTTPMiddlewareAllowsWebSocketAndSSE(t *testing.T) {
	logger := testLogger()
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"ok":true}`))
	})
	mux.HandleFunc("/sse", func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "no flusher", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, "event: connected\ndata: {\"ok\":true}\n\n")
		fl.Flush()
	})

	srv := httptest.NewServer(HTTPMiddleware(logger)(mux))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial failed: %v (resp=%v)", err, resp)
	}
	defer conn.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("expected 101 Switching Protocols, got %d", resp.StatusCode)
	}
	_, msg, err := conn.ReadMessage()
	if err != nil || string(msg) != `{"ok":true}` {
		t.Fatalf("unexpected ws message %q err=%v", string(msg), err)
	}

	sseResp, err := http.Get(srv.URL + "/sse")
	if err != nil {
		t.Fatalf("sse get failed: %v", err)
	}
	defer sseResp.Body.Close()
	bodyBytes, _ := io.ReadAll(sseResp.Body)
	if !strings.Contains(string(bodyBytes), "event: connected") {
		t.Fatalf("unexpected sse body: %q", string(bodyBytes))
	}
}

func TestRedactSecretsAndRequestIDValidation(t *testing.T) {
	redacted := RedactSecrets("key=sk_live_abc1234567890 xprv9s21ZrQH143K2x")
	if strings.Contains(redacted, "abc1234567890") || strings.Contains(redacted, "9s21ZrQH143K2x") {
		t.Fatalf("expected secrets redacted, got %q", redacted)
	}
	if !requestIDRe.MatchString("req-123_abc.4") {
		t.Fatal("expected valid request ID to match")
	}
	if requestIDRe.MatchString("bad\nid\r\ninject") {
		t.Fatal("expected newline-injected request ID to be rejected")
	}
}
