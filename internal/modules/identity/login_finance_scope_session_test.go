package identity_test

import (
	"context"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// addCompanyUnlinked cria uma empresa no tenant sem vincular nenhum usuário a
// ela em identity.user_company — usado para provar que o escopo financeiro
// "global" não depende desse vínculo de login (#259, P1 do parecer sobre
// fcb2a0b: global é TODO o tenant, não só as empresas que o usuário alcança
// no login).
func (f *loginFixture) addCompanyUnlinked(t *testing.T, tenantID uuid.UUID, document string) uuid.UUID {
	t.Helper()
	var companyID uuid.UUID
	ctx := context.Background()
	if err := f.adminPool.QueryRow(ctx, `
		INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1, $2, 'Empresa Não Vinculada Teste', 'funeral', 'active')
		RETURNING id`, tenantID, document).Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	return companyID
}

// TestLoginExposesFinanceScopeCompaniesInSession cobre a #259 (P1 do parecer
// sobre fcb2a0b): a sessão expõe financeCompanyIds segundo
// identity.app_user.finance_scope, independente do vínculo de login
// (identity.user_company).
func TestLoginExposesFinanceScopeCompaniesInSession(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "auth259-finance-session-"+uuid.NewString())
	password := "Finance-Session-Pass-456!"
	session := f.activate(t, owner, password)

	// Tenant com 3 empresas; o owner só está vinculado (user_company) à
	// empresa da ativação — as outras duas nem aparecem lá.
	companyB := f.addCompanyUnlinked(t, owner.TenantID, "00.000.000/0002-FIN259-"+uuid.NewString()[:8])
	companyC := f.addCompanyUnlinked(t, owner.TenantID, "00.000.000/0003-FIN259-"+uuid.NewString()[:8])

	t.Run("global expõe as 3 empresas do tenant, não só o vínculo de login", func(t *testing.T) {
		rotated, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, "")
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		session = rotated
		got := map[uuid.UUID]bool{}
		for _, id := range rotated.FinanceCompanyIDs {
			got[id] = true
		}
		if len(got) != 3 || !got[owner.CompanyID] || !got[companyB] || !got[companyC] {
			t.Fatalf("financeCompanyIds = %v, esperado as 3 empresas do tenant (%s, %s, %s)",
				rotated.FinanceCompanyIDs, owner.CompanyID, companyB, companyC)
		}
	})

	t.Run("empresa excluída (deleted_at) não aparece em financeCompanyIds do global (reteste d9e2d9f, M4)", func(t *testing.T) {
		if _, err := f.adminPool.Exec(context.Background(), `
			UPDATE identity.company SET deleted_at = now()
			 WHERE tenant_id = $1 AND id = $2`, owner.TenantID, companyC); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = f.adminPool.Exec(context.Background(), `
				UPDATE identity.company SET deleted_at = NULL
				 WHERE tenant_id = $1 AND id = $2`, owner.TenantID, companyC)
		})

		rotated, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, "")
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		session = rotated
		got := map[uuid.UUID]bool{}
		for _, id := range rotated.FinanceCompanyIDs {
			got[id] = true
		}
		if got[companyC] {
			t.Fatalf("financeCompanyIds = %v, empresa excluída %s não deveria aparecer", rotated.FinanceCompanyIDs, companyC)
		}
		if len(got) != 2 || !got[owner.CompanyID] || !got[companyB] {
			t.Fatalf("financeCompanyIds = %v, esperado só as 2 empresas não excluídas", rotated.FinanceCompanyIDs)
		}
	})

	t.Run("restricted expõe só as empresas explicitamente listadas", func(t *testing.T) {
		ctxTenant := db.WithTenant(f.ctx, owner.TenantID)
		if _, err := f.repo.SetUserFinanceScope(ctxTenant, "fin-session-restrict-"+uuid.NewString(),
			owner.OwnerUserID, owner.OwnerUserID, identity.FinanceScopeRestricted, []uuid.UUID{companyB}); err != nil {
			t.Fatalf("restringir owner: %v", err)
		}

		rotated, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, "")
		if err != nil {
			t.Fatalf("refresh: %v", err)
		}
		if len(rotated.FinanceCompanyIDs) != 1 || rotated.FinanceCompanyIDs[0] != companyB {
			t.Fatalf("financeCompanyIds = %v, esperado só [%s]", rotated.FinanceCompanyIDs, companyB)
		}
	})
}
