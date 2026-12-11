package finance_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestApproval_FIN03C exercita a aprovação de contas a pagar por teto contra
// Postgres real (issue #160, ADR 0058 §3): AC-03 (vínculo com sessão de
// caixa), AC-07 (acima do teto exige aprovação sem gravar payment), AC-08
// (segregação requisitante/decisor e decisão única), AC-09 (consumo único da
// aprovação concedida), AC-10 (abaixo do teto não exige aprovação; ausência
// de teto é falha fechada) e AC-32 (replay idempotente do pedido de
// aprovação), além de RLS cross-tenant e append-only nas tabelas novas.
func TestApproval_FIN03C(t *testing.T) {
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
	for _, id := range []uuid.UUID{tenantA, tenantB} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
			id, "FIN03C "+id.String(), "doc-"+id.String(), "economic_group", "active"); err != nil {
			t.Fatal(err)
		}
	}
	var companyA uuid.UUID
	if err := adminPool.QueryRow(ctx, `
		INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		tenantA, "cnpj-fin03c-"+tenantA.String(), "FIN03C Empresa", "funeral", "active").Scan(&companyA); err != nil {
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
				"ALTER TABLE finance.cash_session DISABLE TRIGGER cash_session_history_preserve",
				"ALTER TABLE finance.cash_session_count DISABLE TRIGGER cash_session_count_history_preserve",
				"ALTER TABLE finance.cash_point DISABLE TRIGGER cash_point_history_preserve",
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
				"DELETE FROM finance.cash_session_count WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_session WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_point WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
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
				"ALTER TABLE finance.cash_session ENABLE TRIGGER cash_session_history_preserve",
				"ALTER TABLE finance.cash_session_count ENABLE TRIGGER cash_session_count_history_preserve",
				"ALTER TABLE finance.cash_point ENABLE TRIGGER cash_point_history_preserve",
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
			t.Errorf("cleanup FIN-03C: %v", cleanupErr)
		}
	})

	ctxA := testFinanceScope(db.WithTenant(ctx, tenantA))
	ctxB := testFinanceScope(db.WithTenant(ctx, tenantB))

	requester := uuid.New()
	decider := uuid.New()

	newPayable := func(amountCents int64) finance.Installment {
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
		return installment
	}

	// AC-10 (falha fechada): sem nenhum finance.payment_threshold vigente,
	// toda baixa a pagar exige aprovação, qualquer que seja o valor.
	noThresholdInstallment := newPayable(5000)
	_, _, approvalNoThreshold, err := repository.SettlePayableInstallment(ctxA, "settle-ac10-no-threshold",
		noThresholdInstallment.ID, companyA, requester, 5000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"pix", "", uuid.Nil, uuid.Nil, uuid.Nil)
	if !errors.Is(err, finance.ErrApprovalRequired) {
		t.Fatalf("AC-10 sem teto vigente deveria exigir aprovação, recebido %v", err)
	}
	if approvalNoThreshold.ID == uuid.Nil {
		t.Fatal("AC-10 aprovação criada deveria ter ID")
	}

	// Teto vigente de R$1.000,00 para a empresa A a partir de 2026-01-01.
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO finance.payment_threshold (tenant_id, company_id, amount, valid_from)
			VALUES ($1, $2, 1000.00, $3)`, tenantA, companyA, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
		return err
	}); err != nil {
		t.Fatalf("criar teto vigente: %v", err)
	}

	// AC-10: abaixo do teto, a baixa é executada direto, sem aprovação.
	belowThreshold := newPayable(50000)
	payment, settlement, approvalBelow, err := repository.SettlePayableInstallment(ctxA, "settle-ac10-below",
		belowThreshold.ID, companyA, requester, 50000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"pix", "", uuid.Nil, uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("AC-10 abaixo do teto deveria liquidar direto: %v", err)
	}
	if approvalBelow.ID != uuid.Nil {
		t.Fatalf("AC-10 abaixo do teto não deveria criar aprovação: %+v", approvalBelow)
	}
	if payment.ApprovalID != uuid.Nil {
		t.Fatalf("AC-10 payment sem aprovação não deveria ter approval_id: %+v", payment)
	}
	if settlement.ID == uuid.Nil {
		t.Fatal("AC-10 settlement deveria ter sido criado")
	}

	// AC-07: acima do teto, a baixa não é executada; nenhum payment é
	// gravado e a Idempotency-Key original não é consumida.
	overThreshold := newPayable(200000)
	const overKey = "settle-ac07-over"
	_, _, approvalOver, err := repository.SettlePayableInstallment(ctxA, overKey, overThreshold.ID, companyA,
		requester, 200000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil, uuid.Nil)
	if !errors.Is(err, finance.ErrApprovalRequired) {
		t.Fatalf("AC-07 acima do teto deveria exigir aprovação, recebido %v", err)
	}
	if approvalOver.AmountCents != 200000 || approvalOver.SubjectID != overThreshold.ID {
		t.Fatalf("AC-07 aprovação criada não corresponde à baixa: %+v", approvalOver)
	}
	var paymentCountOverKey int
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND idempotency_key=$2`, tenantA, overKey).Scan(&paymentCountOverKey)
	}); err != nil {
		t.Fatal(err)
	}
	if paymentCountOverKey != 0 {
		t.Fatalf("AC-07 Idempotency-Key da baixa original não deveria ter sido consumida; payments=%d", paymentCountOverKey)
	}

	// AC-32: repetir o mesmo pedido (mesma Idempotency-Key, mesma parcela,
	// mesmo valor) devolve o mesmo approval_id, sem duplicar o pedido.
	_, _, approvalReplay, err := repository.SettlePayableInstallment(ctxA, overKey, overThreshold.ID, companyA,
		requester, 200000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil, uuid.Nil)
	if !errors.Is(err, finance.ErrApprovalRequired) || approvalReplay.ID != approvalOver.ID {
		t.Fatalf("AC-32 replay do pedido de aprovação: approval=%+v err=%v", approvalReplay, err)
	}
	var approvalCountOverKey int
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM finance.approval WHERE tenant_id=$1 AND subject_id=$2`, tenantA, overThreshold.ID).Scan(&approvalCountOverKey)
	}); err != nil {
		t.Fatal(err)
	}
	if approvalCountOverKey != 1 {
		t.Fatalf("AC-32 replay não deveria duplicar finance.approval; count=%d", approvalCountOverKey)
	}
	// Corpo diferente (valor diferente, também acima do teto) com a mesma
	// chave é conflito.
	if _, _, _, err := repository.SettlePayableInstallment(ctxA, overKey, overThreshold.ID, companyA,
		requester, 250000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil, uuid.Nil); !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("AC-32 corpo diferente deveria ser ErrIdempotencyConflict, recebido %v", err)
	}

	// SEC-APPROVAL-COMPANY: decisor com empresa ativa diferente da empresa do
	// pedido é recusado, mesmo dentro do mesmo tenant (ADR 0056 §1, decisão do
	// Ronaldo 06/12/2026, Q1 do desenho da fila de aprovação).
	var companyOther uuid.UUID
	if err := adminPool.QueryRow(ctx, `
		INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1, $2, $3, $4, $5) RETURNING id`,
		tenantA, "cnpj-fin03c-other-"+tenantA.String(), "FIN03C Outra Empresa", "funeral", "active").Scan(&companyOther); err != nil {
		t.Fatalf("criar outra empresa do tenant A: %v", err)
	}
	if _, _, err := repository.DecideApproval(ctxA, approvalOver.ID, decider, companyOther, "approved", ""); !errors.Is(err, finance.ErrCompanyNotAllowed) {
		t.Fatalf("SEC-APPROVAL-COMPANY decisor de outra empresa deveria ser ErrCompanyNotAllowed, recebido %v", err)
	}
	var decisionCountAfterCompanyMismatch int
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM finance.approval_decision WHERE tenant_id=$1 AND approval_id=$2`, tenantA, approvalOver.ID).Scan(&decisionCountAfterCompanyMismatch)
	}); err != nil {
		t.Fatal(err)
	}
	if decisionCountAfterCompanyMismatch != 0 {
		t.Fatalf("SEC-APPROVAL-COMPANY decisão recusada por empresa não deveria gravar approval_decision; count=%d", decisionCountAfterCompanyMismatch)
	}

	// AC-08: segregação de funções — quem pediu não pode decidir.
	if _, _, err := repository.DecideApproval(ctxA, approvalOver.ID, requester, companyA, "approved", ""); !errors.Is(err, finance.ErrSelfApprovalNotAllowed) {
		t.Fatalf("AC-08 autoaprovação deveria ser ErrSelfApprovalNotAllowed, recebido %v", err)
	}
	// Backstop no banco: ignorando a checagem da aplicação, o gatilho
	// approval_decision_reject_self também recusa a autoaprovação.
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO finance.approval_decision (tenant_id, approval_id, decision, decided_by) VALUES ($1,$2,'approved',$3)`,
			tenantA, approvalOver.ID, requester)
		return err
	}); err == nil {
		t.Fatal("AC-08 gatilho approval_decision_reject_self deveria recusar a autoaprovação direta via SQL")
	}

	decidedApproval, decision, err := repository.DecideApproval(ctxA, approvalOver.ID, decider, companyA, "approved", "ok")
	if err != nil {
		t.Fatalf("AC-08 decisão por outro usuário: %v", err)
	}
	if decision.Decision != "approved" || decidedApproval.ID != approvalOver.ID {
		t.Fatalf("AC-08 decisão: %+v / aprovação: %+v", decision, decidedApproval)
	}
	// Segunda decisão sobre o mesmo pedido é recusada.
	if _, _, err := repository.DecideApproval(ctxA, approvalOver.ID, decider, companyA, "rejected", ""); !errors.Is(err, finance.ErrApprovalAlreadyDecided) {
		t.Fatalf("AC-08 segunda decisão deveria ser ErrApprovalAlreadyDecided, recebido %v", err)
	}
	// finance.approval.decided v1 publicado via outbox na mesma transação.
	var outboxCount int
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM outbox.event WHERE tenant_id=$1 AND event_type='finance.approval.decided' AND aggregate_id=$2`,
			tenantA, approvalOver.ID).Scan(&outboxCount)
	}); err != nil {
		t.Fatal(err)
	}
	if outboxCount != 1 {
		t.Fatalf("AC-08 esperava 1 evento finance.approval.decided publicado, encontrado %d", outboxCount)
	}

	// AC-09: aprovação concedida libera exatamente a baixa pedida, com uma
	// Idempotency-Key nova; reutilizar o approval_id numa segunda baixa é
	// recusado.
	approvedPayment, approvedSettlement, approvalUsed, err := repository.SettlePayableInstallment(ctxA, "settle-ac09-approved",
		overThreshold.ID, companyA, requester, 200000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"pix", "", uuid.Nil, uuid.Nil, approvalOver.ID)
	if err != nil {
		t.Fatalf("AC-09 baixa com aprovação concedida: %v", err)
	}
	if approvedPayment.ApprovalID != approvalOver.ID || approvalUsed.ID != approvalOver.ID {
		t.Fatalf("AC-09 baixa deveria gravar approval_id=%s; payment=%+v aprovação=%+v", approvalOver.ID, approvedPayment, approvalUsed)
	}
	if approvedSettlement.ID == uuid.Nil {
		t.Fatal("AC-09 settlement deveria ter sido criado")
	}

	// AC-06 (baixa aprovada): repetir a baixa com a MESMA Idempotency-Key e o
	// mesmo corpo devolve exatamente o mesmo payment e settlement, sem consumir
	// a aprovação de novo nem duplicar o pagamento.
	replayPayment, replaySettlement, replayApproval, err := repository.SettlePayableInstallment(ctxA, "settle-ac09-approved",
		overThreshold.ID, companyA, requester, 200000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"pix", "", uuid.Nil, uuid.Nil, approvalOver.ID)
	if err != nil {
		t.Fatalf("AC-06 replay da baixa aprovada: %v", err)
	}
	if replayPayment.ID != approvedPayment.ID || replaySettlement.ID != approvedSettlement.ID {
		t.Fatalf("AC-06 replay deveria devolver o mesmo payment/settlement: payment=%s/%s settlement=%s/%s",
			replayPayment.ID, approvedPayment.ID, replaySettlement.ID, approvedSettlement.ID)
	}
	if replayApproval.ID != approvalOver.ID {
		t.Fatalf("AC-06 replay deveria devolver a aprovação consumida: %s, want %s", replayApproval.ID, approvalOver.ID)
	}
	var paymentsPerApproval int
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND approval_id=$2`, tenantA, approvalOver.ID).Scan(&paymentsPerApproval)
	}); err != nil {
		t.Fatal(err)
	}
	if paymentsPerApproval != 1 {
		t.Fatalf("AC-06 replay da baixa aprovada não deveria duplicar payment; count=%d", paymentsPerApproval)
	}

	// AC-06: a mesma chave com valor diferente é conflito e não grava nada.
	if _, _, _, err := repository.SettlePayableInstallment(ctxA, "settle-ac09-approved",
		overThreshold.ID, companyA, requester, 150000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"pix", "", uuid.Nil, uuid.Nil, approvalOver.ID); !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("AC-06 mesma chave com valor diferente deveria ser ErrIdempotencyConflict, recebido %v", err)
	}

	// AC-06: a mesma chave com parcela diferente (mesmo valor) também é
	// conflito, mesmo que a aprovação corresponda à outra parcela.
	otherApprovedInstallment := newPayable(200000)
	if _, _, _, err := repository.SettlePayableInstallment(ctxA, "settle-ac09-approved",
		otherApprovedInstallment.ID, companyA, requester, 200000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"pix", "", uuid.Nil, uuid.Nil, approvalOver.ID); !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("AC-06 mesma chave com parcela diferente deveria ser ErrIdempotencyConflict, recebido %v", err)
	}
	var approvedKeyPayments int
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND idempotency_key=$2`, tenantA, "settle-ac09-approved").Scan(&approvedKeyPayments)
	}); err != nil {
		t.Fatal(err)
	}
	if approvedKeyPayments != 1 {
		t.Fatalf("AC-06 corpo divergente não deveria gravar payment adicional; count=%d", approvedKeyPayments)
	}

	if _, _, _, err := repository.SettlePayableInstallment(ctxA, "settle-ac09-reuse",
		overThreshold.ID, companyA, requester, 200000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"pix", "", uuid.Nil, uuid.Nil, approvalOver.ID); !errors.Is(err, finance.ErrApprovalAlreadyUsed) {
		t.Fatalf("AC-09 reutilizar approval_id deveria ser ErrApprovalAlreadyUsed, recebido %v", err)
	}
	// Aprovação que não corresponde à parcela/valor pedidos é recusada.
	mismatchInstallment := newPayable(100)
	if _, _, _, err := repository.SettlePayableInstallment(ctxA, "settle-ac09-mismatch",
		mismatchInstallment.ID, companyA, requester, 100, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"pix", "", uuid.Nil, uuid.Nil, approvalOver.ID); !errors.Is(err, finance.ErrApprovalAlreadyUsed) && !errors.Is(err, finance.ErrApprovalNotGranted) {
		t.Fatalf("AC-09 aprovação não correspondente deveria ser recusada, recebido %v", err)
	}

	// AC-03: baixa a pagar vinculada a uma sessão de caixa aberta é aceita;
	// sem sessão aberta (fechada ou inexistente) é recusada.
	ctxACompany := testFinanceScope(db.WithCompany(ctxA, companyA))
	cashPoint, err := repository.CreateCashPoint(ctxACompany, finance.CashPoint{
		CompanyID: companyA, Code: "caixa-ac03", Name: "Caixa AC-03", Status: "active"})
	if err != nil {
		t.Fatalf("AC-03 criar ponto de caixa: %v", err)
	}
	cashSession, err := repository.OpenCashSession(ctxACompany, "cash-open-ac03",
		finance.CashSession{UserID: requester, OpeningAmountCents: 10000, PointID: cashPoint.ID})
	if err != nil {
		t.Fatalf("AC-03 abrir sessão de caixa: %v", err)
	}
	cashInstallment := newPayable(30000)
	_, cashSettlement, _, err := repository.SettlePayableInstallment(ctxA, "settle-ac03-open",
		cashInstallment.ID, companyA, requester, 30000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"cash", "", uuid.Nil, cashSession.ID, uuid.Nil)
	if err != nil {
		t.Fatalf("AC-03 baixa com sessão de caixa aberta: %v", err)
	}
	if cashSettlement.ID == uuid.Nil {
		t.Fatal("AC-03 settlement vinculado à sessão de caixa deveria ter sido criado")
	}
	if _, _, err := repository.CloseCashSession(ctxA, cashSession.ID, "cash-close-ac03", finance.CashClosure{CountedCents: 40000, UserID: requester}); err != nil {
		t.Fatalf("AC-03 fechar sessão de caixa: %v", err)
	}
	closedCashInstallment := newPayable(1000)
	if _, _, _, err := repository.SettlePayableInstallment(ctxA, "settle-ac03-closed",
		closedCashInstallment.ID, companyA, requester, 1000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"cash", "", uuid.Nil, cashSession.ID, uuid.Nil); err == nil {
		t.Fatal("AC-03 baixa contra sessão de caixa fechada deveria ser recusada")
	}
	nonexistentCashInstallment := newPayable(1000)
	if _, _, _, err := repository.SettlePayableInstallment(ctxA, "settle-ac03-nonexistent",
		nonexistentCashInstallment.ID, companyA, requester, 1000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"cash", "", uuid.Nil, uuid.New(), uuid.Nil); err == nil {
		t.Fatal("AC-03 baixa contra sessão de caixa inexistente deveria ser recusada")
	}

	// Guarda de direção: SettlePayableInstallment recusa parcela de título
	// a receber (contas a pagar é o escopo desta fatia).
	receivableTitle, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 1000,
		DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	receivableInstallment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: receivableTitle.ID, Number: 1,
		AmountCents: 1000, DueDate: receivableTitle.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := repository.SettlePayableInstallment(ctxA, "settle-direction-guard",
		receivableInstallment.ID, companyA, requester, 1000, time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		"pix", "", uuid.Nil, uuid.Nil, uuid.Nil); !errors.Is(err, finance.ErrInvalidApprovalDecision) {
		t.Fatalf("baixa a pagar contra parcela a receber deveria ser recusada, recebido %v", err)
	}

	// RLS cross-tenant negativa: tenant B não vê nada criado pelo tenant A
	// nas três tabelas novas, nem consegue decidir uma aprovação de A.
	for _, table := range []string{"payment_threshold", "approval", "approval_decision"} {
		var count int
		if err := database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM finance."+table).Scan(&count)
		}); err != nil {
			t.Fatalf("RLS em finance.%s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("RLS vazou %d linha(s) de finance.%s para tenant B", count, table)
		}
	}
	if _, _, err := repository.DecideApproval(ctxB, approvalNoThreshold.ID, uuid.New(), uuid.New(), "approved", ""); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("decidir aprovação cross-tenant deveria ser ErrNotFound, recebido %v", err)
	}

	// Append-only: approval e approval_decision não podem ser alterados nem
	// apagados mesmo pela conexão administrativa (trigger reject_mutation).
	if _, err := adminPool.Exec(ctx, "UPDATE finance.approval SET reason_code = 'cash_difference' WHERE id = $1", approvalOver.ID); err == nil {
		t.Fatal("UPDATE em finance.approval deveria ser recusado (append-only)")
	}
	if _, err := adminPool.Exec(ctx, "DELETE FROM finance.approval WHERE id = $1", approvalOver.ID); err == nil {
		t.Fatal("DELETE em finance.approval deveria ser recusado (append-only)")
	}
	if _, err := adminPool.Exec(ctx, "UPDATE finance.approval_decision SET decision = 'rejected' WHERE approval_id = $1", approvalOver.ID); err == nil {
		t.Fatal("UPDATE em finance.approval_decision deveria ser recusado (append-only)")
	}
	if _, err := adminPool.Exec(ctx, "DELETE FROM finance.approval_decision WHERE approval_id = $1", approvalOver.ID); err == nil {
		t.Fatal("DELETE em finance.approval_decision deveria ser recusado (append-only)")
	}

	// Papel da aplicação não tem DELETE em finance.approval nem
	// finance.approval_decision, só o SELECT/INSERT concedido pela
	// migration 0060.
	var canDeleteApproval, canDeleteDecision bool
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT has_table_privilege(current_user,'finance.approval','DELETE'),
			has_table_privilege(current_user,'finance.approval_decision','DELETE')`).Scan(&canDeleteApproval, &canDeleteDecision)
	}); err != nil {
		t.Fatal(err)
	}
	if canDeleteApproval || canDeleteDecision {
		t.Fatalf("amparius_app não deveria ter DELETE em approval/approval_decision: approval=%v decision=%v", canDeleteApproval, canDeleteDecision)
	}
	_ = pgx.ErrNoRows
}
