package security

import (
	"net"
	"testing"
)

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1",
		"10.0.0.5",
		"172.16.0.10",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"0.0.0.0",
		"::1",
		"fc00::1",
		"fe80::1",
		"::ffff:127.0.0.1",
		"::ffff:169.254.169.254",
	}
	for _, s := range blocked {
		ip := net.ParseIP(s)
		if !IsBlockedIP(ip) {
			t.Fatalf("expected IP %s to be blocked", s)
		}
	}

	allowed := []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "2606:4700:4700::1111"}
	for _, s := range allowed {
		ip := net.ParseIP(s)
		if IsBlockedIP(ip) {
			t.Fatalf("expected public IP %s to be allowed", s)
		}
	}
}

func TestValidatePublicAndWebhookURL(t *testing.T) {
	badURLs := []string{
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"//evil.example/phish",
		"https://user:pass@example.com/cb",
		"http://example.com/cb",
		"https://127.0.0.1/hook",
		"https://169.254.169.254/latest/meta-data/",
		"https://localhost/hook",
		"https://redis.internal/hook",
	}
	for _, raw := range badURLs {
		if err := ValidateWebhookURL(raw, "mainnet"); err == nil {
			t.Fatalf("expected mainnet webhook URL %q to be rejected", raw)
		}
	}

	if err := ValidateWebhookURL("https://merchant.example/webhooks/btc", "mainnet"); err != nil {
		t.Fatalf("expected valid https webhook URL on mainnet, got %v", err)
	}
	if err := ValidateWebhookURL("http://localhost:4000/hook", "regtest"); err != nil {
		t.Fatalf("expected http localhost webhook URL on regtest, got %v", err)
	}
	if err := ValidatePublicURL("javascript:alert(1)", "regtest", true); err == nil {
		t.Fatalf("expected javascript: URI to be rejected even on regtest")
	}
	if err := ValidatePublicURL("", "mainnet", true); err != nil {
		t.Fatalf("expected empty optional URL to pass, got %v", err)
	}
}

func TestValidateHexColorAndSanitizeCSV(t *testing.T) {
	if err := ValidateHexColor("#F7931A"); err != nil {
		t.Fatalf("expected valid hex color, got %v", err)
	}
	if err := ValidateHexColor("red; background:url(x)"); err == nil {
		t.Fatalf("expected invalid color string to be rejected")
	}
	if got := SanitizeCSVCell("=CMD|' /C calc'!A0"); got != "'=CMD|' /C calc'!A0" {
		t.Fatalf("unexpected CSV sanitization: %q", got)
	}
	formulaPayloads := []string{
		"\n=1+1",
		" =CMD|' /C calc'!A0",
		"+123",
		"-123",
		"@SUM(A1)",
	}
	for _, p := range formulaPayloads {
		if got := SanitizeCSVCell(p); got != "'"+p {
			t.Fatalf("expected formula payload %q to be prefixed, got %q", p, got)
		}
	}
	if got := SanitizeCSVCell("Acme Store"); got != "Acme Store" {
		t.Fatalf("unexpected normal CSV cell change: %q", got)
	}
}
