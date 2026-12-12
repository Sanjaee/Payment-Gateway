package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"btc-gateway/api/internal/auth"
	"btc-gateway/api/internal/config"
	"btc-gateway/api/internal/repository"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

func newAdminTestServer(adminEmails ...string) *Server {
	return &Server{
		cfg: config.Config{
			Network:     "signet",
			AdminEmails: adminEmails,
		},
	}
}

func TestRequireAdminMiddleware(t *testing.T) {
	srv := newAdminTestServer("admin@example.com")
	nextCalled := false
	protected := srv.requireAdmin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}))

	// 1. No session user in context -> 403
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	rec := httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || nextCalled {
		t.Fatalf("expected 403 and handler skipped without session, got %d (called=%v)", rec.Code, nextCalled)
	}
	if got := rec.Header().Get("Cache-Control"); !strings.Contains(got, "no-store") {
		t.Fatalf("expected Cache-Control no-store, got %q", got)
	}

	// 2. Authenticated non-admin -> 403
	nonAdminCtx := auth.WithSessionUser(context.Background(), auth.SessionUser{
		UserID:     uuid.New(),
		MerchantID: uuid.New(),
		Email:      "merchant@example.com",
	})
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil).WithContext(nonAdminCtx)
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || nextCalled {
		t.Fatalf("expected 403 for non-admin, got %d (called=%v)", rec.Code, nextCalled)
	}

	// 3. Authenticated admin (case-insensitive) -> 200
	adminCtx := auth.WithSessionUser(context.Background(), auth.SessionUser{
		UserID:     uuid.New(),
		MerchantID: uuid.New(),
		Email:      "Admin@Example.com",
	})
	req = httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil).WithContext(adminCtx)
	rec = httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !nextCalled {
		t.Fatalf("expected 200 for admin, got %d (called=%v)", rec.Code, nextCalled)
	}
}

func TestHandleAdminListUsersValidationAndAuth(t *testing.T) {
	srv := newAdminTestServer("admin@example.com")

	// Non-admin direct call -> 403
	nonAdminCtx := auth.WithSessionUser(context.Background(), auth.SessionUser{
		UserID: uuid.New(),
		Email:  "user@example.com",
	})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil).WithContext(nonAdminCtx)
	rec := httptest.NewRecorder()
	srv.handleAdminListUsers(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin direct call, got %d", rec.Code)
	}

	adminCtx := auth.WithSessionUser(context.Background(), auth.SessionUser{
		UserID: uuid.New(),
		Email:  "admin@example.com",
	})
	badQueries := []string{
		"/api/v1/admin/users?status=superadmin",
		"/api/v1/admin/users?wallet=compromised",
		"/api/v1/admin/users?limit=999999",
		"/api/v1/admin/users?offset=-5",
		"/api/v1/admin/users?search=" + strings.Repeat("a", 101),
	}
	for _, target := range badQueries {
		req = httptest.NewRequest(http.MethodGet, target, nil).WithContext(adminCtx)
		rec = httptest.NewRecorder()
		srv.handleAdminListUsers(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for %s, got %d (%s)", target, rec.Code, rec.Body.String())
		}
	}
}

func TestHandleAdminUpdateUserStatusValidationAndAuth(t *testing.T) {
	srv := newAdminTestServer("admin@example.com")
	adminID := uuid.New()
	targetID := uuid.New()

	r := chi.NewRouter()
	r.Patch("/api/v1/admin/users/{id}/status", srv.handleAdminUpdateUserStatus)

	// 1. Non-admin -> 403
	nonAdminCtx := auth.WithSessionUser(context.Background(), auth.SessionUser{
		UserID: uuid.New(),
		Email:  "user@example.com",
	})
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/users/"+targetID.String()+"/status", strings.NewReader(`{"status":"suspended"}`)).WithContext(nonAdminCtx)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-admin mutation, got %d", rec.Code)
	}

	adminCtx := auth.WithSessionUser(context.Background(), auth.SessionUser{
		UserID: adminID,
		Email:  "admin@example.com",
	})

	// 2. Invalid UUID -> 400
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/admin/users/not-a-uuid/status", strings.NewReader(`{"status":"suspended"}`)).WithContext(adminCtx)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid UUID, got %d", rec.Code)
	}

	// 3. Unknown JSON field (mass-assignment attempt) -> 400
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/admin/users/"+targetID.String()+"/status", strings.NewReader(`{"status":"suspended","is_admin":true}`)).WithContext(adminCtx)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown JSON field, got %d", rec.Code)
	}

	// 4. Invalid status -> 400
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/admin/users/"+targetID.String()+"/status", strings.NewReader(`{"status":"deleted"}`)).WithContext(adminCtx)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid status, got %d", rec.Code)
	}

	// 5. Self-modification -> 400
	req = httptest.NewRequest(http.MethodPatch, "/api/v1/admin/users/"+adminID.String()+"/status", strings.NewReader(`{"status":"suspended"}`)).WithContext(adminCtx)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for self-modification, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestEscapeLikePattern(t *testing.T) {
	got := repository.EscapeLikePattern(`100%_admin\test`)
	want := `100\%\_admin\\test`
	if got != want {
		t.Fatalf("EscapeLikePattern mismatch: got %q, want %q", got, want)
	}
}
