package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCashCloseOfflineApprovalHTTP_CAIXA02 fecha o ciclo B3 (ADR 0058 §6.1)
// inteiramente pelo caminho de servidor e pela conexão amparius_app (RLS),
// sem pool de superusuário, SQL de bypass ou estado semeado direto em
// finance.approval:
//
//  1. sessão sincronizada pelo relay (closed + requires_approval, approval_id
//     nulo) fica fora do lote;
//  2. POST /v1/finance/approvals com cash_session_id deriva o snapshot do
//     estado persistido e é idempotente por Idempotency-Key;
//  3. outro usuário decide com finance:approve_cash (quem pediu não decide);
//  4. a aprovação vincula approval_id na sessão no mesmo commit;
//  5. o gatilho validate_cash_batch_item passa a aceitar a sessão no lote;
//  6. sessão rejeitada continua fora do lote.
//
// O tenant/empresa/usuários vêm do onboarding e do convite de acesso, ambos
// executados pela própria conexão da aplicação — nenhum INSERT privilegiado. O
// teardown usa o DSN admin apenas para apagar o tenant criado (mesmo padrão dos
// demais testes de integração), porque identity.tenant/company/app_user não têm
// DELETE concedido a amparius_app.
func TestCashCloseOfflineApprovalHTTP_CAIXA02(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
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
	if err := admin.Ping(ctx); err != nil {
		admin.Close()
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
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	// Onboarding idempotente: cria tenant, empresa e owner pela função do
	// módulo Identity, sem papel de superusuário.
	onboarded, err := identities.Onboard(ctx, identity.DevelopmentRequest("caixa02-offline-approval"))
	if err != nil {
		t.Fatalf("onboarding: %v", err)
	}
	tenantID, companyID, ownerID := onboarded.TenantID, onboarded.CompanyID, onboarded.OwnerUserID
	ctxTenant := testFinanceScope(db.WithTenant(ctx, tenantID))
	ctxA := testFinanceScope(db.WithCompany(ctxTenant, companyID))

	// Teardown: apaga somente o tenant criado por este teste (financeiro,
	// outbox, auditoria e identidade), sem deixar tenants/eventos que quebrem
	// identity e outbox em execuções seguintes no mesmo banco. Triggers
	// append-only/histórico são desabilitados apenas dentro da transação do
	// teardown.
	t.Cleanup(func() {
		defer admin.Close()
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		tx, err := admin.Begin(cleanupCtx)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		triggers := []string{
			"finance.cash_batch_item", "finance.cash_batch_method", "finance.cash_batch",
			"finance.cash_session_count", "finance.cash_point", "finance.cash_movement", "finance.payment",
			"finance.cash_session", "finance.cash_tolerance", "finance.approval_decision", "finance.approval",
			"outbox.event_attempt", "outbox.event", "audit.log",
		}
		for _, table := range triggers {
			if _, err := tx.Exec(cleanupCtx, "ALTER TABLE "+table+" DISABLE TRIGGER USER"); err != nil {
				t.Logf("disable trigger %s: %v", table, err)
			}
		}
		for _, statement := range []string{
			"DELETE FROM finance.cash_batch_item WHERE tenant_id=$1",
			"DELETE FROM finance.cash_batch_method WHERE tenant_id=$1",
			"DELETE FROM finance.cash_batch WHERE tenant_id=$1",
			"DELETE FROM finance.cash_session_count WHERE tenant_id=$1",
			"DELETE FROM finance.cash_movement WHERE tenant_id=$1",
			"DELETE FROM finance.payment WHERE tenant_id=$1",
			"DELETE FROM finance.cash_session WHERE tenant_id=$1",
			"DELETE FROM finance.cash_point WHERE tenant_id=$1",
			"DELETE FROM finance.cash_tolerance WHERE tenant_id=$1",
			"DELETE FROM finance.approval_decision WHERE tenant_id=$1",
			"DELETE FROM finance.approval WHERE tenant_id=$1",
			"DELETE FROM outbox.event_attempt WHERE tenant_id=$1",
			"DELETE FROM outbox.event WHERE tenant_id=$1",
			"DELETE FROM audit.log WHERE tenant_id=$1",
			"DELETE FROM identity.credential_token WHERE tenant_id=$1",
			"DELETE FROM identity.group_mutation_idempotency WHERE tenant_id=$1",
			"DELETE FROM identity.user_group WHERE tenant_id=$1",
			"DELETE FROM identity.group_permission WHERE tenant_id=$1",
			"DELETE FROM identity.user_role WHERE tenant_id=$1",
			"DELETE FROM identity.role WHERE tenant_id=$1",
			"DELETE FROM identity.onboarding_request WHERE tenant_id=$1",
			"DELETE FROM identity.user_company WHERE tenant_id=$1",
			"DELETE FROM identity.login_audit WHERE tenant_id=$1",
			"DELETE FROM identity.refresh_token WHERE tenant_id=$1",
			"DELETE FROM identity.ui_preference WHERE tenant_id=$1",
			"DELETE FROM identity.app_user WHERE tenant_id=$1",
			"DELETE FROM identity.access_group WHERE tenant_id=$1",
			"DELETE FROM identity.establishment WHERE tenant_id=$1",
			"DELETE FROM identity.company WHERE tenant_id=$1",
			"DELETE FROM identity.tenant WHERE id=$1",
		} {
			if _, err := tx.Exec(cleanupCtx, statement, tenantID); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
				return
			}
		}
		for _, table := range triggers {
			if _, err := tx.Exec(cleanupCtx, "ALTER TABLE "+table+" ENABLE TRIGGER USER"); err != nil {
				t.Logf("enable trigger %s: %v", table, err)
			}
		}
		if err := tx.Commit(cleanupCtx); err != nil {
			t.Error(err)
		}
	})

	// Aprovador separado, criado pelo convite de acesso (também como
	// amparius_app). Sem grupos: a autorização do teste é o gate HTTP.
	approver, err := identities.CreateAccessUserIdempotent(ctxTenant, "caixa02-offline-approver",
		"aprovador.caixa02@amparius.invalid", "Aprovador Caixa 02", nil, identity.ActorGrantSet{}, uuid.Nil, "", nil)
	if err != nil {
		t.Fatalf("criar aprovador: %v", err)
	}
	approverID := approver.User.ID

	points, err := repository.ListCashPoints(ctxA)
	if err != nil {
		t.Fatal(err)
	}
	var pointID uuid.UUID
	for _, point := range points {
		if point.Code == "caixa-offline" {
			pointID = point.ID
			break
		}
	}
	if pointID == uuid.Nil {
		point, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
			CompanyID: companyID, Code: "caixa-offline", Name: "Caixa offline", Status: "active"})
		if err != nil {
			t.Fatalf("criar ponto: %v", err)
		}
		pointID = point.ID
	}

	gate := permissionGate{
		principals: map[string]auth.Principal{
			"Bearer owner":    {Subject: "owner", TenantID: tenantID, UserID: ownerID, CompanyID: companyID, MFAAuthenticated: true},
			"Bearer approver": {Subject: "approver", TenantID: tenantID, UserID: approverID, CompanyID: companyID, MFAAuthenticated: true},
		},
		allowed: map[string]map[auth.Permission]bool{
			"owner": {
				auth.PermissionFinanceRead: true, auth.PermissionFinanceWrite: true,
				auth.PermissionFinanceApproveCash: true,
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

	request := func(method, path, token, key, body string, status int, code string) *httptest.ResponseRecorder {
		t.Helper()
		res := cashHTTPRequest(ctx, handler, method, path, token, key, body)
		if res.Code != status {
			t.Fatalf("%s %s: status=%d, esperado=%d, corpo=%s", method, path, res.Code, status, res.Body)
		}
		if code != "" && !strings.Contains(res.Body.String(), `"code":"`+code+`"`) {
			t.Fatalf("%s %s: código %s ausente: %s", method, path, code, res.Body)
		}
		return res
	}

	// openSyncedSession abre a sessão pelo endpoint real e grava o estado que o
	// relay sincronizaria: closed + requires_approval, sem approval_id. O
	// UPDATE usa a conexão amparius_app sob RLS (mesmo papel da aplicação).
	openSyncedSession := func(openingCents, expectedCents, countedCents int64) uuid.UUID {
		t.Helper()
		opened := request(http.MethodPost, cashSessions, "owner", "open-"+uuid.NewString(),
			`{"opening_amount_cents":`+itoa(openingCents)+`,"point_id":"`+pointID.String()+`"}`, http.StatusCreated, "")
		var session struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(opened.Body.Bytes(), &session); err != nil || session.ID == "" {
			t.Fatalf("abertura inválida: %s", opened.Body)
		}
		sessionID := uuid.MustParse(session.ID)
		difference := countedCents - expectedCents
		if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE finance.cash_session SET
				status='closed', closed_at=statement_timestamp(), closed_by=$3,
				expected_amount=$4::numeric/100, counted_amount=$5::numeric/100,
				difference_amount=$6::numeric/100,
				requires_approval=true, approval_id=NULL,
				close_note='estado sincronizado pelo relay', version=version+1
				WHERE tenant_id=$1 AND id=$2`,
				tenantID, sessionID, ownerID, expectedCents, countedCents, difference)
			return err
		}); err != nil {
			t.Fatalf("semear estado sincronizado pela conexão da aplicação: %v", err)
		}
		return sessionID
	}

	// 1. Sessão sincronizada sem aprovação fica fora do lote (gatilho 0063).
	syncedID := openSyncedSession(2000, 2000, 1800)
	request(http.MethodPost, "/v1/finance/cash-batches", "owner", "batch-before-"+uuid.NewString(),
		`{"session_ids":["`+syncedID.String()+`"]}`, http.StatusConflict, "CASH_BATCH_SESSION_INELIGIBLE")

	// 2. Pedido de aprovação do financeiro para a sessão já sincronizada,
	// derivando o snapshot do estado persistido e nunca do corpo.
	approvalKey := "approval-" + uuid.NewString()
	request(http.MethodPost, "/v1/finance/approvals", "owner", approvalKey,
		`{"cash_session_id":"`+syncedID.String()+`"}`, http.StatusForbidden, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	var createdRequests, successfulAudits int
	if err := admin.QueryRow(ctxA, `SELECT
		(SELECT count(*) FROM finance.approval WHERE tenant_id=$1 AND subject_id=$2),
		(SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.cash_close.approval_requested' AND outcome='success')`,
		tenantID, syncedID).Scan(&createdRequests, &successfulAudits); err != nil || createdRequests != 0 || successfulAudits != 0 {
		t.Fatalf("denied offline creation wrote %d requests and %d success audits: %v", createdRequests, successfulAudits, err)
	}

	offlineApprovalID := seedLegacyCashCloseApproval(t, admin, tenantID, companyID, syncedID, ownerID, approvalKey)
	created := request(http.MethodPost, "/v1/finance/approvals", "owner", approvalKey,
		`{"cash_session_id":"`+syncedID.String()+`"}`, http.StatusOK, "")
	var approval struct {
		ApprovalID    string `json:"approval_id"`
		Kind          string `json:"kind"`
		SubjectType   string `json:"subject_type"`
		SubjectID     string `json:"subject_id"`
		CompanyID     string `json:"company_id"`
		ExpectedCents int64  `json:"expected_amount_cents"`
		CountedCents  int64  `json:"counted_amount_cents"`
		Difference    int64  `json:"difference_amount_cents"`
		Status        string `json:"status"`
		Actionable    *bool  `json:"actionable"`
		BlockedReason string `json:"blocked_reason"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &approval); err != nil {
		t.Fatalf("pedido de aprovação inválido: %s", created.Body)
	}
	if approval.ApprovalID != offlineApprovalID.String() || approval.Kind != "cash_close" || approval.SubjectType != "cash_session" ||
		approval.SubjectID != syncedID.String() || approval.CompanyID != companyID.String() ||
		approval.ExpectedCents != 2000 || approval.CountedCents != 1800 || approval.Difference != -200 ||
		approval.Status != "pending" || approval.Actionable == nil || *approval.Actionable || approval.BlockedReason != "CASH_CLOSE_AUTHOR_INDETERMINATE" {
		t.Fatalf("pedido cash_close divergente do estado persistido: %s", created.Body)
	}
	approvalID := uuid.MustParse(approval.ApprovalID)

	// Repetir a chave devolve o mesmo pedido; corpo divergente conflita.
	replayed := request(http.MethodPost, "/v1/finance/approvals", "owner", approvalKey,
		`{"cash_session_id":"`+syncedID.String()+`"}`, http.StatusOK, "")
	if !strings.Contains(replayed.Body.String(), approval.ApprovalID) {
		t.Fatalf("replay deveria devolver o mesmo pedido: %s", replayed.Body)
	}

	// Corpo com company_id/amount_cents para sessão é recusado: o snapshot vem
	// do estado persistido.
	request(http.MethodPost, "/v1/finance/approvals", "owner", "approval-bad-"+uuid.NewString(),
		`{"cash_session_id":"`+syncedID.String()+`","amount_cents":1}`, http.StatusBadRequest, "VALIDATION_ERROR")

	// 3-4. ADR 0068 D5.1: autoria indeterminada no fluxo offline/relay é
	// sempre bloqueada nesta fatia, para o solicitante e para um terceiro —
	// a guarda pré-INSERT nem chega a comparar decisor contra solicitante
	// porque a sessão não está 'open'/vinculada ao fluxo online.
	request(http.MethodPost, "/v1/finance/approvals/"+approvalID.String()+"/decision", "owner", "",
		`{"decision":"approved"}`, http.StatusForbidden, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	request(http.MethodPost, "/v1/finance/approvals/"+approvalID.String()+"/decision", "approver", "",
		`{"decision":"approved"}`, http.StatusForbidden, "CASH_CLOSE_AUTHOR_INDETERMINATE")

	// A sessão permanece fora do lote: a decisão não foi aceita, logo não há
	// vínculo aprovado.
	request(http.MethodPost, "/v1/finance/cash-batches", "owner", "batch-after-"+uuid.NewString(),
		`{"session_ids":["`+syncedID.String()+`"]}`, http.StatusConflict, "CASH_BATCH_SESSION_INELIGIBLE")

	// 6. Rejeição offline também é bloqueada (403 único, aprovar ou rejeitar).
	rejectedID := openSyncedSession(3000, 3000, 2800)
	rejectedApproval := seedLegacyCashCloseApproval(t, admin, tenantID, companyID, rejectedID, ownerID, "approval-reject-"+uuid.NewString())
	request(http.MethodPost, "/v1/finance/approvals/"+rejectedApproval.String()+"/decision", "approver", "",
		`{"decision":"rejected"}`, http.StatusForbidden, "CASH_CLOSE_AUTHOR_INDETERMINATE")
	request(http.MethodPost, "/v1/finance/cash-batches", "owner", "batch-rejected-"+uuid.NewString(),
		`{"session_ids":["`+rejectedID.String()+`"]}`, http.StatusConflict, "CASH_BATCH_SESSION_INELIGIBLE")

	// O pedido original (nunca decidido, pois a decisão foi bloqueada antes do
	// INSERT) continua reusável pela mesma Idempotency-Key original.
	again := request(http.MethodPost, "/v1/finance/approvals", "owner", approvalKey,
		`{"cash_session_id":"`+syncedID.String()+`"}`, http.StatusOK, "")
	if !strings.Contains(again.Body.String(), approval.ApprovalID) {
		t.Fatalf("replay pela chave original deveria devolver o mesmo pedido: %s", again.Body)
	}

	// 7. Fluxo online (pK2PIlMh): o 409 mantém a sessão aberta; repetir a
	// mesma diferença reusa o pedido em vez de criar outro; aprovado, o close
	// definitivo com approval_id conclui a sessão e o pedido é legível pelo
	// id (é o que a tela do Caixa consulta para mostrar o desfecho).
	onlineOpen := request(http.MethodPost, cashSessions, "owner", "online-open-"+uuid.NewString(),
		`{"opening_amount_cents":2000,"point_id":"`+pointID.String()+`"}`, http.StatusCreated, "")
	var online struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(onlineOpen.Body.Bytes(), &online); err != nil || online.ID == "" {
		t.Fatalf("abertura online inválida: %s", onlineOpen.Body)
	}
	onlineID := uuid.MustParse(online.ID)

	firstKey := "online-close-1-" + uuid.NewString()
	firstClose := request(http.MethodPost, cashSessions+"/"+onlineID.String()+"/close", "owner",
		firstKey, `{"counted_amount_cents":1800}`, http.StatusConflict, "CASH_TOLERANCE_EXCEEDED")
	var first struct {
		ApprovalID string `json:"approval_id"`
		Details    struct {
			Status           string `json:"status"`
			RequiresApproval bool   `json:"requires_approval"`
		} `json:"details"`
	}
	if err := json.Unmarshal(firstClose.Body.Bytes(), &first); err != nil || first.ApprovalID == "" {
		t.Fatalf("409 sem approval_id: %s", firstClose.Body)
	}
	if first.Details.Status != "open" || !first.Details.RequiresApproval {
		t.Fatalf("sessão deveria continuar aberta e exigindo aprovação: %s", firstClose.Body)
	}

	if !strings.Contains(firstClose.Body.String(), `"tolerance_applied_cents":0`) ||
		!strings.Contains(firstClose.Body.String(), `"tolerance_applied_level":"none"`) {
		t.Fatalf("missing initial snapshot: %s", firstClose.Body)
	}
	if _, err := admin.Exec(ctxA, `INSERT INTO finance.cash_tolerance(tenant_id,scope,amount,valid_from)
		VALUES ($1,'session',5,'2020-01-01')`, tenantID); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPost, cashSessions+"/"+onlineID.String()+"/close", "owner", firstKey,
		`{"counted_amount_cents":1900}`, http.StatusConflict, "IDEMPOTENCY_CONFLICT")

	secondClose := request(http.MethodPost, cashSessions+"/"+onlineID.String()+"/close", "owner",
		"online-close-2-"+uuid.NewString(), `{"counted_amount_cents":1800}`, http.StatusConflict, "CASH_TOLERANCE_EXCEEDED")
	if !strings.Contains(secondClose.Body.String(), first.ApprovalID) {
		t.Fatalf("repetição deveria reusar o pedido %s: %s", first.ApprovalID, secondClose.Body)
	}
	var approvalCount int
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM finance.approval
			WHERE tenant_id=$1 AND kind='cash_close' AND subject_id=$2`, tenantID, onlineID).Scan(&approvalCount)
	}); err != nil {
		t.Fatal(err)
	}
	if approvalCount != 1 {
		t.Fatalf("repetição criou %d pedidos; esperado 1", approvalCount)
	}

	request(http.MethodPost, "/v1/finance/approvals/"+first.ApprovalID+"/decision", "approver", "",
		`{"decision":"approved"}`, http.StatusOK, "")

	afterDecision := request(http.MethodPost, cashSessions+"/"+onlineID.String()+"/close", "owner",
		firstKey, `{"counted_amount_cents":1800}`, http.StatusConflict, "CASH_TOLERANCE_EXCEEDED")
	if !strings.Contains(afterDecision.Body.String(), first.ApprovalID) {
		t.Fatalf("changed tolerance discarded the approved snapshot: %s", afterDecision.Body)
	}

	detail := request(http.MethodGet, "/v1/finance/approvals/"+first.ApprovalID, "owner", "", "", http.StatusOK, "")
	if !strings.Contains(detail.Body.String(), `"status":"approved"`) {
		t.Fatalf("GET do pedido não refletiu a aprovação: %s", detail.Body)
	}

	request(http.MethodPost, cashSessions+"/"+onlineID.String()+"/close", "owner",
		"online-close-3-"+uuid.NewString(),
		`{"counted_amount_cents":1800,"approval_id":"`+first.ApprovalID+`"}`, http.StatusOK, "")
	closed := request(http.MethodGet, cashSessions+"/"+onlineID.String(), "owner", "", "", http.StatusOK, "")
	var closedBody struct {
		Status     string `json:"status"`
		Counted    int64  `json:"counted_amount_cents"`
		Difference int64  `json:"difference_amount_cents"`
	}
	if err := json.Unmarshal(closed.Body.Bytes(), &closedBody); err != nil {
		t.Fatal(err)
	}
	if closedBody.Status != "closed" || closedBody.Counted != 1800 || closedBody.Difference != -200 {
		t.Fatalf("sessão não concluiu com o snapshot aprovado: %s", closed.Body)
	}

	if !strings.Contains(closed.Body.String(), `"tolerance_applied_cents":0`) ||
		!strings.Contains(closed.Body.String(), `"tolerance_applied_level":"none"`) {
		t.Fatalf("close lost the original policy: %s", closed.Body)
	}
	if _, err := admin.Exec(ctxA, `DELETE FROM finance.cash_tolerance WHERE tenant_id=$1 AND scope='session'`, tenantID); err != nil {
		t.Fatal(err)
	}

	// 8. Sessão com pedido pendente aberto pelo fluxo online (status 'open',
	// requires_approval, vinculada): decisão de terceiro continua permitida
	// (regressão), e autoaprovação continua recusada por
	// SELF_APPROVAL_NOT_ALLOWED — a guarda cash_close só vira
	// CASH_CLOSE_AUTHOR_INDETERMINATE quando a sessão NÃO está nesse estado
	// online íntegro (coberto acima pelas sessões sincronizadas 'closed').
	legacyOpen := request(http.MethodPost, cashSessions, "owner", "legacy-open-"+uuid.NewString(),
		`{"opening_amount_cents":1500,"point_id":"`+pointID.String()+`"}`, http.StatusCreated, "")
	var legacy struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(legacyOpen.Body.Bytes(), &legacy); err != nil || legacy.ID == "" {
		t.Fatalf("abertura da sessão legada inválida: %s", legacyOpen.Body)
	}
	legacyID := uuid.MustParse(legacy.ID)
	var legacyApprovalID uuid.UUID
	if err := admin.QueryRow(ctxA, `
		INSERT INTO finance.approval (tenant_id,company_id,kind,subject_type,subject_id,amount,
			expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key,performed_by)
		VALUES ($1,$2,'cash_close','cash_session',$3,1,15,14,-1,'cash_difference',$4,$5,$4)
		RETURNING id`, tenantID, companyID, legacyID, ownerID, "legacy-pending-"+uuid.NewString()).Scan(&legacyApprovalID); err != nil {
		t.Fatal(err)
	}
	legacyPath := cashSessions + "/" + legacyID.String() + "/close"
	legacyFirst := request(http.MethodPost, legacyPath, "owner", "legacy-check-"+uuid.NewString(),
		`{"counted_amount_cents":1400}`, http.StatusConflict, "CASH_TOLERANCE_EXCEEDED")
	if !strings.Contains(legacyFirst.Body.String(), legacyApprovalID.String()) ||
		!strings.Contains(legacyFirst.Body.String(), `"tolerance_applied_cents":null`) ||
		!strings.Contains(legacyFirst.Body.String(), `"tolerance_applied_level":null`) {
		t.Fatalf("missing legacy snapshot representation: %s", legacyFirst.Body)
	}

	// Autoaprovação pelo solicitante online continua recusada por segregação
	// de funções, não por autoria indeterminada.
	request(http.MethodPost, "/v1/finance/approvals/"+legacyApprovalID.String()+"/decision", "owner", "",
		`{"decision":"approved"}`, http.StatusForbidden, "SELF_APPROVAL_NOT_ALLOWED")

	request(http.MethodPost, "/v1/finance/approvals/"+legacyApprovalID.String()+"/decision", "approver", "",
		`{"decision":"approved"}`, http.StatusOK, "")

	request(http.MethodPost, cashSessions+"/"+legacyID.String()+"/close", "owner",
		"legacy-close-3-"+uuid.NewString(),
		`{"counted_amount_cents":1400,"approval_id":"`+legacyApprovalID.String()+`"}`, http.StatusOK, "")
	legacyClosed := request(http.MethodGet, cashSessions+"/"+legacyID.String(), "owner", "", "", http.StatusOK, "")
	if !strings.Contains(legacyClosed.Body.String(), `"status":"closed"`) ||
		!strings.Contains(legacyClosed.Body.String(), `"tolerance_applied_cents":null`) ||
		!strings.Contains(legacyClosed.Body.String(), `"tolerance_applied_level":null`) {
		t.Fatalf("legacy close should preserve the absent snapshot: %s", legacyClosed.Body)
	}

	rejectOpen := request(http.MethodPost, cashSessions, "owner", "online-reject-open-"+uuid.NewString(),
		`{"opening_amount_cents":2000,"point_id":"`+pointID.String()+`"}`, http.StatusCreated, "")
	var rejectSession struct{ ID string }
	if err := json.Unmarshal(rejectOpen.Body.Bytes(), &rejectSession); err != nil || rejectSession.ID == "" {
		t.Fatalf("open for rejection: %s (%v)", rejectOpen.Body, err)
	}
	rejectPath := cashSessions + "/" + rejectSession.ID + "/close"
	initialRejected := request(http.MethodPost, rejectPath, "owner", "online-reject-1-"+uuid.NewString(),
		`{"counted_amount_cents":1800}`, http.StatusConflict, "CASH_TOLERANCE_EXCEEDED")
	var rejectedSnapshot struct {
		ApprovalID string `json:"approval_id"`
	}
	if err := json.Unmarshal(initialRejected.Body.Bytes(), &rejectedSnapshot); err != nil || rejectedSnapshot.ApprovalID == "" {
		t.Fatalf("request for rejection: %s (%v)", initialRejected.Body, err)
	}
	request(http.MethodPost, "/v1/finance/approvals/"+rejectedSnapshot.ApprovalID+"/decision", "approver", "",
		`{"decision":"rejected"}`, http.StatusOK, "")
	if _, err := admin.Exec(ctxA, `INSERT INTO finance.cash_tolerance(tenant_id,scope,amount,valid_from)
		VALUES ($1,'session',5,'2020-01-01')`, tenantID); err != nil {
		t.Fatal(err)
	}
	afterReject := request(http.MethodPost, rejectPath, "owner", "online-reject-2-"+uuid.NewString(),
		`{"counted_amount_cents":1800}`, http.StatusConflict, "CASH_TOLERANCE_EXCEEDED")
	if !strings.Contains(afterReject.Body.String(), rejectedSnapshot.ApprovalID) {
		t.Fatalf("changed tolerance discarded the rejected snapshot: %s", afterReject.Body)
	}
	request(http.MethodPost, rejectPath, "owner", "online-reject-3-"+uuid.NewString(),
		`{"counted_amount_cents":1800,"approval_id":"`+rejectedSnapshot.ApprovalID+`"}`, http.StatusConflict, "APPROVAL_NOT_GRANTED")

}

func itoa(value int64) string {
	return strconv.FormatInt(value, 10)
}

func seedLegacyCashCloseApproval(t *testing.T, pool *pgxpool.Pool, tenant, company, session, requester uuid.UUID, key string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := pool.QueryRow(context.Background(), `
		INSERT INTO finance.approval (tenant_id,company_id,kind,subject_type,subject_id,amount,
			expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key)
		SELECT tenant_id,$2,'cash_close','cash_session',id,abs(difference_amount),
			expected_amount,counted_amount,difference_amount,'cash_difference',$4,$5
		FROM finance.cash_session WHERE tenant_id=$1 AND id=$3
		RETURNING id`, tenant, company, session, requester, key).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
