package security

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"strings"
)

func IsValidNetwork(n string) bool {
	return n == "regtest" || n == "signet" || n == "mainnet"
}

// ExtractClientIP extracts the client IP safely, trusting X-Forwarded-For / X-Real-IP
// ONLY when the immediate TCP peer (r.RemoteAddr) is within trustedProxies.
func ExtractClientIP(r *http.Request, trustedProxies []*net.IPNet) net.IP {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	remoteIP := net.ParseIP(host)
	if remoteIP == nil {
		return nil
	}

	isTrustedProxy := false
	for _, cidr := range trustedProxies {
		if cidr.Contains(remoteIP) {
			isTrustedProxy = true
			break
		}
	}
	if !isTrustedProxy {
		return remoteIP
	}

	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		parts := strings.Split(xff, ",")
		// Walk from right to left skipping trusted proxies to find the first untrusted hop.
		for i := len(parts) - 1; i >= 0; i-- {
			candidate := net.ParseIP(strings.TrimSpace(parts[i]))
			if candidate == nil {
				continue
			}
			trusted := false
			for _, cidr := range trustedProxies {
				if cidr.Contains(candidate) {
					trusted = true
					break
				}
			}
			if !trusted {
				return candidate
			}
		}
		if first := net.ParseIP(strings.TrimSpace(parts[0])); first != nil {
			return first
		}
	}

	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		if ip := net.ParseIP(xri); ip != nil {
			return ip
		}
	}

	return remoteIP
}

// NormalizeCIDR validates and normalizes an IPv4/IPv6 address or CIDR string.
func NormalizeCIDR(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("empty IP or CIDR")
	}
	if !strings.Contains(trimmed, "/") {
		ip := net.ParseIP(trimmed)
		if ip == nil {
			return "", fmt.Errorf("invalid IP address %q", raw)
		}
		if ip.To4() != nil {
			return ip.String() + "/32", nil
		}
		return ip.String() + "/128", nil
	}
	_, ipNet, err := net.ParseCIDR(trimmed)
	if err != nil {
		return "", fmt.Errorf("invalid CIDR %q: %w", raw, err)
	}
	return ipNet.String(), nil
}

// EvaluateIPAllowlist checks whether clientIP matches any enabled CIDR entry.
// For live environment keys, if allowlistEntries is empty and requireLiveAllowlist is true, it fails closed.
// When any allowlist entry exists (or failClosedIfEmpty is true), clientIP must match an enabled CIDR.
func EvaluateIPAllowlist(clientIP net.IP, enabledCIDRs []string, failClosedIfEmpty bool) bool {
	if clientIP == nil {
		return false
	}
	if len(enabledCIDRs) == 0 {
		return !failClosedIfEmpty
	}
	for _, entry := range enabledCIDRs {
		_, ipNet, err := net.ParseCIDR(entry)
		if err != nil {
			continue
		}
		if ipNet.Contains(clientIP) {
			return true
		}
	}
	return false
}

type GeneratedAPIKey struct {
	KeyID        string
	PublicKey    string
	SecretKey    string
	SecretHash   string
	SecretPrefix string
}

// GenerateAPICredentials creates cryptographically random key_id, public_key, and secret_key.
func GenerateAPICredentials(environment string) (GeneratedAPIKey, error) {
	if environment != "test" && environment != "live" {
		return GeneratedAPIKey{}, fmt.Errorf("invalid environment %q", environment)
	}
	idBytes := make([]byte, 8)
	pubBytes := make([]byte, 16)
	secBytes := make([]byte, 24)
	if _, err := rand.Read(idBytes); err != nil {
		return GeneratedAPIKey{}, err
	}
	if _, err := rand.Read(pubBytes); err != nil {
		return GeneratedAPIKey{}, err
	}
	if _, err := rand.Read(secBytes); err != nil {
		return GeneratedAPIKey{}, err
	}

	keyID := "key_" + hex.EncodeToString(idBytes)
	pubKey := fmt.Sprintf("pk_%s_%s", environment, hex.EncodeToString(pubBytes))
	secKey := fmt.Sprintf("sk_%s_%s", environment, hex.EncodeToString(secBytes))

	return GeneratedAPIKey{
		KeyID:        keyID,
		PublicKey:    pubKey,
		SecretKey:    secKey,
		SecretHash:   HashToken(secKey),
		SecretPrefix: secKey[:14] + "...",
	}, nil
}

func GenerateRandomToken(prefix string, numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(b), nil
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func ConstantTimeHashEqual(expectedHex, rawToken string) bool {
	actualHex := HashToken(rawToken)
	return subtle.ConstantTimeCompare([]byte(expectedHex), []byte(actualHex)) == 1
}

// EncryptAESGCM encrypts plaintext using a 32-byte hex-encoded AES-256-GCM key.
func EncryptAESGCM(hexKey string, plaintext string) (string, error) {
	key, err := hex.DecodeString(strings.TrimSpace(hexKey))
	if err != nil || len(key) != 32 {
		return "", fmt.Errorf("invalid AES-256 key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func DecryptAESGCM(hexKey string, encoded string) (string, error) {
	key, err := hex.DecodeString(strings.TrimSpace(hexKey))
	if err != nil || len(key) != 32 {
		return "", fmt.Errorf("invalid AES-256 key")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("ciphertext too short")
	}
	nonce := raw[:gcm.NonceSize()]
	ciphertext := raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func SignHMACSHA256(secret, message string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

func MaxBodyBytes(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			next.ServeHTTP(w, r)
		})
	}
}

func SecurityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func CORSMiddleware(allowedOrigin string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin != "" {
				if allowedOrigin == "*" {
					w.Header().Set("Access-Control-Allow-Origin", "*")
					w.Header().Set("Vary", "Origin")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-CSRF-Token, Idempotency-Key, X-API-Key, X-API-Secret")
				} else if origin == allowedOrigin {
					w.Header().Set("Access-Control-Allow-Origin", origin)
					w.Header().Set("Access-Control-Allow-Credentials", "true")
					w.Header().Set("Vary", "Origin")
					w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
					w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-CSRF-Token, Idempotency-Key, X-API-Key, X-API-Secret")
				}
			}
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
