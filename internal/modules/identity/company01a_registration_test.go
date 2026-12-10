package identity_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// onboardNoCompanyResult identifica um tenant criado sem nenhuma empresa —
// o estado inicial que a issue #260 precisa cobrir ("tenant sem empresa",
// distinto de onboard(), que já cria a matriz).
type onboardNoCompanyResult struct {
	TenantID uuid.UUID
}

// onboardNoCompany cria só a linha de identity.tenant, sem empresa nem
// usuário — reproduz o estado de um tenant recém-provisionado, antes do
// primeiro cadastro em Configurações > Empresa (issue #260, regra 1).
func (f *loginFixture) onboardNoCompany(t *testing.T, key string) onboardNoCompanyResult {
	t.Helper()
	var tenantID uuid.UUID
	err := f.adminPool.QueryRow(context.Background(), `
		INSERT INTO identity.tenant (name, document, regime, status)
		VALUES ($1, $2, 'simples_nacional', 'active')
		RETURNING id`, "Tenant "+key, "NOCOMPANY-"+key).Scan(&tenantID)
	if err != nil {
		t.Fatal(err)
	}
	f.tenantIDs = append(f.tenantIDs, tenantID)
	return onboardNoCompanyResult{TenantID: tenantID}
}

// allowGate é um platformauth.Gate de teste que sempre concede a permissão
// consultada — usado só para exercitar o ramo "quem pode configurar" de
// RequireTenantCompany sem montar um platformauth.Service completo.
type allowGate struct{}

func (allowGate) Authenticate(context.Context, string) (platformauth.Principal, error) {
	return platformauth.Principal{}, platformauth.ErrAuthenticationUnavailable
}

func (allowGate) Allows(platformauth.Principal, platformauth.Permission) bool { return true }

// TestCompany01ARegisterMatrizAndBranch cobre a issue #260 (FIN-UI-00),
// regras 1 e 2 do Ronaldo (10/12/2026): cadastro da matriz com CNPJ válido,
// bloqueio de um segundo cadastro de matriz no mesmo tenant, e cadastro de
// filial sob a matriz já existente.
func TestCompany01ARegisterMatrizAndBranch(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboardNoCompany(t, "company01a-"+uuid.NewString())
	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)

	t.Run("CNPJ com dígito inválido é rejeitado", func(t *testing.T) {
		_, err := f.repo.RegisterCompany(ctxTenant, "key-cnpj-invalido-"+uuid.NewString(), identity.RegisterCompanyInput{
			Document: "11.222.333/0001-00", // dígitos verificadores errados de propósito
			Name:     "Funerária Teste",
			Kind:     "funeral",
		})
		if err == nil {
			t.Fatal("esperava erro de CNPJ inválido")
		}
	})

	var matrizCompanyID uuid.UUID
	t.Run("cadastro da matriz com CNPJ válido", func(t *testing.T) {
		result, err := f.repo.RegisterCompany(ctxTenant, "key-matriz-"+owner.TenantID.String(), identity.RegisterCompanyInput{
			Document: "11.222.333/0001-81", // CNPJ sintético com dígito verificador válido
			Name:     "Funerária Amparius Teste",
			Kind:     "funeral",
			Street:   "Rua Teste", Number: "1", City: "Fortaleza", State: "CE", Zip: "60000-000",
		})
		if err != nil {
			t.Fatalf("cadastrar matriz: %v", err)
		}
		if result.CompanyID == uuid.Nil || result.EstablishmentID == uuid.Nil {
			t.Fatalf("resultado incompleto: %+v", result)
		}
		matrizCompanyID = result.CompanyID

		hasCompany, err := f.repo.TenantHasCompany(ctxTenant)
		if err != nil {
			t.Fatal(err)
		}
		if !hasCompany {
			t.Fatal("TenantHasCompany deveria ser true após o cadastro")
		}
	})

	t.Run("segunda tentativa de matriz no mesmo tenant é rejeitada", func(t *testing.T) {
		_, err := f.repo.RegisterCompany(ctxTenant, "key-matriz-2-"+uuid.NewString(), identity.RegisterCompanyInput{
			Document: "11.444.777/0001-61",
			Name:     "Outra Empresa",
			Kind:     "funeral",
		})
		if err == nil {
			t.Fatal("esperava ErrCompanyAlreadyRegistered")
		}
	})

	t.Run("replay da mesma Idempotency-Key devolve o mesmo resultado", func(t *testing.T) {
		result, err := f.repo.RegisterCompany(ctxTenant, "key-matriz-"+owner.TenantID.String(), identity.RegisterCompanyInput{
			Document: "11.222.333/0001-81",
			Name:     "Funerária Amparius Teste",
			Kind:     "funeral",
			Street:   "Rua Teste", Number: "1", City: "Fortaleza", State: "CE", Zip: "60000-000",
		})
		if err != nil {
			t.Fatalf("replay deveria funcionar: %v", err)
		}
		if result.CompanyID != matrizCompanyID {
			t.Fatalf("replay criou outra empresa: %s != %s", result.CompanyID, matrizCompanyID)
		}
	})

	t.Run("cadastro de filial sob a matriz", func(t *testing.T) {
		establishmentID, err := f.repo.RegisterBranch(ctxTenant, "key-filial-"+uuid.NewString(), identity.RegisterBranchInput{
			CompanyID: matrizCompanyID,
			Document:  "11.222.333/0002-62",
			Name:      "Filial Centro",
			City:      "Fortaleza", State: "CE",
		})
		if err != nil {
			t.Fatalf("cadastrar filial: %v", err)
		}
		if establishmentID == uuid.Nil {
			t.Fatal("establishmentId vazio")
		}
	})

	t.Run("filial sob empresa de outro tenant falha (RLS)", func(t *testing.T) {
		other := f.onboardNoCompany(t, "company01a-outro-"+uuid.NewString())
		ctxOther := db.WithTenant(f.ctx, other.TenantID)
		_, err := f.repo.RegisterBranch(ctxOther, "key-filial-cross-"+uuid.NewString(), identity.RegisterBranchInput{
			CompanyID: matrizCompanyID, // empresa pertence ao tenant "owner", não a "other"
			Document:  "11.222.333/0003-43",
			Name:      "Filial Indevida",
		})
		if err == nil {
			t.Fatal("esperava ErrEstablishmentCompanyNotFound (RLS: companyId de outro tenant)")
		}
	})
}

// TestCompany01BConcurrentMatrizRegistration cobre a issue #260: duas
// tentativas concorrentes de cadastrar a primeira empresa do mesmo tenant não
// podem resultar em duas matrizes.
func TestCompany01BConcurrentMatrizRegistration(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboardNoCompany(t, "company01b-"+uuid.NewString())
	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)

	const attempts = 5
	var wg sync.WaitGroup
	results := make(chan error, attempts)
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := f.repo.RegisterCompany(ctxTenant, "key-concorrencia-"+uuid.NewString(), identity.RegisterCompanyInput{
				Document: "11.222.333/0001-81",
				Name:     "Funerária Concorrente",
				Kind:     "funeral",
			})
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)

	successes := 0
	for err := range results {
		if err == nil {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("exatamente 1 das %d tentativas concorrentes deveria criar a matriz, %d criaram", attempts, successes)
	}

	var total int
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT count(*) FROM identity.company WHERE tenant_id = $1 AND deleted_at IS NULL`, owner.TenantID).
		Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 1 {
		t.Fatalf("deveria existir exatamente 1 empresa após a corrida, encontrou %d", total)
	}
}

// TestCompany01CRequireTenantCompanyBlocksModule cobre a issue #260, regra 1:
// até a matriz existir, um módulo operacional (aqui simulado) fica bloqueado
// na API com 409 TENANT_COMPANY_NOT_REGISTERED — distinguindo quem pode
// configurar (identity:write) de quem não pode.
func TestCompany01CRequireTenantCompanyBlocksModule(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboardNoCompany(t, "company01c-"+uuid.NewString())
	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)

	moduleCalled := false
	module := identity.RequireTenantCompany(f.repo, allowGate{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		moduleCalled = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/v1/finance/titles", nil).WithContext(ctxTenant)
	rec := httptest.NewRecorder()
	module.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, esperava 409 TENANT_COMPANY_NOT_REGISTERED: %s", rec.Code, rec.Body.String())
	}
	if moduleCalled {
		t.Fatal("o handler do módulo não deveria ter sido chamado sem empresa cadastrada")
	}

	if _, err := f.repo.RegisterCompany(ctxTenant, "key-libera-modulo-"+uuid.NewString(), identity.RegisterCompanyInput{
		Document: "11.222.333/0001-81",
		Name:     "Funerária Amparius Teste",
		Kind:     "funeral",
	}); err != nil {
		t.Fatalf("cadastrar matriz: %v", err)
	}

	rec2 := httptest.NewRecorder()
	module.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("status = %d, esperava 200 após cadastrar a matriz: %s", rec2.Code, rec2.Body.String())
	}
	if !moduleCalled {
		t.Fatal("o handler do módulo deveria ter sido chamado após a matriz existir")
	}
}
