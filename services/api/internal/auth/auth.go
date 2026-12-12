package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	SessionCookieName    = "btc_gw_session"
	OAuthStateCookieName = "btc_gw_oauth_state"
	SessionTTL           = 7 * 24 * time.Hour
)

type GoogleIdentity struct {
	Subject       string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	Picture       string `json:"picture"`
}

type SessionUser struct {
	SessionID        uuid.UUID
	UserID           uuid.UUID
	MerchantID       uuid.UUID
	Email            string
	FullName         string
	AvatarURL        string
	CSRFToken        string
	AuthMethod       string // "google" | "wallet"
	HasGoogleAccount bool
}

// CanManageMultiWallet returns true only when the user is signed in via Google OAuth
// and owns a verified Google account link.
func (u SessionUser) CanManageMultiWallet() bool {
	return u.AuthMethod == "google" && u.HasGoogleAccount
}

type ctxKey int

const sessionUserKey ctxKey = 1

func WithSessionUser(ctx context.Context, u SessionUser) context.Context {
	return context.WithValue(ctx, sessionUserKey, u)
}

func SessionUserFromContext(ctx context.Context) (SessionUser, bool) {
	u, ok := ctx.Value(sessionUserKey).(SessionUser)
	return u, ok
}

type OAuthState struct {
	State        string `json:"state"`
	CodeVerifier string `json:"code_verifier"`
}

func GeneratePKCEState() (OAuthState, string, error) {
	stateBytes := make([]byte, 24)
	verifierBytes := make([]byte, 32)
	if _, err := rand.Read(stateBytes); err != nil {
		return OAuthState{}, "", err
	}
	if _, err := rand.Read(verifierBytes); err != nil {
		return OAuthState{}, "", err
	}
	state := base64.RawURLEncoding.EncodeToString(stateBytes)
	verifier := base64.RawURLEncoding.EncodeToString(verifierBytes)

	h := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(h[:])
	return OAuthState{State: state, CodeVerifier: verifier}, challenge, nil
}

type GoogleAuthOptions struct {
	LoginHint     string
	SelectAccount bool
}

func BuildGoogleAuthURL(clientID, redirectURL, state, codeChallenge string) string {
	return BuildGoogleAuthURLWithOptions(clientID, redirectURL, state, codeChallenge, GoogleAuthOptions{})
}

func BuildGoogleAuthURLWithOptions(clientID, redirectURL, state, codeChallenge string, opts GoogleAuthOptions) string {
	v := url.Values{}
	v.Set("client_id", clientID)
	v.Set("redirect_uri", redirectURL)
	v.Set("response_type", "code")
	v.Set("scope", "openid email profile")
	v.Set("state", state)
	v.Set("code_challenge", codeChallenge)
	v.Set("code_challenge_method", "S256")
	v.Set("access_type", "online")
	if opts.SelectAccount {
		v.Set("prompt", "select_account")
	} else if hint := strings.TrimSpace(opts.LoginHint); hint != "" {
		v.Set("login_hint", hint)
	}
	return "https://accounts.google.com/o/oauth2/v2/auth?" + v.Encode()
}

func ExchangeGoogleCode(ctx context.Context, clientID, clientSecret, redirectURL, code, codeVerifier string) (GoogleIdentity, error) {
	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", clientID)
	form.Set("client_secret", clientSecret)
	form.Set("redirect_uri", redirectURL)
	form.Set("grant_type", "authorization_code")
	form.Set("code_verifier", codeVerifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
	if err != nil {
		return GoogleIdentity{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return GoogleIdentity{}, fmt.Errorf("google token exchange: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return GoogleIdentity{}, fmt.Errorf("google token error (%d): %s", resp.StatusCode, string(body))
	}

	var tokenResp struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	if err := json.Unmarshal(body, &tokenResp); err != nil || tokenResp.AccessToken == "" {
		return GoogleIdentity{}, fmt.Errorf("invalid google token response")
	}

	userReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://openidconnect.googleapis.com/v1/userinfo", nil)
	if err != nil {
		return GoogleIdentity{}, err
	}
	userReq.Header.Set("Authorization", "Bearer "+tokenResp.AccessToken)
	userResp, err := client.Do(userReq)
	if err != nil {
		return GoogleIdentity{}, fmt.Errorf("google userinfo request: %w", err)
	}
	defer userResp.Body.Close()

	userBody, _ := io.ReadAll(io.LimitReader(userResp.Body, 1<<20))
	if userResp.StatusCode != http.StatusOK {
		return GoogleIdentity{}, fmt.Errorf("google userinfo error (%d)", userResp.StatusCode)
	}

	var ident GoogleIdentity
	if err := json.Unmarshal(userBody, &ident); err != nil {
		return GoogleIdentity{}, err
	}
	if ident.Subject == "" || ident.Email == "" {
		return GoogleIdentity{}, fmt.Errorf("incomplete Google identity")
	}
	if !ident.EmailVerified {
		return GoogleIdentity{}, fmt.Errorf("Google email must be verified")
	}
	return ident, nil
}

func VerifyCSRF(expected, provided string) bool {
	if expected == "" || provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) == 1
}

// SetCookieWithTransportSecurity writes an HttpOnly, SameSite=Lax cookie with Secure=true on HTTPS
// (and strictly permits Secure=false only on local HTTP regtest development).
func SetCookieWithTransportSecurity(w http.ResponseWriter, name, value, path string, expires time.Time, maxAge int, isHTTPS bool) {
	// #nosec G124 -- Secure=false is strictly restricted to local HTTP regtest (s.isHTTPS enforces Secure=true on signet/mainnet)
	c := http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		Expires:  expires,
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	}
	if !isHTTPS {
		c.Secure = false
	}
	http.SetCookie(w, &c)
}

func SetSessionCookie(w http.ResponseWriter, rawToken string, isHTTPS bool, expiresAt time.Time) {
	SetCookieWithTransportSecurity(w, SessionCookieName, rawToken, "/", expiresAt, int(time.Until(expiresAt).Seconds()), isHTTPS)
}

func ClearSessionCookie(w http.ResponseWriter, isHTTPS bool) {
	SetCookieWithTransportSecurity(w, SessionCookieName, "", "/", time.Time{}, -1, isHTTPS)
}

func ParseDeviceLabel(userAgent string) string {
	ua := strings.ToLower(userAgent)
	switch {
	case strings.Contains(ua, "playwright"):
		return "Playwright Browser"
	case strings.Contains(ua, "edg/"):
		return "Microsoft Edge"
	case strings.Contains(ua, "chrome/"):
		return "Google Chrome"
	case strings.Contains(ua, "firefox/"):
		return "Mozilla Firefox"
	case strings.Contains(ua, "safari/"):
		return "Apple Safari"
	case strings.Contains(ua, "curl"):
		return "cURL / CLI"
	default:
		return "Web Browser"
	}
}
