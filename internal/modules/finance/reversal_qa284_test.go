package finance_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// qa284Fixture monta tenant, repositório e pool admin para reproduzir as
// sondas do parecer de reprovação do backend do estorno #284
// (docs/qa/f2-estorno-284-backend-parecer-2026-12-14.md). Mesmo padrão de
// limpeza de TestReversePayment_ADR0066.
func qa284Fixture(t *testing.T) (ctx context.Context, repository *finance.Repository, adminPool *pgxpool.Pool, tenantID uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido")
	}
	baseCtx := context.Background()
	database, err := db.New(baseCtx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	adminPool, err = pgxpool.New(baseCtx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(baseCtx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	outboxRepository, err := outbox.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repository, err = finance.NewRepository(database, finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}

	tenantID = uuid.New()
	if _, err := adminPool.Exec(baseCtx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
		tenantID, "QA284 "+tenantID.String(), "doc-"+tenantID.String(), "economic_group", "active"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr == nil {
			defer func() { _ = tx.Rollback(cleanupCtx) }()
			triggers := []string{
				"finance.payment_reversal", "finance.cash_batch_item", "finance.cash_batch_method", "finance.cash_batch",
				"finance.cash_session_count", "finance.cash_point", "finance.cash_movement",
				"finance.settlement", "finance.payment", "finance.installment", "finance.title",
				"finance.cash_session", "outbox.event", "audit.log",
			}
			for _, table := range triggers {
				if _, cleanupErr = tx.Exec(cleanupCtx, "ALTER TABLE "+table+" DISABLE TRIGGER USER"); cleanupErr != nil {
					break
				}
			}
			ids := []uuid.UUID{tenantID}
			for _, statement := range []string{
				"DELETE FROM finance.cash_batch_item WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_batch_method WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_batch WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_session_count WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_movement WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.payment_reversal WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_session WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.cash_point WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM finance.charge_rule WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
				"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
			} {
				if cleanupErr != nil {
					break
				}
				_, cleanupErr = tx.Exec(cleanupCtx, statement, ids)
			}
			for _, table := range triggers {
				if _, err := tx.Exec(cleanupCtx, "ALTER TABLE "+table+" ENABLE TRIGGER USER"); err != nil && cleanupErr == nil {
					cleanupErr = err
				}
			}
			if cleanupErr == nil {
				cleanupErr = tx.Commit(cleanupCtx)
			}
		}
		if cleanupErr != nil {
			t.Errorf("cleanup QA284: %v", cleanupErr)
		}
		adminPool.Close()
	})
	return baseCtx, repository, adminPool, tenantID
}

// TestReversePayment_QA284_EncargosAposEstorno reproduz a sonda do parecer:
// "encargos apos estorno integral na mesma data: esperado_total=103000
// previa_total=100000" — a prévia/baixa não podem herdar penalty/interest de
// um settlement já estornado (P1).
func TestReversePayment_QA284_EncargosAposEstorno(t *testing.T) {
	baseCtx, repository, _, tenantID := qa284Fixture(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))

	rule, err := repository.CreateChargeRule(ctx, finance.ChargeRule{
		Direction: "receivable", PenaltyRateMicros: 20000, DailyInterestRateMicros: 1000,
		ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("criar regra de encargos: %v", err)
	}
	title, err := repository.CreateTitle(ctx, finance.Title{Direction: "receivable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 100000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	paidAt := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)

	payment, settlement, err := repository.SettleInstallment(ctx, "qa284-settle-001", installment.ID, 103000, paidAt, "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("primeira baixa integral com encargos: %v", err)
	}
	if settlement.TotalDueCents != 103000 || settlement.RuleID != rule.ID {
		t.Fatalf("primeira baixa deveria cobrar 103000 (penalty+interest da regra), got %+v", settlement)
	}

	if _, err := repository.ReversePayment(ctx, "qa284-reversal-001", payment.ID, uuid.New(), "erro_operacional", ""); err != nil {
		t.Fatalf("estornar a baixa: %v", err)
	}

	// Sonda: prévia na mesma data, sem baixa anterior efetiva, deve voltar a
	// cobrar o total cheio (103000), não herdar os 100000 "já quitados" do
	// settlement estornado.
	previewResult, _, err := repository.PreviewInstallmentSettlement(ctx, title.ID, installment.ID, nil, paidAt)
	if err != nil {
		t.Fatalf("prévia após estorno: %v", err)
	}
	if previewResult.TotalDue != 103000 {
		t.Fatalf("esperado_total=103000 previa_total=%d (prévia não pode ignorar o estorno do settlement anterior)", previewResult.TotalDue)
	}
	if previewResult.PenaltyTotal != 2000 || previewResult.InterestTotal != 1000 {
		t.Fatalf("prévia após estorno deveria recalcular encargos do zero: penalty=%d interest=%d",
			previewResult.PenaltyTotal, previewResult.InterestTotal)
	}

	// A nova baixa pelo total correto deve ser aceita (não deve falhar com
	// "valor pago excede o total devido").
	_, settlement2, err := repository.SettleInstallment(ctx, "qa284-settle-002", installment.ID, 103000, paidAt, "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("nova baixa pelo total correto: %v", err)
	}
	if settlement2.TotalDueCents != 103000 || settlement2.PrincipalAfterCents != 0 {
		t.Fatalf("segunda baixa deveria fechar a parcela cobrando 103000, got %+v", settlement2)
	}
}

// TestReversePayment_QA284_LIFOLegado reproduz a sonda "pagamento legado mais
// recente" (P2 LIFO): um pagamento legado (sem linha em finance.settlement,
// simulando dado anterior ao modelo de settlement) mais recente que uma baixa
// com settlement deve ser a única estornável.
func TestReversePayment_QA284_LIFOLegado(t *testing.T) {
	baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))

	title, err := repository.CreateTitle(ctx, finance.Title{Direction: "receivable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 100000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}

	// Baixa 1, via caminho normal (com settlement), em 2026-11-20.
	payment1, _, err := repository.SettleInstallment(ctx, "qa284-lifo-001", installment.ID, 50000,
		time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa 1: %v", err)
	}

	// Pagamento legado inserido diretamente (sem settlement), mais recente
	// que a baixa 1 — simula dado anterior ao modelo de settlement.
	legacyPaymentID := uuid.New()
	if _, err := adminPool.Exec(baseCtx, `
		INSERT INTO finance.payment (id, tenant_id, installment_id, amount, principal_amount, paid_at, method, idempotency_key)
		VALUES ($1,$2,$3,500.00,500.00,$4,'pix','qa284-legacy-key-001')`,
		legacyPaymentID, tenantID, installment.ID, time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("inserir pagamento legado: %v", err)
	}

	// A baixa 1 (mais antiga) não pode ser estornada: o legado é mais recente.
	if _, err := repository.ReversePayment(ctx, "qa284-lifo-002", payment1.ID, uuid.New(), "erro_operacional", ""); !errors.Is(err, finance.ErrReversalNotLatest) {
		t.Fatalf("estornar baixa 1 com legado mais recente deveria ser ErrReversalNotLatest, foi %v", err)
	}

	// O pagamento legado mais recente deve poder ser estornado, com
	// composição legada (sem linha em finance.settlement: tudo principal).
	reversal, err := repository.ReversePayment(ctx, "qa284-lifo-003", legacyPaymentID, uuid.New(), "erro_operacional", "")
	if err != nil {
		t.Fatalf("estornar pagamento legado mais recente: %v", err)
	}
	if reversal.PaymentAmountReversedCents != 50000 || reversal.PrincipalReversedCents != 50000 ||
		reversal.PenaltyReversedCents != 0 || reversal.InterestReversedCents != 0 {
		t.Fatalf("composição legada do estorno deveria ser só principal (50000), got %+v", reversal)
	}
}

// TestReversePayment_QA284_IdempotenciaNota reproduz as sondas "mesma chave
// com nota alterada" e "nota com 500 caracteres multibyte" (P2 idempotência).
func TestReversePayment_QA284_IdempotenciaNota(t *testing.T) {
	baseCtx, repository, _, tenantID := qa284Fixture(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))

	title, err := repository.CreateTitle(ctx, finance.Title{Direction: "receivable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 100000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	payment, _, err := repository.SettleInstallment(ctx, "qa284-note-settle-001", installment.ID, 100000,
		time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa integral: %v", err)
	}

	reverser := uuid.New()
	if _, err := repository.ReversePayment(ctx, "qa284-note-key-001", payment.ID, reverser, "erro_operacional", "nota original"); err != nil {
		t.Fatalf("primeiro estorno: %v", err)
	}

	// Sonda: mesma chave com nota alterada deve ser 409 (ErrIdempotencyConflict).
	if _, err := repository.ReversePayment(ctx, "qa284-note-key-001", payment.ID, reverser, "erro_operacional", "nota alterada"); !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("replay com nota alterada deveria ser ErrIdempotencyConflict, foi %v", err)
	}

	// Sonda: limite de 500 CARACTERES (runes), não bytes. "á" ocupa 2 bytes
	// em UTF-8: 500 runes multibyte passam de 500 bytes mas devem ser aceitas.
	note500Runes := strings.Repeat("á", 500)
	if len(note500Runes) <= 500 {
		t.Fatalf("fixture inválida: nota deveria ocupar mais de 500 bytes, ocupou %d", len(note500Runes))
	}
	if _, err := repository.ReversePayment(ctx, "qa284-note-runes-001", payment.ID, reverser, "duplicidade", note500Runes); !errors.Is(err, finance.ErrReversalAlreadyExists) {
		// payment já estornado por outra chave: o teste de limite de nota
		// deve falhar ANTES da regra de negócio, então aceitamos o
		// ErrReversalAlreadyExists aqui (nota validada, não rejeitada por
		// tamanho) e validamos o limite isoladamente abaixo.
		t.Fatalf("nota com exatamente 500 runes não deveria ser rejeitada por tamanho, foi %v", err)
	}

	note501Runes := strings.Repeat("á", 501)
	if _, err := repository.ReversePayment(ctx, "qa284-note-runes-002", payment.ID, reverser, "duplicidade", note501Runes); !errors.Is(err, finance.ErrInvalidReasonCode) {
		t.Fatalf("nota com 501 caracteres multibyte deveria ser rejeitada (ErrInvalidReasonCode), foi %v", err)
	}
}

// TestReversePayment_QA284_IntegridadeAutorObrigatorio reproduz a sonda
// "gravacao de estorno acima do original sem autor" (P1 integridade):
// reversedBy é obrigatório.
func TestReversePayment_QA284_IntegridadeAutorObrigatorio(t *testing.T) {
	baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))

	title, err := repository.CreateTitle(ctx, finance.Title{Direction: "receivable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 100000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	payment, _, err := repository.SettleInstallment(ctx, "qa284-author-settle-001", installment.ID, 100000,
		time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa integral: %v", err)
	}

	if _, err := repository.ReversePayment(ctx, "qa284-author-001", payment.ID, uuid.Nil, "erro_operacional", ""); !errors.Is(err, finance.ErrInvalidReasonCode) {
		t.Fatalf("estorno sem autor (reversedBy=uuid.Nil) deveria falhar com ErrInvalidReasonCode, foi %v", err)
	}
	var count int
	if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal
		WHERE tenant_id=$1 AND payment_id=$2`, tenantID, payment.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("estorno sem autor não pode persistir linha, encontrou %d", count)
	}
}

// TestReversePayment_QA284_RaceLIFO reproduz, sob corrida sincronizada, duas
// tentativas concorrentes de estornar baixas diferentes da MESMA parcela: só
// a mais recente (LIFO) pode ser aceita mesmo quando as duas transações
// competem pelo lock da parcela ao mesmo tempo (P2/P5).
func TestReversePayment_QA284_RaceLIFO(t *testing.T) {
	baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))

	title, err := repository.CreateTitle(ctx, finance.Title{Direction: "receivable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 100000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	payment1, _, err := repository.SettleInstallment(ctx, "qa284-race-001", installment.ID, 50000,
		time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa 1: %v", err)
	}
	payment2, _, err := repository.SettleInstallment(ctx, "qa284-race-002", installment.ID, 50000,
		time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa 2: %v", err)
	}

	var wg sync.WaitGroup
	var errOld, errNew error
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, errOld = repository.ReversePayment(ctx, "qa284-race-old", payment1.ID, uuid.New(), "erro_operacional", "")
	}()
	go func() {
		defer wg.Done()
		<-start
		_, errNew = repository.ReversePayment(ctx, "qa284-race-new", payment2.ID, uuid.New(), "erro_operacional", "")
	}()
	close(start)
	wg.Wait()

	// Sob o lock compartilhado da parcela, a ordem de chegada decide, mas o
	// resultado da baixa MAIS NOVA é obrigatório: ela é a única estornável
	// quando as duas chegam juntas, então errNew TEM de ser nil. A antiga pode
	// entrar em cascata (nil, se a nova comitou primeiro) ou ser bloqueada
	// (ErrReversalNotLatest, se chegou primeiro) — nunca outro erro e nunca
	// ambos falhando (rework parecer r2 P2: resultados obrigatórios).
	if errNew != nil {
		t.Fatalf("estorno da baixa mais nova deveria obrigatoriamente ter sucesso, foi %v (errOld=%v)", errNew, errOld)
	}
	if errOld != nil && !errors.Is(errOld, finance.ErrReversalNotLatest) {
		t.Fatalf("estorno concorrente da baixa antiga deveria ser nil ou ErrReversalNotLatest, foi %v", errOld)
	}
	wantReversals := 1
	if errOld == nil {
		wantReversals = 2
	}
	var reversals int
	if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal
		WHERE tenant_id=$1 AND installment_id=$2`, tenantID, installment.ID).Scan(&reversals); err != nil {
		t.Fatal(err)
	}
	if reversals != wantReversals {
		t.Fatalf("estornos persistidos = %d, esperado %d (errOld=%v errNew=%v)", reversals, wantReversals, errOld, errNew)
	}
}

// TestReversePayment_QA284_RaceCashBatch reproduz, sob corrida sincronizada,
// a inclusão de uma sessão de caixa em lote de conferência correndo ao mesmo
// tempo que o estorno de uma baixa dessa sessão: o lock compartilhado
// (finance.cash_session FOR UPDATE) deve serializar as duas operações, nunca
// deixando o estorno passar quando a sessão já está em lote ativo nem
// vice-versa de forma inconsistente (P2 caixa/lote).
func TestReversePayment_QA284_RaceCashBatch(t *testing.T) {
	baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))

	var companyID uuid.UUID
	if err := adminPool.QueryRow(baseCtx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenantID, "cnpj-qa284-"+tenantID.String(), "QA284 Empresa", "funeral", "active").Scan(&companyID); err != nil {
		t.Fatalf("criar empresa: %v", err)
	}
	ctx = db.WithCompany(ctx, companyID)

	point, err := repository.CreateCashPoint(ctx, finance.CashPoint{CompanyID: companyID, Code: "qa284-ponto", Name: "QA284 Ponto", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto de caixa: %v", err)
	}
	title, err := repository.CreateTitle(ctx, finance.Title{Direction: "receivable", AmountCents: 100000, CompanyID: companyID,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 100000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.New()
	session, err := repository.OpenCashSession(ctx, "qa284-cash-open-001", finance.CashSession{
		UserID: user, OpeningAmountCents: 0, PointID: point.ID})
	if err != nil {
		t.Fatalf("abrir sessão de caixa: %v", err)
	}
	payment, _, err := repository.SettleInstallment(ctx, "qa284-cash-settle-001", installment.ID, 100000,
		time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC), "cash", "", uuid.Nil, session.ID)
	if err != nil {
		t.Fatalf("baixa em dinheiro na sessão: %v", err)
	}
	if _, _, err := repository.CloseCashSession(ctx, session.ID, "qa284-cash-close-001", finance.CashClosure{
		CountedCents: 100000, UserID: user}); err != nil {
		t.Fatalf("fechar sessão de caixa: %v", err)
	}

	// Sessão auxiliar, só para o lote ter com que ser criado (CreateCashBatch
	// exige SessionIDs não vazio); a sessão sob disputa (session) entra
	// depois, via AddCashBatchSession, concorrendo com o estorno.
	installment2, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 2,
		AmountCents: 1, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	auxSession, err := repository.OpenCashSession(ctx, "qa284-cash-open-aux", finance.CashSession{
		UserID: user, OpeningAmountCents: 0, PointID: point.ID})
	if err != nil {
		t.Fatalf("abrir sessão auxiliar: %v", err)
	}
	if _, _, err := repository.SettleInstallment(ctx, "qa284-cash-settle-aux", installment2.ID, 1,
		time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC), "cash", "", uuid.Nil, auxSession.ID); err != nil {
		t.Fatalf("baixa auxiliar: %v", err)
	}
	if _, _, err := repository.CloseCashSession(ctx, auxSession.ID, "qa284-cash-close-aux", finance.CashClosure{
		CountedCents: 1, UserID: user}); err != nil {
		t.Fatalf("fechar sessão auxiliar: %v", err)
	}
	batch, err := repository.CreateCashBatch(ctx, "qa284-cash-batch-001", finance.CashBatchRequest{
		CompanyID: companyID, SessionIDs: []uuid.UUID{auxSession.ID}})
	if err != nil {
		t.Fatalf("criar lote: %v", err)
	}

	var wg sync.WaitGroup
	var errAdd, errReversal error
	start := make(chan struct{})
	wg.Add(2)
	go func() {
		defer wg.Done()
		<-start
		_, errAdd = repository.AddCashBatchSession(ctx, batch.ID, batch.Version, session.ID, uuid.New())
	}()
	go func() {
		defer wg.Done()
		<-start
		_, errReversal = repository.ReversePayment(ctx, "qa284-cash-reversal-001", payment.ID, uuid.New(), "erro_operacional", "")
	}()
	close(start)
	wg.Wait()

	// Sob o lock compartilhado de finance.cash_session, a ordem de chegada
	// decide: se o estorno comita primeiro, a inclusão em lote subsequente é
	// legítima (nada impede colocar em conferência uma sessão cuja baixa já
	// foi estornada antes). O estado PROIBIDO é o inverso: a sessão já em
	// lote ativo e, mesmo assim, o estorno tendo sido aceito (ErrReversalCashSessionInBatch
	// deveria ter bloqueado). Verificamos o estado final no banco, não a
	// ordem dos erros, que é não determinística.
	if errAdd != nil && !errors.Is(errAdd, finance.ErrReversalCashSessionInBatch) {
		t.Fatalf("inclusão em lote não deveria falhar por motivo inesperado: %v", errAdd)
	}
	if errReversal != nil && !errors.Is(errReversal, finance.ErrReversalCashSessionInBatch) {
		t.Fatalf("estorno não deveria falhar por motivo inesperado: %v", errReversal)
	}
	// Se as duas operações tiveram sucesso, a única ordem legítima é o
	// estorno ter comitado ANTES da inclusão em lote (reversed_at anterior
	// ao created_at do item de lote); a ordem inversa já é bloqueada acima
	// por ErrReversalCashSessionInBatch. Checamos os carimbos de tempo para
	// provar que o lock serializou de fato, não que as duas rodaram livres.
	if errAdd == nil && errReversal == nil {
		var reversedAt, batchItemCreatedAt time.Time
		if err := adminPool.QueryRow(baseCtx, `SELECT reversed_at FROM finance.payment_reversal
			WHERE tenant_id=$1 AND payment_id=$2`, tenantID, payment.ID).Scan(&reversedAt); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT created_at FROM finance.cash_batch_item
			WHERE tenant_id=$1 AND session_id=$2`, tenantID, session.ID).Scan(&batchItemCreatedAt); err != nil {
			t.Fatal(err)
		}
		if !reversedAt.Before(batchItemCreatedAt) {
			t.Fatalf("quando as duas operações têm sucesso, o estorno (reversed_at=%s) deve ter comitado antes da inclusão em lote (created_at=%s); ordem inversa deveria ter sido bloqueada pelo lock compartilhado",
				reversedAt, batchItemCreatedAt)
		}
	}
}
