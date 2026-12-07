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
	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// serviceAsGate adapta *platformauth.Service (com SetEffectivePermissions já
// plugado) para ModuleAccessGate, chamando exatamente o método que o
// middleware real usa (AllowsEffective) — não uma cópia da lógica.
type serviceAsGate struct {
	service *platformauth.Service
}

func (g serviceAsGate) AllowsEffective(ctx context.Context, principal platformauth.Principal, permission platformauth.Permission) (platformauth.EffectivePermission, error) {
	return g.service.AllowsEffective(ctx, principal, permission)
}

// TestVisibleModulesGroupPermissionRLSAcrossTenants é o D1 pedido pelo Líder
// no reteste do PR #206 (docs/qa/pr206-visible-modules-group-permission-parecer.md):
// prova o cenário do defeito original (hml) — permissão só por grupo, nunca
// por role — contra o resolver REAL (identity.Repository.ResolveEffectivePermission,
// plugado em *platformauth.Service via SetEffectivePermissions) e sob RLS
// real, com DOIS tenants: o grupo do tenant A nunca dá o módulo a um usuário
// do tenant B, mesmo pedindo o mesmo module_code/action.
//
// Requer os dois bancos descartáveis (o mesmo Postgres, dois databases):
// identity em AMPA_TEST_POSTGRES_DSN/AMPA_TEST_POSTGRES_ADMIN_DSN e o control
// plane em AMPA_CONTROL_POSTGRES_DSN/AMPA_CONTROL_POSTGRES_ADMIN_DSN. Sem
// qualquer um dos quatro, o teste pula explicitamente (nunca finge PASS).
func TestVisibleModulesGroupPermissionRLSAcrossTenants(t *testing.T) {
	identityDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	identityAdminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	controlDSN := os.Getenv("AMPA_CONTROL_POSTGRES_DSN")
	controlAdminDSN := os.Getenv("AMPA_CONTROL_POSTGRES_ADMIN_DSN")
	if identityDSN == "" || identityAdminDSN == "" || controlDSN == "" || controlAdminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN/_ADMIN_DSN e AMPA_CONTROL_POSTGRES_DSN/_ADMIN_DSN não definidos")
	}

	ctx := context.Background()

	identityDB, err := db.New(ctx, identityDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(identityDB.Close)

	var role string
	var bypass bool
	if err := identityDB.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&role, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || bypass {
		t.Fatalf("teste precisa de amparius_app sem BYPASSRLS; role=%s bypass=%v", role, bypass)
	}

	identityAdminPool, err := pgxpool.New(ctx, identityAdminDSN)
	if err != nil {
		t.Fatal(err)
	}

	controlDB, err := db.New(ctx, controlDSN)
	if err != nil {
		identityAdminPool.Close()
		t.Fatal(err)
	}
	t.Cleanup(controlDB.Close)

	controlAdminPool, err := pgxpool.New(ctx, controlAdminDSN)
	if err != nil {
		identityAdminPool.Close()
		t.Fatal(err)
	}

	repository, err := identity.NewRepository(identityDB)
	if err != nil {
		identityAdminPool.Close()
		controlAdminPool.Close()
		t.Fatal(err)
	}
	entitlementService, err := entitlement.NewService(controlDB)
	if err != nil {
		identityAdminPool.Close()
		controlAdminPool.Close()
		t.Fatal(err)
	}

	tenantA, err := repository.Onboard(ctx, identity.DevelopmentRequest("apr1-rls-a-"+uuid.NewString()))
	if err != nil {
		t.Fatalf("onboard tenant A: %v", err)
	}
	tenantB, err := repository.Onboard(ctx, identity.DevelopmentRequest("apr1-rls-b-"+uuid.NewString()))
	if err != nil {
		t.Fatalf("onboard tenant B: %v", err)
	}

	t.Cleanup(func() {
		defer identityAdminPool.Close()
		cleanupCtx := context.Background()
		ids := []uuid.UUID{tenantA.TenantID, tenantB.TenantID}
		for _, statement := range []string{
			`DELETE FROM identity.login_audit WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.establishment WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])`,
		} {
			if _, err := identityAdminPool.Exec(cleanupCtx, statement, ids); err != nil {
				t.Errorf("cleanup identity (%s): %v", statement, err)
				return
			}
		}
	})
	t.Cleanup(func() {
		defer controlAdminPool.Close()
		cleanupCtx := context.Background()
		for _, tenantID := range []uuid.UUID{tenantA.TenantID, tenantB.TenantID} {
			tx, err := controlAdminPool.Begin(cleanupCtx)
			if err != nil {
				t.Errorf("abrir cleanup control plane: %v", err)
				return
			}
			if _, err := tx.Exec(cleanupCtx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID.String()); err == nil {
				for _, statement := range []string{
					"DELETE FROM entitlement.mutation_idempotency WHERE tenant_id = $1",
					"DELETE FROM entitlement.user_quota WHERE tenant_id = $1",
					"DELETE FROM entitlement.license_assignment WHERE tenant_id = $1",
					"DELETE FROM entitlement.license_pool WHERE tenant_id = $1",
				} {
					if _, err = tx.Exec(cleanupCtx, statement, tenantID); err != nil {
						break
					}
				}
			}
			if err == nil {
				err = tx.Commit(cleanupCtx)
			} else {
				_ = tx.Rollback(cleanupCtx)
			}
			if err != nil {
				t.Errorf("cleanup control plane tenant %s: %v", tenantID, err)
			}
		}
	})

	// finance é módulo core (entitlement/read.go): sempre 'active' por
	// desenho, sem precisar de ativação de licença — a visibilidade real
	// depende só da permissão, que é o que este teste prova.

	// Usuário SEM role estático no tenant A, com finance:read só por grupo
	// (ADR 0056) — reproduz o aprovador.homolog0612 do achado em hml.
	memberID := uuid.Must(uuid.NewV7())
	memberEmail := "apr1-member-" + memberID.String() + "@rls.invalid"
	if _, err := identityAdminPool.Exec(ctx,
		`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
		 VALUES ($1, $2, $3, 'Aprovador APR-1 RLS', 'active')`,
		memberID, tenantA.TenantID, memberEmail); err != nil {
		t.Fatalf("criar usuário sem role: %v", err)
	}

	ctxA := db.WithTenant(ctx, tenantA.TenantID)
	if err := identityDB.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		var groupID uuid.UUID
		if err := tx.QueryRow(ctx,
			`INSERT INTO identity.access_group (tenant_id, code, name) VALUES ($1, $2, $3) RETURNING id`,
			tenantA.TenantID, "apr1_finance_"+uuid.NewString(), "Grupo APR-1 Finance").Scan(&groupID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
			 VALUES ($1, $2, 'finance', 'read', NULL, 'all')`,
			tenantA.TenantID, groupID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO identity.user_group (tenant_id, user_id, group_id) VALUES ($1, $2, $3)`,
			tenantA.TenantID, memberID, groupID)
		return err
	}); err != nil {
		t.Fatalf("conceder finance:read por grupo no tenant A: %v", err)
	}

	service := buildServiceWithResolver(t, repository)
	gate := serviceAsGate{service: service}

	principalA := platformauth.Principal{
		Subject: "apr1-a", UserID: memberID, TenantID: tenantA.TenantID, CompanyID: tenantA.CompanyID,
		Roles: nil, MFAAuthenticated: true,
	}
	items := []entitlement.Entitlement{{ModuleCode: entitlement.ModuleFinance, Status: entitlement.StatusActive}}

	t.Run("usuário sem role com finance:read por grupo vê o módulo na própria empresa", func(t *testing.T) {
		got, err := VisibleModules(db.WithTenant(ctx, tenantA.TenantID), items, principalA, gate)
		if err != nil {
			t.Fatalf("erro inesperado: %v", err)
		}
		if len(got) != 1 || got[0] != entitlement.ModuleFinance {
			t.Fatalf("esperado [finance], obtido %v", got)
		}
	})

	t.Run("o mesmo grupo não dá o módulo a um usuário do tenant B (RLS)", func(t *testing.T) {
		// Usuário real do tenant B, criado sem nenhum grupo atribuído (o
		// owner não serve: a migration 0051 semeia o owner com o grupo
		// 'owner', que já concede finance:read por si só e mascararia o
		// teste). Pede a MESMA permissão finance:read; o grupo criado no
		// tenant A nunca deve aparecer na resolução, porque group_permission
		// é filtrada por RLS pelo tenant do contexto (db.WithTenant), nunca
		// por um JOIN explícito no código Go que pudesse ser esquecido.
		loneUserID := uuid.Must(uuid.NewV7())
		if _, err := identityAdminPool.Exec(ctx,
			`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
			 VALUES ($1, $2, $3, 'Sem Grupo Tenant B', 'active')`,
			loneUserID, tenantB.TenantID, "apr1-lone-"+loneUserID.String()+"@rls.invalid"); err != nil {
			t.Fatalf("criar usuário sem grupo no tenant B: %v", err)
		}
		principalB := platformauth.Principal{
			Subject: "apr1-b", UserID: loneUserID, TenantID: tenantB.TenantID, CompanyID: tenantB.CompanyID,
			Roles: nil, MFAAuthenticated: true,
		}
		got, err := VisibleModules(db.WithTenant(ctx, tenantB.TenantID), items, principalB, gate)
		if err != nil {
			t.Fatalf("erro inesperado: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("usuário do tenant B não deveria ver finance via grupo do tenant A, obtido %v", got)
		}
	})

	t.Run("owner do tenant A segue autorizado pelo grupo owner semeado, sem regressão", func(t *testing.T) {
		principalOwnerA := platformauth.Principal{
			Subject: "apr1-owner-a", UserID: tenantA.OwnerUserID, TenantID: tenantA.TenantID, CompanyID: tenantA.CompanyID,
			Roles: []string{"owner"}, MFAAuthenticated: true,
		}
		got, err := VisibleModules(db.WithTenant(ctx, tenantA.TenantID), items, principalOwnerA, gate)
		if err != nil {
			t.Fatalf("erro inesperado: %v", err)
		}
		if len(got) != 1 || got[0] != entitlement.ModuleFinance {
			t.Fatalf("owner do tenant A deveria ver finance (grupo owner semeado), obtido %v", got)
		}
	})

	t.Run("fim-a-fim via HTTP: GET /v1/users/me/visible-modules do usuário do tenant A", func(t *testing.T) {
		httpGate := fixedGate{principal: principalA}
		mux := visibleModulesMux(t, entitlementReaderForCompany{service: entitlementService}, struct {
			platformauth.Gate
			ModuleAccessGate
		}{Gate: httpGate, ModuleAccessGate: gate})
		req := httptest.NewRequest(http.MethodGet, "/v1/users/me/visible-modules", nil)
		req.Header.Set("Authorization", "Bearer token")
		req = req.WithContext(db.WithTenant(req.Context(), tenantA.TenantID))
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
		if len(payload.Modules) != 1 || payload.Modules[0] != entitlement.ModuleFinance {
			t.Fatalf("módulos do usuário do tenant A: %v", payload.Modules)
		}
	})
}

// buildServiceWithResolver monta um *platformauth.Service mínimo (stubs de
// OIDC/MFA/subject/company nunca exercidos neste teste, que chama
// AllowsEffective diretamente) só para plugar o resolver real via
// SetEffectivePermissions, exatamente como cmd/api/main.go faz em produção.
func buildServiceWithResolver(t *testing.T, repository *identity.Repository) *platformauth.Service {
	t.Helper()
	policy, err := platformauth.DefaultRolePolicy()
	if err != nil {
		t.Fatal(err)
	}
	service, err := platformauth.NewService(
		platformauth.OIDCVerifierFunc(func(context.Context, string) (platformauth.OIDCIdentity, error) {
			return platformauth.OIDCIdentity{}, platformauth.ErrAuthenticationUnavailable
		}),
		nil,
		subjectResolverStub{},
		companyResolverStub{},
		policy,
		nil,
		platformauth.MFAPolicyDisabled,
	)
	if err != nil {
		t.Fatal(err)
	}
	service.SetEffectivePermissions(repository)
	return service
}

type subjectResolverStub struct{}

func (subjectResolverStub) ResolveSubject(context.Context, uuid.UUID, string) (platformauth.SubjectRecord, error) {
	return platformauth.SubjectRecord{}, platformauth.ErrAuthenticationUnavailable
}

type companyResolverStub struct{}

func (companyResolverStub) CompanyBelongsToTenant(context.Context, uuid.UUID, uuid.UUID) (bool, error) {
	return false, platformauth.ErrAuthenticationUnavailable
}

// entitlementReaderForCompany adapta entitlement.Service a VisibleModulesReader.
type entitlementReaderForCompany struct {
	service *entitlement.Service
}

func (r entitlementReaderForCompany) ListForCompany(ctx context.Context, companyID uuid.UUID, at time.Time, cursor string, limit int) (entitlement.EntitlementPage, error) {
	return r.service.ListForCompany(ctx, companyID, at, cursor, limit)
}
