package rates

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"btc-gateway/api/internal/redisclient"

	"github.com/gorilla/websocket"
)

const redisKeyMarketSnapshot = "rates:market:snapshot"

type AssetPrice struct {
	Symbol       string    `json:"symbol"`
	USD          float64   `json:"usd"`
	Change24hPct float64   `json:"change_24h_pct"`
	Source       string    `json:"source"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type MarketSnapshot struct {
	Status        string                `json:"status"`
	ActiveSource  string                `json:"active_source"`
	Connected     bool                  `json:"connected"`
	FailoverCount int64                 `json:"failover_count"`
	UpdatedAt     time.Time             `json:"updated_at"`
	Assets        map[string]AssetPrice `json:"assets"`
}

type ExchangeSource struct {
	Name  string
	WSURL string
	Kind  string // "binance_vision" | "coinbase" | "kraken"
}

func DefaultExchangeSources() []ExchangeSource {
	return []ExchangeSource{
		{
			Name:  "binance_vision",
			WSURL: "wss://data-stream.binance.vision/stream?streams=btcusdt@miniTicker/solusdt@miniTicker",
			Kind:  "binance_vision",
		},
		{
			Name:  "coinbase",
			WSURL: "wss://ws-feed.exchange.coinbase.com",
			Kind:  "coinbase",
		},
		{
			Name:  "kraken",
			WSURL: "wss://ws.kraken.com/v2",
			Kind:  "kraken",
		},
	}
}

type PriceFeed struct {
	mode        string
	redis       *redisclient.Client
	logger      *slog.Logger
	httpClient  *http.Client
	sources     []ExchangeSource
	readTimeout time.Duration
	pingEvery   time.Duration

	mu            sync.RWMutex
	snap          MarketSnapshot
	lastRedisSave time.Time
	dirty         bool
	subs          map[chan MarketSnapshot]struct{}
}

func NewPriceFeed(mode string, redis *redisclient.Client, logger *slog.Logger) *PriceFeed {
	normalized := strings.ToLower(strings.TrimSpace(mode))
	if normalized == "" {
		normalized = "live"
	}
	if logger == nil {
		logger = slog.Default()
	}
	now := time.Now().UTC()
	return &PriceFeed{
		mode:        normalized,
		redis:       redis,
		logger:      logger,
		httpClient:  &http.Client{Timeout: 8 * time.Second},
		sources:     DefaultExchangeSources(),
		readTimeout: 20 * time.Second,
		pingEvery:   15 * time.Second,
		subs:        make(map[chan MarketSnapshot]struct{}),
		snap: MarketSnapshot{
			Status:    "initializing",
			UpdatedAt: now,
			Assets: map[string]AssetPrice{
				"BTC":  {Symbol: "BTC", Source: "initializing"},
				"SOL":  {Symbol: "SOL", Source: "initializing"},
				"HYPE": {Symbol: "HYPE", Source: "initializing"},
				"USDC": {Symbol: "USDC", USD: 1.0, Source: "peg", UpdatedAt: now},
				"USDT": {Symbol: "USDT", USD: 1.0, Source: "peg", UpdatedAt: now},
			},
		},
	}
}

// SetSources overrides the exchange WebSocket failover list (used by tests or custom deployments).
func (p *PriceFeed) SetSources(sources []ExchangeSource) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(sources) > 0 {
		cp := make([]ExchangeSource, len(sources))
		copy(cp, sources)
		p.sources = cp
	}
}

// SetTimings overrides WebSocket read timeout and ping interval (useful for deterministic tests).
func (p *PriceFeed) SetTimings(readTimeout, pingEvery time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if readTimeout > 0 {
		p.readTimeout = readTimeout
	}
	if pingEvery > 0 {
		p.pingEvery = pingEvery
	}
}

// Snapshot returns a race-free deep copy of the latest pure-USD market snapshot.
func (p *PriceFeed) Snapshot() MarketSnapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return cloneSnapshot(p.snap)
}

func cloneSnapshot(in MarketSnapshot) MarketSnapshot {
	assets := make(map[string]AssetPrice, len(in.Assets))
	for k, v := range in.Assets {
		assets[k] = v
	}
	in.Assets = assets
	return in
}

// Subscribe registers a bounded channel that receives throttled MarketSnapshot updates (max 1Hz).
func (p *PriceFeed) Subscribe() (<-chan MarketSnapshot, func()) {
	ch := make(chan MarketSnapshot, 4)
	p.mu.Lock()
	p.subs[ch] = struct{}{}
	initial := cloneSnapshot(p.snap)
	p.mu.Unlock()

	select {
	case ch <- initial:
	default:
	}

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			p.mu.Lock()
			delete(p.subs, ch)
			close(ch)
			p.mu.Unlock()
		})
	}
	return ch, cancel
}

func (p *PriceFeed) Run(ctx context.Context) {
	if p.mode == "static" {
		p.mu.Lock()
		now := time.Now().UTC()
		p.snap.Status = "static"
		p.snap.ActiveSource = "static"
		p.snap.Connected = false
		p.snap.UpdatedAt = now
		p.snap.Assets["USDC"] = AssetPrice{
			Symbol:    "USDC",
			USD:       1.0,
			Source:    "peg",
			UpdatedAt: now,
		}
		p.snap.Assets["USDT"] = AssetPrice{
			Symbol:    "USDT",
			USD:       1.0,
			Source:    "peg",
			UpdatedAt: now,
		}
		p.mu.Unlock()
		p.broadcastNow()
		return
	}

	p.loadCachedSnapshot(ctx)

	go p.runBroadcaster(ctx)
	go p.seedInitialPrices(ctx)
	go p.runHyperliquidPricePoller(ctx)

	p.runWSFailoverLoop(ctx)
}

func (p *PriceFeed) loadCachedSnapshot(ctx context.Context) {
	if p.redis == nil {
		return
	}
	var cached MarketSnapshot
	if ok, err := p.redis.GetJSON(ctx, redisKeyMarketSnapshot, &cached); err == nil && ok && len(cached.Assets) > 0 {
		p.mu.Lock()
		for sym, ap := range cached.Assets {
			if isValidPositive(ap.USD) && p.snap.Assets[sym].USD == 0 {
				p.snap.Assets[sym] = AssetPrice{
					Symbol:       sym,
					USD:          ap.USD,
					Change24hPct: ap.Change24hPct,
					Source:       ap.Source,
					UpdatedAt:    ap.UpdatedAt,
				}
			}
		}
		if p.snap.Assets["BTC"].USD > 0 || p.snap.Assets["SOL"].USD > 0 {
			p.snap.Status = "seeded"
		}
		p.dirty = true
		p.mu.Unlock()
	}
}

func (p *PriceFeed) runBroadcaster(ctx context.Context) {
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.mu.Lock()
			if !p.dirty {
				p.mu.Unlock()
				continue
			}
			p.dirty = false
			snap := cloneSnapshot(p.snap)
			saveRedis := p.redis != nil && time.Since(p.lastRedisSave) >= 5*time.Second
			if saveRedis {
				p.lastRedisSave = time.Now()
			}
			p.mu.Unlock()

			p.fanout(snap)
			if saveRedis {
				cacheCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				_ = p.redis.SetJSON(cacheCtx, redisKeyMarketSnapshot, snap, 5*time.Minute)
				cancel()
			}
		}
	}
}

func (p *PriceFeed) broadcastNow() {
	p.mu.Lock()
	p.dirty = false
	snap := cloneSnapshot(p.snap)
	p.mu.Unlock()
	p.fanout(snap)
}

func (p *PriceFeed) fanout(snap MarketSnapshot) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for ch := range p.subs {
		select {
		case ch <- snap:
		default:
			// Drop oldest frame so SSE subscribers always observe fresh prices without blocking.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- snap:
			default:
			}
		}
	}
}

func (p *PriceFeed) seedInitialPrices(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(1500 * time.Millisecond):
	}
	p.mu.RLock()
	needSeed := p.snap.Assets["BTC"].USD == 0 || p.snap.Assets["SOL"].USD == 0
	p.mu.RUnlock()
	if !needSeed {
		return
	}

	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	// Fast one-shot Coinbase spot seed (only executes if WS hasn't delivered both ticks yet).
	for _, pair := range []struct {
		Symbol string
		URL    string
	}{
		{"BTC", "https://api.coinbase.com/v2/prices/BTC-USD/spot"},
		{"SOL", "https://api.coinbase.com/v2/prices/SOL-USD/spot"},
	} {
		p.mu.RLock()
		alreadySet := p.snap.Assets[pair.Symbol].USD > 0
		p.mu.RUnlock()
		if alreadySet {
			continue
		}
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, pair.URL, nil)
		if err != nil {
			continue
		}
		resp, err := p.httpClient.Do(req)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			continue
		}
		var spot struct {
			Data struct {
				Amount string `json:"amount"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &spot) != nil {
			continue
		}
		if price, err := strconv.ParseFloat(spot.Data.Amount, 64); err == nil && isValidPositive(price) {
			p.applyTick(pair.Symbol, price, 0, "coinbase_spot", false)
		}
	}
}

func (p *PriceFeed) runWSFailoverLoop(ctx context.Context) {
	idx := 0
	backoff := 1 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}
		p.mu.RLock()
		sources := append([]ExchangeSource(nil), p.sources...)
		p.mu.RUnlock()
		if len(sources) == 0 {
			return
		}
		src := sources[idx%len(sources)]
		connectedAt := time.Now()
		err := p.streamSource(ctx, src)
		if ctx.Err() != nil {
			return
		}

		// Reset backoff if the connection stayed alive for >= 30s.
		if time.Since(connectedAt) >= 30*time.Second {
			backoff = 1 * time.Second
		}

		nextIdx := (idx + 1) % len(sources)
		nextSrc := sources[nextIdx]
		p.mu.Lock()
		p.snap.Connected = false
		p.snap.FailoverCount++
		if p.snap.Assets["BTC"].USD > 0 || p.snap.Assets["SOL"].USD > 0 {
			p.snap.Status = "seeded"
		} else {
			p.snap.Status = "initializing"
		}
		p.snap.UpdatedAt = time.Now().UTC()
		p.dirty = true
		failoverCount := p.snap.FailoverCount
		p.mu.Unlock()

		errMsg := "connection closed"
		if err != nil {
			errMsg = err.Error()
		}
		p.logger.Warn("rates_ws_failover",
			slog.String("from_source", src.Name),
			slog.String("to_source", nextSrc.Name),
			slog.Int64("failover_count", failoverCount),
			slog.Duration("retry_in", backoff),
			slog.String("error", errMsg),
		)

		idx = nextIdx
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > 15*time.Second {
			backoff = 15 * time.Second
		}
	}
}

func (p *PriceFeed) streamSource(ctx context.Context, src ExchangeSource) error {
	dialer := websocket.Dialer{
		HandshakeTimeout: 10 * time.Second,
	}
	conn, _, err := dialer.DialContext(ctx, src.WSURL, nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	p.mu.RLock()
	readTimeout := p.readTimeout
	pingEvery := p.pingEvery
	p.mu.RUnlock()

	conn.SetReadLimit(64 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(readTimeout))
	})

	if subMsg := subscribePayloadFor(src.Kind); subMsg != nil {
		_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := conn.WriteJSON(subMsg); err != nil {
			return err
		}
	}

	p.mu.Lock()
	p.snap.ActiveSource = src.Name
	p.snap.Connected = true
	p.snap.Status = "live"
	p.snap.UpdatedAt = time.Now().UTC()
	p.dirty = true
	p.mu.Unlock()
	p.logger.Info("rates_ws_connected", slog.String("source", src.Name))
	p.broadcastNow()

	done := make(chan struct{})
	defer close(done)

	go func() {
		ticker := time.NewTicker(pingEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				_ = conn.Close()
				return
			case <-done:
				return
			case <-ticker.C:
				_ = conn.WriteControl(websocket.PingMessage, []byte("ping"), time.Now().Add(5*time.Second))
			}
		}
	}()

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(readTimeout))
		ticks := parseExchangeMessage(src.Kind, msg)
		for _, t := range ticks {
			p.applyTick(t.Symbol, t.USD, t.Change24hPct, src.Name, true)
		}
	}
}

func subscribePayloadFor(kind string) any {
	switch kind {
	case "coinbase":
		return map[string]any{
			"type":        "subscribe",
			"product_ids": []string{"BTC-USD", "SOL-USD"},
			"channels":    []string{"ticker"},
		}
	case "kraken":
		return map[string]any{
			"method": "subscribe",
			"params": map[string]any{
				"channel": "ticker",
				"symbol":  []string{"BTC/USD", "SOL/USD"},
			},
		}
	default:
		return nil
	}
}

type parsedTick struct {
	Symbol       string
	USD          float64
	Change24hPct float64
}

func parseExchangeMessage(kind string, raw []byte) []parsedTick {
	switch kind {
	case "binance_vision":
		if t, ok := parseBinanceMiniTicker(raw); ok {
			return []parsedTick{t}
		}
	case "coinbase":
		if t, ok := parseCoinbaseTicker(raw); ok {
			return []parsedTick{t}
		}
	case "kraken":
		return parseKrakenV2Ticker(raw)
	}
	return nil
}

func parseBinanceMiniTicker(raw []byte) (parsedTick, bool) {
	var envelope struct {
		Stream string `json:"stream"`
		Data   struct {
			Symbol string `json:"s"`
			Close  string `json:"c"`
			Open   string `json:"o"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return parsedTick{}, false
	}
	symRaw := strings.ToUpper(strings.TrimSpace(envelope.Data.Symbol))
	closeStr := envelope.Data.Close
	openStr := envelope.Data.Open
	// Also support direct non-combined stream payload.
	if symRaw == "" {
		var direct struct {
			Symbol string `json:"s"`
			Close  string `json:"c"`
			Open   string `json:"o"`
		}
		if json.Unmarshal(raw, &direct) != nil {
			return parsedTick{}, false
		}
		symRaw = strings.ToUpper(strings.TrimSpace(direct.Symbol))
		closeStr = direct.Close
		openStr = direct.Open
	}

	var sym string
	switch symRaw {
	case "BTCUSDT":
		sym = "BTC"
	case "SOLUSDT":
		sym = "SOL"
	default:
		return parsedTick{}, false
	}
	price, err := strconv.ParseFloat(closeStr, 64)
	if err != nil || !isValidPositive(price) {
		return parsedTick{}, false
	}
	var changePct float64
	if openPrice, err := strconv.ParseFloat(openStr, 64); err == nil && isValidPositive(openPrice) {
		changePct = ((price - openPrice) / openPrice) * 100.0
	}
	return parsedTick{
		Symbol:       sym,
		USD:          price,
		Change24hPct: math.Round(changePct*100) / 100,
	}, true
}

func parseCoinbaseTicker(raw []byte) (parsedTick, bool) {
	var msg struct {
		Type      string `json:"type"`
		ProductID string `json:"product_id"`
		Price     string `json:"price"`
		Open24h   string `json:"open_24h"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil || msg.Type != "ticker" {
		return parsedTick{}, false
	}
	var sym string
	switch strings.ToUpper(strings.TrimSpace(msg.ProductID)) {
	case "BTC-USD":
		sym = "BTC"
	case "SOL-USD":
		sym = "SOL"
	default:
		return parsedTick{}, false
	}
	price, err := strconv.ParseFloat(msg.Price, 64)
	if err != nil || !isValidPositive(price) {
		return parsedTick{}, false
	}
	var changePct float64
	if openPrice, err := strconv.ParseFloat(msg.Open24h, 64); err == nil && isValidPositive(openPrice) {
		changePct = ((price - openPrice) / openPrice) * 100.0
	}
	return parsedTick{
		Symbol:       sym,
		USD:          price,
		Change24hPct: math.Round(changePct*100) / 100,
	}, true
}

func parseKrakenV2Ticker(raw []byte) []parsedTick {
	var msg struct {
		Channel string `json:"channel"`
		Data    []struct {
			Symbol    string  `json:"symbol"`
			Last      float64 `json:"last"`
			ChangePct float64 `json:"change_pct"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &msg); err != nil || msg.Channel != "ticker" {
		return nil
	}
	out := make([]parsedTick, 0, len(msg.Data))
	for _, d := range msg.Data {
		var sym string
		switch strings.ToUpper(strings.TrimSpace(d.Symbol)) {
		case "BTC/USD", "XBT/USD":
			sym = "BTC"
		case "SOL/USD":
			sym = "SOL"
		default:
			continue
		}
		if !isValidPositive(d.Last) {
			continue
		}
		pct := d.ChangePct
		if math.IsNaN(pct) || math.IsInf(pct, 0) {
			pct = 0
		}
		out = append(out, parsedTick{
			Symbol:       sym,
			USD:          d.Last,
			Change24hPct: math.Round(pct*100) / 100,
		})
	}
	return out
}

func (p *PriceFeed) applyTick(symbol string, usd, changePct float64, source string, isLive bool) {
	if !isValidPositive(usd) {
		return
	}
	now := time.Now().UTC()
	p.mu.Lock()
	defer p.mu.Unlock()

	prev := p.snap.Assets[symbol]
	if changePct == 0 && prev.Change24hPct != 0 && !isLive {
		changePct = prev.Change24hPct
	}
	p.snap.Assets[symbol] = AssetPrice{
		Symbol:       symbol,
		USD:          usd,
		Change24hPct: changePct,
		Source:       source,
		UpdatedAt:    now,
	}
	p.snap.Assets["USDC"] = AssetPrice{
		Symbol:    "USDC",
		USD:       1.0,
		Source:    "peg",
		UpdatedAt: now,
	}
	p.snap.Assets["USDT"] = AssetPrice{
		Symbol:    "USDT",
		USD:       1.0,
		Source:    "peg",
		UpdatedAt: now,
	}
	if isLive {
		p.snap.Status = "live"
		p.snap.ActiveSource = source
		p.snap.Connected = true
	} else if p.snap.Status == "initializing" {
		p.snap.Status = "seeded"
	}
	p.snap.UpdatedAt = now
	p.dirty = true
}

func isValidPositive(v float64) bool {
	return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

// runHyperliquidPricePoller polls Hyperliquid's public info endpoint every 15s for live HYPE/USD price
// without affecting Bitcoin or Solana WebSocket feeds.
func (p *PriceFeed) runHyperliquidPricePoller(ctx context.Context) {
	p.fetchHyperliquidHYPE(ctx)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.fetchHyperliquidHYPE(ctx)
		}
	}
}

func (p *PriceFeed) fetchHyperliquidHYPE(ctx context.Context) {
	reqCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	// Primary: metaAndAssetCtxs returns both mark/mid price and 24h prevDayPx.
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, "https://api.hyperliquid.xyz/info", bytes.NewReader([]byte(`{"type":"metaAndAssetCtxs"}`)))
	if err == nil {
		req.Header.Set("Content-Type", "application/json")
		if resp, doErr := p.httpClient.Do(req); doErr == nil {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				var raw []json.RawMessage
				if json.Unmarshal(body, &raw) == nil && len(raw) >= 2 {
					var meta struct {
						Universe []struct {
							Name string `json:"name"`
						} `json:"universe"`
					}
					var ctxs []struct {
						MidPx     string `json:"midPx"`
						MarkPx    string `json:"markPx"`
						PrevDayPx string `json:"prevDayPx"`
					}
					if json.Unmarshal(raw[0], &meta) == nil && json.Unmarshal(raw[1], &ctxs) == nil {
						for i, u := range meta.Universe {
							if u.Name == "HYPE" && i < len(ctxs) {
								pxStr := ctxs[i].MidPx
								if pxStr == "" {
									pxStr = ctxs[i].MarkPx
								}
								px, pErr := strconv.ParseFloat(pxStr, 64)
								if pErr == nil && isValidPositive(px) {
									var chg float64
									if prev, prevErr := strconv.ParseFloat(ctxs[i].PrevDayPx, 64); prevErr == nil && isValidPositive(prev) {
										chg = ((px - prev) / prev) * 100
									}
									p.applyTick("HYPE", px, chg, "hyperliquid", true)
									return
								}
							}
						}
					}
				}
			}
		}
	}

	// Fallback: lightweight allMids call.
	req2, err := http.NewRequestWithContext(reqCtx, http.MethodPost, "https://api.hyperliquid.xyz/info", bytes.NewReader([]byte(`{"type":"allMids"}`)))
	if err != nil {
		return
	}
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := p.httpClient.Do(req2)
	if err != nil {
		return
	}
	body2, _ := io.ReadAll(io.LimitReader(resp2.Body, 512*1024))
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		return
	}
	var mids map[string]string
	if json.Unmarshal(body2, &mids) == nil {
		if px, pErr := strconv.ParseFloat(mids["HYPE"], 64); pErr == nil && isValidPositive(px) {
			p.applyTick("HYPE", px, 0, "hyperliquid", true)
		}
	}
}
