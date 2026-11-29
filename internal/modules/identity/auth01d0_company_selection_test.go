package identity_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestAUTH01D0LoginWithoutCompanyIDAutoSelectsSingleCompany confirma que a
// fatia AUTH-01D.0 não muda o caminho mais comum: um usuário com uma única
// empresa vinculada continua logando com sucesso mesmo sem informar
// companyId, exatamente como se tivesse informado o único ID válido.
func TestAUTH01D0LoginWithoutCompanyIDAutoSelectsSingleCompany(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "auth01d0-single-"+uuid.NewString())
	password := "Single-Company-Auto-999!"
	f.activate(t, owner, password)

	session, err := f.service.Login(f.ctx, "owner.dev@amparius.invalid", password, uuid.Nil, "198.51.100.50")
	if err != nil {
		t.Fatalf("login sem companyId com uma única empresa vinculada deveria suceder: %v", err)
	}
	if session.AccessToken == "" || session.CompanyID != owner.CompanyID {
		t.Fatalf("sessão inesperada: %+v", session)
	}
}

// TestAUTH01D0LoginWithoutCompanyIDReturnsRealSelectionList cobre o caminho
// principal da Lacuna 1 (docs/design/auth-01d-telas-login.md §8.1): senha
// correta, companyId ausente, mais de uma empresa vinculada. A resposta deve
// trazer a lista real (nunca antes da senha), não emitir token nenhum e
// gravar a auditoria dedicada da migration 0043.
func TestAUTH01D0LoginWithoutCompanyIDReturnsRealSelectionList(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "auth01d0-selecao-"+uuid.NewString())
	password := "Company-Selection-Req-888!"
	f.activate(t, owner, password)
	secondCompanyID := f.addCompany(t, owner.TenantID, owner.OwnerUserID, "00.000.000/0002-SEL-"+uuid.NewString()[:8])

	session, err := f.service.Login(f.ctx, "owner.dev@amparius.invalid", password, uuid.Nil, "198.51.100.51")
	var selection *identity.CompanySelectionRequiredError
	if !errors.As(err, &selection) {
		t.Fatalf("esperava *CompanySelectionRequiredError, obtido session=%+v err=%v", session, err)
	}
	if session.AccessToken != "" || session.RefreshToken != "" {
		t.Fatalf("resposta de seleção não deveria emitir token nenhum: %+v", session)
	}
	if len(selection.Companies) != 2 {
		t.Fatalf("esperava exatamente 2 empresas na lista de seleção, obtido %d: %+v", len(selection.Companies), selection.Companies)
	}
	seen := map[uuid.UUID]bool{}
	for _, company := range selection.Companies {
		seen[company.ID] = true
	}
	if !seen[owner.CompanyID] || !seen[secondCompanyID] {
		t.Fatalf("lista de seleção não cobre as duas empresas esperadas: %+v", selection.Companies)
	}

	// A senha foi comprovada: a auditoria grava o resultado dedicado da
	// migration 0043, nunca 'success' (nenhum token emitido) e nunca sem
	// rastro nenhum.
	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)
	if err := f.database.WithTenantTx(ctxTenant, func(ctx context.Context, tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM identity.login_audit WHERE user_id = $1 AND result = $2`,
			owner.OwnerUserID, string(identity.LoginAuditCompanySelectionRequired),
		).Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("esperava exatamente 1 linha de auditoria company_selection_required, obtido %d", count)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Login seguinte, agora informando o companyId escolhido, continua
	// funcionando normalmente (a rota antiga não foi afetada).
	chosen, err := f.service.Login(f.ctx, "owner.dev@amparius.invalid", password, secondCompanyID, "198.51.100.52")
	if err != nil {
		t.Fatalf("login informando companyId após a seleção deveria suceder: %v", err)
	}
	if chosen.CompanyID != secondCompanyID {
		t.Fatalf("CompanyID da sessão escolhida = %s, esperado %s", chosen.CompanyID, secondCompanyID)
	}
}

// TestAUTH01D0LoginWithoutCompanyIDPreservesAntiEnumeration garante que
// omitir companyId não abre uma via alternativa para distinguir e-mail
// inexistente de senha errada, nem para "adivinhar" ambiguidade de empresas
// sem provar a senha primeiro: o sentinel continua uniforme nos dois casos.
func TestAUTH01D0LoginWithoutCompanyIDPreservesAntiEnumeration(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "auth01d0-antienum-"+uuid.NewString())
	password := "Anti-Enum-No-Company-777!"
	f.activate(t, owner, password)
	f.addCompany(t, owner.TenantID, owner.OwnerUserID, "00.000.000/0002-ANTIENUM-"+uuid.NewString()[:8])

	// E-mail inexistente, companyId omitido.
	_, errUnknown := f.service.Login(f.ctx, "nao-existe-"+uuid.NewString()+"@amparius.invalid", "qualquer", uuid.Nil, "198.51.100.60")
	if !errors.Is(errUnknown, identity.ErrInvalidCredentials) {
		t.Fatalf("e-mail inexistente sem companyId deveria devolver ErrInvalidCredentials, obtido %v", errUnknown)
	}

	// E-mail existente (com mais de uma empresa vinculada), senha errada,
	// companyId omitido: continua ErrInvalidCredentials, nunca a seleção.
	_, errWrongPassword := f.service.Login(f.ctx, "owner.dev@amparius.invalid", "senha-errada-qualquer", uuid.Nil, "198.51.100.61")
	var selection *identity.CompanySelectionRequiredError
	if errors.As(errWrongPassword, &selection) {
		t.Fatalf("senha errada não deveria revelar a lista de seleção de empresas: %+v", selection.Companies)
	}
	if !errors.Is(errWrongPassword, identity.ErrInvalidCredentials) {
		t.Fatalf("senha errada sem companyId deveria devolver ErrInvalidCredentials, obtido %v", errWrongPassword)
	}

	// 5 tentativas erradas aplicam o mesmo bloqueio de sempre mesmo sem
	// companyId informado.
	for i := 0; i < 5; i++ {
		if _, err := f.service.Login(f.ctx, "owner.dev@amparius.invalid", "senha-errada-lock", uuid.Nil, "198.51.100.62"); !errors.Is(err, identity.ErrInvalidCredentials) {
			t.Fatalf("tentativa %d sem companyId: esperava ErrInvalidCredentials, obtido %v", i, err)
		}
	}
	if _, err := f.service.Login(f.ctx, "owner.dev@amparius.invalid", password, uuid.Nil, "198.51.100.63"); !errors.Is(err, identity.ErrAccountLocked) {
		t.Fatalf("conta bloqueada, mesmo com senha correta e companyId omitido, deveria devolver ErrAccountLocked, obtido %v", err)
	}
}

// TestAUTH01D0CompanySelectionNeverLeaksAcrossTenants cobre a exigência
// explícita do brief ("dois tenants simultâneos"): dois tenants distintos
// compartilham o mesmo e-mail de owner, cada um tornado ambíguo
// independentemente via addCompany. A lista de seleção devolvida para a
// senha de um tenant nunca pode conter empresas do outro tenant.
func TestAUTH01D0CompanySelectionNeverLeaksAcrossTenants(t *testing.T) {
	f := newLoginFixture(t)
	assertNoBypassRLS(t, f.database)

	tenantA := f.onboard(t, "auth01d0-cruzado-a-"+uuid.NewString())
	tenantB := f.onboard(t, "auth01d0-cruzado-b-"+uuid.NewString())
	passwordA := "Cross-Tenant-A-Pass-321!"
	passwordB := "Cross-Tenant-B-Pass-654!"
	f.activate(t, tenantA, passwordA)
	f.activate(t, tenantB, passwordB)
	secondCompanyA := f.addCompany(t, tenantA.TenantID, tenantA.OwnerUserID, "00.000.000/0002-CRUZA-"+uuid.NewString()[:8])
	secondCompanyB := f.addCompany(t, tenantB.TenantID, tenantB.OwnerUserID, "00.000.000/0002-CRUZB-"+uuid.NewString()[:8])

	_, errA := f.service.Login(f.ctx, "owner.dev@amparius.invalid", passwordA, uuid.Nil, "198.51.100.70")
	var selectionA *identity.CompanySelectionRequiredError
	if !errors.As(errA, &selectionA) {
		t.Fatalf("tenant A: esperava *CompanySelectionRequiredError, obtido %v", errA)
	}
	assertOnlyCompanies(t, "tenant A", selectionA.Companies, tenantA.CompanyID, secondCompanyA)

	_, errB := f.service.Login(f.ctx, "owner.dev@amparius.invalid", passwordB, uuid.Nil, "198.51.100.71")
	var selectionB *identity.CompanySelectionRequiredError
	if !errors.As(errB, &selectionB) {
		t.Fatalf("tenant B: esperava *CompanySelectionRequiredError, obtido %v", errB)
	}
	assertOnlyCompanies(t, "tenant B", selectionB.Companies, tenantB.CompanyID, secondCompanyB)
}

func assertOnlyCompanies(t *testing.T, label string, companies []identity.Company, expected ...uuid.UUID) {
	t.Helper()
	if len(companies) != len(expected) {
		t.Fatalf("%s: esperava %d empresas na lista de seleção, obtido %d: %+v", label, len(expected), len(companies), companies)
	}
	want := map[uuid.UUID]bool{}
	for _, id := range expected {
		want[id] = true
	}
	for _, company := range companies {
		if !want[company.ID] {
			t.Fatalf("%s: lista de seleção vazou empresa %s de outro tenant: %+v", label, company.ID, companies)
		}
	}
}
