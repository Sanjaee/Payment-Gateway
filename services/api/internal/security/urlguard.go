package security

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	hexColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	cgnatNet   = mustParseCIDR("100.64.0.0/10")
	benchNet   = mustParseCIDR("198.18.0.0/15")
	ietfNet    = mustParseCIDR("192.0.0.0/24")
)

func mustParseCIDR(s string) *net.IPNet {
	_, n, err := net.ParseCIDR(s)
	if err != nil {
		panic(err)
	}
	return n
}

// IsBlockedIP returns true for loopback, private, link-local, CGNAT, multicast,
// unspecified, and IPv4-mapped IPv6 addresses targeting internal resources.
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
		if cgnatNet.Contains(ip) || benchNet.Contains(ip) || ietfNet.Contains(ip) {
			return true
		}
		// 240.0.0.0/4 reserved / future use
		if ip[0]&0xf0 == 0xf0 {
			return true
		}
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

func containsControlChar(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// ValidatePublicURL strictly validates user-supplied redirect or asset URLs,
// rejecting javascript:, data:, vbscript:, embedded credentials, and protocol-relative URLs.
func ValidatePublicURL(raw, network string, allowEmpty bool) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		if allowEmpty {
			return nil
		}
		return fmt.Errorf("URL is required")
	}
	if containsControlChar(trimmed) {
		return fmt.Errorf("URL contains invalid control characters")
	}
	if strings.HasPrefix(trimmed, "//") {
		return fmt.Errorf("protocol-relative URLs are not allowed")
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid URL: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && (network != "regtest" || scheme != "http") {
		if network == "regtest" {
			return fmt.Errorf("URL scheme must be https or http")
		}
		return fmt.Errorf("URL scheme must be https")
	}
	if u.User != nil {
		return fmt.Errorf("URL credentials are not allowed")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return fmt.Errorf("URL host is required")
	}
	return nil
}

// ValidateWebhookURL checks that a merchant webhook target URL is safe to dial.
// Outside regtest, it requires https:// and rejects localhost, internal suffixes, and non-global IPs.
func ValidateWebhookURL(raw, network string) error {
	if err := ValidatePublicURL(raw, network, false); err != nil {
		return err
	}
	if network == "regtest" {
		return nil
	}
	u, _ := url.Parse(strings.TrimSpace(raw))
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".localdomain") {
		return fmt.Errorf("webhook host cannot target internal domains")
	}
	if ip := net.ParseIP(host); ip != nil && IsBlockedIP(ip) {
		return fmt.Errorf("webhook host cannot target non-public IP addresses")
	}
	return nil
}

// ValidateHexColor enforces strict 6-digit CSS hex colors (#RRGGBB).
func ValidateHexColor(raw string) error {
	if !hexColorRe.MatchString(strings.TrimSpace(raw)) {
		return fmt.Errorf("color must be a 6-digit hex value like #F7931A")
	}
	return nil
}

// SafeDialContext resolves DNS and blocks connections to non-global IPs at connect time
// (defeating DNS rebinding and HTTP-level SSRF when allowPrivate is false).
func SafeDialContext(allowPrivate bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return func(ctx context.Context, netProto, addr string) (net.Conn, error) {
		if allowPrivate {
			return dialer.DialContext(ctx, netProto, addr)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid target address: %w", err)
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("resolve webhook host: %w", err)
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("webhook host resolved to no addresses")
		}
		// Validate EVERY resolved IP before dialing to defeat DNS-rebinding SSRF.
		var ipv4s, ipv6s []net.IP
		for _, ipAddr := range ips {
			if IsBlockedIP(ipAddr.IP) {
				return nil, fmt.Errorf("blocked connection to non-public IP %s", ipAddr.IP.String())
			}
			if ipAddr.IP.To4() != nil {
				ipv4s = append(ipv4s, ipAddr.IP)
			} else {
				ipv6s = append(ipv6s, ipAddr.IP)
			}
		}
		// Prefer IPv4 first (Docker bridges often lack IPv6 routing) and fall back across
		// all validated A/AAAA records when a single provider IP is unreachable.
		ordered := append(ipv4s, ipv6s...)
		var lastErr error
		for _, ip := range ordered {
			perDial := dialer
			if len(ordered) > 1 {
				perDial = &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
			}
			conn, dErr := perDial.DialContext(ctx, netProto, net.JoinHostPort(ip.String(), port))
			if dErr == nil {
				return conn, nil
			}
			lastErr = dErr
			if ctx.Err() != nil {
				break
			}
		}
		return nil, lastErr
	}
}

// SanitizeCSVCell neutralizes spreadsheet formula injection in exported CSV cells.
func SanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@':
			return "'" + s
		}
	}
	return s
}
