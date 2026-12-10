//go:build integration

package blockchain

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"btc-gateway/api/internal/address"
	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/webhook"

	"github.com/btcsuite/btcd/btcec/v2/schnorr"
	"github.com/btcsuite/btcd/btcutil/v2/hdkeychain"
	"github.com/btcsuite/btcd/chaincfg/v2"
	"github.com/btcsuite/btcd/txscript/v2"
	"github.com/btcsuite/btcd/wire/v2"
	"github.com/btcsuite/btcd/chainhash/v2"
	"github.com/jackc/pgx/v5/pgxpool"
)

type apiTestClient struct {
	baseURL string
	http    *http.Client
	csrf    string
}

func (c *apiTestClient) doJSON(t *testing.T, method, path string, body any, headers map[string]string) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.baseURL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" && (method == "POST" || method == "PUT" || method == "PATCH" || method == "DELETE") {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, path, err)
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, respBytes
}

func TestEndToEndRegtestPaymentGateway(t *testing.T) {
	baseURL := os.Getenv("TEST_API_BASE_URL")
	if baseURL == "" {
		baseURL = "http://localhost:3000"
	}
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://btcgateway:regtest-pg-pass@localhost:5432/btcgateway_regtest?sslmode=disable"
	}
	rpcURL := os.Getenv("TEST_BITCOIN_RPC_URL")
	if rpcURL == "" {
		rpcURL = "http://127.0.0.1:18443"
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("pg connect: %v", err)
	}
	defer pool.Close()

	repo := repository.New(pool)
	rpc := bitcoin.NewRPCClient(rpcURL, "btcwallet", "regtest-local-dev-pass")
	minerAddr, err := rpc.EnsureRegtestMinerWallet(ctx, "regtest_miner")
	if err != nil {
		t.Fatalf("EnsureRegtestMinerWallet: %v", err)
	}

	// Start local webhook receiver reachable from Docker containers via host.docker.internal
	ln, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("listen webhook receiver: %v", err)
	}
	defer ln.Close()
	whPort := ln.Addr().(*net.TCPAddr).Port

	var whMu sync.Mutex
	var whEvents []string
	var whSecret string
	whServer := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			sig := r.Header.Get(webhook.SignatureHeader)
			whMu.Lock()
			sec := whSecret
			whMu.Unlock()
			if sec != "" && !webhook.VerifySignatureHeader(sec, sig, raw, time.Now().UTC(), 5*time.Minute) {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			var evt struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal(raw, &evt)
			whMu.Lock()
			whEvents = append(whEvents, evt.Type)
			whMu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}),
	}
	go func() { _ = whServer.Serve(ln) }()
	defer whServer.Close()

	jar, _ := cookiejar.New(nil)
	client := &apiTestClient{
		baseURL: baseURL,
		http:    &http.Client{Jar: jar, Timeout: 20 * time.Second},
	}

	// 1. Google Regtest OAuth Login + CSRF enforcement
	uniqueEmail := fmt.Sprintf("integration-%d@regtest.local", time.Now().UnixNano())
	status, raw := client.doJSON(t, "POST", "/api/v1/auth/google/regtest-login", map[string]string{
		"email":     uniqueEmail,
		"full_name": "Integration Merchant",
	}, nil)
	if status != 200 {
		t.Fatalf("regtest login status=%d body=%s", status, string(raw))
	}
	var loginResp struct {
		CSRFToken string `json:"csrf_token"`
		HasWallet bool   `json:"has_wallet"`
	}
	_ = json.Unmarshal(raw, &loginResp)
	if loginResp.CSRFToken == "" || loginResp.HasWallet {
		t.Fatalf("unexpected login response: %+v", loginResp)
	}

	// Verify CSRF rejects mutation without X-CSRF-Token
	status, _ = client.doJSON(t, "POST", "/api/v1/wallets/register", map[string]any{}, nil)
	if status != 403 {
		t.Fatalf("expected 403 csrf_invalid, got %d", status)
	}
	client.csrf = loginResp.CSRFToken

	// 2. Generate fresh HD master seed locally in test harness & register BIP84 + BIP86 xpubs ONLY
	seed := make([]byte, 32)
	_, _ = rand.Read(seed)
	master, err := hdkeychain.NewMaster(seed, &chaincfg.RegressionNetParams)
	if err != nil {
		t.Fatal(err)
	}
	fpBytes := make([]byte, 4)
	fp := master.ParentFingerprint()
	_ = fp
	// Derive BIP84 m/84'/1'/0' and BIP86 m/86'/1'/0'
	p84, _ := master.Derive(hdkeychain.HardenedKeyStart + 84)
	c84, _ := p84.Derive(hdkeychain.HardenedKeyStart + 1)
	a84, _ := c84.Derive(hdkeychain.HardenedKeyStart + 0)
	tpub84, _ := a84.Neuter()

	p86, _ := master.Derive(hdkeychain.HardenedKeyStart + 86)
	c86, _ := p86.Derive(hdkeychain.HardenedKeyStart + 1)
	a86, _ := c86.Derive(hdkeychain.HardenedKeyStart + 0)
	tpub86, _ := a86.Neuter()
	_ = fpBytes

	// Custody check: reject private extended key (tprv)
	status, _ = client.doJSON(t, "POST", "/api/v1/wallets/register", map[string]any{
		"label":               "Bad Custody Wallet",
		"master_fingerprint":  "11223344",
		"mnemonic_word_count": 12,
		"accounts": []map[string]any{
			{
				"purpose":             "bip84",
				"account_index":       0,
				"derivation_path":     "m/84'/1'/0'",
				"account_xpub":        a84.String(),
				"external_descriptor": "wpkh([11223344/84'/1'/0']" + a84.String() + "/0/*)",
				"internal_descriptor": "wpkh([11223344/84'/1'/0']" + a84.String() + "/1/*)",
			},
		},
	}, nil)
	if status != 400 {
		t.Fatalf("expected 400 custody rejection for tprv, got %d", status)
	}

	// Valid public-only registration
	status, raw = client.doJSON(t, "POST", "/api/v1/wallets/register", map[string]any{
		"label":               "Gateway Regtest Wallet",
		"master_fingerprint":  "aabbccdd",
		"mnemonic_word_count": 12,
		"accounts": []map[string]any{
			{
				"purpose":             "bip84",
				"account_index":       0,
				"derivation_path":     "m/84'/1'/0'",
				"account_xpub":        tpub84.String(),
				"external_descriptor": "wpkh([aabbccdd/84'/1'/0']" + tpub84.String() + "/0/*)",
				"internal_descriptor": "wpkh([aabbccdd/84'/1'/0']" + tpub84.String() + "/1/*)",
			},
			{
				"purpose":             "bip86",
				"account_index":       0,
				"derivation_path":     "m/86'/1'/0'",
				"account_xpub":        tpub86.String(),
				"external_descriptor": "tr([aabbccdd/86'/1'/0']" + tpub86.String() + "/0/*)",
				"internal_descriptor": "tr([aabbccdd/86'/1'/0']" + tpub86.String() + "/1/*)",
			},
		},
	}, nil)
	if status != 201 {
		t.Fatalf("wallet register failed status=%d body=%s", status, string(raw))
	}

	// 3. Configure Webhook Endpoint & capture secret
	status, raw = client.doJSON(t, "POST", "/api/v1/webhooks/endpoints", map[string]any{
		"url":         fmt.Sprintf("http://host.docker.internal:%d/webhook", whPort),
		"description": "Integration test webhook receiver",
	}, nil)
	if status != 201 {
		t.Fatalf("webhook create failed status=%d body=%s", status, string(raw))
	}
	var whResp struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(raw, &whResp)
	whMu.Lock()
	whSecret = whResp.Secret
	whMu.Unlock()

	// 4. Create Live API Key & test IP Allowlist (fail-closed)
	status, raw = client.doJSON(t, "POST", "/api/v1/api-keys", map[string]any{
		"name":        "Live Integration Key",
		"environment": "live",
		"permissions": []string{"invoices:create", "invoices:read", "transactions:read", "balance:read"},
	}, nil)
	if status != 201 {
		t.Fatalf("create api key failed: %d %s", status, string(raw))
	}
	var keyResp struct {
		APIKey struct {
			PublicKey string `json:"public_key"`
		} `json:"api_key"`
		SecretKey string `json:"secret_key"`
	}
	_ = json.Unmarshal(raw, &keyResp)
	apiHeaders := map[string]string{
		"X-API-Key":       keyResp.APIKey.PublicKey,
		"X-API-Secret":    keyResp.SecretKey,
		"Idempotency-Key": "idem-order-10001",
	}

	// Add non-matching IP CIDR to live allowlist and verify 403 fail-closed
	status, raw = client.doJSON(t, "POST", "/api/v1/ip-allowlists", map[string]any{
		"environment": "live",
		"cidr":        "203.0.113.0/24",
		"label":       "Remote only",
	}, nil)
	if status != 201 {
		t.Fatalf("create ip allowlist failed: %d %s", status, string(raw))
	}
	var allowEntry struct {
		Entry struct {
			ID string `json:"id"`
		} `json:"entry"`
	}
	_ = json.Unmarshal(raw, &allowEntry)

	status, _ = client.doJSON(t, "GET", "/v1/balance", nil, apiHeaders)
	if status != 403 {
		t.Fatalf("expected 403 ip_not_allowed, got %d", status)
	}

	// Remove blocking allowlist entry so API calls proceed (or allow 172.16.0.0/12 + 192.168.0.0/16 + 127.0.0.1/32)
	status, _ = client.doJSON(t, "DELETE", "/api/v1/ip-allowlists/"+allowEntry.Entry.ID, nil, nil)
	if status != 200 {
		t.Fatalf("delete ip allowlist failed: %d", status)
	}

	// 5. POST /v1/invoices with Idempotency-Key & test replay + conflict
	invReq := map[string]any{
		"external_id": "ORDER-10001",
		"amount":      "0.0005",
		"description": "Integration BTC Invoice",
	}
	status, raw = client.doJSON(t, "POST", "/v1/invoices", invReq, apiHeaders)
	if status != 201 {
		t.Fatalf("POST /v1/invoices failed: %d %s", status, string(raw))
	}
	var invCreated struct {
		ID           string `json:"id"`
		BTCAddress   string `json:"btc_address"`
		BTCAmount    string `json:"btc_amount"`
		RequiredSats int64  `json:"required_sats"`
	}
	_ = json.Unmarshal(raw, &invCreated)
	if invCreated.ID == "" || !strings.HasPrefix(invCreated.BTCAddress, "bcrt1q") || invCreated.RequiredSats <= 0 {
		t.Fatalf("unexpected created invoice: %+v", invCreated)
	}

	// Replay identical payload -> same invoice ID
	status, rawReplay := client.doJSON(t, "POST", "/v1/invoices", invReq, apiHeaders)
	if status != 201 {
		t.Fatalf("idempotent replay failed: %d", status)
	}
	var invReplay struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rawReplay, &invReplay)
	if invReplay.ID != invCreated.ID {
		t.Fatalf("idempotency mismatch: %s vs %s", invReplay.ID, invCreated.ID)
	}

	// Replay with different payload -> 409 Conflict
	status, _ = client.doJSON(t, "POST", "/v1/invoices", map[string]any{
		"external_id": "ORDER-10002",
		"amount":      "0.001",
	}, apiHeaders)
	if status != 409 {
		t.Fatalf("expected 409 idempotency_conflict, got %d", status)
	}

	// 6. Send exact BTC payment in Regtest (0-conf mempool first -> detected, then mine 1 block -> confirmed)
	status, _ = client.doJSON(t, "POST", "/api/v1/regtest/faucet", map[string]any{
		"address":     invCreated.BTCAddress,
		"amount_btc":  invCreated.BTCAmount,
		"mine_blocks": 0,
	}, nil)
	if status != 200 {
		t.Fatalf("faucet 0-conf failed: %d", status)
	}

	status, rawInv := client.doJSON(t, "GET", "/v1/invoices/"+invCreated.ID, nil, apiHeaders)
	if status != 200 {
		t.Fatalf("get invoice failed: %d", status)
	}
	var invState struct {
		Status string `json:"status"`
	}
	_ = json.Unmarshal(rawInv, &invState)
	if invState.Status != "detected" {
		t.Fatalf("expected 0-conf status 'detected', got %q", invState.Status)
	}

	// Mine 1 block & verify confirmed
	status, mineRaw := client.doJSON(t, "POST", "/api/v1/regtest/mine", map[string]any{"blocks": 1}, nil)
	if status != 200 {
		t.Fatalf("mine 1 block failed: %d", status)
	}
	var mineResp struct {
		BlockHashes []string `json:"block_hashes"`
	}
	_ = json.Unmarshal(mineRaw, &mineResp)

	status, rawInv = client.doJSON(t, "GET", "/v1/invoices/"+invCreated.ID, nil, apiHeaders)
	_ = json.Unmarshal(rawInv, &invState)
	if invState.Status != "confirmed" {
		t.Fatalf("expected confirmed after 1 block, got %q", invState.Status)
	}

	// Verify idempotent SyncToTip does not duplicate ledger_entries
	scanner := NewScanner("regtest", rpc, repo, "tcp://127.0.0.1:28332", "tcp://127.0.0.1:28333", 0, nil)
	if err := scanner.SyncToTip(ctx); err != nil {
		t.Fatalf("idempotent SyncToTip failed: %v", err)
	}
	var ledgerCount int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM ledger_entries WHERE reference_id = $1 AND entry_type = 'invoice_payment_confirmed'`, invCreated.ID).Scan(&ledgerCount)
	if ledgerCount != 1 {
		t.Fatalf("expected exactly 1 ledger entry for confirmed invoice, got %d", ledgerCount)
	}

	// 7. Reorg test: invalidate mined block, verify reorg rollback & reorg_reversal ledger entry, then reconsider & re-confirm
	if len(mineResp.BlockHashes) == 1 {
		orphanHash := mineResp.BlockHashes[0]
		if err := rpc.InvalidateBlock(ctx, orphanHash); err != nil {
			t.Fatalf("InvalidateBlock: %v", err)
		}
		_, _ = rpc.GenerateToAddress(ctx, 2, minerAddr)
		if err := scanner.SyncToTip(ctx); err != nil {
			t.Fatalf("reorg SyncToTip: %v", err)
		}
		var reversalCount int
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM ledger_entries WHERE reference_id = $1 AND entry_type = 'reorg_reversal'`, invCreated.ID).Scan(&reversalCount)
		if reversalCount != 1 {
			t.Fatalf("expected 1 reorg_reversal ledger entry, got %d", reversalCount)
		}

		_ = rpc.ReconsiderBlock(ctx, orphanHash)
		_, _ = rpc.GenerateToAddress(ctx, 1, minerAddr)
		_ = scanner.SyncToTip(ctx)
	}

	// 8. Fund both BIP84 (index 0) and BIP86 (index 0) and test non-custodial PSBT withdrawal!
	addr84, _ := address.DeriveBIP84Address(tpub84.String(), "regtest", "external", 0)
	addr86, _ := address.DeriveBIP86Address(tpub86.String(), "regtest", "external", 0)
	client.doJSON(t, "POST", "/api/v1/regtest/faucet", map[string]any{"address": addr84.Address, "amount_btc": "0.02", "mine_blocks": 1}, nil)
	client.doJSON(t, "POST", "/api/v1/regtest/faucet", map[string]any{"address": addr86.Address, "amount_btc": "0.02", "mine_blocks": 1}, nil)

	// Cross-network rejection check (mainnet bc1q address must fail on regtest)
	status, _ = client.doJSON(t, "POST", "/api/v1/withdrawals/prepare", map[string]any{
		"destination_address": "bc1qcr8te4kr609gcawutmrza0j4xv80jy8z306fyu",
		"amount_sats":         50000,
		"fee_rate_sat_vb":     2,
	}, nil)
	if status != 400 {
		t.Fatalf("expected 400 cross-network rejection, got %d", status)
	}

	// Prepare non-custodial withdrawal to minerAddr
	status, raw = client.doJSON(t, "POST", "/api/v1/withdrawals/prepare", map[string]any{
		"destination_address": minerAddr,
		"amount_sats":         100000,
		"fee_rate_sat_vb":     2,
	}, nil)
	if status != 201 {
		t.Fatalf("prepare withdrawal failed: %d %s", status, string(raw))
	}
	var wdPrep struct {
		Withdrawal repository.WithdrawalRecord `json:"withdrawal"`
	}
	_ = json.Unmarshal(raw, &wdPrep)

	// Sign the returned unsigned transaction inputs locally in Go test harness (verifying both P2WPKH & P2TR)
	signedHex := signRegtestWithdrawalLocally(t, wdPrep.Withdrawal, a84, a86)

	status, raw = client.doJSON(t, "POST", "/api/v1/withdrawals/"+wdPrep.Withdrawal.PublicID+"/broadcast", map[string]any{
		"signed_tx_hex": signedHex,
	}, nil)
	if status != 200 {
		t.Fatalf("broadcast withdrawal failed: %d %s", status, string(raw))
	}

	// Mine 1 block & confirm withdrawal
	client.doJSON(t, "POST", "/api/v1/regtest/mine", map[string]any{"blocks": 1}, nil)
	status, raw = client.doJSON(t, "GET", "/api/v1/withdrawals", nil, nil)
	if status != 200 {
		t.Fatalf("list withdrawals failed: %d", status)
	}
	if !strings.Contains(string(raw), `"confirmed"`) {
		t.Fatalf("expected confirmed withdrawal in list: %s", string(raw))
	}

	// Wait briefly for listener webhook worker to deliver verified HMAC events
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		whMu.Lock()
		n := len(whEvents)
		whMu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	whMu.Lock()
	deliveredCount := len(whEvents)
	whMu.Unlock()
	if deliveredCount == 0 {
		t.Fatalf("expected HMAC-verified webhook deliveries to local receiver, got 0")
	}
}

func signRegtestWithdrawalLocally(t *testing.T, wd repository.WithdrawalRecord, acct84, acct86 *hdkeychain.ExtendedKey) string {
	t.Helper()
	msgTx := wire.NewMsgTx(2)
	prevOuts := make(map[wire.OutPoint]*wire.TxOut)

	for _, u := range wd.SelectedUTXOs {
		h, err := chainhash.NewHashFromStr(u.TxID)
		if err != nil {
			t.Fatal(err)
		}
		op := wire.NewOutPoint(h, uint32(u.Vout))
		msgTx.AddTxIn(wire.NewTxIn(op, nil, nil))
		spk, _ := hex.DecodeString(u.ScriptPubKeyHex)
		prevOuts[*op] = wire.NewTxOut(u.AmountSats, spk)
	}

	destSpk, _, err := address.ScriptPubKeyForAddress(wd.DestinationAddress, "regtest")
	if err != nil {
		t.Fatal(err)
	}
	msgTx.AddTxOut(wire.NewTxOut(wd.AmountSats, destSpk))
	if wd.ChangeSats >= 546 && wd.ChangeAddress != "" {
		chgSpk, _, err := address.ScriptPubKeyForAddress(wd.ChangeAddress, "regtest")
		if err != nil {
			t.Fatal(err)
		}
		msgTx.AddTxOut(wire.NewTxOut(wd.ChangeSats, chgSpk))
	}

	fetcher := txscript.NewMultiPrevOutFetcher(prevOuts)
	sigHashes := txscript.NewTxSigHashes(msgTx, fetcher)

	for i, u := range wd.SelectedUTXOs {
		acct := acct84
		if u.Purpose == "bip86" {
			acct = acct86
		}
		chainNum := uint32(0)
		if u.Chain == "internal" {
			chainNum = 1
		}
		ck, _ := acct.Derive(chainNum)
		lk, _ := ck.Derive(uint32(u.DerivationIndex))
		priv, err := lk.ECPrivKey()
		if err != nil {
			t.Fatal(err)
		}
		spk, _ := hex.DecodeString(u.ScriptPubKeyHex)

		if u.Purpose == "bip86" {
			witness, err := txscript.TaprootWitnessSignature(msgTx, sigHashes, i, u.AmountSats, spk, txscript.SigHashDefault, priv)
			if err != nil {
				t.Fatalf("sign taproot input %d: %v (xonly=%x)", i, err, schnorr.SerializePubKey(priv.PubKey()))
			}
			msgTx.TxIn[i].Witness = witness
		} else {
			witness, err := txscript.WitnessSignature(msgTx, sigHashes, i, u.AmountSats, spk, txscript.SigHashAll, priv, true)
			if err != nil {
				t.Fatalf("sign segwit input %d: %v", i, err)
			}
			msgTx.TxIn[i].Witness = witness
		}
	}

	var buf bytes.Buffer
	if err := msgTx.Serialize(&buf); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(buf.Bytes())
}
