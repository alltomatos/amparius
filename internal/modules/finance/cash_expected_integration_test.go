package finance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCashCloseExpectedPreconditionPostgres prova a pré-condição opcional do
// esperado no fechamento de caixa (78nd6DmA) contra Postgres real e pelo
// caminho HTTP:
//
//	(a) esperado confere → 200 e sessão fechada;
//	(b) esperado diverge → 409 CASH_EXPECTED_CHANGED sem efeito colateral
//	    (sessão aberta, sem contagem, sem pedido, sem evento) e a sessão
//	    continua fechável com o esperado correto;
//	(c) sem o campo → fecha como antes (compatibilidade relay/legado);
//	(d) approval_id mantém a semântica atual: o snapshot aprovado governa e o
//	    fluxo com aprovação conclui em 200;
//	(e) replay da mesma chave/corpo repete; o esperado entra no fingerprint e
//	    um valor diferente com a mesma chave responde IDEMPOTENCY_CONFLICT;
//	(f) duas requisições concorrentes com o mesmo esperado: uma fecha, a outra
//	    responde CASH_SESSION_ALREADY_CLOSED.
func TestCashCloseExpectedPreconditionPostgres(t *testing.T) {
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
	outboxRepository, err := outbox.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := finance.NewRepository(database, finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}

	tenantID, companyID := uuid.New(), uuid.UUID{}
	if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status)
		VALUES ($1,'78nd6DmA fixture',$1::uuid::text,'economic_group','active')`, tenantID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupCashExpectedTenant(t, adminDSN, tenantID) })
	if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,'Caixa 78nd6DmA','funeral','active') RETURNING id`,
		tenantID, "cnpj-78nd6dma-"+tenantID.String()).Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	var pointID uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO finance.cash_point (tenant_id, company_id, code, name, status)
		VALUES ($1,$2,'caixa','Caixa principal','active') RETURNING id`, tenantID, companyID).Scan(&pointID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_tolerance (tenant_id, scope, amount, valid_from)
		VALUES ($1,'session',5.00,'2020-01-01')`, tenantID); err != nil {
		t.Fatal(err)
	}
	ownerID, approverID := uuid.New(), uuid.New()
	for _, item := range []struct {
		id, email, name string
	}{{ownerID.String(), "operador@78nd6dma.teste", "Operador do Caixa"}, {approverID.String(), "aprovador@78nd6dma.teste", "Aprovador do Caixa"}} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.app_user (id,tenant_id,email,name,status)
			VALUES ($1,$2,$3,$4,'active')`, item.id, tenantID, item.email, item.name); err != nil {
			t.Fatal(err)
		}
	}

	gate := permissionGate{
		principals: map[string]auth.Principal{
			"Bearer owner":    {Subject: "owner", TenantID: tenantID, UserID: ownerID, CompanyID: companyID, MFAAuthenticated: true},
			"Bearer approver": {Subject: "approver", TenantID: tenantID, UserID: approverID, CompanyID: companyID, MFAAuthenticated: true},
		},
		allowed: map[string]map[auth.Permission]bool{
			"owner": {
				auth.PermissionFinanceRead: true, auth.PermissionFinanceWrite: true,
			},
			"approver": {
				auth.PermissionFinanceRead: true, auth.PermissionFinanceApproveCash: true,
			},
		},
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator: gate,
		AuthenticatedRoutes: append(
			scopedAuthenticatedRoutes(repository),
			scopedApprovalRoutes(repository)...,
		),
	}).Handler()
	ctxTenant := testFinanceScope(db.WithTenant(ctx, tenantID))

	request := func(method, path, token, key, body string) (int, string, []byte) {
		t.Helper()
		res := cashHTTPRequest(ctx, handler, method, path, token, key, body)
		return res.Code, res.Body.String(), res.Body.Bytes()
	}
	mustStatus := func(status int, code string, wantStatus int, wantCode string, body string) {
		t.Helper()
		if status != wantStatus {
			t.Fatalf("status=%d, esperado=%d, corpo=%s", status, wantStatus, body)
		}
		if wantCode != "" && !cashBodyHasCode(body, wantCode) {
			t.Fatalf("código %s ausente: %s", wantCode, body)
		}
	}
	openSession := func(label string) uuid.UUID {
		t.Helper()
		status, body, raw := request(http.MethodPost, cashSessions, "owner", "open-"+label+"-"+uuid.NewString(),
			fmt.Sprintf(`{"opening_amount_cents":10000,"point_id":%q}`, pointID))
		mustStatus(status, "", http.StatusCreated, "", body)
		var opened struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &opened); err != nil || opened.ID == "" {
			t.Fatalf("abertura inválida (%s): %s", label, body)
		}
		return uuid.MustParse(opened.ID)
	}
	cashIn := func(sessionID uuid.UUID, cents int64) {
		t.Helper()
		status, body, _ := request(http.MethodPost, cashMovements, "owner", "move-"+uuid.NewString(),
			fmt.Sprintf(`{"session_id":%q,"kind":"in","amount_cents":%d,"reason":"suprimento"}`, sessionID, cents))
		mustStatus(status, "", http.StatusCreated, "", body)
	}
	count := func(query string, args ...any) int64 {
		t.Helper()
		var value int64
		if err := database.WithTenantTx(ctxTenant, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, query, args...).Scan(&value)
		}); err != nil {
			t.Fatal(err)
		}
		return value
	}
	readSession := func(id uuid.UUID) map[string]json.RawMessage {
		t.Helper()
		status, body, raw := request(http.MethodGet, cashSessions+"/"+id.String(), "owner", "", "")
		mustStatus(status, "", http.StatusOK, "", body)
		var item map[string]json.RawMessage
		if err := json.Unmarshal(raw, &item); err != nil {
			t.Fatal(err)
		}
		return item
	}

	// (a) esperado confere → 200.
	sessionA := openSession("a")
	cashIn(sessionA, 2000)
	status, body, raw := request(http.MethodPost, cashSessions+"/"+sessionA.String()+"/close", "owner", "close-a-replay",
		`{"counted_amount_cents":12000,"expected_amount_cents":12000}`)
	mustStatus(status, "", http.StatusOK, "", body)
	var closedA struct {
		Status     string `json:"status"`
		Expected   int64  `json:"expected_amount_cents"`
		Counted    int64  `json:"counted_amount_cents"`
		Difference int64  `json:"difference_amount_cents"`
		ClosedAt   string `json:"closed_at"`
	}
	if err := json.Unmarshal(raw, &closedA); err != nil {
		t.Fatal(err)
	}
	if closedA.Status != "closed" || closedA.Expected != 12000 || closedA.Counted != 12000 || closedA.Difference != 0 || closedA.ClosedAt == "" {
		t.Fatalf("(a) fechamento com esperado conferido: %s", body)
	}

	// (e) replay idempotente: mesma chave e mesmo corpo repetem sem efeito novo.
	status, body, raw = request(http.MethodPost, cashSessions+"/"+sessionA.String()+"/close", "owner", "close-a-replay",
		`{"counted_amount_cents":12000,"expected_amount_cents":12000}`)
	mustStatus(status, "", http.StatusOK, "", body)
	var replayed struct {
		ClosedAt string `json:"closed_at"`
	}
	if err := json.Unmarshal(raw, &replayed); err != nil || replayed.ClosedAt != closedA.ClosedAt {
		t.Fatalf("(e) replay deveria repetir o mesmo fechamento: %s", body)
	}
	status, body, _ = request(http.MethodPost, cashSessions+"/"+sessionA.String()+"/close", "owner", "close-a-replay",
		`{"counted_amount_cents":12000,"expected_amount_cents":11000}`)
	mustStatus(status, "IDEMPOTENCY_CONFLICT", http.StatusConflict, "IDEMPOTENCY_CONFLICT", body)

	// (b) esperado diverge → 409 CASH_EXPECTED_CHANGED sem efeito colateral.
	sessionB := openSession("b")
	cashIn(sessionB, 2000)
	status, body, raw = request(http.MethodPost, cashSessions+"/"+sessionB.String()+"/close", "owner", "close-b-"+uuid.NewString(),
		`{"counted_amount_cents":11900,"expected_amount_cents":11000,"counts":[{"method":"pix","counted_amount_cents":100}]}`)
	mustStatus(status, "CASH_EXPECTED_CHANGED", http.StatusConflict, "CASH_EXPECTED_CHANGED", body)
	var changed struct {
		Code    string `json:"code"`
		Details struct {
			Status     string `json:"status"`
			Expected   int64  `json:"expected_amount_cents"`
			Counted    int64  `json:"counted_amount_cents"`
			Difference int64  `json:"difference_amount_cents"`
		} `json:"details"`
	}
	if err := json.Unmarshal(raw, &changed); err != nil {
		t.Fatal(err)
	}
	if changed.Details.Status != "open" || changed.Details.Expected != 12000 ||
		changed.Details.Counted != 11900 || changed.Details.Difference != -100 {
		t.Fatalf("(b) details da sessão real incorretos: %s", body)
	}
	stillOpen := readSession(sessionB)
	if string(stillOpen["status"]) != `"open"` || string(stillOpen["counted_amount_cents"]) != "null" ||
		string(stillOpen["difference_amount_cents"]) != "null" || string(stillOpen["requires_approval"]) != "false" ||
		string(stillOpen["approval_id"]) != "null" {
		t.Fatalf("(b) sessão deveria continuar aberta e sem fechamento: %s", body)
	}
	if got := count(`SELECT count(*) FROM finance.cash_session_count WHERE tenant_id=$1 AND session_id=$2`, tenantID, sessionB); got != 0 {
		t.Fatalf("(b) recusa não pode gravar contagens, achou %d", got)
	}
	if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1 AND kind='cash_close' AND subject_id=$2`, tenantID, sessionB); got != 0 {
		t.Fatalf("(b) recusa não pode criar pedido, achou %d", got)
	}
	if got := count(`SELECT count(*) FROM outbox.event WHERE tenant_id=$1 AND event_type='finance.cash_session.closed' AND aggregate_id=$2`, tenantID, sessionB); got != 0 {
		t.Fatalf("(b) recusa não pode publicar evento, achou %d", got)
	}
	// A sessão recusada continua fechável com o esperado correto.
	status, body, _ = request(http.MethodPost, cashSessions+"/"+sessionB.String()+"/close", "owner", "close-b-ok-"+uuid.NewString(),
		`{"counted_amount_cents":11900,"expected_amount_cents":12000}`)
	mustStatus(status, "", http.StatusOK, "", body)
	if got := count(`SELECT count(*) FROM outbox.event WHERE tenant_id=$1 AND event_type='finance.cash_session.closed' AND aggregate_id=$2`, tenantID, sessionB); got != 1 {
		t.Fatalf("(b) fechamento correto deveria publicar um evento, achou %d", got)
	}

	// (c) sem o campo → fecha como antes (compatibilidade relay/legado).
	sessionC := openSession("c")
	status, body, raw = request(http.MethodPost, cashSessions+"/"+sessionC.String()+"/close", "owner", "close-c-"+uuid.NewString(),
		`{"counted_amount_cents":9500}`)
	mustStatus(status, "", http.StatusOK, "", body)
	var closedC struct {
		Status     string `json:"status"`
		Expected   int64  `json:"expected_amount_cents"`
		Difference int64  `json:"difference_amount_cents"`
	}
	if err := json.Unmarshal(raw, &closedC); err != nil || closedC.Status != "closed" || closedC.Expected != 10000 || closedC.Difference != -500 {
		t.Fatalf("(c) fechamento sem expected_amount_cents mudou: %s", body)
	}

	// (d1) approval_id desconhecido continua respondendo como referência
	// inexistente (semântica opaca atual), nunca o novo 409, e sem efeito
	// colateral.
	sessionD := openSession("d")
	status, body, _ = request(http.MethodPost, cashSessions+"/"+sessionD.String()+"/close", "owner", "close-d-bad-"+uuid.NewString(),
		fmt.Sprintf(`{"counted_amount_cents":10000,"expected_amount_cents":10000,"approval_id":%q}`, uuid.NewString()))
	mustStatus(status, "FINANCE_REFERENCE_NOT_FOUND", http.StatusNotFound, "FINANCE_REFERENCE_NOT_FOUND", body)
	if string(readSession(sessionD)["status"]) != `"open"` {
		t.Fatal("(d1) recusa com approval_id desconhecido deveria manter a sessão aberta")
	}
	status, body, _ = request(http.MethodPost, cashSessions+"/"+sessionD.String()+"/close", "owner", "close-d-ok-"+uuid.NewString(),
		`{"counted_amount_cents":10000,"expected_amount_cents":10000}`)
	mustStatus(status, "", http.StatusOK, "", body)

	// (d2) fluxo com aprovação inalterado: acima da tolerância pede aprovação,
	// o snapshot aprovado governa e o close definitivo conclui em 200.
	sessionE := openSession("e")
	status, body, raw = request(http.MethodPost, cashSessions+"/"+sessionE.String()+"/close", "owner", "close-e-"+uuid.NewString(),
		`{"counted_amount_cents":4000,"expected_amount_cents":10000}`)
	mustStatus(status, "CASH_TOLERANCE_EXCEEDED", http.StatusConflict, "CASH_TOLERANCE_EXCEEDED", body)
	var tolerance struct {
		ApprovalID string `json:"approval_id"`
	}
	if err := json.Unmarshal(raw, &tolerance); err != nil || tolerance.ApprovalID == "" {
		t.Fatalf("(d2) 409 sem approval_id: %s", body)
	}
	status, body, _ = request(http.MethodPost, "/v1/finance/approvals/"+tolerance.ApprovalID+"/decision", "approver", "",
		`{"decision":"approved"}`)
	mustStatus(status, "", http.StatusOK, "", body)
	status, body, raw = request(http.MethodPost, cashSessions+"/"+sessionE.String()+"/close", "owner", "close-e-final-"+uuid.NewString(),
		fmt.Sprintf(`{"counted_amount_cents":4000,"expected_amount_cents":10000,"approval_id":%q}`, tolerance.ApprovalID))
	mustStatus(status, "", http.StatusOK, "", body)
	var closedE struct {
		Status     string `json:"status"`
		Difference int64  `json:"difference_amount_cents"`
	}
	if err := json.Unmarshal(raw, &closedE); err != nil || closedE.Status != "closed" || closedE.Difference != -6000 {
		t.Fatalf("(d2) close com aprovação não concluiu pelo snapshot: %s", body)
	}

	// (f) concorrência: mesmo esperado, chaves diferentes → uma fecha, a outra
	// recebe ALREADY_CLOSED.
	sessionF := openSession("f")
	start := make(chan struct{})
	type outcome struct {
		status int
		body   string
	}
	results := make(chan outcome, 2)
	var wait sync.WaitGroup
	for _, key := range []string{"race-f-1-" + uuid.NewString(), "race-f-2-" + uuid.NewString()} {
		wait.Add(1)
		go func(key string) {
			defer wait.Done()
			<-start
			status, body, _ := request(http.MethodPost, cashSessions+"/"+sessionF.String()+"/close", "owner", key,
				`{"counted_amount_cents":10000,"expected_amount_cents":10000}`)
			results <- outcome{status: status, body: body}
		}(key)
	}
	close(start)
	wait.Wait()
	close(results)
	closedCount, alreadyClosed := 0, 0
	for item := range results {
		switch item.status {
		case http.StatusOK:
			closedCount++
		case http.StatusConflict:
			if !cashBodyHasCode(item.body, "CASH_SESSION_ALREADY_CLOSED") {
				t.Fatalf("(f) corrida retornou outro conflito: %s", item.body)
			}
			alreadyClosed++
		default:
			t.Fatalf("(f) status inesperado: %d %s", item.status, item.body)
		}
	}
	if closedCount != 1 || alreadyClosed != 1 {
		t.Fatalf("(f) esperado 1 fechamento e 1 ALREADY_CLOSED, obteve %d/%d", closedCount, alreadyClosed)
	}
}

func cashBodyHasCode(body, code string) bool {
	var envelope struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		return false
	}
	return envelope.Code == code
}

func cleanupCashExpectedTenant(t *testing.T, adminDSN string, tenantID uuid.UUID) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Error(err)
		return
	}
	defer admin.Close()
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Error(err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Error(err)
		return
	}
	for _, statement := range []string{
		`DELETE FROM finance.cash_batch_item WHERE tenant_id=$1`,
		`DELETE FROM finance.cash_batch_method WHERE tenant_id=$1`,
		`DELETE FROM finance.cash_batch WHERE tenant_id=$1`,
		`DELETE FROM finance.cash_session_count WHERE tenant_id=$1`,
		`DELETE FROM finance.payment WHERE tenant_id=$1`,
		`DELETE FROM finance.cash_movement WHERE tenant_id=$1`,
		`DELETE FROM finance.cash_session WHERE tenant_id=$1`,
		`DELETE FROM finance.cash_point WHERE tenant_id=$1`,
		`DELETE FROM finance.cash_tolerance WHERE tenant_id=$1`,
		`DELETE FROM finance.approval_decision WHERE tenant_id=$1`,
		`DELETE FROM finance.approval WHERE tenant_id=$1`,
		`DELETE FROM outbox.event_attempt WHERE tenant_id=$1`,
		`DELETE FROM outbox.event WHERE tenant_id=$1`,
		`DELETE FROM audit.log WHERE tenant_id=$1`,
		`DELETE FROM identity.app_user WHERE tenant_id=$1`,
		`DELETE FROM identity.company WHERE tenant_id=$1`,
		`DELETE FROM identity.tenant WHERE id=$1`,
	} {
		if _, err := tx.Exec(ctx, statement, tenantID); err != nil {
			t.Errorf("cleanup %q: %v", statement, err)
			return
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Error(err)
	}
}
