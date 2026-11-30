package controlplane

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/entitlement"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestVisibleModulesEndpointWithControlPlanePostgres roda a rota completa
// GET /v1/users/me/visible-modules contra o PostgreSQL real do control plane
// (AMPA_CONTROL_POSTGRES_DSN), com licenças reais: funeral e inventory ativos
// para a empresa. Prova por papel que manager/operator recebem só os seus
// módulos (sem identity) e que inventory não sai sem permissão de leitura.
func TestVisibleModulesEndpointWithControlPlanePostgres(t *testing.T) {
	dsn := os.Getenv("AMPA_CONTROL_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_CONTROL_POSTGRES_DSN não definido")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)

	var role string
	var bypass bool
	if err := database.WithTenantTx(db.WithTenant(ctx, uuid.New()), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper OR rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&role, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if bypass {
		t.Fatalf("integração exige papel sem SUPERUSER/BYPASSRLS; role=%s bypass=%v", role, bypass)
	}

	service, err := entitlement.NewService(database)
	if err != nil {
		t.Fatal(err)
	}
	tenantID, companyID := uuid.New(), uuid.New()
	t.Cleanup(func() {
		cleanupCtx := db.WithTenant(context.Background(), tenantID)
		if err := database.WithTenantTx(cleanupCtx, func(ctx context.Context, tx pgx.Tx) error {
			for _, statement := range []string{
				"DELETE FROM entitlement.license_assignment WHERE tenant_id = $1",
				"DELETE FROM entitlement.license_pool WHERE tenant_id = $1",
			} {
				if _, err := tx.Exec(ctx, statement, tenantID); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Errorf("cleanup control plane: %v", err)
		}
	})

	tenantCtx := db.WithTenant(ctx, tenantID)
	for _, module := range []string{entitlement.ModuleFuneral, entitlement.ModuleInventory} {
		if err := service.SetModuleQuota(tenantCtx, module, 2); err != nil {
			t.Fatalf("quota %s: %v", module, err)
		}
		from := time.Now().UTC().Truncate(24 * time.Hour)
		if _, err := service.Activate(tenantCtx, uuid.New(), entitlement.ActivateInput{
			ModuleCode: module, CompanyID: companyID, Origin: entitlement.OriginAdmin, ValidFrom: &from,
		}); err != nil {
			t.Fatalf("ativar %s: %v", module, err)
		}
	}

	policy, err := platformauth.DefaultRolePolicy()
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string][]string{
		"owner":    {"identity", "party", "catalog", "finance", "funeral"},
		"manager":  {"party", "catalog", "finance", "funeral"},
		"operator": {"party", "catalog", "finance", "funeral"},
	}
	for roleName, want := range cases {
		t.Run(roleName, func(t *testing.T) {
			principal := principalWithRoles(roleName)
			principal.TenantID = tenantID
			principal.CompanyID = companyID
			mux := visibleModulesMux(t, service, fixedGate{principal: principal, policy: &policy})
			req := httptest.NewRequest(http.MethodGet, "/v1/users/me/visible-modules", nil)
			req.Header.Set("Authorization", "Bearer token")
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			var payload struct {
				Modules []string `json:"modules"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if len(payload.Modules) != len(want) {
				t.Fatalf("papel %s: módulos %v, esperado %v", roleName, payload.Modules, want)
			}
			for i := range want {
				if payload.Modules[i] != want[i] {
					t.Fatalf("papel %s: módulos %v, esperado %v", roleName, payload.Modules, want)
				}
			}
			for _, module := range payload.Modules {
				if module == entitlement.ModuleInventory {
					t.Fatalf("papel %s recebeu inventory, que não tem permissão de leitura: %v", roleName, payload.Modules)
				}
			}
		})
	}
}
