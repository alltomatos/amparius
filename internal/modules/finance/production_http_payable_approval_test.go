package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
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

// TestFinancePaymentsHTTP_PayableApprovalGate é o rework da FIN-03C (#160,
// PR #166): o parecer do Analista (docs/qa/fin-03c-parecer.md) reprovou por
// bloqueante que POST /v1/finance/payments não aplicava o teto de aprovação
// a contas a pagar — chamava CreatePaymentIdempotent direto, ignorando
// payment_threshold/approval_id. Este teste exercita o endpoint HTTP real
// contra Postgres como amparius_app: acima do teto sem approval_id (409 sem
// gravar payment), aprovação concedida e consumida uma única vez,
// segregação de funções, abaixo do teto (direto), sem teto (falha fechada) e
// o caminho receivable preservado.
func TestFinancePaymentsHTTP_PayableApprovalGate(t *testing.T) {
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

	tenantA, tenantB := uuid.New(), uuid.New()
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$2,'economic_group','active')`, tenantB, "FIN03F-"+tenantB.String()); err != nil {
		t.Fatal(err)
	}
	var role string
	var superuser, bypass bool
	if err := database.WithTenantTx(db.WithTenant(ctx, tenantA), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&role, &superuser, &bypass)
	}); err != nil || role != "amparius_app" || superuser || bypass {
		t.Fatalf("papel de teste: %s superuser=%v bypass=%v err=%v", role, superuser, bypass, err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
		tenantA, "FIN03C-HTTP "+tenantA.String(), "doc-"+tenantA.String(), "economic_group", "active"); err != nil {
		t.Fatal(err)
	}
	var companyA uuid.UUID
	if err := adminPool.QueryRow(ctx, `
		INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		tenantA, "cnpj-fin03c-http-"+tenantA.String(), "FIN03C HTTP Empresa", "funeral", "active").Scan(&companyA); err != nil {
		t.Fatalf("criar empresa do tenant A: %v", err)
	}

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr == nil {
			defer func() { _ = tx.Rollback(cleanupCtx) }()
			ids := []uuid.UUID{tenantA, tenantB}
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
			t.Errorf("cleanup FIN-03C HTTP: %v", cleanupErr)
		}
	})

	ctxA := testFinanceScope(db.WithTenant(ctx, tenantA))
	requesterID, deciderID := uuid.New(), uuid.New()
	for id, email := range map[uuid.UUID]string{requesterID: "requester@fin03c.teste", deciderID: "decider@fin03c.teste"} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.app_user (id,tenant_id,email,name,status) VALUES ($1,$2,$3,$3,'active')`,
			id, tenantA, email); err != nil {
			t.Fatalf("criar app_user de teste: %v", err)
		}
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.role (tenant_id,code,name) VALUES ($1,'owner','Owner'),($1,'admin','Admin'),($1,'viewer','Viewer')`, tenantA); err != nil {
		t.Fatal(err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.user_role (tenant_id,user_id,role_id)
		SELECT tenant_id, CASE code WHEN 'owner' THEN $2::uuid ELSE $3::uuid END, id
		FROM identity.role WHERE tenant_id=$1 AND code IN ('owner','admin')`, tenantA, requesterID, deciderID); err != nil {
		t.Fatal(err)
	}
	for attempt := 1; attempt <= 2; attempt++ {
		if _, err := adminPool.Exec(ctx, `SELECT identity.seed_rbac_groups($1)`, tenantA); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := adminPool.QueryRow(ctx, `
			SELECT count(*) FROM identity.group_permission p
			JOIN identity.access_group g ON g.tenant_id=p.tenant_id AND g.id=p.group_id
			WHERE p.tenant_id=$1 AND p.module_code='finance'
			AND p.action IN ('approve_payment','approve_cash','approve_cash_batch','configure_approval_threshold')
			AND p.company_id IS NULL AND p.record_scope='all'`, tenantA).Scan(&count); err != nil || count != 8 {
			t.Fatalf("seed %d: esperava 8 concessões, obtive %d (%v)", attempt, count, err)
		}
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	requesterPrincipal := auth.Principal{Subject: "requester", TenantID: tenantA, UserID: requesterID, CompanyID: companyA, MFAAuthenticated: true}
	reader, outsider, decider := requesterPrincipal, requesterPrincipal, requesterPrincipal
	reader.Subject = "reader"
	outsider.TenantID = tenantB
	decider.UserID = deciderID
	reader.UserID = uuid.New()
	gate := thresholdTestGate{
		cashTestGate: cashTestGate{"Bearer requester": requesterPrincipal, "Bearer reader": reader, "Bearer outsider": outsider, "Bearer decider": decider},
		resolver:     identities,
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator:       gate,
		AuthenticatedRoutes: append(scopedAuthenticatedRoutes(repository, identities), scopedApprovalRoutes(repository)...),
	}).Handler()
	const thresholds = "/v1/finance/payment-thresholds"
	createThreshold := func(token, from string, status int, code string) string {
		t.Helper()
		res := cashHTTPRequest(ctx, handler, "POST", thresholds, token, "", `{"company_id":"`+companyA.String()+`","amount_cents":50000,"valid_from":"`+from+`"}`)
		assertCashHTTP(t, res, status, code)
		if status != 201 {
			return ""
		}
		var item finance.PaymentThreshold
		if err := json.Unmarshal(res.Body.Bytes(), &item); err != nil || item.ID == uuid.Nil || item.Version != 1 {
			t.Fatalf("teto criado: %s (%v)", res.Body, err)
		}
		return item.ID.String()
	}
	endThreshold := func(token, id, date string, status int, code string) {
		t.Helper()
		assertCashHTTP(t, cashHTTPRequest(ctx, handler, "PATCH", thresholds+"/"+id, token, "", `{"valid_to":"`+date+`","expected_version":1}`), status, code)
	}

	newPayable := func(amountCents int64) uuid.UUID {
		title, err := repository.CreateTitle(ctxA, finance.Title{Direction: "payable", AmountCents: amountCents,
			DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
		if err != nil {
			t.Fatalf("criar título a pagar: %v", err)
		}
		installment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: title.ID, Number: 1,
			AmountCents: amountCents, DueDate: title.DueDate, Status: "open"})
		if err != nil {
			t.Fatalf("criar parcela a pagar: %v", err)
		}
		return installment.ID
	}
	paymentCount := func(key string) int {
		var count int
		if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND idempotency_key=$2`, tenantA, key).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}
	post := func(key, body string) (int, map[string]any) {
		req := cashHTTPRequest(ctx, handler, "POST", financePayments, "requester", key, body)
		var result map[string]any
		if err := json.Unmarshal(req.Body.Bytes(), &result); err != nil {
			t.Fatalf("resposta inválida: %s", req.Body)
		}
		return req.Code, result
	}

	// Sem nenhum finance.payment_threshold vigente: falha fechada, qualquer
	// baixa a pagar exige aprovação e nenhum payment é gravado.
	noThreshold := newPayable(5000)
	code, body := post("http-ac10-no-threshold", `{"installment_id":"`+noThreshold.String()+`","amount_cents":5000,"method":"pix"}`)
	if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
		t.Fatalf("sem teto deveria exigir aprovação: status=%d body=%v", code, body)
	}
	if paymentCount("http-ac10-no-threshold") != 0 {
		t.Fatal("sem teto não deveria gravar payment")
	}

	createThreshold("reader", "2000-01-01", 403, "PERMISSION_DENIED")
	future := createThreshold("requester", "2099-01-01", 201, "")
	code, body = post("http-future", `{"installment_id":"`+noThreshold.String()+`","amount_cents":5000,"method":"pix"}`)
	if code != 409 || body["code"] != "APPROVAL_REQUIRED" || paymentCount("http-future") != 0 {
		t.Fatalf("teto futuro: %d %v", code, body)
	}
	endThreshold("requester", future, "2099-02-01", 200, "")
	createThreshold("requester", "2000-01-01", 409, "PAYMENT_THRESHOLD_OVERLAP")
	res := cashHTTPRequest(ctx, handler, "POST", thresholds, "requester", "", `{"company_id":"`+companyA.String()+`","amount_cents":50000,"valid_from":"2000-01-01","valid_to":"2098-12-31"}`)
	assertCashHTTP(t, res, 201, "")
	var active finance.PaymentThreshold
	if err := json.Unmarshal(res.Body.Bytes(), &active); err != nil || active.ID == uuid.Nil {
		t.Fatalf("teto vigente: %s (%v)", res.Body, err)
	}
	endThreshold("outsider", active.ID.String(), "2000-02-01", 403, "PERMISSION_DENIED")
	if _, err := repository.EndPaymentThreshold(testFinanceScope(db.WithTenant(ctx, tenantB)), active.ID, time.Date(2000, 2, 1, 0, 0, 0, 0, time.UTC), 1); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("alteração de teto de outro tenant: %v", err)
	}
	if err := database.WithTenantTx(db.WithTenant(ctx, tenantB), func(ctx context.Context, tx pgx.Tx) error {
		var count int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM finance.payment_threshold WHERE id=$1`, active.ID).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			t.Errorf("RLS retornou %d teto(s) de outro tenant", count)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Abaixo do teto: liquida direto via HTTP, sem aprovação.
	belowThresholdBefore := time.Now().Add(-time.Minute)
	belowThreshold := newPayable(50000)
	code, body = post("http-below", `{"installment_id":"`+belowThreshold.String()+`","amount_cents":50000,"method":"pix"}`)
	if code != 201 {
		t.Fatalf("abaixo do teto deveria liquidar direto: status=%d body=%v", code, body)
	}
	if approvalID, ok := body["approval_id"]; ok && approvalID != nil && approvalID != "00000000-0000-0000-0000-000000000000" {
		t.Fatalf("abaixo do teto não deveria consumir aprovação: %v", body)
	}
	// P1 (rework #7): baixa direta sem paid_at explícito não pode gravar a
	// data zero (0001-01-01); settlement.paid_at deve usar o mesmo instante
	// do payment.
	belowPaymentID, _ := body["id"].(string)
	var belowPaymentPaidAt, belowSettlementPaidAt time.Time
	if err := database.WithTenantTx(db.WithTenant(ctx, tenantA), func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT paid_at FROM finance.payment WHERE tenant_id=$1 AND id=$2`, tenantA, belowPaymentID).Scan(&belowPaymentPaidAt); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT paid_at FROM finance.settlement WHERE tenant_id=$1 AND payment_id=$2`, tenantA, belowPaymentID).Scan(&belowSettlementPaidAt)
	}); err != nil {
		t.Fatal(err)
	}
	if belowPaymentPaidAt.Before(belowThresholdBefore) {
		t.Fatalf("payment.paid_at não deveria ser ano 0001 nem anterior ao teste: %v", belowPaymentPaidAt)
	}
	if !belowSettlementPaidAt.Equal(belowPaymentPaidAt) {
		t.Fatalf("settlement.paid_at deveria usar a mesma data do payment: payment=%v settlement=%v", belowPaymentPaidAt, belowSettlementPaidAt)
	}

	// Acima do teto, sem approval_id no corpo: 409 com approval_id criado, sem
	// gravar payment.
	above := newPayable(200000)
	code, body = post("http-above", `{"installment_id":"`+above.String()+`","amount_cents":200000,"method":"pix"}`)
	if code != 409 || body["code"] != "APPROVAL_REQUIRED" {
		t.Fatalf("acima do teto sem approval_id deveria ser 409 APPROVAL_REQUIRED: status=%d body=%v", code, body)
	}
	approvalIDValue, _ := body["approval_id"].(string)
	approvalID, err := uuid.Parse(approvalIDValue)
	if err != nil || approvalID == uuid.Nil {
		t.Fatalf("resposta 409 deveria trazer approval_id: %v", body)
	}
	if paymentCount("http-above") != 0 {
		t.Fatal("acima do teto sem aprovação não deveria gravar payment")
	}

	decisionPath := "/v1/finance/approvals/" + approvalID.String() + "/decision"
	assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", decisionPath, "requester", "", `{"decision":"approved"}`), 403, "SELF_APPROVAL_NOT_ALLOWED")
	assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", decisionPath, "decider", "", `{"decision":"approved"}`), 200, "")
	endThreshold("requester", active.ID.String(), "2000-02-01", 200, "")
	endThreshold("requester", active.ID.String(), "2000-02-01", 409, "VERSION_CONFLICT")
	assertCashHTTP(t, cashHTTPRequest(ctx, handler, "PATCH", thresholds+"/"+active.ID.String(), "requester", "", `{"valid_to":"2000-02-02","expected_version":2}`), 400, "VALIDATION_ERROR")
	code, body = post("http-ended", `{"installment_id":"`+noThreshold.String()+`","amount_cents":5000,"method":"pix"}`)
	if code != 409 || body["code"] != "APPROVAL_REQUIRED" || paymentCount("http-ended") != 0 {
		t.Fatalf("teto encerrado: %d %v", code, body)
	}

	// Com approval_id aprovado no corpo: 201 e consumo da aprovação.
	code, body = post("http-approved", `{"installment_id":"`+above.String()+`","amount_cents":200000,"method":"pix","approval_id":"`+approvalID.String()+`"}`)
	if code != 201 {
		t.Fatalf("com aprovação concedida deveria liquidar: status=%d body=%v", code, body)
	}
	if got, _ := body["approval_id"].(string); got != approvalID.String() {
		t.Fatalf("payment deveria registrar approval_id consumido: %v", body)
	}

	// AC-06 via HTTP: repetir o POST com a MESMA Idempotency-Key devolve 201
	// com o mesmo payment.id, sem duplicar o pagamento nem rejeitar a
	// aprovação como já usada (o replay é idempotente antes dessa checagem).
	approvedPaymentID, _ := body["id"].(string)
	if approvedPaymentID == "" {
		t.Fatalf("baixa aprovada deveria retornar payment.id: %v", body)
	}
	code, body = post("http-approved", `{"installment_id":"`+above.String()+`","amount_cents":200000,"method":"pix","approval_id":"`+approvalID.String()+`"}`)
	if code != 201 {
		t.Fatalf("replay da baixa aprovada deveria ser 201: status=%d body=%v", code, body)
	}
	if got, _ := body["id"].(string); got != approvedPaymentID {
		t.Fatalf("replay deveria devolver o mesmo payment.id: got=%q want=%q body=%v", got, approvedPaymentID, body)
	}
	if paymentCount("http-approved") != 1 {
		t.Fatalf("replay não deveria duplicar payment; count=%d", paymentCount("http-approved"))
	}

	// Reutilizar o mesmo approval_id numa segunda tentativa com uma
	// Idempotency-Key NOVA (mesma parcela, já liquidada) continua sendo
	// rejeitado por consumo único.
	code, body = post("http-reuse", `{"installment_id":"`+above.String()+`","amount_cents":200000,"method":"pix","approval_id":"`+approvalID.String()+`"}`)
	if code != 409 || body["code"] != "APPROVAL_ALREADY_USED" {
		t.Fatalf("reaproveitar approval_id deveria ser rejeitado: status=%d body=%v", code, body)
	}

	// Caminho receivable: sem gate de aprovação, mas liquidando via
	// SettleInstallment (grava settlement e atualiza status).
	receivableTitle, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 10000,
		DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "sale"})
	if err != nil {
		t.Fatalf("criar título a receber: %v", err)
	}
	receivableInstallment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: receivableTitle.ID, Number: 1,
		AmountCents: 10000, DueDate: receivableTitle.DueDate, Status: "open"})
	if err != nil {
		t.Fatalf("criar parcela a receber: %v", err)
	}
	code, body = post("http-receivable", `{"installment_id":"`+receivableInstallment.ID.String()+`","amount_cents":10000,"method":"pix"}`)
	if code != 201 {
		t.Fatalf("receivable deveria liquidar sem gate de aprovação: status=%d body=%v", code, body)
	}

	// Achado 2 da auditoria de hml (docs/qa/hml-auditoria-2026-12-06.md): a
	// baixa de AR precisa gravar settlement (histórico) e atualizar o status
	// da parcela/título, como já ocorre na baixa a pagar.
	settlements, err := repository.ListTitleSettlements(ctxA, receivableTitle.ID, 10, 0)
	if err != nil {
		t.Fatalf("listar settlements do título a receber: %v", err)
	}
	if len(settlements) != 1 {
		t.Fatalf("baixa de AR deveria gravar 1 settlement; obtive %d", len(settlements))
	}
	settledInstallment, err := repository.GetInstallmentByID(ctxA, receivableInstallment.ID)
	if err != nil {
		t.Fatalf("consultar parcela a receber: %v", err)
	}
	if settledInstallment.Status != "paid" {
		t.Fatalf("parcela a receber deveria ficar paid após baixa total; status=%q", settledInstallment.Status)
	}
	settledTitle, err := repository.GetTitleByID(ctxA, receivableTitle.ID)
	if err != nil {
		t.Fatalf("consultar título a receber: %v", err)
	}
	if settledTitle.Status != "paid" {
		t.Fatalf("título a receber deveria ficar paid após baixa total; status=%q", settledTitle.Status)
	}

	// Reteste de hml (docs/qa/hml-reteste-baixa-ar-2026-12-06.md): sobrepagamento
	// deve devolver 409 FINANCE_CONFLICT (ErrOverpayment), nunca 503
	// FINANCE_UNAVAILABLE.
	overpayThresholdRes := cashHTTPRequest(ctx, handler, "POST", thresholds, "requester", "", `{"company_id":"`+companyA.String()+`","amount_cents":50000,"valid_from":"2020-01-01","valid_to":"2050-01-01"}`)
	assertCashHTTP(t, overpayThresholdRes, 201, "")
	overpayPayable := newPayable(30000)
	code, body = post("http-overpay-ap", `{"installment_id":"`+overpayPayable.String()+`","amount_cents":40000,"method":"pix"}`)
	if code != 409 || body["code"] != "FINANCE_CONFLICT" {
		t.Fatalf("sobrepagamento de AP deveria ser 409 FINANCE_CONFLICT: status=%d body=%v", code, body)
	}
	if paymentCount("http-overpay-ap") != 0 {
		t.Fatal("sobrepagamento de AP não deveria gravar payment")
	}

	overpayReceivableTitle, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 50000,
		DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "sale"})
	if err != nil {
		t.Fatalf("criar título a receber (sobrepagamento): %v", err)
	}
	overpayReceivableInstallment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: overpayReceivableTitle.ID, Number: 1,
		AmountCents: 50000, DueDate: overpayReceivableTitle.DueDate, Status: "open"})
	if err != nil {
		t.Fatalf("criar parcela a receber (sobrepagamento): %v", err)
	}
	code, body = post("http-overpay-ar", `{"installment_id":"`+overpayReceivableInstallment.ID.String()+`","amount_cents":60000,"method":"pix"}`)
	if code != 409 || body["code"] != "FINANCE_CONFLICT" {
		t.Fatalf("sobrepagamento de AR deveria ser 409 FINANCE_CONFLICT: status=%d body=%v", code, body)
	}
	if paymentCount("http-overpay-ar") != 0 {
		t.Fatal("sobrepagamento de AR não deveria gravar payment")
	}

	// Baixa parcial de AR (lacuna apontada pelo Analista): status
	// partially_paid e saldo remanescente corretos.
	partialReceivableTitle, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 30000,
		DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "sale"})
	if err != nil {
		t.Fatalf("criar título a receber (parcial): %v", err)
	}
	partialReceivableInstallment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: partialReceivableTitle.ID, Number: 1,
		AmountCents: 30000, DueDate: partialReceivableTitle.DueDate, Status: "open"})
	if err != nil {
		t.Fatalf("criar parcela a receber (parcial): %v", err)
	}
	code, body = post("http-partial-ar", `{"installment_id":"`+partialReceivableInstallment.ID.String()+`","amount_cents":12000,"method":"pix"}`)
	if code != 201 {
		t.Fatalf("baixa parcial de AR deveria liquidar: status=%d body=%v", code, body)
	}
	partialSettlements, err := repository.ListTitleSettlements(ctxA, partialReceivableTitle.ID, 10, 0)
	if err != nil {
		t.Fatalf("listar settlements da baixa parcial de AR: %v", err)
	}
	if len(partialSettlements) != 1 {
		t.Fatalf("baixa parcial de AR deveria gravar 1 settlement; obtive %d", len(partialSettlements))
	}
	partialInstallment, err := repository.GetInstallmentByID(ctxA, partialReceivableInstallment.ID)
	if err != nil {
		t.Fatalf("consultar parcela a receber (parcial): %v", err)
	}
	if partialInstallment.Status != "partially_paid" {
		t.Fatalf("parcela a receber deveria ficar partially_paid; status=%q", partialInstallment.Status)
	}
	partialTitle, err := repository.GetTitleByID(ctxA, partialReceivableTitle.ID)
	if err != nil {
		t.Fatalf("consultar título a receber (parcial): %v", err)
	}
	if partialTitle.Status != "partially_paid" {
		t.Fatalf("título a receber deveria ficar partially_paid; status=%q", partialTitle.Status)
	}
	partialBalance, err := repository.GetTitleBalance(ctxA, partialReceivableTitle.ID)
	if err != nil {
		t.Fatalf("consultar saldo do título a receber (parcial): %v", err)
	}
	if partialBalance.PaidCents != 12000 || partialBalance.BalanceCents != 18000 {
		t.Fatalf("saldo da baixa parcial de AR incorreto: paid=%d balance=%d", partialBalance.PaidCents, partialBalance.BalanceCents)
	}
}

type thresholdTestGate struct {
	cashTestGate
	resolver auth.EffectivePermissionResolver
}

func (g thresholdTestGate) AllowsEffective(ctx context.Context, principal auth.Principal, permission auth.Permission) (auth.EffectivePermission, error) {
	module, action, _ := strings.Cut(string(permission), ":")
	return g.resolver.ResolveEffectivePermission(ctx, principal.TenantID, principal.UserID, principal.CompanyID, module, action)
}
