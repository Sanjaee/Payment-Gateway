package auth

import (
	"net/url"
	"testing"
)

func TestPKCEAndGoogleAuthURL(t *testing.T) {
	st, challenge, err := GeneratePKCEState()
	if err != nil {
		t.Fatalf("GeneratePKCEState failed: %v", err)
	}
	if st.State == "" || st.CodeVerifier == "" || challenge == "" {
		t.Fatal("expected non-empty PKCE state and challenge")
	}

	rawURL := BuildGoogleAuthURL("client-123", "http://localhost:8080/api/v1/auth/google/callback", st.State, challenge)
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("invalid url: %v", err)
	}
	q := parsed.Query()
	if q.Get("code_challenge_method") != "S256" || q.Get("state") != st.State || q.Get("scope") != "openid email profile" {
		t.Fatalf("unexpected query params: %v", q)
	}
	if q.Get("prompt") != "" || q.Get("login_hint") != "" {
		t.Fatalf("expected default URL to omit prompt and login_hint, got prompt=%q login_hint=%q", q.Get("prompt"), q.Get("login_hint"))
	}

	hintedRaw := BuildGoogleAuthURLWithOptions("client-123", "http://localhost:8080/api/v1/auth/google/callback", st.State, challenge, GoogleAuthOptions{
		LoginHint: "user@example.com",
	})
	hintedParsed, err := url.Parse(hintedRaw)
	if err != nil {
		t.Fatalf("invalid hinted url: %v", err)
	}
	hq := hintedParsed.Query()
	if hq.Get("login_hint") != "user@example.com" || hq.Get("prompt") != "" {
		t.Fatalf("expected login_hint without prompt, got login_hint=%q prompt=%q", hq.Get("login_hint"), hq.Get("prompt"))
	}

	selectRaw := BuildGoogleAuthURLWithOptions("client-123", "http://localhost:8080/api/v1/auth/google/callback", st.State, challenge, GoogleAuthOptions{
		LoginHint:     "user@example.com",
		SelectAccount: true,
	})
	selectParsed, err := url.Parse(selectRaw)
	if err != nil {
		t.Fatalf("invalid select url: %v", err)
	}
	sq := selectParsed.Query()
	if sq.Get("prompt") != "select_account" || sq.Get("login_hint") != "" {
		t.Fatalf("expected prompt=select_account without login_hint, got prompt=%q login_hint=%q", sq.Get("prompt"), sq.Get("login_hint"))
	}
}

func TestVerifyCSRF(t *testing.T) {
	if !VerifyCSRF("csrf_abc123", "csrf_abc123") {
		t.Fatal("expected matching CSRF tokens to verify")
	}
	if VerifyCSRF("csrf_abc123", "csrf_wrong") {
		t.Fatal("expected mismatched CSRF tokens to fail")
	}
	if VerifyCSRF("", "") {
		t.Fatal("expected empty CSRF tokens to fail")
	}
}
