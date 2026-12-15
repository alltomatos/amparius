package identity_test

import (
	"context"
	"os"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestMigration0077BackfillFinanceReversePaymentP3 reproduz as sondas do
// parecer de reprovação (docs/qa/f2-estorno-284-backend-parecer-2026-12-14.md,
// P3): migrations/0077_finance_payment_reversal.sql concede
// finance:reverse_payment a owner/admin sem duplicar a linha para
// company_id NULL (UNIQUE não bloqueia NULL=NULL), cobrindo os 4 cenários
// exigidos: tenant com/sem concessão prévia, tenant novo, reaplicação da
// migration e preservação da concessão original pelo Down.
func TestMigration0077BackfillFinanceReversePaymentP3(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido")
	}

	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	repository, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	countFinanceReversePermission := func(tenantID, groupID uuid.UUID) int {
		var count int
		if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM identity.group_permission
			WHERE tenant_id=$1 AND group_id=$2 AND module_code='finance' AND action='reverse_payment'
			  AND company_id IS NULL AND record_scope='all'`, tenantID, groupID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	// seed_rbac_groups é bootstrap administrativo (SECURITY DEFINER); como em
	// rbac01a_integration_test.go, repository.Onboard não a chama, então o
	// teste a executa pelo pool admin depois de cada Onboard. O onboarding cria
	// apenas o papel owner; o papel admin é criado como fixture para que a
	// semente materialize também o grupo admin e o backfill seja provado nos
	// dois grupos (owner e admin), como no parecer.
	seedAsAdmin := func(tenantID uuid.UUID) {
		t.Helper()
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.role (tenant_id, code, name)
			VALUES ($1, 'admin', 'Administrador')
			ON CONFLICT (tenant_id, code) DO NOTHING`, tenantID); err != nil {
			t.Fatalf("criar papel admin (fixture): %v", err)
		}
		if _, err := adminPool.Exec(ctx, `SELECT identity.seed_rbac_groups($1)`, tenantID); err != nil {
			t.Fatalf("seed_rbac_groups: %v", err)
		}
	}
	groupID := func(tenantID uuid.UUID, code string) uuid.UUID {
		var id uuid.UUID
		if err := adminPool.QueryRow(ctx, `SELECT id FROM identity.access_group WHERE tenant_id=$1 AND code=$2`,
			tenantID, code).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}

	// Cenário 1: tenant SEM concessão prévia (simula estado pré-migration:
	// remove a linha que o seed_rbac_groups já atualizado criaria) — o
	// backfill deve conceder exatamente uma linha a owner e a admin.
	tenant1, err := repository.Onboard(ctx, identity.DevelopmentRequest("mig0077-t1-"+uuid.NewString()))
	if err != nil {
		t.Fatalf("onboard tenant 1: %v", err)
	}
	seedAsAdmin(tenant1.TenantID)
	ownerID1 := groupID(tenant1.TenantID, "owner")
	adminID1 := groupID(tenant1.TenantID, "admin")
	if _, err := adminPool.Exec(ctx, `DELETE FROM identity.group_permission
		WHERE tenant_id=$1 AND module_code='finance' AND action='reverse_payment'`, tenant1.TenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := adminPool.Exec(ctx, `SELECT identity.grant_finance_reverse_payment($1)`, tenant1.TenantID); err != nil {
		t.Fatalf("backfill tenant sem concessão prévia: %v", err)
	}
	if got := countFinanceReversePermission(tenant1.TenantID, ownerID1); got != 1 {
		t.Fatalf("owner deveria ter exatamente 1 linha de finance:reverse_payment, got %d", got)
	}
	if got := countFinanceReversePermission(tenant1.TenantID, adminID1); got != 1 {
		t.Fatalf("admin deveria ter exatamente 1 linha de finance:reverse_payment, got %d", got)
	}

	// Cenário 2 (achado do Analista): tenant COM concessão prévia — reaplicar
	// o backfill não pode duplicar a linha (owner não pode ficar com 2
	// linhas, mesmo sem UNIQUE bloquear company_id NULL=NULL).
	if _, err := adminPool.Exec(ctx, `SELECT identity.grant_finance_reverse_payment($1)`, tenant1.TenantID); err != nil {
		t.Fatalf("backfill tenant com concessão prévia (reaplicação): %v", err)
	}
	if got := countFinanceReversePermission(tenant1.TenantID, ownerID1); got != 1 {
		t.Fatalf("reaplicar o backfill duplicou a linha: owner ficou com %d linhas (esperado 1)", got)
	}
	if got := countFinanceReversePermission(tenant1.TenantID, adminID1); got != 1 {
		t.Fatalf("reaplicar o backfill duplicou a linha: admin ficou com %d linhas (esperado 1)", got)
	}

	// Cenário 3: tenant NOVO (onboard após a migration) — seed_rbac_groups já
	// concede finance:reverse_payment sem precisar do backfill; chamar o
	// backfill de novo (simulação de reaplicação da migration completa) não
	// pode duplicar.
	tenant2, err := repository.Onboard(ctx, identity.DevelopmentRequest("mig0077-t2-"+uuid.NewString()))
	if err != nil {
		t.Fatalf("onboard tenant 2 (novo): %v", err)
	}
	seedAsAdmin(tenant2.TenantID)
	ownerID2 := groupID(tenant2.TenantID, "owner")
	if got := countFinanceReversePermission(tenant2.TenantID, ownerID2); got != 1 {
		t.Fatalf("tenant novo deveria nascer com exatamente 1 linha de finance:reverse_payment via seed_rbac_groups, got %d", got)
	}
	if _, err := adminPool.Exec(ctx, `SELECT identity.grant_finance_reverse_payment($1)`, tenant2.TenantID); err != nil {
		t.Fatalf("backfill sobre tenant novo (reaplicação da migration): %v", err)
	}
	if got := countFinanceReversePermission(tenant2.TenantID, ownerID2); got != 1 {
		t.Fatalf("reaplicar o backfill sobre tenant novo duplicou a linha: owner ficou com %d linhas", got)
	}

	// Cenário 4: Down preserva concessão ORIGINAL (não registrada no log de
	// upgrade) e remove só a que o backfill registrou. Simula um tenant que
	// já tinha a permissão concedida manualmente antes da migration 0077
	// (sem entrada em identity.finance_reverse_payment_upgrade_log).
	tenant3, err := repository.Onboard(ctx, identity.DevelopmentRequest("mig0077-t3-"+uuid.NewString()))
	if err != nil {
		t.Fatalf("onboard tenant 3: %v", err)
	}
	seedAsAdmin(tenant3.TenantID)
	ownerID3 := groupID(tenant3.TenantID, "owner")
	if _, err := adminPool.Exec(ctx, `DELETE FROM identity.group_permission
		WHERE tenant_id=$1 AND module_code='finance' AND action='reverse_payment' AND group_id=$2`,
		tenant3.TenantID, ownerID3); err != nil {
		t.Fatal(err)
	}
	// Concessão "original" (pré-migration, sem log de upgrade).
	var originalPermissionID uuid.UUID
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.group_permission
		(tenant_id, group_id, module_code, action, company_id, record_scope)
		VALUES ($1,$2,'finance','reverse_payment', NULL, 'all') RETURNING id`,
		tenant3.TenantID, ownerID3).Scan(&originalPermissionID); err != nil {
		t.Fatal(err)
	}
	// O Down só apaga o que está em finance_reverse_payment_upgrade_log; a
	// concessão "original" acima não está lá, logo o DELETE do Down (mesma
	// instrução da seção +goose Down da 0077) deve preservá-la.
	if _, err := adminPool.Exec(ctx, `
		DELETE FROM identity.group_permission gp
		USING identity.finance_reverse_payment_upgrade_log l
		WHERE gp.id = l.permission_id AND gp.tenant_id = $1`, tenant3.TenantID); err != nil {
		t.Fatalf("simular DELETE do Down: %v", err)
	}
	var stillThere bool
	if err := adminPool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identity.group_permission WHERE id=$1)`,
		originalPermissionID).Scan(&stillThere); err != nil {
		t.Fatal(err)
	}
	if !stillThere {
		t.Fatalf("Down apagou a concessão original de finance:reverse_payment que não veio do backfill (id=%s)", originalPermissionID)
	}

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		ids := []uuid.UUID{tenant1.TenantID, tenant2.TenantID, tenant3.TenantID}
		for _, statement := range []string{
			`DELETE FROM identity.finance_reverse_payment_upgrade_log WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.login_audit WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.establishment WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])`,
		} {
			if _, err := adminPool.Exec(cleanupCtx, statement, ids); err != nil {
				t.Errorf("cleanup migration0077: %v", err)
			}
		}
	})
}
