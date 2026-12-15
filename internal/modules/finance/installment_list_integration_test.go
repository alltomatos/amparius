package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFinanceInstallmentListPostgres cobre a listagem transversal de parcelas
// (#271, FIN-UI-12) com PostgreSQL real e papel de aplicação sob RLS:
//   - filtros por vencimento/status da PARCELA, direção do título e empresa;
//   - paginação por cursor (due_date, id) sem duplicar/omitir parcelas;
//   - escopo global × restrito (um CNPJ, dois CNPJs, vazio), legado sem CNPJ
//     visível só no global e company_id fora do escopo devolvendo página vazia;
//   - tenant externo invisível;
//   - saldo após baixa parcial (parcela e título);
//   - estado legado incoerente (pagamento sem settlement não atualiza o status
//     persistido) exposto com status persistido + saldo derivado.
func TestFinanceInstallmentListPostgres(t *testing.T) {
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

	// A DSN de teste precisa usar o papel de aplicação sem bypass de RLS.
	appPool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer appPool.Close()
	var roleName string
	var superuser, bypassRLS bool
	if err := appPool.QueryRow(ctx, `SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&roleName, &superuser, &bypassRLS); err != nil {
		t.Fatalf("consultar papel da aplicação: %v", err)
	}
	if superuser || bypassRLS {
		t.Fatalf("AMPA_TEST_POSTGRES_DSN deve usar papel de aplicação sem bypass de RLS (papel=%s super=%v bypass=%v)", roleName, superuser, bypassRLS)
	}
	t.Logf("papel da aplicação: %s (super=%v bypass_rls=%v)", roleName, superuser, bypassRLS)

	repo, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	tenantA, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin271-a-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	tenantB, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin271-b-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	cleanupFinance261(t, admin, []uuid.UUID{tenantA.TenantID, tenantB.TenantID})

	companyA := tenantA.CompanyID
	companyA2 := uuid.Must(uuid.NewV7())
	companyB := tenantB.CompanyID
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,'funeral','active')`,
		companyA2, tenantA.TenantID, "cnpj-271-"+uuid.NewString(), "Empresa A2 (271)"); err != nil {
		t.Fatalf("criar segunda empresa do tenant A: %v", err)
	}

	day := func(value string) time.Time {
		t.Helper()
		parsed, parseErr := time.Parse("2006-01-02", value)
		if parseErr != nil {
			t.Fatalf("data inválida %q: %v", value, parseErr)
		}
		return parsed
	}
	globalA := testFinanceScope(db.WithTenant(ctx, tenantA.TenantID))
	globalB := testFinanceScope(db.WithTenant(ctx, tenantB.TenantID))

	createTitle := func(ctx context.Context, key string, companyID uuid.UUID, direction string, amountCents int64, titleDue, description string, installments []finance.Installment) finance.Title {
		t.Helper()
		created, createErr := repo.CreateTitleIdempotent(ctx, key, finance.Title{
			CompanyID: companyID, Direction: direction, AmountCents: amountCents,
			DueDate: day(titleDue), Status: "open", Origin: "manual", Description: description,
			Installments: installments,
		})
		if createErr != nil {
			t.Fatalf("criar título %s: %v", key, createErr)
		}
		return created
	}

	titleA1 := createTitle(globalA, "fin271-a1", companyA, "receivable", 10000, "2026-12-10", "Título A1 parcelado", []finance.Installment{
		{Number: 1, AmountCents: 6000, DueDate: day("2026-12-01"), Status: "open"},
		{Number: 2, AmountCents: 4000, DueDate: day("2027-01-01"), Status: "open"},
	})
	a1Installments, err := repo.ListInstallmentBalances(globalA, titleA1.ID, 0)
	if err != nil || len(a1Installments) != 2 {
		t.Fatalf("parcelas do título A1: %+v (%v)", a1Installments, err)
	}
	if _, _, err := repo.SettleInstallment(globalA, "fin271-partial", a1Installments[0].ID, 2500, day("2026-12-05"), "pix", "", uuid.Nil, uuid.Nil); err != nil {
		t.Fatalf("baixa parcial da parcela 1 do título A1: %v", err)
	}

	titleA2 := createTitle(globalA, "fin271-a2", companyA2, "payable", 5000, "2026-11-15", "Título A2 a pagar", []finance.Installment{
		{Number: 1, AmountCents: 5000, DueDate: day("2026-11-15"), Status: "open"},
	})
	a2Installments, err := repo.ListInstallmentBalances(globalA, titleA2.ID, 0)
	if err != nil || len(a2Installments) != 1 {
		t.Fatalf("parcela do título A2: %+v (%v)", a2Installments, err)
	}

	// Legado sem CNPJ no tenant A: título/parcela sem company_id e pagamento
	// legado sem settlement gravado pelo caminho direto (não atualiza status).
	legacyTitleID := uuid.Must(uuid.NewV7())
	legacyInstallmentID := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx, `
		INSERT INTO finance.title (id, tenant_id, direction, amount, due_date, status, origin, description, company_id)
		VALUES ($1,$2,'receivable',30.00,$3,'open','manual','Título legado sem CNPJ',NULL)`,
		legacyTitleID, tenantA.TenantID, "2026-10-01"); err != nil {
		t.Fatalf("criar título legado: %v", err)
	}
	if _, err := admin.Exec(ctx, `
		INSERT INTO finance.installment (id, tenant_id, title_id, number, amount, due_date, status)
		VALUES ($1,$2,$3,1,30.00,$4,'open')`,
		legacyInstallmentID, tenantA.TenantID, legacyTitleID, "2026-10-01"); err != nil {
		t.Fatalf("criar parcela legada: %v", err)
	}
	if _, err := repo.CreatePaymentIdempotent(globalA, "fin271-legacy-payment", finance.Payment{
		InstallmentID: legacyInstallmentID, AmountCents: 3000, PaidAt: day("2026-10-05"), Method: "pix",
	}); err != nil {
		t.Fatalf("gravar pagamento legado sem settlement: %v", err)
	}

	titleB1 := createTitle(globalB, "fin271-b1", companyB, "receivable", 7000, "2026-12-03", "Título do tenant B", []finance.Installment{
		{Number: 1, AmountCents: 7000, DueDate: day("2026-12-03"), Status: "open"},
	})
	b1Installments, err := repo.ListInstallmentBalances(globalB, titleB1.ID, 0)
	if err != nil || len(b1Installments) != 1 {
		t.Fatalf("parcela do título B1: %+v (%v)", b1Installments, err)
	}

	listOK := func(ctx context.Context, filter finance.InstallmentListFilter) ([]finance.InstallmentListItem, *finance.InstallmentListPosition) {
		t.Helper()
		items, next, listErr := repo.ListInstallmentPage(ctx, filter)
		if listErr != nil {
			t.Fatalf("listar parcelas: %v", listErr)
		}
		return items, next
	}
	ids := func(items []finance.InstallmentListItem) []uuid.UUID {
		out := make([]uuid.UUID, 0, len(items))
		for _, item := range items {
			out = append(out, item.ID)
		}
		return out
	}
	assertIDs := func(label string, items []finance.InstallmentListItem, want ...uuid.UUID) {
		t.Helper()
		got := ids(items)
		if len(got) != len(want) {
			t.Fatalf("%s: %d parcelas (%v), esperado %d (%v)", label, len(got), got, len(want), want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: ordem/ids = %v, esperado %v", label, got, want)
			}
		}
	}
	ptrDate := func(value string) *time.Time {
		parsed := day(value)
		return &parsed
	}

	// --- Global sem filtro: tenant inteiro, inclusive legado, em due_date,id.
	all, next := listOK(globalA, finance.InstallmentListFilter{})
	if next != nil {
		t.Fatalf("lista completa não deveria ter cursor seguinte: %+v", next)
	}
	assertIDs("global A", all, legacyInstallmentID, a2Installments[0].ID, a1Installments[0].ID, a1Installments[1].ID)

	byID := map[uuid.UUID]finance.InstallmentListItem{}
	for _, item := range all {
		byID[item.ID] = item
	}
	// Baixa parcial: parcela 1 de 6000 pagou 2500 -> saldo 3500; título 10000
	// ficou com 2500 pago e 7500 de saldo (3500 + 4000 da parcela 2).
	a1First := byID[a1Installments[0].ID]
	if a1First.Number != 1 || a1First.AmountCents != 6000 || a1First.DueDate.Format("2006-01-02") != "2026-12-01" ||
		a1First.Status != "partially_paid" || a1First.PaidCents != 2500 || a1First.BalanceCents != 3500 ||
		a1First.Direction != "receivable" || a1First.CompanyID != companyA ||
		a1First.TitleStatus != "partially_paid" || a1First.TitleDueDate.Format("2006-01-02") != "2026-12-10" ||
		a1First.TitleDescription != "Título A1 parcelado" {
		t.Fatalf("parcela 1 do título A1 após baixa parcial: %+v", a1First)
	}
	if second := byID[a1Installments[1].ID]; second.Status != "open" || second.PaidCents != 0 || second.BalanceCents != 4000 ||
		second.CompanyID != companyA || second.TitleStatus != "partially_paid" {
		t.Fatalf("parcela 2 do título A1: %+v", second)
	}
	titleBalance, err := repo.GetTitleBalance(globalA, titleA1.ID)
	if err != nil || titleBalance.PaidCents != 2500 || titleBalance.BalanceCents != 7500 {
		t.Fatalf("saldo do título A1 após baixa parcial: %+v (%v)", titleBalance, err)
	}
	if a1First.BalanceCents+byID[a1Installments[1].ID].BalanceCents != titleBalance.BalanceCents {
		t.Fatalf("soma dos saldos das parcelas (%d) difere do saldo do título (%d)",
			a1First.BalanceCents+byID[a1Installments[1].ID].BalanceCents, titleBalance.BalanceCents)
	}
	titleA1Now, err := repo.GetTitleByID(globalA, titleA1.ID)
	if err != nil || titleA1Now.Status != "partially_paid" {
		t.Fatalf("status do título A1 após baixa parcial: %+v (%v)", titleA1Now, err)
	}
	detailA1, err := repo.ListInstallmentBalances(globalA, titleA1.ID, 0)
	if err != nil || len(detailA1) != 2 || detailA1[0].Status != a1First.Status || detailA1[0].PaidCents != a1First.PaidCents ||
		detailA1[0].BalanceCents != a1First.BalanceCents {
		t.Fatalf("leitura por título divergente da listagem de parcelas: %+v (%v)", detailA1, err)
	}

	if a2 := byID[a2Installments[0].ID]; a2.Status != "open" || a2.AmountCents != 5000 || a2.PaidCents != 0 ||
		a2.BalanceCents != 5000 || a2.Direction != "payable" || a2.CompanyID != companyA2 ||
		a2.TitleStatus != "open" || a2.TitleDueDate.Format("2006-01-02") != "2026-11-15" ||
		a2.TitleDescription != "Título A2 a pagar" {
		t.Fatalf("parcela do título A2: %+v", a2)
	}
	// Estado legado incoerente: o pagamento legado sem settlement abateu 100%
	// do principal (saldo 0), mas o status persistido continua 'open' porque o
	// caminho legado não recalcula status; a listagem reporta os dois campos.
	if legacy := byID[legacyInstallmentID]; legacy.Status != "open" || legacy.PaidCents != 3000 ||
		legacy.BalanceCents != 0 || legacy.CompanyID != uuid.Nil || legacy.TitleStatus != "open" ||
		legacy.Direction != "receivable" {
		t.Fatalf("estado legado incoerente (esperado status persistido open + saldo derivado 0): %+v", legacy)
	}
	if _, ok := byID[b1Installments[0].ID]; ok {
		t.Fatal("tenant B não pode aparecer na listagem do tenant A")
	}

	// --- Filtros combinados.
	items, next := listOK(globalA, finance.InstallmentListFilter{DueFrom: ptrDate("2026-11-01"), DueTo: ptrDate("2026-12-31")})
	assertIDs("due_from/due_to inclusivos", items, a2Installments[0].ID, a1Installments[0].ID)
	if next != nil {
		t.Fatalf("filtro de vencimento não deveria paginar: %+v", next)
	}
	items, _ = listOK(globalA, finance.InstallmentListFilter{DueFrom: ptrDate("2026-12-01"), DueTo: ptrDate("2026-12-01")})
	assertIDs("due_from=due_to inclusivo", items, a1Installments[0].ID)
	items, _ = listOK(globalA, finance.InstallmentListFilter{Status: "partially_paid"})
	assertIDs("status=partially_paid", items, a1Installments[0].ID)
	items, _ = listOK(globalA, finance.InstallmentListFilter{Status: "paid"})
	assertIDs("status=paid (legado com saldo 0 não é reclassificado)", items)
	items, _ = listOK(globalA, finance.InstallmentListFilter{Status: "open"})
	assertIDs("status=open (inclui legado persistido open)", items, legacyInstallmentID, a2Installments[0].ID, a1Installments[1].ID)
	items, _ = listOK(globalA, finance.InstallmentListFilter{Direction: "payable"})
	assertIDs("direction=payable", items, a2Installments[0].ID)
	items, _ = listOK(globalA, finance.InstallmentListFilter{Direction: "receivable"})
	assertIDs("direction=receivable", items, legacyInstallmentID, a1Installments[0].ID, a1Installments[1].ID)
	items, _ = listOK(globalA, finance.InstallmentListFilter{CompanyID: companyA})
	assertIDs("company_id=A", items, a1Installments[0].ID, a1Installments[1].ID)
	items, _ = listOK(globalA, finance.InstallmentListFilter{CompanyID: companyA2})
	assertIDs("company_id=A2", items, a2Installments[0].ID)
	items, _ = listOK(globalA, finance.InstallmentListFilter{CompanyID: uuid.Must(uuid.NewV7())})
	assertIDs("company_id inexistente", items)
	items, _ = listOK(globalA, finance.InstallmentListFilter{Status: "open", Direction: "receivable", CompanyID: companyA})
	assertIDs("filtros combinados", items, a1Installments[1].ID)
	items, _ = listOK(globalA, finance.InstallmentListFilter{Status: "open", Direction: "payable", CompanyID: companyA})
	assertIDs("filtros combinados sem resultado", items)

	// --- Paginação por cursor (due_date,id), preservando filtros.
	page1, next := listOK(globalA, finance.InstallmentListFilter{Limit: 2})
	assertIDs("página 1 limit=2", page1, legacyInstallmentID, a2Installments[0].ID)
	if next == nil || next.ID != a2Installments[0].ID || next.DueDate.Format("2006-01-02") != "2026-11-15" {
		t.Fatalf("cursor da página 1 inesperado: %+v", next)
	}
	page2, next := listOK(globalA, finance.InstallmentListFilter{Limit: 2, After: next})
	assertIDs("página 2 limit=2", page2, a1Installments[0].ID, a1Installments[1].ID)
	if next != nil {
		t.Fatalf("última página não deveria ter cursor: %+v", next)
	}
	expectedOpen := []uuid.UUID{legacyInstallmentID, a2Installments[0].ID, a1Installments[1].ID}
	var cursor *finance.InstallmentListPosition
	for i, wantID := range expectedOpen {
		page, nextCursor := listOK(globalA, finance.InstallmentListFilter{Status: "open", Limit: 1, After: cursor})
		assertIDs("página status=open limit=1", page, wantID)
		if i < len(expectedOpen)-1 {
			if nextCursor == nil {
				t.Fatalf("página %d de status=open deveria ter cursor", i+1)
			}
			cursor = nextCursor
		} else if nextCursor != nil {
			t.Fatalf("última página de status=open não deveria ter cursor: %+v", nextCursor)
		}
	}

	// --- Escopo por CNPJ, legado e tenant externo.
	baseA := db.WithTenant(ctx, tenantA.TenantID)
	restrictedA := auth.WithFinanceScope(baseA, auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyA}})
	restrictedA2 := auth.WithFinanceScope(baseA, auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyA2}})
	restrictedA12 := auth.WithFinanceScope(baseA, auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyA, companyA2}})
	restrictedEmpty := auth.WithFinanceScope(baseA, auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}})
	restrictedNil := auth.WithFinanceScope(baseA, auth.FinanceCompanyScope{})

	items, next = listOK(restrictedA, finance.InstallmentListFilter{})
	assertIDs("restrito A", items, a1Installments[0].ID, a1Installments[1].ID)
	if next != nil {
		t.Fatalf("restrito A não deveria paginar: %+v", next)
	}
	items, _ = listOK(restrictedA2, finance.InstallmentListFilter{})
	assertIDs("restrito A2", items, a2Installments[0].ID)
	items, _ = listOK(restrictedA12, finance.InstallmentListFilter{})
	assertIDs("restrito A+A2", items, a2Installments[0].ID, a1Installments[0].ID, a1Installments[1].ID)
	items, _ = listOK(restrictedA, finance.InstallmentListFilter{CompanyID: companyA})
	assertIDs("restrito A filtrando empresa permitida", items, a1Installments[0].ID, a1Installments[1].ID)
	items, _ = listOK(restrictedA, finance.InstallmentListFilter{CompanyID: companyA2})
	assertIDs("restrito A filtrando empresa fora do escopo devolve vazio", items)
	items, _ = listOK(restrictedEmpty, finance.InstallmentListFilter{})
	assertIDs("restrito vazio", items)
	items, _ = listOK(restrictedNil, finance.InstallmentListFilter{})
	assertIDs("restrito nulo", items)
	if _, _, err := repo.ListInstallmentPage(baseA, finance.InstallmentListFilter{}); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo deveria falhar fechado em ErrFinanceScopeUnavailable, obteve %v", err)
	}

	items, _ = listOK(globalB, finance.InstallmentListFilter{})
	assertIDs("global B", items, b1Installments[0].ID)
	items, _ = listOK(globalB, finance.InstallmentListFilter{CompanyID: companyA})
	assertIDs("tenant B filtrando empresa do tenant A", items)

	// --- HTTP real com o repositório: autenticação, escopo restrito e
	// company_id fora do escopo sem vazamento.
	buildHandler := func(scope auth.FinanceCompanyScope) http.Handler {
		routes := finance.AuthenticatedRoutes(repo)
		for i := range routes {
			nextHandler := routes[i].Handler
			routes[i].Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				nextHandler.ServeHTTP(w, r.WithContext(auth.WithFinanceScope(r.Context(), scope)))
			})
		}
		logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
		gate := cashTestGate{"Bearer owner": {
			Subject: "owner", UserID: tenantA.OwnerUserID, TenantID: tenantA.TenantID,
			CompanyID: companyA, MFAAuthenticated: true,
		}}
		return httpserver.New(logger, httpserver.Options{Authenticator: gate, AuthenticatedRoutes: routes}).Handler()
	}
	getHTTP := func(handler http.Handler, path, token string, wantStatus int) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != wantStatus {
			t.Fatalf("GET %s: status=%d body=%s, esperado %d", path, rec.Code, rec.Body, wantStatus)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("GET %s resposta inválida: %s (%v)", path, rec.Body, err)
		}
		return body
	}

	restrictedHandler := buildHandler(auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyA}})
	getHTTP(restrictedHandler, "/v1/finance/installments", "", http.StatusUnauthorized)
	limited := getHTTP(restrictedHandler, "/v1/finance/installments?direction=receivable&limit=1", "owner", http.StatusOK)
	limitedItems, _ := limited["items"].([]any)
	if len(limitedItems) != 1 || limited["next_cursor"] == nil {
		t.Fatalf("HTTP restrito limit=1 deveria devolver 1 item e next_cursor: %v", limited)
	}
	limitedItem, _ := limitedItems[0].(map[string]any)
	if limitedItem["id"] != a1Installments[0].ID.String() || limitedItem["status"] != "partially_paid" ||
		limitedItem["balance_cents"] != float64(3500) || limitedItem["company_id"] != companyA.String() {
		t.Fatalf("item HTTP restrito inesperado: %v", limitedItem)
	}
	outOfScope := getHTTP(restrictedHandler, "/v1/finance/installments?company_id="+companyA2.String(), "owner", http.StatusOK)
	if list, ok := outOfScope["items"].([]any); !ok || len(list) != 0 {
		t.Fatalf("company_id fora do escopo restrito deveria devolver items vazio: %v", outOfScope)
	}
	globalHandler := buildHandler(auth.FinanceCompanyScope{Global: true})
	byCompany := getHTTP(globalHandler, "/v1/finance/installments?company_id="+companyA.String(), "owner", http.StatusOK)
	byCompanyItems, _ := byCompany["items"].([]any)
	if len(byCompanyItems) != 2 {
		t.Fatalf("HTTP global filtrando company_id=A deveria devolver 2 parcelas: %v", byCompany)
	}
}
