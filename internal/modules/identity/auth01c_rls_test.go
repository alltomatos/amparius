package identity_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestAUTH01CTwoTenantsSimultaneousNoCrossRows é a prova de RLS exigida pela
// fatia AUTH-01C (ADR 0048, seção "AUTH-01C — permissões"): com dois tenants
// com dados reais presentes ao mesmo tempo na mesma instância de Postgres
// descartável, o papel de aplicação (amparius_app, sem SUPERUSER/BYPASSRLS)
// nunca lê linha de um tenant estando no contexto do outro em
// identity.app_user, identity.refresh_token, identity.login_audit e
// identity.credential_token — as quatro tabelas citadas explicitamente no
// ADR para esta prova (TestAUTH01BNewTablesEnforceTenantIsolation já cobre
// refresh_token/login_audit/credential_token; esta soma identity.app_user).
//
// Comando reproduzível (Postgres descartável, AMPA_TEST_POSTGRES_DSN e
// AMPA_TEST_POSTGRES_ADMIN_DSN apontando para o papel dono das tabelas):
//
//	go test ./internal/modules/identity/... -run TestAUTH01CTwoTenantsSimultaneousNoCrossRows -v -count=1
func TestAUTH01CTwoTenantsSimultaneousNoCrossRows(t *testing.T) {
	f := newLoginFixture(t)
	assertNoBypassRLS(t, f.database)

	tenantA := f.onboard(t, "auth01c-rls-a-"+uuid.NewString())
	tenantB := f.onboard(t, "auth01c-rls-b-"+uuid.NewString())
	f.activate(t, tenantA, "Auth01C-Tenant-A-321!")
	f.activate(t, tenantB, "Auth01C-Tenant-B-321!")
	// Uma tentativa de login com senha errada garante uma linha extra de
	// login_audit e preserva a linha de refresh_token/credential_token já
	// gravada pelo bootstrap, para cada tenant — os dois convivem na mesma
	// instância descartável durante toda a verificação abaixo.
	if _, err := f.service.Login(f.ctx, "owner.dev@amparius.invalid", "senha-errada-a", tenantA.CompanyID, "203.0.113.11"); err == nil {
		t.Fatal("login com senha errada do tenant A deveria falhar")
	}
	if _, err := f.service.Login(f.ctx, "owner.dev@amparius.invalid", "senha-errada-b", tenantB.CompanyID, "203.0.113.12"); err == nil {
		t.Fatal("login com senha errada do tenant B deveria falhar")
	}

	// identity.app_user identifica o usuário pela própria PK (id); as demais
	// três tabelas citadas pelo ADR referenciam o owner por user_id.
	tables := []struct {
		name   string
		column string
	}{
		{"identity.app_user", "id"},
		{"identity.refresh_token", "user_id"},
		{"identity.login_audit", "user_id"},
		{"identity.credential_token", "user_id"},
	}

	ctxA := db.WithTenant(f.ctx, tenantA.TenantID)
	ctxB := db.WithTenant(f.ctx, tenantB.TenantID)

	for _, table := range tables {
		// Tenant A sob RLS nunca vê a linha do owner do tenant B, e vice-versa.
		if err := f.database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			return assertZeroRows(ctx, tx, table.name, table.column, tenantB.OwnerUserID)
		}); err != nil {
			t.Fatalf("tenant A / tabela %s: %v", table.name, err)
		}
		if err := f.database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
			return assertZeroRows(ctx, tx, table.name, table.column, tenantA.OwnerUserID)
		}); err != nil {
			t.Fatalf("tenant B / tabela %s: %v", table.name, err)
		}

		// Confirmação simétrica: cada tenant vê sua própria linha, provando
		// que o filtro é RLS por tenant_id e não ausência de dados.
		if err := f.database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			return assertAtLeastOneRow(ctx, tx, table.name, table.column, tenantA.OwnerUserID)
		}); err != nil {
			t.Fatalf("tenant A / tabela %s (própria linha): %v", table.name, err)
		}
		if err := f.database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
			return assertAtLeastOneRow(ctx, tx, table.name, table.column, tenantB.OwnerUserID)
		}); err != nil {
			t.Fatalf("tenant B / tabela %s (própria linha): %v", table.name, err)
		}
	}
}

func assertZeroRows(ctx context.Context, tx pgx.Tx, table, column string, foreignUserID uuid.UUID) error {
	var count int
	query := fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = $1`, table, column)
	if err := tx.QueryRow(ctx, query, foreignUserID).Scan(&count); err != nil {
		return err
	}
	if count != 0 {
		return fmt.Errorf("RLS permitiu %d linha(s) cruzadas em %s", count, table)
	}
	return nil
}

func assertAtLeastOneRow(ctx context.Context, tx pgx.Tx, table, column string, ownUserID uuid.UUID) error {
	var count int
	query := fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s = $1`, table, column)
	if err := tx.QueryRow(ctx, query, ownUserID).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("RLS bloqueou a própria linha em %s", table)
	}
	return nil
}
