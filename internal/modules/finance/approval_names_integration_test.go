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
	"github.com/alltomatos/amparius/internal/modules/outbox"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// countingAppUserNames envolve o serviço público real de Identity e conta as
// chamadas: prova que a lista resolve todos os nomes numa única consulta.
type countingAppUserNames struct {
	inner   finance.AppUserNameResolver
	calls   int
	lastIDs []uuid.UUID
}

func (c *countingAppUserNames) AppUserNames(ctx context.Context, tenantID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	c.calls++
	c.lastIDs = append([]uuid.UUID(nil), ids...)
	return c.inner.AppUserNames(ctx, tenantID, ids)
}

// failingAppUserNames simula o resolvedor indisponível para provar o fail-open
// de exibição: a fila responde 200 sem os nomes.
type failingAppUserNames struct{}

func (failingAppUserNames) AppUserNames(context.Context, uuid.UUID, []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, errors.New("identity indisponível (teste)")
}

// TestApprovalNames cobre os campos requested_by_name/decided_by_name da fila
// de aprovações contra Postgres real com amparius_app NOSUPERUSER/NOBYPASSRLS:
// nome no mesmo tenant, usuário de outro tenant e id inexistente sem nome,
// resolvedor ausente sem nome e request 200, uma única consulta de nomes para
// a lista (sem N+1), decisor com nome no detalhe/decisão e fail-open quando o
// resolvedor falha.
func TestApprovalNames(t *testing.T) {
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
	outboxRepository, err := outbox.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	tenantA, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin-approval-names-a-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	tenantB, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin-approval-names-b-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	cleanupFinance261(t, admin, []uuid.UUID{tenantA.TenantID, tenantB.TenantID})
	// DecideApproval publica finance.approval.decided na outbox; o cleanup do
	// escopo não remove eventos, então este teste remove os seus antes (o
	// trigger append-only é desligado só aqui, no banco descartável).
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve"); err != nil {
			t.Logf("desabilitar trigger da outbox: %v", err)
		}
		if _, err := admin.Exec(ctx, "DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
			[]uuid.UUID{tenantA.TenantID, tenantB.TenantID}); err != nil {
			t.Errorf("remover eventos da outbox: %v", err)
		}
		if _, err := admin.Exec(ctx, "ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve"); err != nil {
			t.Logf("reabilitar trigger da outbox: %v", err)
		}
	})

	// Usuários com nomes distintos por tenant: o de B nunca pode vazar para A.
	createUser := func(tenantID uuid.UUID, name string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `
			INSERT INTO identity.app_user (tenant_id, email, name, status)
			VALUES ($1,$2,$3,'active') RETURNING id`,
			tenantID, "user-"+uuid.NewString()+"@example.test", name).Scan(&id); err != nil {
			t.Fatalf("criar usuário %q: %v", name, err)
		}
		return id
	}
	requesterA := createUser(tenantA.TenantID, "Solicitante Alfa")
	requesterA2 := createUser(tenantA.TenantID, "Solicitante Alfa 2")
	deciderA := createUser(tenantA.TenantID, "Decisor Alfa")
	requesterB := createUser(tenantB.TenantID, "Solicitante Beta")

	insertApproval := func(tenantID, companyID, requestedBy uuid.UUID) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `
			INSERT INTO finance.approval
				(tenant_id, company_id, kind, subject_type, subject_id, amount,
				 reason_code, requested_by, idempotency_key)
			VALUES ($1,$2,'payment_release','installment',$3,100.00,'above_threshold',$4,$5)
			RETURNING id`,
			tenantID, companyID, uuid.New(), requestedBy, "fin-approval-names-"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatalf("criar aprovação: %v", err)
		}
		return id
	}
	insertDecision := func(tenantID, approvalID, decidedBy uuid.UUID) {
		t.Helper()
		if _, err := admin.Exec(ctx, `
			INSERT INTO finance.approval_decision (tenant_id, approval_id, decision, decided_by)
			VALUES ($1,$2,'approved',$3)`, tenantID, approvalID, decidedBy); err != nil {
			t.Fatalf("criar decisão: %v", err)
		}
	}

	approvalSameTenant := insertApproval(tenantA.TenantID, tenantA.CompanyID, requesterA)
	// Mesmo usuário em dois pedidos: prova a deduplicação de ids no lote.
	approvalSameTenant2 := insertApproval(tenantA.TenantID, tenantA.CompanyID, requesterA)
	approvalOtherTenant := insertApproval(tenantA.TenantID, tenantA.CompanyID, requesterB)
	approvalMissing := insertApproval(tenantA.TenantID, tenantA.CompanyID, uuid.New())
	approvalDecided := insertApproval(tenantA.TenantID, tenantA.CompanyID, requesterA2)
	insertDecision(tenantA.TenantID, approvalDecided, deciderA)

	baseCtx := db.WithTenant(ctx, tenantA.TenantID)
	globalCtx := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{Global: true})

	counter := &countingAppUserNames{inner: identities}
	repo, err := finance.NewRepository(database,
		finance.WithAppUserNameResolver(counter), finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}

	// Uma única consulta de nomes para a lista inteira (sem N+1), com
	// solicitantes e decisor juntos e ids deduplicados.
	items, err := repo.ListApprovals(globalCtx, "", "", uuid.Nil)
	if err != nil {
		t.Fatalf("listar aprovações: %v", err)
	}
	if len(items) != 5 {
		t.Fatalf("esperava 5 aprovações, obteve %d", len(items))
	}
	if counter.calls != 1 {
		t.Fatalf("lista deveria resolver nomes numa única consulta, fez %d chamadas", counter.calls)
	}
	if len(counter.lastIDs) != 5 {
		t.Fatalf("ids do lote deveriam ser 5 (requesterA, requesterA2, requesterB, id inexistente e deciderA), obteve %v", counter.lastIDs)
	}
	seenIDs := map[uuid.UUID]struct{}{}
	requesterACount := 0
	for _, id := range counter.lastIDs {
		if _, dup := seenIDs[id]; dup {
			t.Fatalf("id repetido no lote de nomes: %s", id)
		}
		seenIDs[id] = struct{}{}
		if id == requesterA {
			requesterACount++
		}
	}
	if requesterACount != 1 {
		t.Fatalf("solicitante repetido em dois pedidos deveria aparecer uma vez no lote, obteve %d", requesterACount)
	}

	byID := map[uuid.UUID]finance.ApprovalWithDecision{}
	for _, item := range items {
		byID[item.ID] = item
	}
	if got := byID[approvalSameTenant].RequestedByName; got != "Solicitante Alfa" {
		t.Fatalf("nome do solicitante no mesmo tenant: %q", got)
	}
	if got := byID[approvalSameTenant2].RequestedByName; got != "Solicitante Alfa" {
		t.Fatalf("nome do solicitante repetido em outro pedido: %q", got)
	}
	if got := byID[approvalOtherTenant].RequestedByName; got != "" {
		t.Fatalf("usuário de outro tenant não pode resolver nome, obteve %q", got)
	}
	if got := byID[approvalMissing].RequestedByName; got != "" {
		t.Fatalf("id inexistente não pode resolver nome, obteve %q", got)
	}
	if byID[approvalDecided].Decision == nil || byID[approvalDecided].Decision.DecidedByName != "Decisor Alfa" {
		t.Fatalf("nome do decisor na lista: %+v", byID[approvalDecided].Decision)
	}

	// Decisão (detalhe): devolve os dois nomes resolvidos.
	decided, decision, err := repo.DecideApproval(globalCtx, approvalSameTenant, deciderA, tenantA.CompanyID, "approved", "")
	if err != nil {
		t.Fatalf("decidir aprovação: %v", err)
	}
	if decided.RequestedByName != "Solicitante Alfa" {
		t.Fatalf("nome do solicitante na decisão: %q", decided.RequestedByName)
	}
	if decision.DecidedByName != "Decisor Alfa" {
		t.Fatalf("nome do decisor na decisão: %q", decision.DecidedByName)
	}

	// Resolvedor ausente: a fila responde 200 sem os nomes, sem falhar.
	withoutResolver, err := finance.NewRepository(database, finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}
	itemsNoResolver, err := withoutResolver.ListApprovals(globalCtx, "", "", uuid.Nil)
	if err != nil {
		t.Fatalf("lista sem resolvedor não pode falhar: %v", err)
	}
	for _, item := range itemsNoResolver {
		if item.RequestedByName != "" {
			t.Fatalf("sem resolvedor não deveria haver nome: %+v", item)
		}
		if item.Decision != nil && item.Decision.DecidedByName != "" {
			t.Fatalf("sem resolvedor não deveria haver nome de decisor: %+v", item.Decision)
		}
	}

	// Resolvedor que falha: mesma fail-open de exibição.
	failing, err := finance.NewRepository(database,
		finance.WithAppUserNameResolver(failingAppUserNames{}), finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}
	itemsFailing, err := failing.ListApprovals(globalCtx, "", "", uuid.Nil)
	if err != nil {
		t.Fatalf("falha do resolvedor não pode derrubar a fila: %v", err)
	}
	if len(itemsFailing) != len(itemsNoResolver) {
		t.Fatalf("itens com resolvedor falhando: %d", len(itemsFailing))
	}
	for _, item := range itemsFailing {
		if item.RequestedByName != "" {
			t.Fatalf("resolvedor falhando não deveria preencher nome: %+v", item)
		}
	}

	// HTTP: GET /v1/finance/approvals com resolvedor ausente responde 200 e o
	// JSON simplesmente não traz os campos opcionais de nome.
	routes := finance.ApprovalAuthenticatedRoutes(withoutResolver)
	mux := http.NewServeMux()
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	gate := scopePermissionGate{
		principal: scopeHTTPPrincipal(tenantA.TenantID, tenantA.CompanyID), token: "token",
		allowed: map[platformauth.Permission]bool{platformauth.PermissionFinanceRead: true},
	}
	resolver := scopeHTTPResolver{scope: platformauth.FinanceCompanyScope{Global: true}}
	for _, route := range routes {
		handler := platformauth.RequireFinanceScope(resolver)(route.Handler)
		handler = platformauth.Require(gate, route.Permission, logger)(handler)
		mux.Handle(route.Pattern, handler)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/finance/approvals", nil)
	req.Header.Set("Authorization", "Bearer token")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET sem resolvedor: %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decodificar resposta: %v", err)
	}
	if len(body.Items) == 0 {
		t.Fatal("resposta HTTP sem itens")
	}
	for _, item := range body.Items {
		if _, ok := item["requested_by_name"]; ok {
			t.Fatalf("sem resolvedor o campo requested_by_name não deveria aparecer: %+v", item)
		}
		if _, ok := item["decided_by_name"]; ok {
			t.Fatalf("sem resolvedor o campo decided_by_name não deveria aparecer: %+v", item)
		}
		if _, ok := item["requested_by"]; !ok {
			t.Fatalf("requested_by (id) precisa continuar no payload: %+v", item)
		}
	}
}
