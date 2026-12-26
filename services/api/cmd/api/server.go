package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/bitcoin"
	"btc-gateway/api/internal/config"
	"btc-gateway/api/internal/invoice"
	"btc-gateway/api/internal/provider"
	"btc-gateway/api/internal/rates"
	"btc-gateway/api/internal/redisclient"
	"btc-gateway/api/internal/repository"
	"btc-gateway/api/internal/security"
	"btc-gateway/api/internal/websocket"
	"btc-gateway/api/internal/withdrawal"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type Server struct {
	cfg               config.Config
	repo              *repository.Repository
	redis             *redisclient.Client
	rpc               *bitcoin.RPCClient
	providerMgr       *provider.Manager
	solMgr            *provider.SolanaManager
	hypeMgr           *provider.HyperEVMManager
	ratesSvc          *rates.Service
	priceFeed         *rates.PriceFeed
	invoiceSvc        *invoice.Service
	withdrawSvc       *withdrawal.Service
	hub               *websocket.Hub
	logger            *slog.Logger
	netStatusMu       sync.Mutex
	netStatusCachedAt time.Time
	netStatusCached   map[string]any
}

func NewServer(
	cfg config.Config,
	repo *repository.Repository,
	redis *redisclient.Client,
	rpc *bitcoin.RPCClient,
	providerMgr *provider.Manager,
	solMgr *provider.SolanaManager,
	ratesSvc *rates.Service,
	priceFeed *rates.PriceFeed,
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
		providerMgr: providerMgr,
		solMgr:      solMgr,
		ratesSvc:    ratesSvc,
		priceFeed:   priceFeed,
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

	// Health & Public Node/Rates/Observability Endpoints
	r.Get("/health", s.handleHealth)
	r.Get("/health/bitcoin", s.handleHealthBitcoin)
	r.Get("/health/solana", s.handleHealthSolana)
	r.Get("/health/hyperevm", s.handleHealthHyperEVM)
	r.Get("/health/providers", s.handleHealthProviders)
	r.Get("/metrics", s.handleMetrics)
	r.Post("/api/v1/webhooks/solana", s.handleSolanaProviderWebhook)
	r.Get("/api/v1/health", s.handleHealth)
	r.Get("/api/v1/network/status", s.handleNetworkStatus)
	r.Get("/api/v1/rates", s.handleGetRates)
	r.Get("/api/v1/rates/live", s.handleGetLiveRates)
	r.Get("/api/v1/rates/stream", s.handleRatesSSE)

	// Google OAuth & Non-Custodial Wallet Auth Endpoints
	r.Group(func(ogr chi.Router) {
		ogr.Use(s.rateLimitByIP("auth", 20, time.Minute))
		ogr.Get("/api/v1/auth/config", s.handleAuthConfig)
		ogr.Get("/api/v1/auth/google/start", s.handleGoogleStart)
		ogr.Get("/api/v1/auth/google/callback", s.handleGoogleCallback)
		ogr.Post("/api/v1/auth/google/regtest-login", s.handleGoogleRegtestLogin)
		ogr.Post("/api/v1/auth/wallet/challenge", s.handleWalletAuthChallenge)
		ogr.Post("/api/v1/auth/wallet/login", s.handleWalletAuthLogin)
	})

	// Public White-Label Checkout Endpoints (no auth, zero secret exposure)
	r.Group(func(cr chi.Router) {
		cr.Use(s.rateLimitByIP("checkout", 60, time.Minute))
		cr.Get("/api/v1/checkout/{publicId}", s.handleGetCheckout)
		cr.Get("/api/v1/checkout/{publicId}/events", s.handleCheckoutSSE)
	})

	// Regtest-only Mining & Faucet Helpers (strictly blocked on Signet & Mainnet)
	r.Group(func(rr chi.Router) {
		rr.Use(s.rateLimitByIP("regtest", 30, time.Minute))
		rr.Post("/api/v1/regtest/mine", s.handleRegtestMine)
		rr.Post("/api/v1/regtest/faucet", s.handleRegtestFaucet)
	})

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
		ar.Get("/api/v1/wallets", s.handleListWallets)
		ar.Post("/api/v1/wallets", s.handleAddWallet)
		ar.Post("/api/v1/wallets/{id}/activate", s.handleActivateWallet)
		ar.Delete("/api/v1/wallets/{id}", s.handleDeleteWallet)
		ar.Get("/api/v1/wallets/me", s.handleGetMyWallet)
		ar.Post("/api/v1/wallets/addresses/next", s.handleNextReceiveAddress)
		ar.Get("/api/v1/wallets/addresses", s.handleListWalletAddresses)
		ar.Get("/api/v1/wallets/utxos", s.handleListUTXOs)

		// Non-Custodial Solana Watch-Only Wallets & Multi-Chain Balances/Invoices
		ar.Post("/api/v1/solana/wallets/register", s.handleRegisterSolanaWallet)
		ar.Get("/api/v1/solana/wallets", s.handleListSolanaWallets)
		ar.Get("/api/v1/solana/blockhash", s.handleSolanaLatestBlockhash)
		ar.With(s.rateLimitByUser("withdraw", 10, time.Minute)).Post("/api/v1/solana/broadcast", s.handleSolanaBroadcast)
		ar.Post("/api/v1/hyperevm/wallets/register", s.handleRegisterHyperEVMWallet)
		ar.Get("/api/v1/hyperevm/wallets", s.handleListHyperEVMWallets)
		ar.Get("/api/v1/hyperevm/fee-params", s.handleHyperEVMFeeParams)
		ar.With(s.rateLimitByUser("withdraw", 10, time.Minute)).Post("/api/v1/hyperevm/broadcast", s.handleHyperEVMBroadcast)
		ar.Get("/api/v1/multi-chain/balances", s.handleListMultiChainBalances)
		ar.Get("/api/v1/multi-chain/invoices", s.handleListMultiChainInvoices)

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
		ar.With(s.rateLimitByUser("withdraw", 10, time.Minute)).Post("/api/v1/withdrawals/prepare", s.handlePrepareWithdrawal)
		ar.With(s.rateLimitByUser("withdraw", 10, time.Minute)).Post("/api/v1/withdrawals/{id}/broadcast", s.handleBroadcastWithdrawal)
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
		ar.With(s.rateLimitByUser("webhook_trigger", 15, time.Minute)).Post("/api/v1/webhooks/endpoints/{id}/test", s.handleTestWebhookEndpoint)
		ar.Get("/api/v1/webhooks/deliveries", s.handleListWebhookDeliveries)
		ar.With(s.rateLimitByUser("webhook_trigger", 15, time.Minute)).Post("/api/v1/webhooks/deliveries/{id}/retry", s.handleRetryWebhookDelivery)

		ar.Get("/api/v1/merchant/branding", s.handleGetBranding)
		ar.Put("/api/v1/merchant/branding", s.handleUpdateBranding)
		ar.Get("/api/v1/settings/notifications", s.handleGetNotificationPrefs)
		ar.Put("/api/v1/settings/notifications", s.handleUpdateNotificationPrefs)
		ar.Get("/api/v1/audit-logs", s.handleListAuditLogs)

		ar.Route("/api/v1/admin", func(adm chi.Router) {
			adm.Use(s.requireAdmin)
			adm.Use(s.rateLimitByUser("admin", 60, time.Minute))
			adm.Get("/platform-fees", s.handleAdminPlatformFees)
			adm.Get("/users", s.handleAdminListUsers)
			adm.With(s.rateLimitByUser("admin_mutate", 20, time.Minute)).Patch("/users/{id}/status", s.handleAdminUpdateUserStatus)
		})
	})

	// Merchant Gateway Public REST API (/v1/*)
	r.Route("/v1", func(vr chi.Router) {
		vr.Get("/assets/currencies/{filename}", s.handleCurrencyIconAsset)
		vr.With(s.requireAPIKey("")).Get("/currencies", s.handleGatewayListCurrencies)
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

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store, private")
		w.Header().Set("Pragma", "no-cache")

		u, ok := auth.SessionUserFromContext(r.Context())
		if !ok || u.UserID == uuid.Nil || !s.cfg.IsAdminEmail(u.Email) {
			if ok && u.UserID != uuid.Nil && s.repo != nil {
				_ = s.repo.InsertAudit(r.Context(), repository.AuditLogInput{
					UserID:       &u.UserID,
					MerchantID:   &u.MerchantID,
					Network:      s.cfg.Network,
					ActorType:    "user",
					ActorID:      u.UserID.String(),
					Action:       "admin.access_denied",
					ResourceType: "admin_route",
					ResourceID:   r.URL.Path,
					IPAddress:    s.clientIPString(r),
					UserAgent:    r.UserAgent(),
					Metadata:     map[string]any{"method": r.Method},
				})
			}
			writeError(w, http.StatusForbidden, "forbidden", "Admin privileges required")
			return
		}
		next.ServeHTTP(w, r)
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
				s.writeInternalError(w, r, "allowlist_error", err)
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

			// Sliding/fixed window rate limit per API Key ID (configurable via API_KEY_RATE_LIMIT_PER_MIN, default 300/min)
			keyLimit := int64(s.cfg.APIKeyRateLimitPerMin)
			if keyLimit <= 0 {
				keyLimit = 300
			}
			allowed, _, _ := s.redis.AllowRateLimit(r.Context(), "rl:apikey:"+authKey.KeyID, keyLimit, time.Minute)
			if !allowed {
				w.Header().Set("Retry-After", "60")
				writeError(w, http.StatusTooManyRequests, "rate_limited", "API rate limit exceeded")
				return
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

func (s *Server) rateLimitByIP(scope string, limit int64, window time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := s.clientIPString(r)
			if ip == "" {
				ip = "unknown"
			}
			allowed, _, _ := s.redis.AllowRateLimit(r.Context(), "rl:ip:"+scope+":"+ip, limit, window)
			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(int(window.Seconds())))
				writeError(w, http.StatusTooManyRequests, "rate_limited", "Too many requests; please try again shortly")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) rateLimitByUser(scope string, limit int64, window time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := s.clientIPString(r)
			if u, ok := auth.SessionUserFromContext(r.Context()); ok {
				key = u.UserID.String()
			}
			allowed, _, _ := s.redis.AllowRateLimit(r.Context(), "rl:user:"+scope+":"+key, limit, window)
			if !allowed {
				w.Header().Set("Retry-After", strconv.Itoa(int(window.Seconds())))
				writeError(w, http.StatusTooManyRequests, "rate_limited", "Too many requests; please try again shortly")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func (s *Server) clientIPString(r *http.Request) string {
	ip := security.ExtractClientIP(r, s.cfg.TrustedProxyCIDRs)
	if ip == nil {
		return ""
	}
	return ip.String()
}

func (s *Server) isHTTPS(r *http.Request) bool {
	if s.cfg.Network == "mainnet" ||
		strings.HasPrefix(strings.ToLower(s.cfg.PublicBaseURL), "https://") ||
		strings.HasPrefix(strings.ToLower(s.cfg.AllowedOrigin), "https://") {
		return true
	}
	if r.TLS != nil {
		return true
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		host = strings.TrimSpace(r.RemoteAddr)
	}
	remoteIP := net.ParseIP(host)
	if remoteIP != nil {
		for _, cidr := range s.cfg.TrustedProxyCIDRs {
			if cidr.Contains(remoteIP) {
				return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
			}
		}
	}
	return false
}

func (s *Server) writeInternalError(w http.ResponseWriter, r *http.Request, code string, err error) {
	if s.logger != nil && err != nil {
		s.logger.Error("internal_handler_error", slog.String("code", code), slog.String("path", r.URL.Path), slog.String("error", err.Error()))
	}
	writeError(w, http.StatusInternalServerError, code, "Internal server error")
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
