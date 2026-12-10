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
