package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/entitlement"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/config"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// visibleModulesTestGate é o Gate de teste do roteador real: bearer fixo e
// permissões pela DefaultRolePolicy (mesma do middleware de produção).
type visibleModulesTestGate struct {
	principal auth.Principal
	policy    auth.RolePolicy
}

func (g visibleModulesTestGate) Authenticate(_ context.Context, header string) (auth.Principal, error) {
	if header != "Bearer visible-modules-token" {
		return auth.Principal{}, auth.ErrInvalidBearer
	}
	return g.principal, nil
}

func (g visibleModulesTestGate) Allows(principal auth.Principal, permission auth.Permission) bool {
	return g.policy.Allows(principal.Roles, permission)
}

func (g visibleModulesTestGate) AllowsEffective(_ context.Context, principal auth.Principal, permission auth.Permission) (auth.EffectivePermission, error) {
	if !g.policy.Allows(principal.Roles, permission) {
		return auth.EffectivePermission{}, nil
	}
	return auth.EffectivePermission{Allowed: true, RecordScope: auth.RecordScopeAll}, nil
}

// TestVisibleModulesLegacyTenantWithoutAptaMatrix prova, no handler montado por
// buildHandler (o mesmo do binário), que um token vinculado a CNPJ em tenant
// sem matriz apta recebe lista vazia e não vê licença de outra empresa.
func TestVisibleModulesLegacyTenantWithoutAptaMatrix(t *testing.T) {
	appDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	controlDSN := os.Getenv("AMPA_CONTROL_POSTGRES_DSN")
	if appDSN == "" || adminDSN == "" || controlDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN, AMPA_TEST_POSTGRES_ADMIN_DSN e AMPA_CONTROL_POSTGRES_DSN são necessários")
	}
	ctx := context.Background()
	cell, err := db.New(ctx, appDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cell.Close)
	control, err := db.New(ctx, controlDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(control.Close)
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	repo, err := identity.NewRepository(cell)
	if err != nil {
		t.Fatal(err)
	}

	// A: tenant que receberá licença de Financeiro, depois degradado para
	// documento placeholder (sem matriz apta). B: outro tenant/empresa, com
	// Funeral, cuja licença não pode aparecer para A.
	a, err := repo.Onboard(ctx, identity.DevelopmentRequest("visible-modules-a-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupAuth01D1Tenant(t, admin, a.TenantID) })
	b, err := repo.Onboard(ctx, identity.DevelopmentRequest("visible-modules-b-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupAuth01D1Tenant(t, admin, b.TenantID) })

	service, err := entitlement.NewService(control)
	if err != nil {
		t.Fatal(err)
	}
	// B recebe o módulo opcional funeral; A não recebe opcional (só vê os
	// módulos core do catálogo, que independem de licença).
	if err := service.SetModuleQuota(db.WithTenant(ctx, b.TenantID), entitlement.ModuleFuneral, 2); err != nil {
		t.Fatal(err)
	}
	from := time.Now().UTC().Truncate(24 * time.Hour)
	if _, err := service.Activate(db.WithTenant(ctx, b.TenantID), uuid.New(), entitlement.ActivateInput{
		ModuleCode: entitlement.ModuleFuneral, CompanyID: b.CompanyID, Origin: entitlement.OriginAdmin, ValidFrom: &from,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := admin.Exec(ctx,
		`UPDATE identity.company SET document='00.000.000/0000-HML' WHERE tenant_id=$1 AND id=$2`,
		a.TenantID, a.CompanyID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx,
		`UPDATE identity.establishment SET document='00.000.000/0001-HML' WHERE tenant_id=$1 AND company_id=$2`,
		a.TenantID, a.CompanyID); err != nil {
		t.Fatal(err)
	}

	policy, err := auth.DefaultRolePolicy()
	if err != nil {
		t.Fatal(err)
	}
	principal := auth.Principal{
		Issuer: "test", Subject: a.OwnerUserID.String(), UserID: a.OwnerUserID,
		TenantID: a.TenantID, CompanyID: a.CompanyID, Roles: []string{"owner"}, MFAAuthenticated: true,
	}
	cfg := config.Config{
		Env:              "production",
		PostgresDSN:      appDSN,
		ControlPlaneDSN:  controlDSN,
		RedisAddr:        "127.0.0.1:1",
		RabbitMQURL:      "amqp://amparius:amparius@127.0.0.1:1/",
		ReadinessTimeout: 500 * time.Millisecond,
	}
	// O buildHandler só monta visible-modules quando o autenticador de tenant
	// existe e implementa ModuleAccessGate; o emissor real é construído com
	// esta seed, e o override abaixo troca só o Gate usado nas requisições.
	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AuthSigningKeySeed = base64.StdEncoding.EncodeToString(priv.Seed())
	cfg.AuthSigningKeyID = "kid-visible-modules-test"
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler, closeAll, err := buildHandler(ctx, cfg, logger, nil,
		func(options *httpserver.Options) {
			options.Authenticator = visibleModulesTestGate{principal: principal, policy: policy}
		})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeAll)

	getModules := func() []string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/users/me/visible-modules", nil)
		req.Header.Set("Authorization", "Bearer visible-modules-token")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("visible-modules: %d %s", rec.Code, rec.Body.String())
		}
		var payload struct {
			Modules []string `json:"modules"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("resposta inválida: %v (%s)", err, rec.Body.String())
		}
		return payload.Modules
	}

	modules := getModules()
	if len(modules) != 0 {
		t.Fatalf("tenant sem matriz apta não pode ver módulo operacional, veio %v", modules)
	}

	// Volta o documento de A para válido: agora os módulos core da própria
	// empresa aparecem e a licença de Funeral de B continua ausente.
	if _, err := admin.Exec(ctx,
		`UPDATE identity.company SET document='11.222.333/0001-81' WHERE tenant_id=$1 AND id=$2`,
		a.TenantID, a.CompanyID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx,
		`UPDATE identity.establishment SET document='11.222.333/0001-81' WHERE tenant_id=$1 AND company_id=$2`,
		a.TenantID, a.CompanyID); err != nil {
		t.Fatal(err)
	}
	modules = getModules()
	if len(modules) == 0 {
		t.Fatalf("tenant apta deveria ver os módulos core, veio lista vazia")
	}
	for _, module := range modules {
		if module == entitlement.ModuleFuneral {
			t.Fatalf("licença de Funeral de outra empresa vazou para A: %v", modules)
		}
	}
}
