package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFinancePaymentsHTTP_PayableResumeApproval cobre a F2 fatia 1 (QHQ6ucNT,
// #265, parecer docs/qa/financeiro-f2-parecer-desenho-2026-12-14.md e mapa
// docs/plans/financeiro-f2-mapa-2026-12-14.md): AP-1 (decisão do
// Líder/Ronaldo 14/12/2026) — retomada da aprovação de uma baixa a pagar só
// pelo solicitante autorizado — e AP-2 — campo aditivo `consumed` em
// finance.approval, derivado de EXISTS(payment.approval_id), sem alterar o
// status da decisão. Exercita o endpoint HTTP real contra Postgres como
// amparius_app (RLS ativa).
func TestFinancePaymentsHTTP_PayableResumeApproval(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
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

	tenantA := uuid.New()
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$2,'economic_group','active')`,
		tenantA, "F2AP1-"+tenantA.String()); err != nil {
		t.Fatal(err)
	}
	var companyA uuid.UUID
	if err := adminPool.QueryRow(ctx, `
		INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		tenantA, "cnpj-f2ap1-"+tenantA.String(), "F2AP1 Empresa", "funeral", "active").Scan(&companyA); err != nil {
		t.Fatalf("criar empresa do tenant A: %v", err)
	}

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr == nil {
			defer func() { _ = tx.Rollback(cleanupCtx) }()
			ids := []uuid.UUID{tenantA}
			for _, statement := range []string{
				"ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve",
				"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
				"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
				"ALTER TABLE finance.approval_decision DISABLE TRIGGER approval_decision_append_only",
				"ALTER TABLE finance.approval DISABLE TRIGGER approval_append_only",
				"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
				"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
				"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			} {
				if _, cleanupErr = tx.Exec(cleanupCtx, statement); cleanupErr != nil {
					break
				}
			}
			for _, statement := range []string{
				"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.approval_decision WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.approval WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.payment_threshold WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.charge_rule WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
			} {
				if cleanupErr != nil {
					break
				}
				_, cleanupErr = tx.Exec(cleanupCtx, statement, ids)
			}
			for _, statement := range []string{
				"ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve",
				"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
				"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
				"ALTER TABLE finance.approval_decision ENABLE TRIGGER approval_decision_append_only",
				"ALTER TABLE finance.approval ENABLE TRIGGER approval_append_only",
				"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
				"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
				"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
			} {
				if cleanupErr != nil {
					break
				}
				if _, cleanupErr = tx.Exec(cleanupCtx, statement); cleanupErr != nil {
					break
				}
			}
			if cleanupErr == nil {
				cleanupErr = tx.Commit(cleanupCtx)
			}
		}
		if cleanupErr != nil {
			t.Errorf("cleanup F2 AP-1/AP-2: %v", cleanupErr)
		}
	})

	ctxA := testFinanceScope(db.WithTenant(ctx, tenantA))
	requesterID, deciderID, otherRequesterID := uuid.New(), uuid.New(), uuid.New()
	for id, email := range map[uuid.UUID]string{
		requesterID:      "requester@f2ap1.teste",
		deciderID:        "decider@f2ap1.teste",
		otherRequesterID: "other@f2ap1.teste",
	} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.app_user (id,tenant_id,email,name,status) VALUES ($1,$2,$3,$3,'active')`,
			id, tenantA, email); err != nil {
			t.Fatalf("criar app_user de teste: %v", err)
		}
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.role (tenant_id,code,name) VALUES ($1,'owner','Owner'),($1,'admin','Admin')`, tenantA); err != nil {
		t.Fatal(err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.user_role (tenant_id,user_id,role_id)
		SELECT tenant_id, CASE code WHEN 'owner' THEN $2::uuid WHEN 'admin' THEN $3::uuid ELSE $4::uuid END, id
		FROM identity.role WHERE tenant_id=$1 AND code IN ('owner','admin')`, tenantA, requesterID, deciderID, otherRequesterID); err != nil {
		t.Fatal(err)
	}
	// otherRequester também precisa de finance:write para tentar retomar; dá-lo owner também (duas linhas user_role).
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.user_role (tenant_id,user_id,role_id)
		SELECT tenant_id, $2::uuid, id FROM identity.role WHERE tenant_id=$1 AND code='owner'`, tenantA, otherRequesterID); err != nil {
		t.Fatal(err)
	}
	if _, err := adminPool.Exec(ctx, `SELECT identity.seed_rbac_groups($1)`, tenantA); err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	requesterPrincipal := auth.Principal{Subject: "requester", TenantID: tenantA, UserID: requesterID, CompanyID: companyA, MFAAuthenticated: true}
	decider := requesterPrincipal
	decider.UserID = deciderID
	decider.Subject = "decider"
	otherRequester := requesterPrincipal
	otherRequester.UserID = otherRequesterID
	otherRequester.Subject = "other"
	gate := thresholdTestGate{
		cashTestGate: cashTestGate{"Bearer requester": requesterPrincipal, "Bearer decider": decider, "Bearer other": otherRequester},
		resolver:     identities,
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator:       gate,
		AuthenticatedRoutes: append(scopedAuthenticatedRoutes(repository, identities), scopedApprovalRoutes(repository)...),
	}).Handler()

	const thresholds = "/v1/finance/payment-thresholds"
	// Teto vigente baixo o bastante para forçar aprovação em qualquer baixa deste teste.
	if res := cashHTTPRequest(ctx, handler, "POST", thresholds, "requester", "", `{"company_id":"`+companyA.String()+`","amount_cents":1,"valid_from":"2000-01-01","valid_to":"2098-12-31"}`); res.Code != 201 {
		t.Fatalf("criar teto vigente: status=%d body=%s", res.Code, res.Body)
	}

	newPayableDue := func(amountCents int64, dueDate time.Time) (uuid.UUID, uuid.UUID) {
		title, err := repository.CreateTitle(ctxA, finance.Title{Direction: "payable", AmountCents: amountCents,
			DueDate: dueDate, Status: "open", Origin: "manual", CompanyID: companyA})
		if err != nil {
			t.Fatalf("criar título a pagar: %v", err)
		}
		installment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: title.ID, Number: 1,
			AmountCents: amountCents, DueDate: title.DueDate, Status: "open"})
		if err != nil {
			t.Fatalf("criar parcela a pagar: %v", err)
		}
		return title.ID, installment.ID
	}
	newPayable := func(amountCents int64) uuid.UUID {
		_, installmentID := newPayableDue(amountCents, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC))
		return installmentID
	}
	// newPayableWithoutCompany cria título sem CompanyID: a regra de encargo
	// companyA criada no meio do teste não resolve para ele, então o total
	// devido é o principal cheio (usado nos cenários de replay concorrente).
	newPayableWithoutCompany := func(amountCents int64) uuid.UUID {
		title, err := repository.CreateTitle(ctxA, finance.Title{Direction: "payable", AmountCents: amountCents,
			DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
		if err != nil {
			t.Fatalf("criar título a pagar sem empresa: %v", err)
		}
		installment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: title.ID, Number: 1,
			AmountCents: amountCents, DueDate: title.DueDate, Status: "open"})
		if err != nil {
			t.Fatalf("criar parcela a pagar sem empresa: %v", err)
		}
		return installment.ID
	}
	getPreview := func(token string, titleID, installmentID uuid.UUID, paidAt time.Time) (int, map[string]any) {
		path := "/v1/finance/titles/" + titleID.String() + "/installments/" + installmentID.String() +
			"/settlement-preview?paid_at=" + paidAt.Format(time.RFC3339)
		req := cashHTTPRequest(ctx, handler, "GET", path, token, "", "")
		var result map[string]any
		if err := json.Unmarshal(req.Body.Bytes(), &result); err != nil {
			t.Fatalf("resposta inválida: %s", req.Body)
		}
		return req.Code, result
	}
	post := func(token, key, body string) (int, map[string]any) {
		req := cashHTTPRequest(ctx, handler, "POST", financePayments, token, key, body)
		var result map[string]any
		if err := json.Unmarshal(req.Body.Bytes(), &result); err != nil {
			t.Fatalf("resposta inválida: %s", req.Body)
		}
		return req.Code, result
	}
	getApprovals := func(token, query string) (int, map[string]any) {
		req := cashHTTPRequest(ctx, handler, "GET", "/v1/finance/approvals"+query, token, "", "")
		var result map[string]any
		if err := json.Unmarshal(req.Body.Bytes(), &result); err != nil {
			t.Fatalf("resposta inválida: %s", req.Body)
		}
		return req.Code, result
	}

	// AP-1: só o solicitante original pode concluir a baixa com o approval_id
	// concedido, mesmo que outro usuário com finance:write conheça o id.
	installment := newPayable(200000)
	code, body := post("requester", "ap1-request", `{"installment_id":"`+installment.String()+`","amount_cents":200000,"method":"pix"}`)
	if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
		t.Fatalf("acima do teto deveria exigir aprovação: status=%d body=%v", code, body)
	}
	approvalIDValue, _ := body["approval_id"].(string)
	approvalID, err := uuid.Parse(approvalIDValue)
	if err != nil || approvalID == uuid.Nil {
		t.Fatalf("resposta 409 deveria trazer approval_id: %v", body)
	}

	// AP-2 (antes da decisão): consumed=false, status=pending.
	code, body = getApprovals("requester", "?subject_id="+installment.String())
	if code != 200 {
		t.Fatalf("GET /approvals por subject_id: status=%d body=%v", code, body)
	}
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("filtro subject_id deveria achar exatamente 1 pedido: %v", items)
	}
	pending := items[0].(map[string]any)
	if pending["consumed"] != false || pending["status"] != "pending" {
		t.Fatalf("pedido pendente deveria ter consumed=false status=pending: %v", pending)
	}

	// Decide (segregação de funções já coberta em outro teste).
	decisionPath := "/v1/finance/approvals/" + approvalID.String() + "/decision"
	assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", decisionPath, "decider", "", `{"decision":"approved"}`), 200, "")

	// Outro usuário autorizado (finance:write, não o solicitante) tenta retomar:
	// 403 APPROVAL_REQUESTER_MISMATCH, nenhum payment gravado.
	code, body = post("other", "ap1-other-resume", `{"installment_id":"`+installment.String()+`","amount_cents":200000,"method":"pix","approval_id":"`+approvalID.String()+`"}`)
	if code != 403 || body["code"] != "APPROVAL_REQUESTER_MISMATCH" {
		t.Fatalf("retomada por outro usuário deveria ser 403 APPROVAL_REQUESTER_MISMATCH: status=%d body=%v", code, body)
	}
	var paymentCount int
	if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND approval_id=$2`, tenantA, approvalID).Scan(&paymentCount); err != nil {
		t.Fatal(err)
	}
	if paymentCount != 0 {
		t.Fatalf("retomada rejeitada não deveria gravar payment; count=%d", paymentCount)
	}

	// O solicitante original retoma a baixa com sucesso.
	code, body = post("requester", "ap1-resume", `{"installment_id":"`+installment.String()+`","amount_cents":200000,"method":"pix","approval_id":"`+approvalID.String()+`"}`)
	if code != 201 {
		t.Fatalf("retomada pelo solicitante deveria liquidar: status=%d body=%v", code, body)
	}
	paymentID, _ := body["id"].(string)

	// P2.1 (parecer f2-ap-265-retomada-revisao-independente-2026-12-14.md):
	// replay legítimo (mesmo solicitante, mesma chave, mesmo corpo) devolve o
	// mesmo pagamento, sem gravar de novo.
	code, body = post("requester", "ap1-resume", `{"installment_id":"`+installment.String()+`","amount_cents":200000,"method":"pix","approval_id":"`+approvalID.String()+`"}`)
	if code != 201 || body["id"] != paymentID {
		t.Fatalf("replay legítimo deveria devolver o mesmo pagamento: status=%d body=%v (want id=%s)", code, body, paymentID)
	}
	// Outro operador não pode obter o resultado reutilizando a mesma
	// Idempotency-Key do solicitante original, mesmo com o corpo idêntico.
	code, body = post("other", "ap1-resume", `{"installment_id":"`+installment.String()+`","amount_cents":200000,"method":"pix","approval_id":"`+approvalID.String()+`"}`)
	if code != 403 || body["code"] != "APPROVAL_REQUESTER_MISMATCH" {
		t.Fatalf("replay por outro operador deveria ser 403 APPROVAL_REQUESTER_MISMATCH: status=%d body=%v", code, body)
	}
	// O solicitante original com a mesma chave mas método diferente é corpo
	// divergente: 409 IDEMPOTENCY_CONFLICT, sem aceitar a alteração.
	code, body = post("requester", "ap1-resume", `{"installment_id":"`+installment.String()+`","amount_cents":200000,"method":"card","approval_id":"`+approvalID.String()+`"}`)
	if code != 409 || body["code"] != "IDEMPOTENCY_CONFLICT" {
		t.Fatalf("replay com método diferente deveria ser 409 IDEMPOTENCY_CONFLICT: status=%d body=%v", code, body)
	}
	if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND approval_id=$2`, tenantA, approvalID).Scan(&paymentCount); err != nil {
		t.Fatal(err)
	}
	if paymentCount != 1 {
		t.Fatalf("replay por outro operador e com método divergente não deveriam gravar payment novo; count=%d", paymentCount)
	}

	// P2.1 (rework #4, f2-ap-265-retomada-reteste-2026-12-14.md): quando o
	// cliente envia paid_at explícito, ele entra na comparação do replay;
	// reenviar o mesmo instante é aceito, um instante diferente é conflito.
	installmentPaidAt := newPayable(200000)
	code, body = post("requester", "ap1-paidat-request", `{"installment_id":"`+installmentPaidAt.String()+`","amount_cents":200000,"method":"pix"}`)
	if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
		t.Fatalf("paid_at: acima do teto deveria exigir aprovação: status=%d body=%v", code, body)
	}
	approvalPaidAtID, err := uuid.Parse(body["approval_id"].(string))
	if err != nil {
		t.Fatalf("paid_at: approval_id inválido: %v", body)
	}
	assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+approvalPaidAtID.String()+"/decision", "decider", "", `{"decision":"approved"}`), 200, "")
	explicitPaidAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	resumePaidAtBody := `{"installment_id":"` + installmentPaidAt.String() + `","amount_cents":200000,"method":"pix","approval_id":"` + approvalPaidAtID.String() + `","paid_at":"` + explicitPaidAt + `"}`
	code, body = post("requester", "ap1-paidat-resume", resumePaidAtBody)
	if code != 201 {
		t.Fatalf("paid_at: retomada com paid_at explícito deveria liquidar: status=%d body=%v", code, body)
	}
	paidAtPaymentID, _ := body["id"].(string)
	// Replay com o mesmo paid_at explícito: devolve o mesmo pagamento.
	code, body = post("requester", "ap1-paidat-resume", resumePaidAtBody)
	if code != 201 || body["id"] != paidAtPaymentID {
		t.Fatalf("paid_at: replay com o mesmo instante deveria devolver o mesmo pagamento: status=%d body=%v (want id=%s)", code, body, paidAtPaymentID)
	}
	// Replay com a mesma chave mas paid_at diferente: 409 IDEMPOTENCY_CONFLICT.
	otherPaidAt := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	resumePaidAtDivergentBody := `{"installment_id":"` + installmentPaidAt.String() + `","amount_cents":200000,"method":"pix","approval_id":"` + approvalPaidAtID.String() + `","paid_at":"` + otherPaidAt + `"}`
	code, body = post("requester", "ap1-paidat-resume", resumePaidAtDivergentBody)
	if code != 409 || body["code"] != "IDEMPOTENCY_CONFLICT" {
		t.Fatalf("paid_at: replay com instante divergente deveria ser 409 IDEMPOTENCY_CONFLICT: status=%d body=%v", code, body)
	}
	var paidAtPaymentCount int
	if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND approval_id=$2`, tenantA, approvalPaidAtID).Scan(&paidAtPaymentCount); err != nil {
		t.Fatal(err)
	}
	if paidAtPaymentCount != 1 {
		t.Fatalf("paid_at: replay divergente não deveria gravar payment novo; count=%d", paidAtPaymentCount)
	}

	// AP-2 (depois do consumo): consumed=true, status continua approved (não
	// muda por causa do consumo).
	code, body = getApprovals("requester", "?subject_id="+installment.String())
	if code != 200 {
		t.Fatalf("GET /approvals após consumo: status=%d body=%v", code, body)
	}
	items, _ = body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("ainda deveria haver 1 pedido para a parcela: %v", items)
	}
	consumed := items[0].(map[string]any)
	if consumed["consumed"] != true || consumed["status"] != "approved" {
		t.Fatalf("pedido consumido deveria ter consumed=true status=approved: %v", consumed)
	}

	// Filtro kind aditivo: kind=payment_release encontra o mesmo pedido;
	// kind inexistente não encontra nada; resposta sem filtros continua igual.
	code, body = getApprovals("requester", "?kind=payment_release&subject_id="+installment.String())
	if code != 200 {
		t.Fatalf("GET /approvals por kind: status=%d body=%v", code, body)
	}
	if items, _ = body["items"].([]any); len(items) != 1 {
		t.Fatalf("filtro kind=payment_release deveria achar o pedido: %v", items)
	}
	code, body = getApprovals("requester", "?kind=cash_close&subject_id="+installment.String())
	if code != 200 {
		t.Fatalf("GET /approvals por kind incompatível: status=%d body=%v", code, body)
	}
	if items, _ = body["items"].([]any); len(items) != 0 {
		t.Fatalf("filtro kind=cash_close não deveria achar pedido de payment_release: %v", items)
	}
	code, body = getApprovals("requester", "?subject_id=not-a-uuid")
	if code != 400 || body["code"] != "VALIDATION_ERROR" {
		t.Fatalf("subject_id inválido deveria ser 400 VALIDATION_ERROR: status=%d body=%v", code, body)
	}

	// Reutilizar o mesmo approval_id com chave nova continua 409 por consumo
	// único (comportamento preservado; a checagem de requester não substitui
	// a de uso único).
	code, body = post("requester", "ap1-reuse", `{"installment_id":"`+installment.String()+`","amount_cents":200000,"method":"pix","approval_id":"`+approvalID.String()+`"}`)
	if code != 409 || body["code"] != "APPROVAL_ALREADY_USED" {
		t.Fatalf("reaproveitar approval_id já consumido deveria ser 409 APPROVAL_ALREADY_USED: status=%d body=%v", code, body)
	}

	// Regra de encargo vigente para a parcela a pagar (multa, juros e
	// desconto), para provar que a retomada com approval_id fixo compõe a
	// baixa exatamente como a prévia (F2 fatia QHQ6ucNT/#265, "tratar a
	// divergência principal x dinheiro... cobrindo baixa com encargos e
	// desconto").
	if _, err := repository.CreateChargeRule(ctxA, finance.ChargeRule{
		Direction: "payable", CompanyID: companyA,
		PenaltyRateMicros: 20000, DailyInterestRateMicros: 1000, DiscountRateMicros: 50000,
		ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("criar regra de encargo a pagar: %v", err)
	}

	resumeWithComposition := func(name string, dueDate, paidAt time.Time, idempotencyPrefix string) {
		t.Run(name, func(t *testing.T) {
			titleID, installmentID := newPayableDue(200000, dueDate)

			previewCode, preview := getPreview("requester", titleID, installmentID, paidAt)
			if previewCode != 200 {
				t.Fatalf("settlement-preview: status=%d body=%v", previewCode, preview)
			}
			totalDue := int64(preview["total_due_cents"].(float64))

			requestBody := `{"installment_id":"` + installmentID.String() + `","amount_cents":` + itoa(totalDue) +
				`,"method":"pix","paid_at":"` + paidAt.Format(time.RFC3339) + `"}`
			code, body := post("requester", idempotencyPrefix+"-request", requestBody)
			if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
				t.Fatalf("acima do teto deveria exigir aprovação: status=%d body=%v", code, body)
			}
			approvalID, err := uuid.Parse(body["approval_id"].(string))
			if err != nil {
				t.Fatalf("approval_id inválido: %v", body)
			}
			decisionPath := "/v1/finance/approvals/" + approvalID.String() + "/decision"
			assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", decisionPath, "decider", "", `{"decision":"approved"}`), 200, "")

			resumeBody := `{"installment_id":"` + installmentID.String() + `","amount_cents":` + itoa(totalDue) +
				`,"method":"pix","paid_at":"` + paidAt.Format(time.RFC3339) + `","approval_id":"` + approvalID.String() + `"}`
			code, payment := post("requester", idempotencyPrefix+"-resume", resumeBody)
			if code != 201 {
				t.Fatalf("retomada do solicitante deveria liquidar: status=%d body=%v", code, payment)
			}
			// O valor aprovado fica fixo: a retomada não aceita valor diferente do
			// que foi usado para pedir aprovação.
			mismatchBody := `{"installment_id":"` + installmentID.String() + `","amount_cents":` + itoa(totalDue+1) +
				`,"method":"pix","paid_at":"` + paidAt.Format(time.RFC3339) + `","approval_id":"` + approvalID.String() + `"}`
			code, body = post("requester", idempotencyPrefix+"-resume-other-amount", mismatchBody)
			if code != 409 || body["code"] != "APPROVAL_NOT_GRANTED" {
				t.Fatalf("retomada com valor diferente do aprovado deveria ser 409 APPROVAL_NOT_GRANTED: status=%d body=%v", code, body)
			}

			settlementsPath := "/v1/finance/titles/" + titleID.String() + "/settlements"
			req := cashHTTPRequest(ctx, handler, "GET", settlementsPath, "requester", "", "")
			var settlementsResponse map[string]any
			if err := json.Unmarshal(req.Body.Bytes(), &settlementsResponse); err != nil {
				t.Fatalf("resposta de settlements inválida: %s", req.Body)
			}
			items, _ := settlementsResponse["items"].([]any)
			if len(items) != 1 {
				t.Fatalf("deveria haver exatamente 1 settlement: %v", items)
			}
			settlement := items[0].(map[string]any)
			for _, field := range []string{"penalty_total_cents", "interest_total_cents", "discount_total_cents", "total_due_cents"} {
				if settlement[field] != preview[field] {
					t.Fatalf("%s da baixa (%v) deveria bater com a prévia (%v)", field, settlement[field], preview[field])
				}
			}
			if int64(settlement["payment_amount_cents"].(float64)) != totalDue {
				t.Fatalf("payment_amount_cents da baixa deveria ser o total aprovado: %v != %d", settlement["payment_amount_cents"], totalDue)
			}

			// ADR 0058: quitação (inclusive via desconto) zera o saldo do
			// título e da parcela, não só o dinheiro pago (P2.3 do parecer
			// f2-ap-265-retomada-revisao-independente-2026-12-14.md).
			titleReq := cashHTTPRequest(ctx, handler, "GET", "/v1/finance/titles/"+titleID.String(), "requester", "", "")
			var titleBody map[string]any
			if err := json.Unmarshal(titleReq.Body.Bytes(), &titleBody); err != nil {
				t.Fatalf("resposta de título inválida: %s", titleReq.Body)
			}
			if titleBody["status"] != "paid" || int64(titleBody["balance_cents"].(float64)) != 0 {
				t.Fatalf("título quitado deveria estar status=paid balance_cents=0: %v", titleBody)
			}
			installmentsReq := cashHTTPRequest(ctx, handler, "GET", "/v1/finance/titles/"+titleID.String()+"/installments", "requester", "", "")
			var installmentsBody map[string]any
			if err := json.Unmarshal(installmentsReq.Body.Bytes(), &installmentsBody); err != nil {
				t.Fatalf("resposta de parcelas inválida: %s", installmentsReq.Body)
			}
			installmentItems, _ := installmentsBody["items"].([]any)
			if len(installmentItems) != 1 {
				t.Fatalf("deveria haver exatamente 1 parcela: %v", installmentItems)
			}
			installmentItem := installmentItems[0].(map[string]any)
			if installmentItem["status"] != "paid" || int64(installmentItem["balance_cents"].(float64)) != 0 {
				t.Fatalf("parcela quitada deveria estar status=paid balance_cents=0: %v", installmentItem)
			}
		})
	}
	// Multa e juros: vencida há 10 dias.
	resumeWithComposition("retomada com multa e juros", time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC), "ap1-charges")
	// Desconto: paga no vencimento.
	resumeWithComposition("retomada com desconto", time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC), time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC), "ap1-discount")

	// P2.2 (parecer f2-ap-265-retomada-revisao-independente-2026-12-14.md):
	// duas retomadas concorrentes com chaves de idempotência diferentes para
	// a mesma aprovação devem gerar exatamente 1×201 e 1×409
	// APPROVAL_ALREADY_USED, nunca 409 FINANCE_CONFLICT.
	t.Run("retomadas concorrentes consomem a aprovação uma única vez", func(t *testing.T) {
		// Sem CompanyID: a regra de encargo (escopo companyA) não resolve
		// para este título, então nenhuma multa/juros/desconto altera o
		// total devido e a corrida permanece só sobre o consumo da
		// aprovação.
		raceTitle, err := repository.CreateTitle(ctxA, finance.Title{Direction: "payable", AmountCents: 200000,
			DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
		if err != nil {
			t.Fatalf("criar título da corrida: %v", err)
		}
		raceInstallmentRow, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: raceTitle.ID, Number: 1,
			AmountCents: 200000, DueDate: raceTitle.DueDate, Status: "open"})
		if err != nil {
			t.Fatalf("criar parcela da corrida: %v", err)
		}
		raceInstallment := raceInstallmentRow.ID
		code, body := post("requester", "ap1-race-request", `{"installment_id":"`+raceInstallment.String()+`","amount_cents":200000,"method":"pix"}`)
		if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
			t.Fatalf("acima do teto deveria exigir aprovação: status=%d body=%v", code, body)
		}
		raceApprovalID, err := uuid.Parse(body["approval_id"].(string))
		if err != nil {
			t.Fatalf("approval_id inválido: %v", body)
		}
		assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+raceApprovalID.String()+"/decision",
			"decider", "", `{"decision":"approved"}`), 200, "")

		resumeBody := `{"installment_id":"` + raceInstallment.String() + `","amount_cents":200000,"method":"pix","approval_id":"` + raceApprovalID.String() + `"}`
		var wg sync.WaitGroup
		codes := make([]int, 2)
		bodies := make([]map[string]any, 2)
		keys := []string{"ap1-race-a", "ap1-race-b"}
		for i := range keys {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				codes[i], bodies[i] = post("requester", keys[i], resumeBody)
			}(i)
		}
		wg.Wait()

		var okCount, usedCount int
		for i, code := range codes {
			switch code {
			case 201:
				okCount++
			case 409:
				if bodies[i]["code"] == "APPROVAL_ALREADY_USED" {
					usedCount++
				} else {
					t.Fatalf("perdedora da corrida deveria ser 409 APPROVAL_ALREADY_USED, recebido %v", bodies[i])
				}
			default:
				t.Fatalf("resultado inesperado na corrida: status=%d body=%v", code, bodies[i])
			}
		}
		if okCount != 1 || usedCount != 1 {
			t.Fatalf("corrida deveria gerar 1x201 e 1x409 APPROVAL_ALREADY_USED: codes=%v bodies=%v", codes, bodies)
		}
		var raceCount int
		if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND approval_id=$2`, tenantA, raceApprovalID).Scan(&raceCount); err != nil {
			t.Fatal(err)
		}
		if raceCount != 1 {
			t.Fatalf("consumo único da aprovação deveria gravar exatamente 1 payment; count=%d", raceCount)
		}
	})

	// P2.1 (rework #5, f2-ap-265-retomada-terceiro-reteste-2026-12-14.md):
	// parcela a pagar já quitada via desconto deve recusar TANTO a prévia
	// quanto a retomada (mesmo depois de aprovada) com 409 FINANCE_CONFLICT,
	// sem gravar nada por cima. Antes do rework #5, settlement-preview e
	// SettlePayableInstallment/SettleInstallment ainda usavam
	// SUM(principal_amount) sem settlement e ofereciam saldo cheio sobre uma
	// parcela já quitada, permitindo uma segunda baixa indevida.
	t.Run("parcela quitada por desconto recusa prévia e retomada", func(t *testing.T) {
		dueDate := time.Date(2026, 12, 25, 15, 0, 0, 0, time.UTC)
		titleID, installmentID := newPayableDue(200000, dueDate)

		previewCode, preview := getPreview("requester", titleID, installmentID, dueDate)
		if previewCode != 200 {
			t.Fatalf("prévia inicial: status=%d body=%v", previewCode, preview)
		}
		totalDue := int64(preview["total_due_cents"].(float64))

		requestBody := `{"installment_id":"` + installmentID.String() + `","amount_cents":` + itoa(totalDue) +
			`,"method":"pix","paid_at":"` + dueDate.Format(time.RFC3339) + `"}`
		code, body := post("requester", "ap1-discharge-request", requestBody)
		if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
			t.Fatalf("acima do teto deveria exigir aprovação: status=%d body=%v", code, body)
		}
		approvalID, err := uuid.Parse(body["approval_id"].(string))
		if err != nil {
			t.Fatalf("approval_id inválido: %v", body)
		}
		assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+approvalID.String()+"/decision",
			"decider", "", `{"decision":"approved"}`), 200, "")
		resumeBody := `{"installment_id":"` + installmentID.String() + `","amount_cents":` + itoa(totalDue) +
			`,"method":"pix","paid_at":"` + dueDate.Format(time.RFC3339) + `","approval_id":"` + approvalID.String() + `"}`
		code, body = post("requester", "ap1-discharge-resume", resumeBody)
		if code != 201 {
			t.Fatalf("retomada deveria quitar a parcela: status=%d body=%v", code, body)
		}

		// Parcela já quitada (via desconto): a prévia agora deve recusar.
		previewCode, preview = getPreview("requester", titleID, installmentID, time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
		if previewCode != 409 || preview["code"] != "FINANCE_CONFLICT" {
			t.Fatalf("prévia sobre parcela quitada deveria ser 409 FINANCE_CONFLICT: status=%d body=%v", previewCode, preview)
		}

		// Uma segunda aprovação/retomada sobre a mesma parcela já quitada deve
		// ser recusada em SettlePayableInstallment/SettleInstallment com 409
		// FINANCE_CONFLICT, sem gravar payment/settlement novo.
		code, body = post("requester", "ap1-discharge-second-request", `{"installment_id":"`+installmentID.String()+`","amount_cents":2,"method":"pix"}`)
		if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
			t.Fatalf("segunda tentativa acima do teto deveria exigir aprovação: status=%d body=%v", code, body)
		}
		secondApprovalID, err := uuid.Parse(body["approval_id"].(string))
		if err != nil {
			t.Fatalf("approval_id da segunda tentativa inválido: %v", body)
		}
		assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+secondApprovalID.String()+"/decision",
			"decider", "", `{"decision":"approved"}`), 200, "")
		code, body = post("requester", "ap1-discharge-second-resume",
			`{"installment_id":"`+installmentID.String()+`","amount_cents":2,"method":"pix","approval_id":"`+secondApprovalID.String()+`"}`)
		if code != 409 || body["code"] != "FINANCE_CONFLICT" {
			t.Fatalf("retomada sobre parcela já quitada deveria ser 409 FINANCE_CONFLICT: status=%d body=%v", code, body)
		}
		var settlementCount int
		if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.settlement s JOIN finance.payment p ON p.tenant_id=s.tenant_id AND p.id=s.payment_id
			WHERE s.tenant_id=$1 AND p.installment_id=$2`, tenantA, installmentID).Scan(&settlementCount); err != nil {
			t.Fatal(err)
		}
		if settlementCount != 1 {
			t.Fatalf("retomada recusada não deveria gravar settlement novo; count=%d", settlementCount)
		}
	})

	// P2.2 (rework #5, f2-ap-265-retomada-terceiro-reteste-2026-12-14.md):
	// duas retomadas CONCORRENTES com a MESMA Idempotency-Key precisam
	// serializar pela chave (lockFinanceKey) e comparar o corpo inteiro;
	// payload divergente (method diferente) não pode gerar 2×201 para "o
	// mesmo pagamento" — deve ser 1×201 + 1×409 IDEMPOTENCY_CONFLICT.
	t.Run("retomada concorrente com mesma chave e payload divergente", func(t *testing.T) {
		installmentID := newPayableWithoutCompany(200000)
		code, body := post("requester", "ap1-key-race-request", `{"installment_id":"`+installmentID.String()+`","amount_cents":200000,"method":"pix"}`)
		if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
			t.Fatalf("acima do teto deveria exigir aprovação: status=%d body=%v", code, body)
		}
		approvalID, err := uuid.Parse(body["approval_id"].(string))
		if err != nil {
			t.Fatalf("approval_id inválido: %v", body)
		}
		assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+approvalID.String()+"/decision",
			"decider", "", `{"decision":"approved"}`), 200, "")

		const sharedKey = "ap1-key-race-shared"
		bodyPix := `{"installment_id":"` + installmentID.String() + `","amount_cents":200000,"method":"pix","approval_id":"` + approvalID.String() + `"}`
		bodyCard := `{"installment_id":"` + installmentID.String() + `","amount_cents":200000,"method":"card","approval_id":"` + approvalID.String() + `"}`
		payloads := []string{bodyPix, bodyCard}
		var wg sync.WaitGroup
		codes := make([]int, 2)
		bodies := make([]map[string]any, 2)
		for i := range payloads {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				codes[i], bodies[i] = post("requester", sharedKey, payloads[i])
			}(i)
		}
		wg.Wait()

		var okCount, conflictCount int
		for i, code := range codes {
			switch code {
			case 201:
				okCount++
			case 409:
				if bodies[i]["code"] == "IDEMPOTENCY_CONFLICT" {
					conflictCount++
				} else {
					t.Fatalf("perdedora com payload divergente deveria ser 409 IDEMPOTENCY_CONFLICT, recebido %v", bodies[i])
				}
			default:
				t.Fatalf("resultado inesperado na corrida de chave: status=%d body=%v", code, bodies[i])
			}
		}
		if okCount != 1 || conflictCount != 1 {
			t.Fatalf("corrida com payload divergente deveria gerar 1x201 e 1x409 IDEMPOTENCY_CONFLICT: codes=%v bodies=%v", codes, bodies)
		}
		var paymentCount int
		if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND approval_id=$2`, tenantA, approvalID).Scan(&paymentCount); err != nil {
			t.Fatal(err)
		}
		if paymentCount != 1 {
			t.Fatalf("corrida com payload divergente deveria gravar exatamente 1 payment; count=%d", paymentCount)
		}
	})

	// Payload IDÊNTICO concorrente com a mesma chave: as duas devem devolver
	// 201 com o MESMO payment_id (replay legítimo, não duplicação).
	t.Run("retomada concorrente com mesma chave e payload idêntico", func(t *testing.T) {
		installmentID := newPayableWithoutCompany(200000)
		code, body := post("requester", "ap1-key-race-same-request", `{"installment_id":"`+installmentID.String()+`","amount_cents":200000,"method":"pix"}`)
		if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
			t.Fatalf("acima do teto deveria exigir aprovação: status=%d body=%v", code, body)
		}
		approvalID, err := uuid.Parse(body["approval_id"].(string))
		if err != nil {
			t.Fatalf("approval_id inválido: %v", body)
		}
		assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+approvalID.String()+"/decision",
			"decider", "", `{"decision":"approved"}`), 200, "")

		const sharedKey = "ap1-key-race-same-shared"
		sameBody := `{"installment_id":"` + installmentID.String() + `","amount_cents":200000,"method":"pix","approval_id":"` + approvalID.String() + `"}`
		var wg sync.WaitGroup
		codes := make([]int, 2)
		bodies := make([]map[string]any, 2)
		for i := range codes {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				codes[i], bodies[i] = post("requester", sharedKey, sameBody)
			}(i)
		}
		wg.Wait()

		if codes[0] != 201 || codes[1] != 201 {
			t.Fatalf("payload idêntico concorrente deveria devolver 201 nas duas chamadas: codes=%v bodies=%v", codes, bodies)
		}
		if bodies[0]["id"] != bodies[1]["id"] {
			t.Fatalf("payload idêntico concorrente deveria devolver o MESMO payment_id: %v != %v", bodies[0]["id"], bodies[1]["id"])
		}
		var paymentCount int
		if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND approval_id=$2`, tenantA, approvalID).Scan(&paymentCount); err != nil {
			t.Fatal(err)
		}
		if paymentCount != 1 {
			t.Fatalf("payload idêntico concorrente deveria gravar exatamente 1 payment; count=%d", paymentCount)
		}
	})

	// P2 (rework #6, f2-ap-265-retomada-quarto-reteste-2026-12-14.md):
	// duas retomadas concorrentes com a MESMA chave e o MESMO corpo SEM
	// paid_at explícito precisam devolver 2×201 com o mesmo payment_id e um
	// único payment. Antes do rework #6, SettlePayableInstallment preenchia
	// paid_at com time.Now() antes de chamar SettleInstallment; quando as
	// duas chamadas cursavam a transação concorrente de gravação, a segunda
	// comparava dois instantes gerados internamente e devolvia 409
	// IDEMPOTENCY_CONFLICT. Várias rodadas com início sincronizado (e
	// pequeno atraso alternado) exercitam essa janela concorrente.
	t.Run("retomada concorrente sem paid_at com mesmo corpo", func(t *testing.T) {
		for round := 0; round < 8; round++ {
			installmentID := newPayableWithoutCompany(200000)
			requestKey := "ap1-key-race-nodate-request-" + itoa(int64(round))
			code, body := post("requester", requestKey, `{"installment_id":"`+installmentID.String()+`","amount_cents":200000,"method":"pix"}`)
			if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
				t.Fatalf("rodada %d: acima do teto deveria exigir aprovação: status=%d body=%v", round, code, body)
			}
			approvalID, err := uuid.Parse(body["approval_id"].(string))
			if err != nil {
				t.Fatalf("rodada %d: approval_id inválido: %v", round, body)
			}
			assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+approvalID.String()+"/decision",
				"decider", "", `{"decision":"approved"}`), 200, "")

			sharedKey := "ap1-key-race-nodate-shared-" + itoa(int64(round))
			sameBody := `{"installment_id":"` + installmentID.String() + `","amount_cents":200000,"method":"pix","approval_id":"` + approvalID.String() + `"}`
			start := make(chan struct{})
			var wg sync.WaitGroup
			codes := make([]int, 2)
			bodies := make([]map[string]any, 2)
			for i := range codes {
				wg.Add(1)
				go func(i int) {
					defer wg.Done()
					<-start
					if i == 1 && round%2 == 1 {
						time.Sleep(time.Duration(round) * time.Millisecond)
					}
					codes[i], bodies[i] = post("requester", sharedKey, sameBody)
				}(i)
			}
			close(start)
			wg.Wait()

			if codes[0] != 201 || codes[1] != 201 {
				t.Fatalf("rodada %d: retomadas concorrentes sem paid_at deveriam devolver 201 nas duas: codes=%v bodies=%v", round, codes, bodies)
			}
			if bodies[0]["id"] != bodies[1]["id"] {
				t.Fatalf("rodada %d: retomadas concorrentes sem paid_at deveriam devolver o MESMO payment_id: %v != %v", round, bodies[0]["id"], bodies[1]["id"])
			}
			var paymentCount int
			if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND approval_id=$2`, tenantA, approvalID).Scan(&paymentCount); err != nil {
				t.Fatal(err)
			}
			if paymentCount != 1 {
				t.Fatalf("rodada %d: retomadas concorrentes sem paid_at deveriam gravar exatamente 1 payment; count=%d", round, paymentCount)
			}
		}
	})

	// P1 (rework #7): retomada aprovada sem paid_at explícito preenchia o
	// payment/settlement com a data zero (0001-01-01) porque
	// settleInstallmentTx recebia o paidAt original (zero), não o
	// effectivePaidAt já calculado para o teto. Confere que payment e
	// settlement gravam "agora" e que o replay devolve o mesmo pagamento.
	t.Run("retomada aprovada sem paid_at grava paid_at próximo de agora", func(t *testing.T) {
		installmentID := newPayableWithoutCompany(200000)
		requestKey := "ap1-key-paidat-p1-request"
		before := time.Now().Add(-time.Minute)
		code, body := post("requester", requestKey, `{"installment_id":"`+installmentID.String()+`","amount_cents":200000,"method":"pix"}`)
		if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
			t.Fatalf("acima do teto deveria exigir aprovação: status=%d body=%v", code, body)
		}
		approvalID, err := uuid.Parse(body["approval_id"].(string))
		if err != nil {
			t.Fatalf("approval_id inválido: %v", body)
		}
		assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+approvalID.String()+"/decision",
			"decider", "", `{"decision":"approved"}`), 200, "")

		resumeKey := "ap1-key-paidat-p1-resume"
		resumeBody := `{"installment_id":"` + installmentID.String() + `","amount_cents":200000,"method":"pix","approval_id":"` + approvalID.String() + `"}`
		code, body = post("requester", resumeKey, resumeBody)
		if code != 201 {
			t.Fatalf("retomada aprovada sem paid_at deveria liquidar: status=%d body=%v", code, body)
		}
		paymentID := body["id"].(string)

		var paymentPaidAt, settlementPaidAt time.Time
		if err := adminPool.QueryRow(ctx, `SELECT paid_at FROM finance.payment WHERE tenant_id=$1 AND id=$2`, tenantA, paymentID).Scan(&paymentPaidAt); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(ctx, `SELECT paid_at FROM finance.settlement WHERE tenant_id=$1 AND payment_id=$2`, tenantA, paymentID).Scan(&settlementPaidAt); err != nil {
			t.Fatal(err)
		}
		if paymentPaidAt.Before(before) {
			t.Fatalf("payment.paid_at não deveria ser ano 0001 nem anterior ao teste: %v", paymentPaidAt)
		}
		if !settlementPaidAt.Equal(paymentPaidAt) {
			t.Fatalf("settlement.paid_at deveria usar a mesma data do payment: payment=%v settlement=%v", paymentPaidAt, settlementPaidAt)
		}

		// Replay com a mesma chave e o mesmo corpo (sem paid_at): devolve o
		// mesmo pagamento, sem comparar paid_at (não explícito).
		code, body = post("requester", resumeKey, resumeBody)
		if code != 201 || body["id"] != paymentID {
			t.Fatalf("replay sem paid_at deveria devolver o mesmo pagamento: status=%d body=%v (want id=%s)", code, body, paymentID)
		}
	})

	_ = strings.TrimSpace
}
