package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFinanceScopeRepositoryPostgres cobre a #261 no repositório com
// PostgreSQL real e papel de aplicação: global com filtro, restrito a B,
// restrito a B+C, título legado sem CNPJ só no global, tenant externo,
// detalhe/parcelas/aprovações/projeção/tetos fora do escopo.
func TestFinanceScopeRepositoryPostgres(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := finance.NewRepository(database, finance.WithCostCenterCompanyAccess(identities))
	if err != nil {
		t.Fatal(err)
	}

	tenant, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin261-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	other, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin261-other-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	cleanupFinance261(t, admin, []uuid.UUID{tenant.TenantID, other.TenantID})

	companyB := uuid.Must(uuid.NewV7())
	companyC := uuid.Must(uuid.NewV7())
	companyD := uuid.Must(uuid.NewV7())
	for _, c := range []struct {
		id   uuid.UUID
		doc  string
		name string
	}{
		{companyB, "11.222.333/0101-44", "Empresa B"},
		{companyC, "11.222.333/0201-07", "Empresa C"},
		{companyD, "11.444.777/0001-61", "Empresa D externa"},
	} {
		tenantID := tenant.TenantID
		if c.id == companyD {
			tenantID = other.TenantID
		}
		if _, err := admin.Exec(ctx, `
			INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
			VALUES ($1,$2,$3,$4,'funeral','active')`, c.id, tenantID, c.doc, c.name); err != nil {
			t.Fatal(err)
		}
	}

	type fixture struct {
		id        uuid.UUID
		companyID *uuid.UUID
	}
	titles := map[string]fixture{
		"A":      {uuid.Must(uuid.NewV7()), &tenant.CompanyID},
		"B":      {uuid.Must(uuid.NewV7()), &companyB},
		"C":      {uuid.Must(uuid.NewV7()), &companyC},
		"legacy": {uuid.Must(uuid.NewV7()), nil},
	}
	installments := map[string]uuid.UUID{}
	for name, item := range titles {
		tenantID := tenant.TenantID
		if name == "D" {
			tenantID = other.TenantID
		}
		var company any
		if item.companyID != nil {
			company = *item.companyID
		}
		if _, err := admin.Exec(ctx, `
			INSERT INTO finance.title (id, tenant_id, direction, amount, due_date, status, origin, company_id)
			VALUES ($1,$2,'receivable',100.00,$3,'open','manual',$4)`,
			item.id, tenantID, time.Now().UTC().Format("2006-01-02"), company); err != nil {
			t.Fatalf("título %s: %v", name, err)
		}
		var installmentID uuid.UUID
		if err := admin.QueryRow(ctx, `
			INSERT INTO finance.installment (tenant_id, title_id, number, amount, due_date, status)
			VALUES ($1,$2,1,100.00,$3,'open') RETURNING id`,
			tenantID, item.id, time.Now().UTC().Format("2006-01-02")).Scan(&installmentID); err != nil {
			t.Fatalf("parcela %s: %v", name, err)
		}
		installments[name] = installmentID
	}
	externalTitle := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx, `
		INSERT INTO finance.title (id, tenant_id, direction, amount, due_date, status, origin, company_id)
		VALUES ($1,$2,'receivable',100.00,$3,'open','manual',$4)`,
		externalTitle, other.TenantID, time.Now().UTC().Format("2006-01-02"), companyD); err != nil {
		t.Fatal(err)
	}
	externalInstallment := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx, `
		INSERT INTO finance.installment (id, tenant_id, title_id, number, amount, due_date, status)
		VALUES ($1,$2,$3,1,100.00,$4,'open')`,
		externalInstallment, other.TenantID, externalTitle, time.Now().UTC().Format("2006-01-02")); err != nil {
		t.Fatal(err)
	}

	for _, companyID := range []uuid.UUID{tenant.CompanyID, companyB, companyC} {
		if _, err := admin.Exec(ctx, `
			INSERT INTO finance.approval (tenant_id, company_id, kind, subject_type, subject_id, amount, reason_code, requested_by, idempotency_key)
			VALUES ($1,$2,'payment_release','installment',$3,100.00,'above_threshold',$4,$5)`,
			tenant.TenantID, companyID, uuid.New(), tenant.OwnerUserID, "fin261-approval-"+uuid.NewString()); err != nil {
			t.Fatal(err)
		}
	}
	for _, companyID := range []uuid.UUID{tenant.CompanyID, companyB} {
		if _, err := admin.Exec(ctx, `
			INSERT INTO finance.payment_threshold (tenant_id, company_id, amount, valid_from)
			VALUES ($1,$2,500.00,current_date)`, tenant.TenantID, companyID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := admin.Exec(ctx, `
		INSERT INTO finance.payment_threshold (tenant_id, company_id, amount, valid_from)
		VALUES ($1,NULL,900.00,current_date)`, tenant.TenantID); err != nil {
		t.Fatal(err)
	}

	baseCtx := platformauth.WithPrincipal(db.WithTenant(ctx, tenant.TenantID), platformauth.Principal{
		Subject: "fin261-scope", UserID: tenant.OwnerUserID, TenantID: tenant.TenantID, CompanyID: tenant.CompanyID, MFAAuthenticated: true,
	})
	globalCtx := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{Global: true})
	restrictedB := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyB}})
	restrictedBC := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyB, companyC}})
	// P1-A: restrito com slice vazio e com slice nulo são negações reais, não
	// "global". Ausência de escopo no contexto também nega.
	restrictedEmpty := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}})
	restrictedNil := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{})
	absentScope := baseCtx

	titleIDs := func(f filter) map[uuid.UUID]bool {
		items, _, err := repo.ListTitlePage(f.ctx, finance.TitleListFilter{})
		if err != nil {
			t.Fatalf("%s: listar títulos: %v", f.name, err)
		}
		out := map[uuid.UUID]bool{}
		for _, item := range items {
			out[item.ID] = true
		}
		return out
	}
	globalTitles := titleIDs(filter{"global", globalCtx})
	if len(globalTitles) != 4 || !globalTitles[titles["legacy"].id] {
		t.Fatalf("global deveria ver 4 títulos incluindo legado: %v", globalTitles)
	}
	if got := titleIDs(filter{"B", restrictedB}); len(got) != 1 || !got[titles["B"].id] {
		t.Fatalf("restrito a B deveria ver só o título B: %v", got)
	}
	if got := titleIDs(filter{"B+C", restrictedBC}); len(got) != 2 || !got[titles["B"].id] || !got[titles["C"].id] {
		t.Fatalf("restrito a B+C deveria ver B e C: %v", got)
	}
	if got := titleIDs(filter{"B", restrictedB}); got[titles["legacy"].id] {
		t.Fatal("título legado sem CNPJ não pode aparecer no restrito")
	}

	// #261-A2, parecer 8a570be P2: alvo opaco fora do escopo responde como
	// inexistente (404 ErrNotFound), nunca ErrFinanceScopeDenied (403).
	if _, err := repo.GetTitleByID(restrictedB, titles["A"].id); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("detalhe do título A no escopo B deveria ser ErrNotFound, obteve %v", err)
	}
	if _, err := repo.GetTitleByID(globalCtx, titles["A"].id); err != nil {
		t.Fatalf("global deveria ler o título A: %v", err)
	}
	if _, err := repo.GetTitleByID(restrictedB, titles["legacy"].id); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("detalhe do título legado no restrito deveria ser ErrNotFound, obteve %v", err)
	}
	if _, err := repo.GetTitleByID(globalCtx, titles["legacy"].id); err != nil {
		t.Fatalf("global deveria ler o título legado: %v", err)
	}
	if _, err := repo.ListInstallmentBalances(restrictedB, titles["A"].id, 0); !errors.Is(err, finance.ErrFinanceScopeDenied) {
		t.Fatalf("parcelas do título A no escopo B deveriam ser negadas, obteve %v", err)
	}
	if _, err := repo.GetTitleByID(restrictedB, externalTitle); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("título de outro tenant deveria ser ErrNotFound, obteve %v", err)
	}

	approvals, err := repo.ListApprovals(restrictedB, "", "", uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(approvals) != 1 || approvals[0].CompanyID != companyB {
		t.Fatalf("aprovações no escopo B: %+v", approvals)
	}

	// #274 §6.1: projeção segue a mesma fronteira da listagem — empresa fora
	// do escopo restrito responde 404 opaco (ErrNotFound).
	if _, err := repo.ProjectCashFlow(restrictedB, tenant.CompanyID, nil); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("projeção de A no escopo B deveria ser 404 opaco, obteve %v", err)
	}
	if _, err := repo.ProjectCashFlow(restrictedB, companyB, nil); err != nil {
		t.Fatalf("projeção de B no escopo B: %v", err)
	}

	if _, err := repo.ListPaymentThresholds(restrictedB, tenant.CompanyID, time.Now().UTC()); !errors.Is(err, finance.ErrFinanceScopeDenied) {
		t.Fatalf("tetos de A no escopo B deveriam ser negados, obteve %v", err)
	}
	if _, err := repo.ListPaymentThresholds(restrictedB, companyB, time.Now().UTC()); err != nil {
		t.Fatalf("tetos de B no escopo B: %v", err)
	}
	if _, err := repo.CreatePaymentThreshold(restrictedB, tenant.CompanyID, 1000, time.Now().UTC(), nil); !errors.Is(err, finance.ErrFinanceScopeDenied) {
		t.Fatalf("criar teto em A no escopo B deveria ser negado, obteve %v", err)
	}

	// P1-A — restrito vazio/nulo não pode virar "global": listas vazias e
	// qualquer alvo negado.
	for _, tc := range []filter{
		{"restrito vazio", restrictedEmpty},
		{"restrito nulo", restrictedNil},
	} {
		items, _, err := repo.ListTitlePage(tc.ctx, finance.TitleListFilter{})
		if err != nil {
			t.Fatalf("%s: listar títulos: %v", tc.name, err)
		}
		if len(items) != 0 {
			t.Fatalf("%s: lista de títulos deveria ser vazia, obteve %d", tc.name, len(items))
		}
		approvals, err := repo.ListApprovals(tc.ctx, "", "", uuid.Nil)
		if err != nil {
			t.Fatalf("%s: listar aprovações: %v", tc.name, err)
		}
		if len(approvals) != 0 {
			t.Fatalf("%s: lista de aprovações deveria ser vazia, obteve %d", tc.name, len(approvals))
		}
		if _, err := repo.GetTitleByID(tc.ctx, titles["A"].id); !errors.Is(err, finance.ErrNotFound) {
			t.Fatalf("%s: detalhe de A deveria ser ErrNotFound, obteve %v", tc.name, err)
		}
		if _, err := repo.CreatePaymentThreshold(tc.ctx, companyB, 1000, time.Now().UTC(), nil); !errors.Is(err, finance.ErrFinanceScopeDenied) {
			t.Fatalf("%s: criar teto deveria ser negado, obteve %v", tc.name, err)
		}
	}

	// P1-A — ausência de escopo nega leitura e escrita, nunca libera.
	if _, _, err := repo.ListTitlePage(absentScope, finance.TitleListFilter{}); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo: listar títulos deveria falhar fechado, obteve %v", err)
	}
	if _, err := repo.ListApprovals(absentScope, "", "", uuid.Nil); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo: listar aprovações deveria falhar fechado, obteve %v", err)
	}
	if _, err := repo.GetTitleByID(absentScope, titles["A"].id); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo: detalhe deveria falhar fechado, obteve %v", err)
	}
	if _, err := repo.ProjectCashFlow(absentScope, companyB, nil); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo: projeção deveria falhar fechado, obteve %v", err)
	}
	if _, err := repo.CreatePaymentThreshold(absentScope, companyB, 1000, time.Now().UTC(), nil); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo: criar teto deveria falhar fechado, obteve %v", err)
	}
	if _, err := repo.EndPaymentThreshold(absentScope, uuid.New(), time.Now().UTC(), 1); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo: encerrar teto deveria falhar fechado, obteve %v", err)
	}
	if _, err := repo.CreateTitle(absentScope, finance.Title{
		Direction: "receivable", AmountCents: 100, DueDate: time.Now().UTC(), Status: "open",
		Origin: "manual", CompanyID: companyB,
	}); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo: criar título deveria falhar fechado, obteve %v", err)
	}
	if _, err := repo.RequestPaymentApproval(absentScope, "fin261-absent-"+uuid.NewString(), installments["B"], companyB, tenant.OwnerUserID, 10000, uuid.Nil); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo: pedido de aprovação deveria falhar fechado, obteve %v", err)
	}

	// P1-B — o pedido de aprovação precisa da empresa real da parcela, não só
	// da empresa declarada.
	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := admin.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("contar (%s): %v", query, err)
		}
		return n
	}
	titlesBefore := count(`SELECT count(*) FROM finance.title WHERE tenant_id=$1`, tenant.TenantID)
	installmentsBefore := count(`SELECT count(*) FROM finance.installment WHERE tenant_id=$1`, tenant.TenantID)
	approvalsBefore := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`, tenant.TenantID)
	paymentsBefore := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`, tenant.TenantID)
	auditBefore := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_requested' AND outcome='success'`, tenant.TenantID)
	outboxBefore := count(`SELECT count(*) FROM outbox.event WHERE tenant_id=$1`, tenant.TenantID)

	for _, tc := range []struct {
		name              string
		ctx               context.Context
		installmentID     uuid.UUID
		declaredCompanyID uuid.UUID
		want              error
	}{
		{"parcela A declarada B no escopo B", restrictedB, installments["A"], companyB, finance.ErrNotFound},
		{"parcela A declarada B no global", globalCtx, installments["A"], companyB, finance.ErrFinanceScopeDenied},
		{"parcela de outro tenant", restrictedB, externalInstallment, companyB, finance.ErrNotFound},
		{"parcela inexistente", restrictedB, uuid.New(), companyB, finance.ErrNotFound},
		{"parcela legada no escopo restrito", restrictedB, installments["legacy"], companyB, finance.ErrNotFound},
	} {
		key := "fin261-deny-" + uuid.NewString()
		if _, err := repo.RequestPaymentApproval(tc.ctx, key, tc.installmentID, tc.declaredCompanyID, tenant.OwnerUserID, 10000, uuid.Nil); !errors.Is(err, tc.want) {
			t.Fatalf("%s: esperava %v, obteve %v", tc.name, tc.want, err)
		}
	}

	// Negativa não pode deixar aprovação, evento, auditoria de sucesso,
	// pagamento, título ou parcela novos.
	if got := count(`SELECT count(*) FROM finance.title WHERE tenant_id=$1`, tenant.TenantID); got != titlesBefore {
		t.Fatalf("negativa alterou títulos: antes=%d depois=%d", titlesBefore, got)
	}
	if got := count(`SELECT count(*) FROM finance.installment WHERE tenant_id=$1`, tenant.TenantID); got != installmentsBefore {
		t.Fatalf("negativa alterou parcelas: antes=%d depois=%d", installmentsBefore, got)
	}
	if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`, tenant.TenantID); got != approvalsBefore {
		t.Fatalf("negativa criou aprovação: antes=%d depois=%d", approvalsBefore, got)
	}
	if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`, tenant.TenantID); got != paymentsBefore {
		t.Fatalf("negativa criou pagamento: antes=%d depois=%d", paymentsBefore, got)
	}
	if got := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_requested' AND outcome='success'`, tenant.TenantID); got != auditBefore {
		t.Fatalf("negativa gravou auditoria de sucesso: antes=%d depois=%d", auditBefore, got)
	}
	if got := count(`SELECT count(*) FROM outbox.event WHERE tenant_id=$1`, tenant.TenantID); got != outboxBefore {
		t.Fatalf("negativa publicou evento: antes=%d depois=%d", outboxBefore, got)
	}

	// Título legado (sem CNPJ) só é aprovado no escopo global; a empresa do
	// pedido é a declarada e o replay exige a mesma empresa e o mesmo escopo.
	legacyKey := "fin261-legacy-" + uuid.NewString()
	legacyApproval, err := repo.RequestPaymentApproval(globalCtx, legacyKey, installments["legacy"], companyB, tenant.OwnerUserID, 10000, uuid.Nil)
	if err != nil {
		t.Fatalf("legado no global deveria ser aprovado: %v", err)
	}
	if legacyApproval.CompanyID != companyB || legacyApproval.SubjectID != installments["legacy"] {
		t.Fatalf("aprovação inesperada do legado: %+v", legacyApproval)
	}
	replayed, err := repo.RequestPaymentApproval(globalCtx, legacyKey, installments["legacy"], companyB, tenant.OwnerUserID, 10000, uuid.Nil)
	if err != nil || replayed.ID != legacyApproval.ID {
		t.Fatalf("replay do legado deveria devolver o mesmo pedido: %+v (%v)", replayed, err)
	}
	if _, err := repo.RequestPaymentApproval(globalCtx, legacyKey, installments["legacy"], companyC, tenant.OwnerUserID, 10000, uuid.Nil); !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("replay do legado com outra empresa declarada deveria conflitar, obteve %v", err)
	}
	if _, err := repo.RequestPaymentApproval(restrictedB, legacyKey, installments["legacy"], companyB, tenant.OwnerUserID, 10000, uuid.Nil); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("replay do legado com escopo restrito deveria ser negado, obteve %v", err)
	}

	// Parcela com empresa: replay dentro do mesmo escopo devolve o mesmo
	// pedido; escopo que não cobre a empresa declarada nega antes do replay.
	boundKey := "fin261-bound-" + uuid.NewString()
	boundApproval, err := repo.RequestPaymentApproval(globalCtx, boundKey, installments["B"], companyB, tenant.OwnerUserID, 10000, uuid.Nil)
	if err != nil {
		t.Fatalf("parcela B declarada B no global deveria ser aprovada: %v", err)
	}
	boundReplay, err := repo.RequestPaymentApproval(restrictedB, boundKey, installments["B"], companyB, tenant.OwnerUserID, 10000, uuid.Nil)
	if err != nil || boundReplay.ID != boundApproval.ID {
		t.Fatalf("replay no mesmo escopo deveria devolver o mesmo pedido: %+v (%v)", boundReplay, err)
	}
	restrictedA := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{tenant.CompanyID}})
	if _, err := repo.RequestPaymentApproval(restrictedA, boundKey, installments["B"], companyB, tenant.OwnerUserID, 10000, uuid.Nil); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("replay com escopo alterado deveria ser negado, obteve %v", err)
	}

	assertFinanceScopeHTTP(t, repo, tenant.TenantID, tenant.CompanyID, companyB, titles["A"].id, titles["B"].id)
}

type scopeHTTPGate struct {
	principal platformauth.Principal
	token     string
}

func (g scopeHTTPGate) Authenticate(_ context.Context, authorization string) (platformauth.Principal, error) {
	if authorization != "Bearer "+g.token {
		return platformauth.Principal{}, platformauth.ErrInvalidBearer
	}
	return g.principal, nil
}

func (g scopeHTTPGate) Allows(platformauth.Principal, platformauth.Permission) bool { return true }

type scopeHTTPResolver struct {
	scope platformauth.FinanceCompanyScope
}

func (r scopeHTTPResolver) ResolveFinanceCompanyScope(context.Context, uuid.UUID, uuid.UUID) (platformauth.FinanceCompanyScope, error) {
	return r.scope, nil
}

// assertFinanceScopeHTTP prova URL/ID/filtro no roteador HTTP: lista filtrada,
// detalhe fora do escopo 403 FINANCE_SCOPE_DENIED e sessão com empresa ativa
// fora do escopo negada no middleware antes do handler.
func assertFinanceScopeHTTP(t *testing.T, repo *finance.Repository, tenantID, companyA, companyB, titleA, titleB uuid.UUID) {
	t.Helper()
	resolver := scopeHTTPResolver{scope: platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyB}}}
	routes := finance.AuthenticatedRoutes(repo)
	mux := http.NewServeMux()
	for _, route := range routes {
		scoped := platformauth.RequireFinanceScope(resolver)(route.Handler)
		mux.Handle(route.Pattern, platformauth.Require(scopeHTTPGate{principal: scopeHTTPPrincipal(tenantID, companyB), token: "token-b"}, route.Permission, nil)(scoped))
	}
	request := func(path, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := request("/v1/finance/titles", "token-b")
	if rec.Code != http.StatusOK {
		t.Fatalf("lista no escopo B: %d %s", rec.Code, rec.Body.String())
	}
	var list struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || list.Items[0].ID != titleB.String() {
		t.Fatalf("lista no escopo B deveria trazer só o título B: %s", rec.Body.String())
	}

	// #261-A2, parecer 8a570be P2: alvo opaco (título existente fora do
	// escopo) responde 404 FINANCE_REFERENCE_NOT_FOUND, igual a inexistente;
	// 403 FINANCE_SCOPE_DENIED fica reservado à empresa ativa/pedida.
	rec = request("/v1/finance/titles/"+titleA.String(), "token-b")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "FINANCE_REFERENCE_NOT_FOUND") {
		t.Fatalf("detalhe de A no escopo B: %d %s", rec.Code, rec.Body.String())
	}
	if rec := request("/v1/finance/titles/"+titleB.String(), "token-b"); rec.Code != http.StatusOK {
		t.Fatalf("detalhe de B no escopo B: %d %s", rec.Code, rec.Body.String())
	}

	// Sessão com empresa ativa A e escopo restrito a B: middleware nega.
	outsideMux := http.NewServeMux()
	for _, route := range routes {
		scoped := platformauth.RequireFinanceScope(resolver)(route.Handler)
		outsideMux.Handle(route.Pattern, platformauth.Require(scopeHTTPGate{principal: scopeHTTPPrincipal(tenantID, companyA), token: "token-a"}, route.Permission, nil)(scoped))
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/finance/titles", nil)
	req.Header.Set("Authorization", "Bearer token-a")
	rec = httptest.NewRecorder()
	outsideMux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "FINANCE_SCOPE_DENIED") {
		t.Fatalf("sessão fora do escopo: %d %s", rec.Code, rec.Body.String())
	}
}

func scopeHTTPPrincipal(tenantID, companyID uuid.UUID) platformauth.Principal {
	return platformauth.Principal{
		Subject: "scope-http", UserID: uuid.New(), TenantID: tenantID,
		CompanyID: companyID, MFAAuthenticated: true,
	}
}

type filter struct {
	name string
	ctx  context.Context
}

// cleanupFinance261 remove as linhas financeiras e de identidade dos tenants
// do teste; os gatilhos append-only são desligados só no cleanup administrativo.
func cleanupFinance261(t *testing.T, admin *pgxpool.Pool, tenantIDs []uuid.UUID) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		disable := []string{
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
			"ALTER TABLE finance.approval DISABLE TRIGGER approval_append_only",
			"ALTER TABLE finance.approval_decision DISABLE TRIGGER approval_decision_append_only",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
		}
		enable := []string{
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
			"ALTER TABLE finance.approval ENABLE TRIGGER approval_append_only",
			"ALTER TABLE finance.approval_decision ENABLE TRIGGER approval_decision_append_only",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
		}
		for _, statement := range disable {
			if _, err := admin.Exec(ctx, statement); err != nil {
				t.Logf("desabilitar trigger: %v", err)
			}
		}
		tx, err := admin.Begin(ctx)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = tx.Rollback(ctx) }()
		for _, statement := range []string{
			"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.approval_decision WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.approval WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment_threshold WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_finance_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.establishment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
		} {
			if _, err := tx.Exec(ctx, statement, tenantIDs); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
				return
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Error(err)
		}
		for _, statement := range enable {
			if _, err := admin.Exec(ctx, statement); err != nil {
				t.Logf("reabilitar trigger: %v", err)
			}
		}
	})
}
