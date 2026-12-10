package identity_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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

	// Chave e corpo fixos para os testes de idempotência da filial abaixo
	// (parecer #260-A, P2 idempotência: replay integral, máscara e endereço).
	branchKey := "key-filial-" + uuid.NewString()
	branchInput := identity.RegisterBranchInput{
		CompanyID: matrizCompanyID,
		Document:  "11.222.333/0002-62",
		Name:      "Filial Centro",
		City:      "Fortaleza", State: "CE",
	}
	var branchEstablishmentID uuid.UUID
	t.Run("cadastro de filial sob a matriz", func(t *testing.T) {
		establishmentID, err := f.repo.RegisterBranch(ctxTenant, branchKey, branchInput)
		if err != nil {
			t.Fatalf("cadastrar filial: %v", err)
		}
		if establishmentID == uuid.Nil {
			t.Fatal("establishmentId vazio")
		}
		branchEstablishmentID = establishmentID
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
		if !errors.Is(err, identity.ErrEstablishmentCompanyNotFound) {
			t.Fatalf("esperava ErrEstablishmentCompanyNotFound especificamente, obteve: %v", err)
		}
	})

	t.Run("filial com raiz de CNPJ diferente da empresa é rejeitada (ADR 0007 §7)", func(t *testing.T) {
		_, err := f.repo.RegisterBranch(ctxTenant, "key-filial-raiz-"+uuid.NewString(), identity.RegisterBranchInput{
			CompanyID: matrizCompanyID,
			Document:  "11.444.777/0001-61", // raiz 11.444.777 diferente da matriz 11.222.333
			Name:      "Filial Raiz Diferente",
		})
		if !errors.Is(err, identity.ErrInvalidCompanyRequest) {
			t.Fatalf("esperava ErrInvalidCompanyRequest por raiz de CNPJ diferente, obteve: %v", err)
		}
	})

	t.Run("replay integral da filial devolve o mesmo establishmentId", func(t *testing.T) {
		established, err := f.repo.RegisterBranch(ctxTenant, branchKey, branchInput)
		if err != nil {
			t.Fatalf("replay da filial deveria funcionar: %v", err)
		}
		if established != branchEstablishmentID {
			t.Fatalf("replay criou outro estabelecimento: %s != %s", established, branchEstablishmentID)
		}
	})

	t.Run("máscara de CNPJ diferente na mesma chave da filial é replay, não conflito", func(t *testing.T) {
		unmasked := branchInput
		unmasked.Document = "11222333000262" // mesmo CNPJ sem pontuação
		established, err := f.repo.RegisterBranch(ctxTenant, branchKey, unmasked)
		if err != nil {
			t.Fatalf("máscara de CNPJ deveria ser replay, não conflito: %v", err)
		}
		if established != branchEstablishmentID {
			t.Fatalf("máscara criou outro estabelecimento: %s != %s", established, branchEstablishmentID)
		}
	})

	t.Run("filial com endereço alterado na mesma chave gera conflito", func(t *testing.T) {
		changed := branchInput
		changed.City = "Sobral"
		_, err := f.repo.RegisterBranch(ctxTenant, branchKey, changed)
		if !errors.Is(err, identity.ErrGroupIdempotencyConflict) {
			t.Fatalf("esperava ErrGroupIdempotencyConflict por endereço diferente na filial, obteve: %v", err)
		}
	})

	t.Run("replay com endereço alterado na mesma Idempotency-Key gera conflito", func(t *testing.T) {
		_, err := f.repo.RegisterCompany(ctxTenant, "key-matriz-"+owner.TenantID.String(), identity.RegisterCompanyInput{
			Document: "11.222.333/0001-81",
			Name:     "Funerária Amparius Teste",
			Kind:     "funeral",
			Street:   "Rua Diferente", Number: "999", City: "Fortaleza", State: "CE", Zip: "60000-000",
		})
		if !errors.Is(err, identity.ErrGroupIdempotencyConflict) {
			t.Fatalf("esperava ErrGroupIdempotencyConflict por endereço diferente no replay, obteve: %v", err)
		}
	})

	t.Run("máscara de CNPJ diferente na mesma chave da matriz é replay, não conflito", func(t *testing.T) {
		result, err := f.repo.RegisterCompany(ctxTenant, "key-matriz-"+owner.TenantID.String(), identity.RegisterCompanyInput{
			Document: "11222333000181", // mesmo CNPJ sem pontuação
			Name:     "Funerária Amparius Teste",
			Kind:     "funeral",
			Street:   "Rua Teste", Number: "1", City: "Fortaleza", State: "CE", Zip: "60000-000",
		})
		if err != nil {
			t.Fatalf("máscara de CNPJ deveria ser replay, não conflito: %v", err)
		}
		if result.CompanyID != matrizCompanyID {
			t.Fatalf("máscara criou outra empresa: %s != %s", result.CompanyID, matrizCompanyID)
		}
	})
}

// TestCompany01A2MatrizRootMismatchRejected cobre o parecer #260-A (P2 CNPJ):
// a raiz do estabelecimento matriz informado precisa ser a mesma raiz da
// empresa (ADR 0007 §7) — uma matriz não pode nascer com o estabelecimento
// vinculado a outra entidade legal.
func TestCompany01A2MatrizRootMismatchRejected(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboardNoCompany(t, "company01a2-"+uuid.NewString())
	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)

	_, err := f.repo.RegisterCompany(ctxTenant, "key-matriz-raiz-"+uuid.NewString(), identity.RegisterCompanyInput{
		Document:              "11.222.333/0001-81",
		EstablishmentDocument: "11.444.777/0001-61", // raiz diferente da empresa
		Name:                  "Funerária Raiz Divergente",
		Kind:                  "funeral",
	})
	if !errors.Is(err, identity.ErrInvalidCompanyRequest) {
		t.Fatalf("esperava ErrInvalidCompanyRequest por raiz divergente entre empresa e estabelecimento matriz, obteve: %v", err)
	}
}

// TestCompany01A3AllZeroCNPJRejected cobre o parecer #260-A (P2 CNPJ):
// sequências não atribuíveis pela Receita Federal (todo-zero) passam o
// dígito verificador por construção mas nunca são emitidas como CNPJ real.
func TestCompany01A3AllZeroCNPJRejected(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboardNoCompany(t, "company01a3-"+uuid.NewString())
	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)

	_, err := f.repo.RegisterCompany(ctxTenant, "key-matriz-zero-"+uuid.NewString(), identity.RegisterCompanyInput{
		Document: "00.000.000/0000-00",
		Name:     "Funerária Inválida",
		Kind:     "funeral",
	})
	if !errors.Is(err, identity.ErrInvalidCompanyRequest) {
		t.Fatalf("esperava ErrInvalidCompanyRequest para CNPJ todo-zero, obteve: %v", err)
	}
}

// TestCompany01BConcurrentMatrizRegistration cobre a issue #260: duas
// tentativas concorrentes de cadastrar a primeira empresa do mesmo tenant não
// podem resultar em duas matrizes.
func TestCompany01BConcurrentMatrizRegistration(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboardNoCompany(t, "company01b-"+uuid.NewString())
	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)

	// 5 CNPJs distintos e válidos (parecer #260-A: "corrida com CNPJs
	// distintos, não o mesmo documento repetido") — só a primeira empresa do
	// tenant pode nascer, independente do CNPJ de cada tentativa.
	documents := []string{
		"11.222.333/0001-81",
		"11.222.333/0101-44",
		"11.222.333/0201-07",
		"11.222.333/0301-70",
		"11.222.333/0401-32",
	}
	attempts := len(documents)
	var wg sync.WaitGroup
	results := make(chan error, attempts)
	for i, doc := range documents {
		wg.Add(1)
		go func(i int, doc string) {
			defer wg.Done()
			_, err := f.repo.RegisterCompany(ctxTenant, "key-concorrencia-"+uuid.NewString(), identity.RegisterCompanyInput{
				Document: doc,
				Name:     "Funerária Concorrente",
				Kind:     "funeral",
			})
			results <- err
		}(i, doc)
	}
	wg.Wait()
	close(results)

	successes, conflicts := 0, 0
	for err := range results {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, identity.ErrCompanyAlreadyRegistered):
			conflicts++
		default:
			t.Fatalf("erro inesperado na corrida (esperava sucesso ou ErrCompanyAlreadyRegistered): %v", err)
		}
	}
	if successes != 1 {
		t.Fatalf("exatamente 1 das %d tentativas concorrentes deveria criar a matriz, %d criaram", attempts, successes)
	}
	if conflicts != attempts-1 {
		t.Fatalf("as outras %d tentativas deveriam falhar com ErrCompanyAlreadyRegistered, %d falharam assim", attempts-1, conflicts)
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

// TestCompany01DMatrizAptaStates cobre o parecer #260-A (P1 guard, ADR 0062):
// TenantHasCompany precisa distinguir nenhuma linha / placeholder / suspensa
// / sem estabelecimento matriz / matriz apta.
func TestCompany01DMatrizAptaStates(t *testing.T) {
	f := newLoginFixture(t)

	assertHasCompany := func(t *testing.T, tenantID uuid.UUID, want bool, label string) {
		t.Helper()
		ctxTenant := db.WithTenant(f.ctx, tenantID)
		got, err := f.repo.TenantHasCompany(ctxTenant)
		if err != nil {
			t.Fatalf("%s: TenantHasCompany: %v", label, err)
		}
		if got != want {
			t.Fatalf("%s: TenantHasCompany = %v, esperava %v", label, got, want)
		}
	}

	t.Run("nenhuma linha de empresa", func(t *testing.T) {
		tenant := f.onboardNoCompany(t, "company01d-norow-"+uuid.NewString())
		assertHasCompany(t, tenant.TenantID, false, "sem empresa")
	})

	t.Run("placeholder legado de hml não é matriz apta", func(t *testing.T) {
		tenant := f.onboardNoCompany(t, "company01d-placeholder-"+uuid.NewString())
		companyID := uuid.Must(uuid.NewV7())
		if _, err := f.adminPool.Exec(f.ctx,
			`INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
			 VALUES ($1, $2, '00.000.000/0000-HML', 'Tenant Placeholder', 'funeral', 'active')`,
			companyID, tenant.TenantID); err != nil {
			t.Fatalf("inserir empresa placeholder: %v", err)
		}
		if _, err := f.adminPool.Exec(f.ctx,
			`INSERT INTO identity.establishment (tenant_id, company_id, document, name, is_headquarters, status)
			 VALUES ($1, $2, '00.000.000/0001-HML', 'Matriz Placeholder', true, 'active')`,
			tenant.TenantID, companyID); err != nil {
			t.Fatalf("inserir estabelecimento placeholder: %v", err)
		}
		assertHasCompany(t, tenant.TenantID, false, "placeholder hml")
	})

	t.Run("empresa suspensa não é matriz apta", func(t *testing.T) {
		tenant := f.onboardNoCompany(t, "company01d-suspensa-"+uuid.NewString())
		companyID := uuid.Must(uuid.NewV7())
		if _, err := f.adminPool.Exec(f.ctx,
			`INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
			 VALUES ($1, $2, '11.222.333/0501-78', 'Empresa Suspensa', 'funeral', 'suspended')`,
			companyID, tenant.TenantID); err != nil {
			t.Fatalf("inserir empresa suspensa: %v", err)
		}
		if _, err := f.adminPool.Exec(f.ctx,
			`INSERT INTO identity.establishment (tenant_id, company_id, document, name, is_headquarters, status)
			 VALUES ($1, $2, '11.222.333/0001-91', 'Matriz Suspensa', true, 'active')`,
			tenant.TenantID, companyID); err != nil {
			t.Fatalf("inserir estabelecimento da empresa suspensa: %v", err)
		}
		assertHasCompany(t, tenant.TenantID, false, "empresa suspensa")
	})

	t.Run("empresa ativa sem estabelecimento matriz não é matriz apta", func(t *testing.T) {
		tenant := f.onboardNoCompany(t, "company01d-sem-matriz-"+uuid.NewString())
		if _, err := f.adminPool.Exec(f.ctx,
			`INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
			 VALUES ($1, $2, '11.222.333/0601-99', 'Empresa Sem Matriz', 'funeral', 'active')`,
			uuid.Must(uuid.NewV7()), tenant.TenantID); err != nil {
			t.Fatalf("inserir empresa sem estabelecimento matriz: %v", err)
		}
		assertHasCompany(t, tenant.TenantID, false, "sem estabelecimento matriz")
	})

	t.Run("empresa ativa com matriz ativa é matriz apta", func(t *testing.T) {
		tenant := f.onboardNoCompany(t, "company01d-apta-"+uuid.NewString())
		ctxTenant := db.WithTenant(f.ctx, tenant.TenantID)
		if _, err := f.repo.RegisterCompany(ctxTenant, "key-apta-"+uuid.NewString(), identity.RegisterCompanyInput{
			Document: "11.222.333/0001-81",
			Name:     "Funerária Apta",
			Kind:     "funeral",
		}); err != nil {
			t.Fatalf("cadastrar matriz apta: %v", err)
		}
		assertHasCompany(t, tenant.TenantID, true, "matriz apta")
	})
}

// TestCompany01EAllowsEffectiveForCompany cobre o parecer #260-A (P2
// permissões): identity.company:write precisa ser validado contra a empresa
// ALVO (companyId no caminho), não a empresa da sessão — um gestor restrito à
// empresa A é autorizado em A e negado em B, um papel sem a permissão é
// negado, e a revogação é respeitada.
func TestCompany01EAllowsEffectiveForCompany(t *testing.T) {
	f := newLoginFixture(t)
	tenant := f.onboardNoCompany(t, "company01e-"+uuid.NewString())
	ctxTenant := db.WithTenant(f.ctx, tenant.TenantID)

	companyA := uuid.Must(uuid.NewV7())
	companyB := uuid.Must(uuid.NewV7())
	for _, c := range []struct {
		id   uuid.UUID
		doc  string
		name string
	}{
		{companyA, "11.222.333/0001-81", "Empresa A"},
		{companyB, "11.444.777/0001-61", "Empresa B"},
	} {
		if _, err := f.adminPool.Exec(f.ctx,
			`INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
			 VALUES ($1, $2, $3, $4, 'funeral', 'active')`,
			c.id, tenant.TenantID, c.doc, c.name); err != nil {
			t.Fatalf("inserir %s: %v", c.name, err)
		}
	}

	restrictedUserID := uuid.Must(uuid.NewV7())
	if _, err := f.adminPool.Exec(f.ctx,
		`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
		 VALUES ($1, $2, $3, 'Gestor Restrito', 'active')`,
		restrictedUserID, tenant.TenantID, "gestor-"+restrictedUserID.String()+"@company01e.invalid"); err != nil {
		t.Fatalf("criar usuário restrito: %v", err)
	}
	noPermissionUserID := uuid.Must(uuid.NewV7())
	if _, err := f.adminPool.Exec(f.ctx,
		`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
		 VALUES ($1, $2, $3, 'Sem Permissão', 'active')`,
		noPermissionUserID, tenant.TenantID, "sempermissao-"+noPermissionUserID.String()+"@company01e.invalid"); err != nil {
		t.Fatalf("criar usuário sem permissão: %v", err)
	}

	var groupID uuid.UUID
	if err := f.database.WithTenantTx(ctxTenant, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO identity.access_group (tenant_id, code, name) VALUES ($1, $2, $3) RETURNING id`,
			tenant.TenantID, "company01e_restricted", "Gestor Empresa A").Scan(&groupID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
			 VALUES ($1, $2, 'identity.company', 'write', $3, 'all')`,
			tenant.TenantID, groupID, companyA); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO identity.user_group (tenant_id, user_id, group_id) VALUES ($1, $2, $3)`,
			tenant.TenantID, restrictedUserID, groupID)
		return err
	}); err != nil {
		t.Fatalf("montar fixture de permissão restrita a empresa: %v", err)
	}

	keys, err := platformauth.NewEnvKeyProvider(testSigningSeed(t), "kid-test", "", "")
	if err != nil {
		t.Fatalf("construir keys: %v", err)
	}
	issuer, err := platformauth.NewTenantIssuer(keys, time.Minute)
	if err != nil {
		t.Fatalf("construir issuer: %v", err)
	}
	policy, err := platformauth.DefaultRolePolicy()
	if err != nil {
		t.Fatalf("construir policy: %v", err)
	}
	authenticator, err := platformauth.NewService(issuer, nil, f.repo, f.repo, policy, slog.Default(), platformauth.MFAPolicyDisabled)
	if err != nil {
		t.Fatalf("construir platformauth.Service: %v", err)
	}
	authenticator.SetEffectivePermissions(f.repo)

	principalFor := func(userID uuid.UUID) platformauth.Principal {
		return platformauth.Principal{
			UserID:           userID,
			TenantID:         tenant.TenantID,
			CompanyID:        companyA,
			MFAAuthenticated: true,
		}
	}

	t.Run("gestor restrito a A é autorizado em A", func(t *testing.T) {
		eff, err := authenticator.AllowsEffectiveForCompany(ctxTenant, principalFor(restrictedUserID), platformauth.PermissionIdentityCompanyWrite, companyA)
		if err != nil || !eff.Allowed {
			t.Fatalf("esperava autorizado em A, got=%+v err=%v", eff, err)
		}
	})

	t.Run("gestor restrito a A é negado em B", func(t *testing.T) {
		eff, err := authenticator.AllowsEffectiveForCompany(ctxTenant, principalFor(restrictedUserID), platformauth.PermissionIdentityCompanyWrite, companyB)
		if err != nil || eff.Allowed {
			t.Fatalf("esperava negado em B, got=%+v err=%v", eff, err)
		}
	})

	t.Run("usuário sem a permissão é negado", func(t *testing.T) {
		eff, err := authenticator.AllowsEffectiveForCompany(ctxTenant, principalFor(noPermissionUserID), platformauth.PermissionIdentityCompanyWrite, companyA)
		if err != nil || eff.Allowed {
			t.Fatalf("esperava negado sem grupo com a permissão, got=%+v err=%v", eff, err)
		}
	})

	t.Run("revogação é respeitada", func(t *testing.T) {
		if _, err := f.adminPool.Exec(f.ctx,
			`DELETE FROM identity.group_permission WHERE tenant_id = $1 AND group_id = $2 AND module_code = 'identity.company' AND action = 'write'`,
			tenant.TenantID, groupID); err != nil {
			t.Fatalf("revogar permissão: %v", err)
		}
		eff, err := authenticator.AllowsEffectiveForCompany(ctxTenant, principalFor(restrictedUserID), platformauth.PermissionIdentityCompanyWrite, companyA)
		if err != nil || eff.Allowed {
			t.Fatalf("esperava negado após revogação, got=%+v err=%v", eff, err)
		}
	})
}

// TestCompany01FLegacyCompanyDocumentBlocksBranch cobre o parecer de reteste
// #260-A (P2, fail-closed): quando o documento da empresa legada não
// normaliza, a raiz da filial não pode ser provada e o cadastro é recusado
// com erro específico — nunca aceito por omissão da checagem.
func TestCompany01FLegacyCompanyDocumentBlocksBranch(t *testing.T) {
	f := newLoginFixture(t)
	tenant := f.onboardNoCompany(t, "company01f-"+uuid.NewString())
	ctxTenant := db.WithTenant(f.ctx, tenant.TenantID)

	companyID := uuid.Must(uuid.NewV7())
	if _, err := f.adminPool.Exec(f.ctx,
		`INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
		 VALUES ($1, $2, '00.000.000/0000-HML', 'Empresa Legada', 'funeral', 'active')`,
		companyID, tenant.TenantID); err != nil {
		t.Fatalf("inserir empresa legada: %v", err)
	}

	_, err := f.repo.RegisterBranch(ctxTenant, "key-legado-"+uuid.NewString(), identity.RegisterBranchInput{
		CompanyID: companyID,
		Document:  "11.222.333/0002-62",
		Name:      "Filial Sob Empresa Legada",
	})
	if !errors.Is(err, identity.ErrCompanyDocumentNotSanitized) {
		t.Fatalf("esperava ErrCompanyDocumentNotSanitized, obteve: %v", err)
	}

	var count int
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT count(*) FROM identity.establishment WHERE tenant_id = $1 AND company_id = $2`,
		tenant.TenantID, companyID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("nenhuma filial deveria ser criada sob empresa legada, encontrou %d", count)
	}
}
