package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/config"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFinanceScopeWiringBothHandlerMounts prova que as duas montagens do
// binário (onboarding dev e padrão) passam pelo middleware de escopo
// financeiro (#261): com o wiring correto, a rota responde 200; sem ele, o
// repositório fail-closed responderia 503 FINANCE_SCOPE_UNAVAILABLE.
func TestFinanceScopeWiringBothHandlerMounts(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	repo, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	provisioned, err := repo.Onboard(ctx, identity.DevelopmentRequest("fin261-wiring-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupAuth01D1Tenant(t, admin, provisioned.TenantID) })

	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	base := config.Config{
		Env:                 "production",
		EnableDevOnboarding: false,
		PostgresDSN:         dsn,
		RedisAddr:           "127.0.0.1:1",
		RabbitMQURL:         "amqp://amparius:amparius@127.0.0.1:1/",
		ReadinessTimeout:    500 * time.Millisecond,
		AuthSigningKeySeed:  base64.StdEncoding.EncodeToString(priv.Seed()),
		AuthSigningKeyID:    "kid-fin261-wiring",
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	build := func(cfg config.Config) http.Handler {
		t.Helper()
		handler, closeHandler, err := buildHandler(ctx, cfg, logger, nil)
		if err != nil {
			t.Fatalf("buildHandler (env=%s dev=%v): %v", cfg.Env, cfg.EnableDevOnboarding, err)
		}
		t.Cleanup(closeHandler)
		return handler
	}
	standard := build(base)
	devCfg := base
	devCfg.Env = "development"
	devCfg.EnableDevOnboarding = true
	dev := build(devCfg)

	password := "Fin261-Wiring-" + uuid.NewString()
	ctxTenant := db.WithTenant(ctx, provisioned.TenantID)
	bootstrapToken, _, err := repo.IssueCredentialToken(ctxTenant, provisioned.OwnerUserID, "bootstrap", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(standard)
	t.Cleanup(server.Close)
	status, body, raw := doAuthRequest(t, server.Client(), http.MethodPost, server.URL+"/v1/auth/bootstrap/complete",
		map[string]any{"token": bootstrapToken, "password": password, "companyId": provisioned.CompanyID.String()}, "", "")
	if status != http.StatusOK {
		t.Fatalf("bootstrap/complete = %d: %s", status, raw)
	}
	token := asString(t, body, "accessToken")

	for name, handler := range map[string]http.Handler{"padrão": standard, "dev": dev} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/finance/titles", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items"`) {
			t.Fatalf("montagem %s: GET /v1/finance/titles = %d %s; esperava 200 com escopo resolvido", name, rec.Code, rec.Body.String())
		}
	}

	// Sem o Bearer o middleware de autenticação responde antes; a rota existe
	// nas duas montagens e não vira 404.
	for name, handler := range map[string]http.Handler{"padrão": standard, "dev": dev} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/finance/titles", nil))
		if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), `"code":"AUTHENTICATION_REQUIRED"`) {
			t.Fatalf("montagem %s sem auth = %d %s", name, rec.Code, rec.Body.String())
		}
	}
}
