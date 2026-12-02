package identity_test

import (
	"context"
	"os"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestRBAC01BResolveEffectivePermission prova, via a função Go que o
// middleware HTTP de fato chama (identity.Repository.ResolveEffectivePermission),
// os critérios de autorização efetiva da ADR 0056 §1/§3 (RBAC-01B / #146):
// soma de dois grupos, empresa A permitida e B negada, record_scope "all"
// vencendo "own" quando grupos divergem, isolamento entre dois tenants e a
// versão de permissão usada pela claim `pver`.
//
// Comando reproduzível (Postgres descartável, amparius_app NOSUPERUSER/
// NOBYPASSRLS):
//
//	go test ./internal/modules/identity/... -run TestRBAC01BResolveEffectivePermission -v -count=1
func TestRBAC01BResolveEffectivePermission(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN nao definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN nao definido")
	}

	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	var role string
	var bypass bool
	if err := database.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&role, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || bypass {
		t.Fatalf("teste precisa usar amparius_app sem BYPASSRLS; role=%s bypass=%v", role, bypass)
	}

	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}

	repository, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	tenant1, err := repository.Onboard(ctx, identity.DevelopmentRequest("rbac01b-t1-"+uuid.NewString()))
	if err != nil {
		t.Fatalf("onboard tenant 1: %v", err)
	}
	tenant2, err := repository.Onboard(ctx, identity.DevelopmentRequest("rbac01b-t2-"+uuid.NewString()))
	if err != nil {
		t.Fatalf("onboard tenant 2: %v", err)
	}

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		ids := []uuid.UUID{tenant1.TenantID, tenant2.TenantID}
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
			if _, err := adminPool.Exec(cleanupCtx, statement, ids); err != nil {
				t.Errorf("cleanup RBAC-01B (%s): %v", statement, err)
				return
			}
		}
	})

	ctx1 := db.WithTenant(ctx, tenant1.TenantID)
	ctx2 := db.WithTenant(ctx, tenant2.TenantID)
	appTx := func(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
		return database.WithTenantTx(ctx, fn)
	}

	companyB := uuid.Must(uuid.NewV7())
	if _, err := adminPool.Exec(ctx,
		`INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
		 VALUES ($1, $2, $3, $4, 'funeral', 'active')`,
		companyB, tenant1.TenantID, "cnpj-rbac01b-b-"+companyB.String(), "Empresa B RBAC-01B"); err != nil {
		t.Fatalf("criar segunda empresa: %v", err)
	}

	memberID := uuid.Must(uuid.NewV7())
	memberEmail := "member-" + memberID.String() + "@rbac01b.invalid"
	if _, err := adminPool.Exec(ctx,
		`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
		 VALUES ($1, $2, $3, 'Membro RBAC-01B', 'active')`,
		memberID, tenant1.TenantID, memberEmail); err != nil {
		t.Fatalf("criar usuario membro: %v", err)
	}

	createGroup := func(tx pgx.Tx, ctxc context.Context, tenantID uuid.UUID, code string) uuid.UUID {
		var id uuid.UUID
		if err := tx.QueryRow(ctxc,
			`INSERT INTO identity.access_group (tenant_id, code, name) VALUES ($1, $2, $3) RETURNING id`,
			tenantID, code, "Grupo "+code).Scan(&id); err != nil {
			t.Fatalf("criar grupo %s: %v", code, err)
		}
		return id
	}

	var financeGroupID, catalogGroupID, ownOnlyGroupID uuid.UUID
	if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
		financeGroupID = createGroup(tx, ctx, tenant1.TenantID, "rbac01b_finance")
		catalogGroupID = createGroup(tx, ctx, tenant1.TenantID, "rbac01b_catalog")
		ownOnlyGroupID = createGroup(tx, ctx, tenant1.TenantID, "rbac01b_own_only")

		grants := []struct {
			group   uuid.UUID
			module  string
			action  string
			company *uuid.UUID
			scope   string
		}{
			{financeGroupID, "finance", "read", nil, "all"},
			{catalogGroupID, "catalog", "read", nil, "all"},
			{financeGroupID, "funeral", "write", &companyB, "all"},
			{ownOnlyGroupID, "party", "read", nil, "own"},
		}
		for _, g := range grants {
			if _, err := tx.Exec(ctx,
				`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
				 VALUES ($1, $2, $3, $4, $5, $6)`,
				tenant1.TenantID, g.group, g.module, g.action, g.company, g.scope); err != nil {
				return err
			}
		}
		for _, groupID := range []uuid.UUID{financeGroupID, catalogGroupID} {
			if _, err := tx.Exec(ctx,
				`INSERT INTO identity.user_group (tenant_id, user_id, group_id) VALUES ($1, $2, $3)`,
				tenant1.TenantID, memberID, groupID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("preparar fixture: %v", err)
	}

	t.Run("1 soma de dois grupos", func(t *testing.T) {
		eff, err := repository.ResolveEffectivePermission(ctx1, tenant1.TenantID, memberID, tenant1.CompanyID, "finance", "read")
		if err != nil || !eff.Allowed || eff.RecordScope != platformauth.RecordScopeAll {
			t.Fatalf("finance:read deveria ser concedido via grupo finance, got=%+v err=%v", eff, err)
		}
		eff, err = repository.ResolveEffectivePermission(ctx1, tenant1.TenantID, memberID, tenant1.CompanyID, "catalog", "read")
		if err != nil || !eff.Allowed {
			t.Fatalf("catalog:read deveria ser concedido via grupo catalog, got=%+v err=%v", eff, err)
		}
		eff, err = repository.ResolveEffectivePermission(ctx1, tenant1.TenantID, memberID, tenant1.CompanyID, "funeral", "read")
		if err != nil || eff.Allowed {
			t.Fatalf("funeral:read nao foi concedido por nenhum grupo, deveria negar, got=%+v err=%v", eff, err)
		}
	})

	t.Run("2 empresa A permitida e B negada", func(t *testing.T) {
		eff, err := repository.ResolveEffectivePermission(ctx1, tenant1.TenantID, memberID, companyB, "funeral", "write")
		if err != nil || !eff.Allowed {
			t.Fatalf("funeral:write deveria valer na empresa B (concedida), got=%+v err=%v", eff, err)
		}
		eff, err = repository.ResolveEffectivePermission(ctx1, tenant1.TenantID, memberID, tenant1.CompanyID, "funeral", "write")
		if err != nil || eff.Allowed {
			t.Fatalf("funeral:write NAO deveria valer na empresa A, so foi concedida para B, got=%+v err=%v", eff, err)
		}
	})

	t.Run("3 record_scope own filtra, all ve tudo", func(t *testing.T) {
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.user_group (tenant_id, user_id, group_id) VALUES ($1, $2, $3)`,
				tenant1.TenantID, memberID, ownOnlyGroupID)
			return err
		}); err != nil {
			t.Fatalf("atribuir grupo own-only: %v", err)
		}
		eff, err := repository.ResolveEffectivePermission(ctx1, tenant1.TenantID, memberID, tenant1.CompanyID, "party", "read")
		if err != nil || !eff.Allowed || eff.RecordScope != platformauth.RecordScopeOwn {
			t.Fatalf("party:read deveria ser 'own' (unico grupo concede, e so em own), got=%+v err=%v", eff, err)
		}

		// Segundo grupo concedendo a MESMA permissao em 'all': o efetivo vira
		// 'all', porque grupos so somam acesso (ADR 0056 §1), nunca restringem.
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, record_scope)
				 VALUES ($1, $2, 'party', 'read', 'all')`,
				tenant1.TenantID, financeGroupID)
			return err
		}); err != nil {
			t.Fatalf("conceder party:read em all: %v", err)
		}
		eff, err = repository.ResolveEffectivePermission(ctx1, tenant1.TenantID, memberID, tenant1.CompanyID, "party", "read")
		if err != nil || !eff.Allowed || eff.RecordScope != platformauth.RecordScopeAll {
			t.Fatalf("party:read deveria virar 'all' quando outro grupo concede 'all', got=%+v err=%v", eff, err)
		}
	})

	t.Run("4 isolamento entre dois tenants", func(t *testing.T) {
		// Desde a migration 0051 o tenant novo nasce com o owner no grupo
		// owner; logo o ponto de isolamento é outro: o membro criado somente
		// no tenant1 não pode ser resolvido com o contexto do tenant2 (RLS),
		// e o owner do tenant2 não herda nenhum grupo do tenant1.
		eff, err := repository.ResolveEffectivePermission(ctx2, tenant2.TenantID, memberID, tenant2.CompanyID, "finance", "read")
		if err != nil {
			t.Fatalf("leitura sob o tenant2 não deveria falhar: %v", err)
		}
		if eff.Allowed {
			t.Fatalf("usuário do tenant1 não pode ter permissão no tenant2: %+v", eff)
		}

		eff, err = repository.ResolveEffectivePermission(ctx2, tenant2.TenantID, tenant2.OwnerUserID, tenant2.CompanyID, "finance", "read")
		if err != nil || !eff.Allowed {
			t.Fatalf("owner do tenant2 deveria ter o grupo owner semeado no próprio tenant, got=%+v err=%v", eff, err)
		}

		// Tentar resolver o usuário do tenant1 informando o tenant2 no
		// contexto deve falhar fail-closed (tenant do contexto diverge).
		if _, err := repository.ResolveEffectivePermission(ctx2, tenant1.TenantID, memberID, tenant1.CompanyID, "finance", "read"); err == nil {
			t.Fatal("resolver com tenant do contexto diferente do tenant solicitado deveria falhar")
		}
	})

	t.Run("5 permission_version e has-any", func(t *testing.T) {
		version, err := repository.PermissionVersion(ctx1, tenant1.TenantID, memberID)
		if err != nil {
			t.Fatalf("ler permission_version: %v", err)
		}
		if version < 1 {
			t.Fatalf("permission_version deveria ser >= 1 apos os vinculos criados, veio %d", version)
		}

		hasAny, err := repository.HasAnyEffectivePermission(ctx1, tenant1.TenantID, memberID)
		if err != nil || !hasAny {
			t.Fatalf("membro com grupos atribuidos deveria ter ao menos uma permissao efetiva, got=%v err=%v", hasAny, err)
		}

		loneUserID := uuid.Must(uuid.NewV7())
		if _, err := adminPool.Exec(ctx,
			`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
			 VALUES ($1, $2, $3, 'Sem Grupo RBAC-01B', 'active')`,
			loneUserID, tenant1.TenantID, "lone-"+loneUserID.String()+"@rbac01b.invalid"); err != nil {
			t.Fatalf("criar usuario sem grupo: %v", err)
		}
		hasAny, err = repository.HasAnyEffectivePermission(ctx1, tenant1.TenantID, loneUserID)
		if err != nil || hasAny {
			t.Fatalf("usuario sem nenhum grupo nao deveria ter permissao efetiva, got=%v err=%v", hasAny, err)
		}
	})
}
