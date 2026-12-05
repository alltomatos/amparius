package finance_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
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

	tenantA := uuid.New()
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
				"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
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

	ctxA := db.WithTenant(ctx, tenantA)
	requesterID, deciderID := uuid.New(), uuid.New()
	for id, email := range map[uuid.UUID]string{requesterID: "requester@fin03c.teste", deciderID: "decider@fin03c.teste"} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.app_user (id,tenant_id,email,name,status) VALUES ($1,$2,$3,$3,'active')`,
			id, tenantA, email); err != nil {
			t.Fatalf("criar app_user de teste: %v", err)
		}
	}
	requesterPrincipal := auth.Principal{Subject: "requester", TenantID: tenantA, UserID: requesterID, CompanyID: companyA, MFAAuthenticated: true}
	handler := cashTestHandler(repository, cashTestGate{"Bearer requester": requesterPrincipal})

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

	// Teto vigente de R$1.000,00 para a empresa A a partir de 2026-01-01.
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO finance.payment_threshold (tenant_id, company_id, amount, valid_from)
			VALUES ($1, $2, 1000.00, $3)`, tenantA, companyA, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		return err
	}); err != nil {
		t.Fatalf("criar teto vigente: %v", err)
	}

	// Abaixo do teto: liquida direto via HTTP, sem aprovação.
	belowThreshold := newPayable(50000)
	code, body = post("http-below", `{"installment_id":"`+belowThreshold.String()+`","amount_cents":50000,"method":"pix"}`)
	if code != 201 {
		t.Fatalf("abaixo do teto deveria liquidar direto: status=%d body=%v", code, body)
	}
	if approvalID, ok := body["approval_id"]; ok && approvalID != nil && approvalID != "00000000-0000-0000-0000-000000000000" {
		t.Fatalf("abaixo do teto não deveria consumir aprovação: %v", body)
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

	// Segregação de funções: o próprio requisitante não pode decidir seu
	// pedido (a decisão roda pelo motor da FIN-03C, já exercitada via HTTP em
	// POST /v1/finance/approvals/{id}/decision; aqui confirmamos o backstop
	// que bloqueia o fluxo de baixa).
	if _, _, err := repository.DecideApproval(ctxA, approvalID, requesterID, "approved", ""); err == nil {
		t.Fatal("requisitante não deveria conseguir decidir sua própria aprovação")
	}
	if _, _, err := repository.DecideApproval(ctxA, approvalID, deciderID, "approved", ""); err != nil {
		t.Fatalf("decisor diferente deveria aprovar: %v", err)
	}

	// Com approval_id aprovado no corpo: 201 e consumo da aprovação.
	code, body = post("http-approved", `{"installment_id":"`+above.String()+`","amount_cents":200000,"method":"pix","approval_id":"`+approvalID.String()+`"}`)
	if code != 201 {
		t.Fatalf("com aprovação concedida deveria liquidar: status=%d body=%v", code, body)
	}
	if got, _ := body["approval_id"].(string); got != approvalID.String() {
		t.Fatalf("payment deveria registrar approval_id consumido: %v", body)
	}

	// Reutilizar o mesmo approval_id numa segunda tentativa (mesma parcela, já
	// liquidada) é rejeitado por consumo único.
	code, body = post("http-reuse", `{"installment_id":"`+above.String()+`","amount_cents":200000,"method":"pix","approval_id":"`+approvalID.String()+`"}`)
	if code != 409 || body["code"] != "APPROVAL_ALREADY_USED" {
		t.Fatalf("reaproveitar approval_id deveria ser rejeitado: status=%d body=%v", code, body)
	}

	// Caminho receivable preservado: continua usando CreatePaymentIdempotent,
	// sem qualquer gate de aprovação.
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
}
