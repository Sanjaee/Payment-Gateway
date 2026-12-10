package security

import (
	"net"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractClientIPTrustedProxyOnly(t *testing.T) {
	_, privateNet, _ := net.ParseCIDR("10.0.0.0/8")
	trusted := []*net.IPNet{privateNet}

	// Untrusted peer spoofing X-Forwarded-For must be ignored.
	reqSpoof := httptest.NewRequest("GET", "/v1/invoices", nil)
	reqSpoof.RemoteAddr = "203.0.113.55:43210"
	reqSpoof.Header.Set("X-Forwarded-For", "198.51.100.10")
	ip := ExtractClientIP(reqSpoof, trusted)
	if ip == nil || ip.String() != "203.0.113.55" {
		t.Fatalf("expected peer IP 203.0.113.55 when untrusted, got %v", ip)
	}

	// Trusted proxy peer extracts client IP from X-Forwarded-For.
	reqProxy := httptest.NewRequest("GET", "/v1/invoices", nil)
	reqProxy.RemoteAddr = "10.0.0.5:8080"
	reqProxy.Header.Set("X-Forwarded-For", "198.51.100.10, 10.0.0.2")
	ip = ExtractClientIP(reqProxy, trusted)
	if ip == nil || ip.String() != "198.51.100.10" {
		t.Fatalf("expected forwarded client IP 198.51.100.10, got %v", ip)
	}
}

func TestNormalizeAndEvaluateIPAllowlist(t *testing.T) {
	v4, err := NormalizeCIDR("198.51.100.25")
	if err != nil || v4 != "198.51.100.25/32" {
		t.Fatalf("unexpected v4 normalize: %q %v", v4, err)
	}
	v6, err := NormalizeCIDR("2001:db8::/32")
	if err != nil || v6 != "2001:db8::/32" {
		t.Fatalf("unexpected v6 normalize: %q %v", v6, err)
	}

	if !EvaluateIPAllowlist(net.ParseIP("198.51.100.25"), []string{v4, v6}, true) {
		t.Fatal("expected IPv4 match")
	}
	if !EvaluateIPAllowlist(net.ParseIP("2001:db8::1234"), []string{v4, v6}, true) {
		t.Fatal("expected IPv6 CIDR match")
	}
	if EvaluateIPAllowlist(net.ParseIP("198.51.100.26"), []string{v4, v6}, true) {
		t.Fatal("expected non-matching IP to be rejected")
	}
	// Fail-closed when empty & failClosedIfEmpty=true
	if EvaluateIPAllowlist(net.ParseIP("198.51.100.25"), nil, true) {
		t.Fatal("expected fail-closed rejection on empty allowlist")
	}
	// Fail-open when empty & failClosedIfEmpty=false (test mode without allowlist)
	if !EvaluateIPAllowlist(net.ParseIP("198.51.100.25"), nil, false) {
		t.Fatal("expected allow when allowlist is empty and failClosedIfEmpty=false")
	}
}

func TestAPICredentialsAndAESGCM(t *testing.T) {
	creds, err := GenerateAPICredentials("live")
	if err != nil {
		t.Fatalf("GenerateAPICredentials failed: %v", err)
	}
	if !strings.HasPrefix(creds.KeyID, "key_") || !strings.HasPrefix(creds.PublicKey, "pk_live_") || !strings.HasPrefix(creds.SecretKey, "sk_live_") {
		t.Fatalf("unexpected credential prefixes: %+v", creds)
	}
	if !ConstantTimeHashEqual(creds.SecretHash, creds.SecretKey) {
		t.Fatal("expected constant time hash match")
	}
	if ConstantTimeHashEqual(creds.SecretHash, creds.SecretKey+"x") {
		t.Fatal("expected wrong secret rejection")
	}

	hexKey := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	enc, err := EncryptAESGCM(hexKey, "whsec_super_secret")
	if err != nil {
		t.Fatalf("EncryptAESGCM failed: %v", err)
	}
	dec, err := DecryptAESGCM(hexKey, enc)
	if err != nil || dec != "whsec_super_secret" {
		t.Fatalf("DecryptAESGCM failed: %q %v", dec, err)
	}
}
