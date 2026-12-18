package finance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestApprovalCashActionabilityPostgres prova, contra Postgres real com
// amparius_app NOSUPERUSER/NOBYPASSRLS, os campos de estado da fila de
// aprovação (fatia DDJDZPdO): actionable/blocked_reason refletem o estado do
// subject de caixa, são calculados na mesma consulta da listagem, aparecem na
// criação e não aparecem em pedido decidido nem em kind fora de caixa. A
// decisão continua sendo a validação de verdade (409), coberta pelas suítes
// existentes.
func TestApprovalCashActionabilityPostgres(t *testing.T) {
	f := setupCashA2(t)
	tenantID, activeCompany, owner := f.tenant.TenantID, f.tenant.CompanyID, f.tenant.OwnerUserID
	ctxA := cashCtx(tenantID, activeCompany, platformauth.FinanceCompanyScope{Global: true})

	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(f.ctx, query, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, query)
		}
	}

	// newSession cria uma sessão do ponto A com esperado 100,00 e o contado
	// informado. Só sessão 'closed' carrega totais persistidos.
	newSession := func(status string, requiresApproval bool, countedCents int64) uuid.UUID {
		t.Helper()
		id := uuid.New()
		mustExec(`INSERT INTO finance.cash_session
			(id,tenant_id,user_id,opening_amount,status,point_id,opened_at,closed_at,
			 expected_amount,counted_amount,difference_amount,requires_approval)
			VALUES ($1,$2,$3,100.00,$4,$5,now(),
			 CASE WHEN $4='closed' THEN now() END,
			 CASE WHEN $4='closed' THEN 100.00 END,
			 CASE WHEN $4='closed' THEN $6::numeric END,
			 CASE WHEN $4='closed' THEN $6::numeric - 100.00 END,
			 $7)`,
			id, tenantID, owner, status, f.pointA, money(countedCents), requiresApproval)
		return id
	}

	// insertApproval grava o pedido pelo pool administrativo (mesmo padrão dos
	// testes de escopo da #261); expected/counted/difference nulos são
	// payment_release.
	insertApproval := func(kind, subjectType, reason string, subjectID, companyID uuid.UUID, expected, counted, difference any) uuid.UUID {
		t.Helper()
		amount := "100.00"
		if raw, ok := difference.(string); ok {
			amount = strings.TrimPrefix(raw, "-")
		}
		var id uuid.UUID
		if err := f.pool.QueryRow(f.ctx, `INSERT INTO finance.approval
			(tenant_id,company_id,kind,subject_type,subject_id,amount,
			 expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key)
			VALUES ($1,$2,$3,$4,$5,$6::numeric,$7::numeric,$8::numeric,$9::numeric,$10,$11,$12)
			RETURNING id`,
			tenantID, companyID, kind, subjectType, subjectID, amount,
			expected, counted, difference, reason, owner, "a11y-"+uuid.NewString()).Scan(&id); err != nil {
			t.Fatalf("criar aprovação %s/%s: %v", kind, reason, err)
		}
		return id
	}

	// Casos de cash_close.
	sOk := newSession("closed", true, 9000)
	aOk := insertApproval("cash_close", "cash_session", "cash_difference", sOk, activeCompany, "100.00", "90.00", "-10.00")

	sLinked := newSession("closed", true, 6000)
	aLinked := insertApproval("cash_close", "cash_session", "cash_difference", sLinked, activeCompany, "100.00", "60.00", "-40.00")
	mustExec(`UPDATE finance.cash_session SET approval_id=$3, version=version+1, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenantID, sLinked, aLinked)

	sMismatch := newSession("closed", true, 7000)
	aMismatch := insertApproval("cash_close", "cash_session", "cash_difference", sMismatch, activeCompany, "100.00", "90.00", "-10.00")

	aOpen := insertApproval("cash_close", "cash_session", "cash_difference", f.sessionAOpen, activeCompany, "100.00", "90.00", "-10.00")

	mustExec(`UPDATE finance.cash_session SET approval_id=$3, requires_approval=false
		WHERE tenant_id=$1 AND id=$2`, tenantID, f.sessionAOpen, aOpen)
	aWrongCompany := insertApproval("cash_close", "cash_session", "cash_difference", f.sessionBOpen, activeCompany, "100.00", "90.00", "-10.00")
	mustExec(`UPDATE finance.cash_session SET approval_id=$3, requires_approval=true
		WHERE tenant_id=$1 AND id=$2`, tenantID, f.sessionBOpen, aWrongCompany)
	aWrongSubject := insertApproval("cash_close", "cash_batch", "cash_difference", f.sessionAOpen, activeCompany, "100.00", "90.00", "-10.00")

	aMissing := insertApproval("cash_close", "cash_session", "cash_difference", uuid.New(), activeCompany, "100.00", "90.00", "-10.00")

	var openKey string
	if err := f.pool.QueryRow(f.ctx, `SELECT idempotency_key FROM finance.approval WHERE tenant_id=$1 AND id=$2`,
		tenantID, aOpen).Scan(&openKey); err != nil {
		t.Fatal(err)
	}
	replayed, err := f.repo.RequestCashCloseApproval(ctxA, openKey, f.sessionAOpen, owner)
	if err != nil || replayed.Actionable == nil || *replayed.Actionable ||
		replayed.BlockedReason == nil || *replayed.BlockedReason != "CASH_CLOSE_AUTHOR_INDETERMINATE" {
		t.Fatalf("replay of ineligible online approval: %+v (%v)", replayed, err)
	}

	// Casos de cash_batch: pending_approval, fechado e inexistente.
	batchPendingID := uuid.New()
	aBatchPending := insertApproval("cash_batch", "cash_batch", "batch_difference", batchPendingID, activeCompany, "100.00", "90.00", "-10.00")
	mustExec(`INSERT INTO finance.cash_batch
		(id,tenant_id,company_id,status,expected_amount,counted_amount,difference_amount,
		 requires_approval,approval_id,idempotency_key)
		VALUES ($1,$2,$3,'pending_approval',100.00,90.00,-10.00,true,$4,$5)`,
		batchPendingID, tenantID, activeCompany, aBatchPending, "a11y-batch-"+uuid.NewString())

	aBatchClosed := insertApproval("cash_batch", "cash_batch", "batch_difference", f.batchAClosed, activeCompany, "100.00", "90.00", "-10.00")
	aBatchMissing := insertApproval("cash_batch", "cash_batch", "batch_difference", uuid.New(), activeCompany, "100.00", "90.00", "-10.00")

	// Lote pending_approval de OUTRA empresa do mesmo tenant: a RLS de
	// finance.cash_batch é só por tenant (0074), então o subject é avaliado
	// normalmente mesmo com a empresa ativa A.
	otherBatchID := uuid.New()
	aBatchOtherCompany := insertApproval("cash_batch", "cash_batch", "batch_difference", otherBatchID, f.companyB, "100.00", "90.00", "-10.00")
	mustExec(`INSERT INTO finance.cash_batch
		(id,tenant_id,company_id,status,expected_amount,counted_amount,difference_amount,
		 requires_approval,approval_id,idempotency_key)
		VALUES ($1,$2,$3,'pending_approval',100.00,90.00,-10.00,true,$4,$5)`,
		otherBatchID, tenantID, f.companyB, aBatchOtherCompany, "a11y-batch-other-"+uuid.NewString())

	// Kind fora de caixa e pedido já decidido: sem os campos.
	aNonCash := insertApproval("payment_release", "installment", "above_threshold", f.installmentB, f.companyB, nil, nil, nil)
	sDecided := newSession("closed", true, 9000)
	aDecided := insertApproval("cash_close", "cash_session", "cash_difference", sDecided, activeCompany, "100.00", "90.00", "-10.00")
	mustExec(`INSERT INTO finance.approval_decision (tenant_id,approval_id,decision,decided_by)
		VALUES ($1,$2,'approved',$3)`, tenantID, aDecided, uuid.New())

	// 1) Listagem pelo repositório: um item por caso, com o motivo esperado.
	items, err := f.repo.ListApprovals(ctxA, "", "", uuid.Nil)
	if err != nil {
		t.Fatalf("listar aprovações: %v", err)
	}
	byID := make(map[uuid.UUID]finance.ApprovalWithDecision, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}
	assertRepo := func(id uuid.UUID, wantActionable *bool, wantReason string) {
		t.Helper()
		item, ok := byID[id]
		if !ok {
			t.Fatalf("pedido %s ausente da listagem", id)
		}
		if wantActionable == nil {
			if item.Actionable != nil || item.BlockedReason != nil {
				t.Fatalf("pedido %s (%s) não deveria emitir campos: actionable=%v reason=%v",
					id, item.Kind, item.Actionable, item.BlockedReason)
			}
			return
		}
		if item.Actionable == nil || *item.Actionable != *wantActionable {
			t.Fatalf("pedido %s (%s) actionable=%v, quer %v (reason=%v)",
				id, item.Kind, item.Actionable, *wantActionable, item.BlockedReason)
		}
		if wantReason == "" {
			if item.BlockedReason != nil {
				t.Fatalf("pedido aplicável %s não deveria ter blocked_reason: %v", id, *item.BlockedReason)
			}
			return
		}
		if item.BlockedReason == nil || *item.BlockedReason != wantReason {
			t.Fatalf("pedido %s blocked_reason=%v, quer %q", id, item.BlockedReason, wantReason)
		}
	}
	trueValue, falseValue := true, false
	assertRepo(aOk, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertRepo(aLinked, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertRepo(aMismatch, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertRepo(aOpen, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertRepo(aWrongCompany, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertRepo(aWrongSubject, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertRepo(aMissing, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertRepo(aBatchPending, &trueValue, "")
	assertRepo(aBatchClosed, &falseValue, "cash_batch_not_pending")
	assertRepo(aBatchMissing, &falseValue, "cash_batch_missing")
	assertRepo(aBatchOtherCompany, &trueValue, "")
	assertRepo(aNonCash, nil, "")
	assertRepo(aDecided, nil, "")

	// Mesmo pedido visto com a empresa ativa B: o lote é visível e está
	// pending_approval, então actionable=true.
	ctxB := cashCtx(tenantID, f.companyB, platformauth.FinanceCompanyScope{Global: true})
	itemsB, err := f.repo.ListApprovals(ctxB, "", "", uuid.Nil)
	if err != nil {
		t.Fatalf("listar aprovações com empresa ativa B: %v", err)
	}
	foundB := false
	for _, item := range itemsB {
		if item.ID != aBatchOtherCompany {
			continue
		}
		foundB = true
		if item.Actionable == nil || !*item.Actionable || item.BlockedReason != nil {
			t.Fatalf("lote de B visto na empresa ativa B deveria ser aplicável: %+v", item)
		}
	}
	if !foundB {
		t.Fatalf("pedido %s ausente da listagem com empresa ativa B", aBatchOtherCompany)
	}

	// 2) A listagem faz UMA consulta com os dois LEFT JOINs (sem N+1),
	// usando o mesmo pool da aplicação (amparius_app).
	t.Run("listagem em uma consulta", func(t *testing.T) {
		counter := &approvalQueryCounter{}
		cfg, err := pgxpool.ParseConfig(os.Getenv("AMPA_TEST_POSTGRES_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		cfg.ConnConfig.Tracer = counter
		pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		database, err := db.NewFromPool(pool)
		if err != nil {
			t.Fatal(err)
		}
		repo, err := finance.NewRepository(database)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repo.ListApprovals(ctxA, "", "", uuid.Nil); err != nil {
			t.Fatalf("listar aprovações (pool contado): %v", err)
		}
		listQueries := 0
		hasBothJoins := false
		for _, query := range counter.sql {
			if !strings.Contains(query, "FROM finance.approval a") {
				continue
			}
			listQueries++
			hasBothJoins = strings.Contains(query, "LEFT JOIN finance.cash_session") &&
				strings.Contains(query, "LEFT JOIN finance.cash_batch")
		}
		if listQueries != 1 {
			t.Fatalf("listagem emitiu %d consultas em finance.approval, quer 1", listQueries)
		}
		if !hasBothJoins {
			t.Fatalf("a consulta da listagem não trouxe os dois LEFT JOINs de Caixa")
		}
	})

	// 3) HTTP: os campos aparecem na lista, na criação e não na decisão.
	// O principal é um app_user real: a criação grava auditoria com ator do
	// contexto, e o decisor não pode ser o solicitante (segregação de funções).
	var deciderID uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO identity.app_user (tenant_id,email,name,status)
		VALUES ($1,$2,'Decisor a11y','active') RETURNING id`,
		tenantID, "decider-"+uuid.NewString()+"@a11y.teste").Scan(&deciderID); err != nil {
		t.Fatalf("criar decisor: %v", err)
	}
	resolver := scopeHTTPResolver{scope: platformauth.FinanceCompanyScope{Global: true}}
	principal := scopeHTTPPrincipal(tenantID, activeCompany)
	principal.UserID = deciderID
	gate := scopeHTTPGate{principal: principal, token: "token"}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	mux := http.NewServeMux()
	for _, route := range finance.ApprovalAuthenticatedRoutes(f.repo, resolver) {
		var handler http.Handler = platformauth.RequireFinanceScope(resolver)(route.Handler)
		if route.PermissionFunc != nil {
			handler = platformauth.RequireResolved(gate, route.PermissionFunc, logger)(handler)
		} else {
			handler = platformauth.Require(gate, route.Permission, logger)(handler)
		}
		mux.Handle(route.Pattern, handler)
	}

	type approvalJSON struct {
		ApprovalID    string  `json:"approval_id"`
		Kind          string  `json:"kind"`
		Actionable    *bool   `json:"actionable"`
		BlockedReason *string `json:"blocked_reason"`
	}
	listHTTP := func() map[string]approvalJSON {
		t.Helper()
		rec := cashDo(t, mux, http.MethodGet, "/v1/finance/approvals", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET approvals: %d %s", rec.Code, rec.Body.String())
		}
		var payload struct {
			Items []approvalJSON `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("lista não JSON: %v", err)
		}
		out := make(map[string]approvalJSON, len(payload.Items))
		for _, item := range payload.Items {
			out[item.ApprovalID] = item
		}
		return out
	}

	httpItems := listHTTP()
	assertHTTP := func(id uuid.UUID, wantActionable *bool, wantReason string) {
		t.Helper()
		item, ok := httpItems[id.String()]
		if !ok {
			keys := make([]string, 0, len(httpItems))
			for key := range httpItems {
				keys = append(keys, key)
			}
			t.Fatalf("pedido %s ausente do JSON da lista (ids=%v)", id, keys)
		}
		if wantActionable == nil {
			if item.Actionable != nil || item.BlockedReason != nil {
				t.Fatalf("JSON de %s não deveria ter actionable/blocked_reason: %+v", id, item)
			}
			return
		}
		if item.Actionable == nil || *item.Actionable != *wantActionable {
			t.Fatalf("JSON de %s actionable=%v, quer %v", id, item.Actionable, *wantActionable)
		}
		if wantReason == "" {
			if item.BlockedReason != nil {
				t.Fatalf("JSON de %s aplicável não deveria ter blocked_reason: %v", id, *item.BlockedReason)
			}
			return
		}
		if item.BlockedReason == nil || *item.BlockedReason != wantReason {
			t.Fatalf("JSON de %s blocked_reason=%v, quer %q", id, item.BlockedReason, wantReason)
		}
	}
	assertHTTP(aOk, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertHTTP(aLinked, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertHTTP(aMismatch, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertHTTP(aOpen, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertHTTP(aWrongCompany, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertHTTP(aWrongSubject, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertHTTP(aMissing, &falseValue, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	assertHTTP(aBatchPending, &trueValue, "")
	assertHTTP(aBatchClosed, &falseValue, "cash_batch_not_pending")
	assertHTTP(aBatchMissing, &falseValue, "cash_batch_missing")
	assertHTTP(aBatchOtherCompany, &trueValue, "")
	assertHTTP(aNonCash, nil, "")
	assertHTTP(aDecided, nil, "")

	// Criação (POST /v1/finance/approvals com cash_session_id): a resposta
	// já traz actionable=true e o pedido aparece assim na lista.
	rec := cashDo(t, mux, http.MethodPost, "/v1/finance/approvals",
		fmt.Sprintf(`{"cash_session_id":%q}`, f.sessionAApproval))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "CASH_CLOSE_AUTHOR_INDETERMINATE") {
		t.Fatalf("POST approvals: %d %s", rec.Code, rec.Body.String())
	}

	rec = cashDo(t, mux, http.MethodPost, "/v1/finance/approvals/"+aOk.String()+"/decision", `{"decision":"approved"}`)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "CASH_CLOSE_AUTHOR_INDETERMINATE") {
		t.Fatalf("decisão: %d %s, esperado 403 CASH_CLOSE_AUTHOR_INDETERMINATE", rec.Code, rec.Body.String())
	}
}

// approvalQueryCounter conta as consultas emitidas pelo pool via tracer do
// pgx, sem depender de pg_stat_statements.
type approvalQueryCounter struct {
	sql []string
}

func (c *approvalQueryCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	c.sql = append(c.sql, data.SQL)
	return ctx
}

func (c *approvalQueryCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
