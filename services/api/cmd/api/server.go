package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/config"
	"btc-gateway/api/internal/invoice"
	"btc-gateway/api/internal/rates"
	"btc-gateway/api/internal/redisclient"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"
	"btc-gateway/api/internal/websocket"
	"btc-gateway/api/internal/withdrawal"

	"github.com/go-chi/chi/v5"
)

type Server struct {
	cfg         config.Config
	repo        *repository.Repository
	redis       *redisclient.Client
	rpc         *bitcoin.RPCClient
	ratesSvc    *rates.Service
	invoiceSvc  *invoice.Service
	withdrawSvc *withdrawal.Service
	hub         *websocket.Hub
	logger      *slog.Logger
}

func NewServer(
	cfg config.Config,
	repo *repository.Repository,
	redis *redisclient.Client,
	rpc *bitcoin.RPCClient,
	ratesSvc *rates.Service,
	invoiceSvc *invoice.Service,
	withdrawSvc *withdrawal.Service,
	hub *websocket.Hub,
	logger *slog.Logger,
) *Server {
	return &Server{
		cfg:         cfg,
		repo:        repo,
		redis:       redis,
		rpc:         rpc,
		ratesSvc:    ratesSvc,
		invoiceSvc:  invoiceSvc,
		withdrawSvc: withdrawSvc,
		hub:         hub,
		logger:      logger,
	}
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(security.MaxBodyBytes(2 << 20))
	r.Use(security.SecurityHeadersMiddleware)
	r.Use(security.CORSMiddleware(s.cfg.AllowedOrigin))

	// Health & Public Node/Rates Endpoints
	r.Get("/api/v1/health", s.handleHealth)
	r.Get("/api/v1/network/status", s.handleNetworkStatus)
	r.Get("/api/v1/rates", s.handleGetRates)

	// Google OAuth Endpoints
	r.Get("/api/v1/auth/config", s.handleAuthConfig)
	r.Get("/api/v1/auth/google/start", s.handleGoogleStart)
	r.Get("/api/v1/auth/google/callback", s.handleGoogleCallback)
	r.Post("/api/v1/auth/google/regtest-login", s.handleGoogleRegtestLogin)

	// Public White-Label Checkout Endpoints (no auth, zero secret exposure)
	r.Get("/api/v1/checkout/{publicId}", s.handleGetCheckout)
	r.Get("/api/v1/checkout/{publicId}/events", s.handleCheckoutSSE)

	// Regtest-only Mining & Faucet Helpers (strictly blocked on Signet & Mainnet)
	r.Post("/api/v1/regtest/mine", s.handleRegtestMine)
	r.Post("/api/v1/regtest/faucet", s.handleRegtestFaucet)

	// Authenticated Dashboard Session Routes (/api/v1/*)
	r.Group(func(ar chi.Router) {
		ar.Use(s.requireSession)

		ar.Get("/api/v1/auth/me", s.handleAuthMe)
		ar.Post("/api/v1/auth/logout", s.handleLogout)
		ar.Get("/api/v1/auth/sessions", s.handleListSessions)
		ar.Delete("/api/v1/auth/sessions/{id}", s.handleRevokeSession)

		ar.Get("/api/v1/ws", s.handleMerchantWS)

		// Non-Custodial Wallet Routes
		ar.Post("/api/v1/wallets/register", s.handleRegisterWallet)
		ar.Get("/api/v1/wallets/me", s.handleGetMyWallet)
		ar.Post("/api/v1/wallets/addresses/next", s.handleNextReceiveAddress)
		ar.Get("/api/v1/wallets/addresses", s.handleListWalletAddresses)
		ar.Get("/api/v1/wallets/utxos", s.handleListUTXOs)

		// Dashboard Overview & Transactions
		ar.Get("/api/v1/dashboard/overview", s.handleDashboardOverview)
		ar.Get("/api/v1/transactions", s.handleListTransactions)

		// Dashboard Invoices
		ar.Get("/api/v1/invoices", s.handleDashboardListInvoices)
		ar.Post("/api/v1/invoices", s.handleDashboardCreateInvoice)
		ar.Get("/api/v1/invoices/{id}", s.handleDashboardGetInvoice)

		// Non-Custodial Withdrawals (Prepare PSBT -> Sign Locally -> Broadcast)
		ar.Get("/api/v1/withdrawals", s.handleListWithdrawals)
		ar.Get("/api/v1/withdrawals/fee-estimate", s.handleFeeEstimate)
		ar.Post("/api/v1/withdrawals/max-spend", s.handleMaxSpend)
		ar.Post("/api/v1/withdrawals/prepare", s.handlePrepareWithdrawal)
		ar.Post("/api/v1/withdrawals/{id}/broadcast", s.handleBroadcastWithdrawal)
		ar.Post("/api/v1/withdrawals/{id}/cancel", s.handleCancelWithdrawal)

		// Developer & Merchant Settings
		ar.Get("/api/v1/api-keys", s.handleListAPIKeys)
		ar.Post("/api/v1/api-keys", s.handleCreateAPIKey)
		ar.Post("/api/v1/api-keys/{id}/rotate", s.handleRotateAPIKey)
		ar.Delete("/api/v1/api-keys/{id}", s.handleRevokeAPIKey)

		ar.Get("/api/v1/ip-allowlists", s.handleListIPAllowlists)
		ar.Post("/api/v1/ip-allowlists", s.handleCreateIPAllowlist)
		ar.Put("/api/v1/ip-allowlists/{id}", s.handleUpdateIPAllowlist)
		ar.Delete("/api/v1/ip-allowlists/{id}", s.handleDeleteIPAllowlist)

		ar.Get("/api/v1/webhooks/endpoints", s.handleListWebhookEndpoints)
		ar.Post("/api/v1/webhooks/endpoints", s.handleCreateWebhookEndpoint)
		ar.Post("/api/v1/webhooks/endpoints/{id}/rotate-secret", s.handleRotateWebhookSecret)
		ar.Patch("/api/v1/webhooks/endpoints/{id}", s.handleToggleWebhookEndpoint)
		ar.Delete("/api/v1/webhooks/endpoints/{id}", s.handleDeleteWebhookEndpoint)
		ar.Post("/api/v1/webhooks/endpoints/{id}/test", s.handleTestWebhookEndpoint)
		ar.Get("/api/v1/webhooks/deliveries", s.handleListWebhookDeliveries)
		ar.Post("/api/v1/webhooks/deliveries/{id}/retry", s.handleRetryWebhookDelivery)

		ar.Get("/api/v1/merchant/branding", s.handleGetBranding)
		ar.Put("/api/v1/merchant/branding", s.handleUpdateBranding)
		ar.Get("/api/v1/settings/notifications", s.handleGetNotificationPrefs)
		ar.Put("/api/v1/settings/notifications", s.handleUpdateNotificationPrefs)
		ar.Get("/api/v1/audit-logs", s.handleListAuditLogs)
	})

	// Merchant Gateway Public REST API (/v1/*)
	r.Route("/v1", func(vr chi.Router) {
		vr.With(s.requireAPIKey("invoices:create")).Post("/invoices", s.handleGatewayCreateInvoice)
		vr.With(s.requireAPIKey("invoices:read")).Get("/invoices", s.handleGatewayListInvoices)
		vr.With(s.requireAPIKey("invoices:read")).Get("/invoices/{id}", s.handleGatewayGetInvoice)
		vr.With(s.requireAPIKey("transactions:read")).Get("/transactions", s.handleGatewayListTransactions)
		vr.With(s.requireAPIKey("balance:read")).Get("/balance", s.handleGatewayGetBalance)
		vr.With(s.requireAPIKey("webhooks:manage")).Get("/webhooks", s.handleGatewayListWebhooks)
		vr.With(s.requireAPIKey("webhooks:manage")).Post("/webhooks", s.handleGatewayCreateWebhook)
		vr.With(s.requireAPIKey("webhooks:manage")).Delete("/webhooks/{id}", s.handleGatewayDeleteWebhook)
		vr.With(s.requireAPIKey("withdrawals:request")).Post("/withdrawals/request", s.handleGatewayRequestWithdrawal)
	})

	return r
}

func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(auth.SessionCookieName)
		if err != nil || strings.TrimSpace(c.Value) == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Authentication required")
			return
		}
		sessUser, err := s.repo.GetSessionByToken(r.Context(), s.cfg.Network, c.Value)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Invalid or expired session")
			return
		}

		// CSRF enforcement for all mutating session-cookie requests
		if r.Method == http.MethodPost || r.Method == http.MethodPut || r.Method == http.MethodPatch || r.Method == http.MethodDelete {
			providedCSRF := r.Header.Get("X-CSRF-Token")
			if !auth.VerifyCSRF(sessUser.CSRFToken, providedCSRF) {
				writeError(w, http.StatusForbidden, "csrf_invalid", "Missing or invalid X-CSRF-Token")
				return
			}
		}

		ctx := auth.WithSessionUser(r.Context(), sessUser)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type apiKeyCtxKey int

const ctxAPIKey apiKeyCtxKey = 1

func apiKeyFromContext(ctx context.Context) (repository.AuthenticatedAPIKey, bool) {
	k, ok := ctx.Value(ctxAPIKey).(repository.AuthenticatedAPIKey)
	return k, ok
}

func (s *Server) requireAPIKey(requiredPerm string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			pubKey, secKey := extractAPICredentials(r)
			if pubKey == "" || secKey == "" {
				writeError(w, http.StatusUnauthorized, "api_auth_required", "Provide X-API-Key and X-API-Secret headers (or Authorization: Bearer pk:sk)")
				return
			}

			authKey, err := s.repo.AuthenticateAPIKey(r.Context(), s.cfg.Network, pubKey, secKey)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "invalid_api_credentials", "Invalid or revoked API credentials")
				return
			}

			clientIP := security.ExtractClientIP(r, s.cfg.TrustedProxyCIDRs)
			enabledCIDRs, hasAnyEntries, err := s.repo.ListEnabledCIDRs(r.Context(), authKey.MerchantID, authKey.Environment)
			if err != nil {
				writeError(w, http.StatusInternalServerError, "allowlist_error", "Failed to evaluate IP allowlist")
				return
			}

			// Fail closed for live credentials when an allowlist has been configured (even if entries were disabled),
			// and enforce any enabled CIDR entries for both test and live keys.
			failClosed := authKey.Environment == "live" && hasAnyEntries
			if !security.EvaluateIPAllowlist(clientIP, enabledCIDRs, failClosed) {
				ipStr := ""
				if clientIP != nil {
					ipStr = clientIP.String()
				}
				_ = s.repo.InsertAudit(r.Context(), repository.AuditLogInput{
					UserID:       &authKey.UserID,
					MerchantID:   &authKey.MerchantID,
					Network:      s.cfg.Network,
					ActorType:    "api_key",
					ActorID:      authKey.KeyID,
					Action:       "api.ip_rejected",
					ResourceType: "ip_allowlist",
					ResourceID:   authKey.Environment,
					IPAddress:    ipStr,
					UserAgent:    r.UserAgent(),
					Metadata:     map[string]any{"path": r.URL.Path, "method": r.Method},
				})
				writeError(w, http.StatusForbidden, "ip_not_allowed", "Client IP is not permitted by merchant IP allowlist")
				return
			}

			if requiredPerm != "" && !authKey.Permissions[requiredPerm] {
				writeError(w, http.StatusForbidden, "insufficient_permissions", "API key lacks required permission: "+requiredPerm)
				return
			}

			// Redis sliding rate limit: 120 requests/minute per API Key ID
			if s.redis != nil {
				allowed, _, err := s.redis.AllowRateLimit(r.Context(), "rl:apikey:"+authKey.KeyID, 120, time.Minute)
				if err == nil && !allowed {
					writeError(w, http.StatusTooManyRequests, "rate_limited", "API rate limit exceeded")
					return
				}
			}

			ctx := context.WithValue(r.Context(), ctxAPIKey, authKey)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func extractAPICredentials(r *http.Request) (string, string) {
	pk := strings.TrimSpace(r.Header.Get("X-API-Key"))
	sk := strings.TrimSpace(r.Header.Get("X-API-Secret"))
	if pk != "" && sk != "" {
		return pk, sk
	}
	authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
		token := strings.TrimSpace(authHdr[7:])
		if parts := strings.SplitN(token, ":", 2); len(parts) == 2 {
			return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		}
	}
	return "", ""
}

func (s *Server) clientIPString(r *http.Request) string {
	ip := security.ExtractClientIP(r, s.cfg.TrustedProxyCIDRs)
	if ip == nil {
		return ""
	}
	return ip.String()
}

func (s *Server) isHTTPS(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func readAndHashBody(r *http.Request) ([]byte, string, error) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, "", err
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	return raw, security.HashToken(string(raw)), nil
}

var _ = errors.Is
