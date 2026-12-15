package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// --- utilidades das sondas do parecer r2 (#284) ---

func qa284R2AppPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Ping(context.Background()); err != nil {
		pool.Close()
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func beginAppTx(ctx context.Context, pool *pgxpool.Pool, tenantID uuid.UUID) (pgx.Tx, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id',$1,true)`, tenantID.String()); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func waitForLockWaiters(t *testing.T, ctx context.Context, adminPool *pgxpool.Pool, pattern string, want int) {
	t.Helper()
	waitForLockWaitersBlockedBy(t, ctx, adminPool, 0, pattern, want)
}

// waitForLockWaitersBlockedBy espera sessões ativas em espera de lock; quando
// blockerPID != 0, exige que o bloqueador seja exatamente esse backend
// (rework parecer r3 P3: barreira atrelada ao PID do bloqueador, com timeout).
func waitForLockWaitersBlockedBy(t *testing.T, ctx context.Context, adminPool *pgxpool.Pool,
	blockerPID int, pattern string, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var count int
		if blockerPID != 0 {
			// Fecha o conjunto transitivo de bloqueados pelo PID do bloqueador:
			// na fila de row lock, o 2º waiter pode apontar pg_blocking_pids para
			// o 1º waiter (que aponta para o bloqueador real).
			err := adminPool.QueryRow(ctx, `
				WITH RECURSIVE blocked(pid) AS (
					SELECT a.pid FROM pg_stat_activity a
					WHERE a.datname = current_database()
					  AND $2 = ANY(pg_blocking_pids(a.pid))
					UNION
					SELECT a.pid FROM pg_stat_activity a
					JOIN blocked b ON b.pid = ANY(pg_blocking_pids(a.pid))
				)
				SELECT count(*) FROM pg_stat_activity a
				JOIN blocked b ON b.pid = a.pid
				WHERE a.datname = current_database()
				  AND a.state = 'active'
				  AND a.wait_event_type = 'Lock'
				  AND a.query ILIKE $1`, pattern, blockerPID).Scan(&count)
			if err != nil {
				t.Fatal(err)
			}
		} else {
			err := adminPool.QueryRow(ctx, `
				SELECT count(*) FROM pg_stat_activity a
				WHERE a.datname = current_database()
				  AND a.state = 'active'
				  AND a.wait_event_type = 'Lock'
				  AND a.query ILIKE $1`, pattern).Scan(&count)
			if err != nil {
				t.Fatal(err)
			}
		}
		if count >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("esperava %d sessão(ões) aguardando lock com padrão %q bloqueada por pid=%d, encontrou %d",
				want, pattern, blockerPID, count)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// cleanupWaitGoroutines deve ser registrado antes dos cleanups que liberam
// locks/barreiras (rollback do bloqueador, close do canal release): pelo LIFO,
// libera primeiro e só então espera as goroutines da sonda, evitando que o
// cleanup da fixture rode concorrente com transações ainda abertas.
func cleanupWaitGoroutines(t *testing.T, wg *sync.WaitGroup) {
	t.Helper()
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() {
			wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Errorf("tempo esgotado aguardando goroutines da sonda terminarem")
		}
	})
}

func txBackendPID(ctx context.Context, tx pgx.Tx) (int, error) {
	var pid int
	err := tx.QueryRow(ctx, `SELECT pg_backend_pid()`).Scan(&pid)
	return pid, err
}

// beginBlockerTx abre uma transação que segura o lock externo das sondas e
// garante rollback em cleanup (libera o lock mesmo se a fixture falhar).
func beginBlockerTx(t *testing.T, ctx context.Context, adminPool *pgxpool.Pool) (pgx.Tx, int) {
	t.Helper()
	tx, err := adminPool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	pid, err := txBackendPID(ctx, tx)
	if err != nil {
		t.Fatal(err)
	}
	return tx, pid
}

func releaseOnce(ch chan struct{}) func() {
	var once sync.Once
	return func() { once.Do(func() { close(ch) }) }
}

func centsDecimal(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

func waitResult(t *testing.T, ch <-chan error, label string) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(10 * time.Second):
		t.Fatalf("tempo esgotado aguardando %s", label)
		return nil
	}
}

// --- P1: integridade e autoria no banco, com role da aplicação e RLS ---

type reversalProbeInput struct {
	key           string
	companyID     any
	settlementID  any
	paymentAmount string
	penalty       string
	interest      string
	principal     string
	writtenOff    string
	restored      string
	before        string
	after         string
	reversedBy    any
	paymentID     uuid.UUID
	installmentID uuid.UUID
}

func probeInsertReversal(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, in reversalProbeInput) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO finance.payment_reversal
			(tenant_id,company_id,payment_id,installment_id,settlement_id,reason_code,note,idempotency_key,
			 payment_amount_reversed,penalty_reversed,interest_reversed,principal_reversed,
			 written_off_reversed,principal_restored,principal_before,principal_after,reversed_by)
		VALUES ($1,$2,$3,$4,$5,'outro','nota-sonda',$6,
		        $7::numeric,$8::numeric,$9::numeric,$10::numeric,$11::numeric,$12::numeric,$13::numeric,$14::numeric,$15)`,
		tenantID, in.companyID, in.paymentID, in.installmentID, in.settlementID, in.key,
		in.paymentAmount, in.penalty, in.interest, in.principal, in.writtenOff, in.restored,
		in.before, in.after, in.reversedBy)
	return err
}

func runReversalProbe(t *testing.T, ctx context.Context, appPool *pgxpool.Pool, tenantID uuid.UUID,
	expectSubstring string, in reversalProbeInput) {
	t.Helper()
	tx, err := beginAppTx(ctx, appPool, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	insertErr := probeInsertReversal(ctx, tx, tenantID, in)
	_ = tx.Rollback(ctx)
	if insertErr == nil {
		t.Fatalf("sonda %q deveria ser rejeitada pelo banco e foi aceita", in.key)
	}
	if !strings.Contains(insertErr.Error(), expectSubstring) {
		t.Fatalf("sonda %q: erro %q não contém %q", in.key, insertErr.Error(), expectSubstring)
	}
	t.Logf("sonda %q rejeitada como esperado: %v", in.key, insertErr)
}

func TestReversePayment_R2_IntegridadeBancoRoleApp(t *testing.T) {
	baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
	appPool := qa284R2AppPool(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))

	// Confirma que a role usada nas sondas SQL é a de aplicação, sem bypass de RLS.
	var currentRole string
	var isSuper, bypassRLS bool
	if err := appPool.QueryRow(baseCtx, `
		SELECT current_user, r.rolsuper, r.rolbypassrls
		FROM pg_roles r WHERE r.rolname = current_user`).Scan(&currentRole, &isSuper, &bypassRLS); err != nil {
		t.Fatal(err)
	}
	if isSuper || bypassRLS {
		t.Fatalf("role da aplicação %q tem super=%v bypassrls=%v; sonda exige role sem bypass", currentRole, isSuper, bypassRLS)
	}
	t.Logf("role da sonda=%s super=%v bypassrls=%v", currentRole, isSuper, bypassRLS)

	var companyID uuid.UUID
	if err := adminPool.QueryRow(baseCtx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,'funeral','active') RETURNING id`,
		tenantID, "cnpj-r2-"+tenantID.String(), "R2 Empresa").Scan(&companyID); err != nil {
		t.Fatal(err)
	}

	// Baixa com desconto: 1000,00 de principal, 950,00 pagos, 50,00 perdoados.
	if _, err := repository.CreateChargeRule(ctx, finance.ChargeRule{
		Direction: "receivable", DiscountRateMicros: 50000,
		ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("criar regra de desconto: %v", err)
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
	payment, settlement, err := repository.SettleInstallment(ctx, "r2-discount-settle-001", installment.ID, 95000,
		time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa com desconto: %v", err)
	}
	if settlement.PrincipalWrittenOffCents != 5000 || settlement.PrincipalPaidCents != 95000 || settlement.PaymentAmountCents != 95000 {
		t.Fatalf("fixture de desconto inesperada: %+v", settlement)
	}
	reverser := uuid.New()

	// 1) Excedente e parcial (regressão do que já era rejeitado).
	runReversalProbe(t, baseCtx, appPool, tenantID, "estorno deve ser integral", reversalProbeInput{
		key: "r2-probe-excess", companyID: nil, settlementID: settlement.ID,
		paymentID: payment.ID, installmentID: installment.ID,
		paymentAmount: "9999.00", penalty: "0.00", interest: "0.00", principal: "9999.00",
		writtenOff: "0.00", restored: "9999.00", before: "0.00", after: "9999.00", reversedBy: reverser,
	})
	runReversalProbe(t, baseCtx, appPool, tenantID, "estorno deve ser integral", reversalProbeInput{
		key: "r2-probe-partial", companyID: nil, settlementID: settlement.ID,
		paymentID: payment.ID, installmentID: installment.ID,
		paymentAmount: "100.00", penalty: "0.00", interest: "0.00", principal: "100.00",
		writtenOff: "0.00", restored: "100.00", before: "0.00", after: "100.00", reversedBy: reverser,
	})

	// 2) Autor nulo: NOT NULL do banco com role da aplicação.
	runReversalProbe(t, baseCtx, appPool, tenantID, "reversed_by", reversalProbeInput{
		key: "r2-probe-null-author", companyID: nil, settlementID: settlement.ID,
		paymentID: payment.ID, installmentID: installment.ID,
		paymentAmount: centsDecimal(settlement.PaymentAmountCents), penalty: centsDecimal(settlement.PenaltyPaidCents),
		interest: centsDecimal(settlement.InterestPaidCents), principal: centsDecimal(settlement.PrincipalPaidCents),
		writtenOff: centsDecimal(settlement.PrincipalWrittenOffCents), restored: "1000.00",
		before: "0.00", after: "1000.00", reversedBy: nil,
	})

	// 3) Valor em dinheiro correto, mas principal perdoado omitido.
	runReversalProbe(t, baseCtx, appPool, tenantID, "componentes do estorno", reversalProbeInput{
		key: "r2-probe-written-off-omitted", companyID: nil, settlementID: settlement.ID,
		paymentID: payment.ID, installmentID: installment.ID,
		paymentAmount: "950.00", penalty: "0.00", interest: "0.00", principal: "950.00",
		writtenOff: "0.00", restored: "950.00", before: "0.00", after: "950.00", reversedBy: reverser,
	})

	// 4) Componentes corretos, saldos inventados (principal_before e after).
	runReversalProbe(t, baseCtx, appPool, tenantID, "principal_before", reversalProbeInput{
		key: "r2-probe-fake-before", companyID: nil, settlementID: settlement.ID,
		paymentID: payment.ID, installmentID: installment.ID,
		paymentAmount: "950.00", penalty: "0.00", interest: "0.00", principal: "950.00",
		writtenOff: "50.00", restored: "1000.00", before: "123.45", after: "1123.45", reversedBy: reverser,
	})
	runReversalProbe(t, baseCtx, appPool, tenantID, "principal_after", reversalProbeInput{
		key: "r2-probe-fake-after", companyID: nil, settlementID: settlement.ID,
		paymentID: payment.ID, installmentID: installment.ID,
		paymentAmount: "950.00", penalty: "0.00", interest: "0.00", principal: "950.00",
		writtenOff: "50.00", restored: "1000.00", before: "0.00", after: "999.99", reversedBy: reverser,
	})

	// 5) Settlement obrigatório omitido em baixa que tem settlement.
	runReversalProbe(t, baseCtx, appPool, tenantID, "settlement_id do estorno deve corresponder", reversalProbeInput{
		key: "r2-probe-settlement-omitted", companyID: nil, settlementID: nil,
		paymentID: payment.ID, installmentID: installment.ID,
		paymentAmount: "950.00", penalty: "0.00", interest: "0.00", principal: "950.00",
		writtenOff: "50.00", restored: "1000.00", before: "0.00", after: "1000.00", reversedBy: reverser,
	})

	// 6) Empresa indevida em título legado (title.company_id NULL).
	legacyTitle, err := repository.CreateTitle(ctx, finance.Title{Direction: "payable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	legacyInstallment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: legacyTitle.ID, Number: 1,
		AmountCents: 100000, DueDate: legacyTitle.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	legacyPayment, legacySettlement, err := repository.SettleInstallment(ctx, "r2-legacy-settle-001", legacyInstallment.ID, 100000,
		time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa legada: %v", err)
	}
	runReversalProbe(t, baseCtx, appPool, tenantID, "company_id do estorno", reversalProbeInput{
		key: "r2-probe-wrong-company-legacy", companyID: companyID, settlementID: legacySettlement.ID,
		paymentID: legacyPayment.ID, installmentID: legacyInstallment.ID,
		paymentAmount: "1000.00", penalty: "0.00", interest: "0.00", principal: "1000.00",
		writtenOff: "0.00", restored: "1000.00", before: "0.00", after: "1000.00", reversedBy: reverser,
	})

	// Nenhuma sonda pode ter persistido estorno.
	var stored int
	if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal WHERE tenant_id=$1`, tenantID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatalf("sondas rejeitadas não podem persistir estorno, encontrou %d linhas", stored)
	}
}

// --- P2: duas chaves distintas concorrentes no mesmo pagamento ---

func TestReversePayment_R2_IdempotenciaChavesConcorrentes(t *testing.T) {
	baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))
	var wg sync.WaitGroup
	cleanupWaitGoroutines(t, &wg)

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
	payment, _, err := repository.SettleInstallment(ctx, "r2-idem-settle-001", installment.ID, 100000,
		time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa: %v", err)
	}

	// Barreira: uma transação externa segura o lock da parcela; as duas
	// requisições ficam aguardando o lock antes de qualquer decisão.
	lockTx, blockerPID := beginBlockerTx(t, baseCtx, adminPool)
	if _, err := lockTx.Exec(baseCtx, `SELECT 1 FROM finance.installment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		tenantID, installment.ID); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 2)
	for _, key := range []string{"r2-idem-key-a", "r2-idem-key-b"} {
		wg.Add(1)
		go func(k string) {
			defer wg.Done()
			_, revErr := repository.ReversePayment(ctx, k, payment.ID, uuid.New(), "duplicidade", "")
			errCh <- revErr
		}(key)
	}
	waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%FROM finance.installment%FOR UPDATE%", 2)
	if err := lockTx.Rollback(baseCtx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	close(errCh)

	var success, alreadyExists int
	for revErr := range errCh {
		switch {
		case revErr == nil:
			success++
		case errors.Is(revErr, finance.ErrReversalAlreadyExists):
			alreadyExists++
		default:
			t.Fatalf("perdedor deveria receber ErrReversalAlreadyExists, recebeu: %v", revErr)
		}
	}
	if success != 1 || alreadyExists != 1 {
		t.Fatalf("chaves distintas concorrentes: sucesso=%d já_estornado=%d, esperado 1 e 1", success, alreadyExists)
	}
	var reversalRows, auditRows, outboxRows int
	if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal WHERE tenant_id=$1 AND payment_id=$2`,
		tenantID, payment.ID).Scan(&reversalRows); err != nil {
		t.Fatal(err)
	}
	if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.reversed' AND resource_id=$2`,
		tenantID, payment.ID).Scan(&auditRows); err != nil {
		t.Fatal(err)
	}
	if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM outbox.event WHERE tenant_id=$1 AND event_type='finance.payment.reversed' AND aggregate_id=$2`,
		tenantID, payment.ID).Scan(&outboxRows); err != nil {
		t.Fatal(err)
	}
	if reversalRows != 1 || auditRows != 1 || outboxRows != 1 {
		t.Fatalf("esperava exatamente 1 estorno/audit/outbox, veio reversal=%d audit=%d outbox=%d",
			reversalRows, auditRows, outboxRows)
	}
}

// --- P2: LIFO com nova baixa em trânsito, barreira na transação da baixa ---

func TestReversePayment_R2_LIFOComBaixaEmTransito(t *testing.T) {
	t.Run("nova baixa em transito vence e bloqueia estorno", func(t *testing.T) {
		baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
		appPool := qa284R2AppPool(t)
		ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))
		var wg sync.WaitGroup
		cleanupWaitGoroutines(t, &wg)

		title, err := repository.CreateTitle(ctx, finance.Title{Direction: "receivable", AmountCents: 150000,
			DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
		if err != nil {
			t.Fatal(err)
		}
		installment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
			AmountCents: 150000, DueDate: title.DueDate, Status: "open"})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := repository.SettleInstallment(ctx, "r2-lifo-a-001", installment.ID, 50000,
			time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil); err != nil {
			t.Fatal(err)
		}
		payment2, _, err := repository.SettleInstallment(ctx, "r2-lifo-a-002", installment.ID, 50000,
			time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
		if err != nil {
			t.Fatal(err)
		}

		// Transação da nova baixa fica aberta com o lock da parcela tomado pelo
		// gatilho de saldo; o estorno precisa aguardar e depois ver a baixa.
		inserted := make(chan struct{})
		release := make(chan struct{})
		releaseFn := releaseOnce(release)
		t.Cleanup(releaseFn)
		payDone := make(chan error, 1)
		pidCh := make(chan int, 1)
		newPaymentID, newSettlementID := uuid.New(), uuid.New()
		wg.Add(1)
		go func() {
			defer wg.Done()
			tx, err := beginAppTx(baseCtx, appPool, tenantID)
			if err != nil {
				payDone <- err
				return
			}
			pid, err := txBackendPID(baseCtx, tx)
			if err != nil {
				_ = tx.Rollback(baseCtx)
				payDone <- err
				return
			}
			pidCh <- pid
			paidAt := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
			if _, err := tx.Exec(ctx, `INSERT INTO finance.payment
				(id,tenant_id,installment_id,amount,principal_amount,paid_at,method,idempotency_key)
				VALUES ($1,$2,$3,500.00,500.00,$4,'pix','r2-lifo-a-new-payment')`,
				newPaymentID, tenantID, installment.ID, paidAt); err != nil {
				_ = tx.Rollback(ctx)
				payDone <- fmt.Errorf("insert payment: %w", err)
				return
			}
			if _, err := tx.Exec(ctx, `INSERT INTO finance.settlement
				(id,tenant_id,payment_id,installment_id,payment_amount,principal_before,principal_after,
				 penalty_total,interest_total,discount_total,penalty_paid,interest_paid,principal_paid,
				 principal_written_off,charges_paid,total_due,paid_at)
				VALUES ($1,$2,$3,$4,500.00,500.00,0,0,0,0,0,0,500.00,0,0,500.00,$5)`,
				newSettlementID, tenantID, newPaymentID, installment.ID, paidAt); err != nil {
				_ = tx.Rollback(ctx)
				payDone <- fmt.Errorf("insert settlement: %w", err)
				return
			}
			close(inserted)
			<-release
			if err := tx.Commit(ctx); err != nil {
				payDone <- err
				return
			}
			payDone <- nil
		}()
		var blockerPID int
		select {
		case blockerPID = <-pidCh:
		case err := <-payDone:
			t.Fatalf("nova baixa em trânsito falhou antes da barreira: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("tempo esgotado aguardando a transação da nova baixa adquirir PID")
		}
		select {
		case <-inserted:
		case err := <-payDone:
			t.Fatalf("nova baixa em trânsito falhou antes de sinalizar inserção: %v", err)
		case <-time.After(5 * time.Second):
			t.Fatal("tempo esgotado aguardando a nova baixa inserir payment/settlement")
		}

		revDone := make(chan error, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, revErr := repository.ReversePayment(ctx, "r2-lifo-a-rev", payment2.ID, uuid.New(), "erro_operacional", "")
			revDone <- revErr
		}()
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%FROM finance.installment%FOR UPDATE%", 1)
		releaseFn()
		if err := waitResult(t, payDone, "transação da nova baixa"); err != nil {
			t.Fatalf("nova baixa em trânsito deveria comitar: %v", err)
		}
		if err := waitResult(t, revDone, "estorno de payment2"); !errors.Is(err, finance.ErrReversalNotLatest) {
			t.Fatalf("estorno com nova baixa em trânsito deveria ser ErrReversalNotLatest, foi %v", err)
		}

		var payments, reversals, settlements int
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND installment_id=$2`,
			tenantID, installment.ID).Scan(&payments); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal WHERE tenant_id=$1 AND installment_id=$2`,
			tenantID, installment.ID).Scan(&reversals); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.settlement WHERE tenant_id=$1 AND payment_id=$2`,
			tenantID, newPaymentID).Scan(&settlements); err != nil {
			t.Fatal(err)
		}
		if payments != 3 || reversals != 0 || settlements != 1 {
			t.Fatalf("estado persistido inesperado: payments=%d reversals=%d settlements_novos=%d", payments, reversals, settlements)
		}
	})

	t.Run("estorno em disputa vence baixa em transito", func(t *testing.T) {
		baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
		appPool := qa284R2AppPool(t)
		ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))
		var wg sync.WaitGroup
		cleanupWaitGoroutines(t, &wg)

		title, err := repository.CreateTitle(ctx, finance.Title{Direction: "receivable", AmountCents: 150000,
			DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
		if err != nil {
			t.Fatal(err)
		}
		installment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
			AmountCents: 150000, DueDate: title.DueDate, Status: "open"})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := repository.SettleInstallment(ctx, "r2-lifo-b-001", installment.ID, 50000,
			time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil); err != nil {
			t.Fatal(err)
		}
		payment2, _, err := repository.SettleInstallment(ctx, "r2-lifo-b-002", installment.ID, 50000,
			time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
		if err != nil {
			t.Fatal(err)
		}

		// Lock externo organiza a fila: o estorno entra primeiro, a baixa em
		// trânsito entra depois; ao liberar, o estorno comita e a baixa segue.
		lockTx, blockerPID := beginBlockerTx(t, baseCtx, adminPool)
		if _, err := lockTx.Exec(baseCtx, `SELECT 1 FROM finance.installment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, installment.ID); err != nil {
			t.Fatal(err)
		}
		revDone := make(chan error, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, revErr := repository.ReversePayment(ctx, "r2-lifo-b-rev", payment2.ID, uuid.New(), "erro_operacional", "")
			revDone <- revErr
		}()
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%FROM finance.installment%FOR UPDATE%", 1)

		payDone := make(chan error, 1)
		newPaymentID := uuid.New()
		wg.Add(1)
		go func() {
			defer wg.Done()
			tx, err := beginAppTx(baseCtx, appPool, tenantID)
			if err != nil {
				payDone <- err
				return
			}
			paidAt := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
			if _, err := tx.Exec(ctx, `INSERT INTO finance.payment
				(id,tenant_id,installment_id,amount,principal_amount,paid_at,method,idempotency_key)
				VALUES ($1,$2,$3,500.00,500.00,$4,'pix','r2-lifo-b-new-payment')`,
				newPaymentID, tenantID, installment.ID, paidAt); err != nil {
				_ = tx.Rollback(ctx)
				payDone <- fmt.Errorf("insert payment: %w", err)
				return
			}
			if _, err := tx.Exec(ctx, `INSERT INTO finance.settlement
				(id,tenant_id,payment_id,installment_id,payment_amount,principal_before,principal_after,
				 penalty_total,interest_total,discount_total,penalty_paid,interest_paid,principal_paid,
				 principal_written_off,charges_paid,total_due,paid_at)
				VALUES ($1,$2,$3,$4,500.00,500.00,0,0,0,0,0,0,500.00,0,0,500.00,$5)`,
				uuid.New(), tenantID, newPaymentID, installment.ID, paidAt); err != nil {
				_ = tx.Rollback(ctx)
				payDone <- fmt.Errorf("insert settlement: %w", err)
				return
			}
			payDone <- tx.Commit(ctx)
		}()
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%INSERT INTO finance.payment%", 1)
		if err := lockTx.Rollback(baseCtx); err != nil {
			t.Fatal(err)
		}
		if revErr := waitResult(t, revDone, "estorno de payment2"); revErr != nil {
			t.Fatalf("estorno em disputa deveria vencer e comitar: %v", revErr)
		}
		if payErr := waitResult(t, payDone, "baixa em trânsito"); payErr != nil {
			t.Fatalf("nova baixa após o estorno deveria ser aceita: %v", payErr)
		}
		var payments, reversals int
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND installment_id=$2`,
			tenantID, installment.ID).Scan(&payments); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal WHERE tenant_id=$1 AND installment_id=$2`,
			tenantID, installment.ID).Scan(&reversals); err != nil {
			t.Fatal(err)
		}
		if payments != 3 || reversals != 1 {
			t.Fatalf("estado persistido inesperado: payments=%d reversals=%d", payments, reversals)
		}
	})
}

// --- P2: Caixa e lote — CreateCashBatch x estorno com barreira e 2 vencedores ---

func setupR2CashPixSession(t *testing.T, ctx context.Context, baseCtx context.Context,
	repository *finance.Repository, adminPool *pgxpool.Pool, tenantID uuid.UUID,
	label string) (companyID, sessionID, paymentID uuid.UUID) {
	t.Helper()
	if err := adminPool.QueryRow(baseCtx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,'funeral','active') RETURNING id`,
		tenantID, "cnpj-r2cash-"+label+"-"+tenantID.String(), "R2 Cash "+label).Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	ctx = db.WithCompany(ctx, companyID)
	point, err := repository.CreateCashPoint(ctx, finance.CashPoint{CompanyID: companyID, Code: "r2-ponto-" + label, Name: "R2 Ponto", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto: %v", err)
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
	session, err := repository.OpenCashSession(ctx, "r2-cash-open-"+label, finance.CashSession{
		UserID: user, OpeningAmountCents: 0, PointID: point.ID})
	if err != nil {
		t.Fatalf("abrir sessão: %v", err)
	}
	payment, _, err := repository.SettleInstallment(ctx, "r2-cash-settle-"+label, installment.ID, 100000,
		time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, session.ID)
	if err != nil {
		t.Fatalf("baixa pix: %v", err)
	}
	if _, _, err := repository.CloseCashSession(ctx, session.ID, "r2-cash-close-"+label, finance.CashClosure{
		CountedCents: 0, UserID: user}); err != nil {
		t.Fatalf("fechar sessão: %v", err)
	}
	return companyID, session.ID, payment.ID
}

func TestCashBatch_R2_CreateVsReversalBarreira(t *testing.T) {
	t.Run("criacao do lote vence e bloqueia estorno", func(t *testing.T) {
		baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
		ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))
		companyID, sessionID, paymentID := setupR2CashPixSession(t, ctx, baseCtx, repository, adminPool, tenantID, "a")
		ctx = testFinanceScope(db.WithCompany(db.WithTenant(baseCtx, tenantID), companyID))
		var wg sync.WaitGroup
		cleanupWaitGoroutines(t, &wg)

		lockTx, blockerPID := beginBlockerTx(t, baseCtx, adminPool)
		if _, err := lockTx.Exec(baseCtx, `SELECT 1 FROM finance.cash_session WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, sessionID); err != nil {
			t.Fatal(err)
		}
		batchDone := make(chan error, 1)
		var batchID uuid.UUID
		wg.Add(1)
		go func() {
			defer wg.Done()
			batch, batchErr := repository.CreateCashBatch(ctx, "r2-batch-a-create", finance.CashBatchRequest{
				CompanyID: companyID, SessionIDs: []uuid.UUID{sessionID}})
			if batchErr == nil {
				batchID = batch.ID
			}
			batchDone <- batchErr
		}()
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%FROM finance.cash_session%FOR UPDATE%", 1)
		revDone := make(chan error, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, revErr := repository.ReversePayment(ctx, "r2-batch-a-rev", paymentID, uuid.New(), "erro_operacional", "")
			revDone <- revErr
		}()
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%FROM finance.cash_session%FOR UPDATE%", 2)
		if err := lockTx.Rollback(baseCtx); err != nil {
			t.Fatal(err)
		}
		if createErr := waitResult(t, batchDone, "criação do lote"); createErr != nil {
			t.Fatalf("criação do lote deveria vencer: %v", createErr)
		}
		if revErr := waitResult(t, revDone, "estorno"); !errors.Is(revErr, finance.ErrReversalCashSessionInBatch) {
			t.Fatalf("estorno deveria ser bloqueado por lote ativo, foi %v", revErr)
		}

		var itemExpected, batchExpected, pixExpected, reversals int64
		if err := adminPool.QueryRow(baseCtx, `SELECT (expected_amount*100)::bigint FROM finance.cash_batch_item
			WHERE tenant_id=$1 AND session_id=$2`, tenantID, sessionID).Scan(&itemExpected); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT (expected_amount*100)::bigint FROM finance.cash_batch
			WHERE tenant_id=$1 AND id=$2`, tenantID, batchID).Scan(&batchExpected); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT (expected_amount*100)::bigint FROM finance.cash_batch_method
			WHERE tenant_id=$1 AND batch_id=$2 AND method='pix'`, tenantID, batchID).Scan(&pixExpected); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal
			WHERE tenant_id=$1 AND payment_id=$2`, tenantID, paymentID).Scan(&reversals); err != nil {
			t.Fatal(err)
		}
		if itemExpected != 100000 || batchExpected != 100000 || pixExpected != 100000 || reversals != 0 {
			t.Fatalf("valores persistidos inesperados: item=%d total=%d pix=%d reversals=%d",
				itemExpected, batchExpected, pixExpected, reversals)
		}
	})

	t.Run("estorno vence e lote calcula depois do estorno", func(t *testing.T) {
		baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
		ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))
		companyID, sessionID, paymentID := setupR2CashPixSession(t, ctx, baseCtx, repository, adminPool, tenantID, "b")
		ctx = testFinanceScope(db.WithCompany(db.WithTenant(baseCtx, tenantID), companyID))
		var wg sync.WaitGroup
		cleanupWaitGoroutines(t, &wg)

		lockTx, blockerPID := beginBlockerTx(t, baseCtx, adminPool)
		if _, err := lockTx.Exec(baseCtx, `SELECT 1 FROM finance.cash_session WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, sessionID); err != nil {
			t.Fatal(err)
		}
		revDone := make(chan error, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, revErr := repository.ReversePayment(ctx, "r2-batch-b-rev", paymentID, uuid.New(), "erro_operacional", "")
			revDone <- revErr
		}()
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%FROM finance.cash_session%FOR UPDATE%", 1)

		batchDone := make(chan error, 1)
		var batchID uuid.UUID
		wg.Add(1)
		go func() {
			defer wg.Done()
			batch, batchErr := repository.CreateCashBatch(ctx, "r2-batch-b-create", finance.CashBatchRequest{
				CompanyID: companyID, SessionIDs: []uuid.UUID{sessionID}})
			if batchErr == nil {
				batchID = batch.ID
			}
			batchDone <- batchErr
		}()
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%FROM finance.cash_session%FOR UPDATE%", 2)
		if err := lockTx.Rollback(baseCtx); err != nil {
			t.Fatal(err)
		}
		if revErr := waitResult(t, revDone, "estorno"); revErr != nil {
			t.Fatalf("estorno deveria vencer e comitar: %v", revErr)
		}
		if createErr := waitResult(t, batchDone, "criação do lote"); createErr != nil {
			t.Fatalf("criação do lote deveria completar após o estorno: %v", createErr)
		}

		var itemExpected, batchExpected, pixExpected, reversals int64
		if err := adminPool.QueryRow(baseCtx, `SELECT (expected_amount*100)::bigint FROM finance.cash_batch_item
			WHERE tenant_id=$1 AND session_id=$2`, tenantID, sessionID).Scan(&itemExpected); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT (expected_amount*100)::bigint FROM finance.cash_batch
			WHERE tenant_id=$1 AND id=$2`, tenantID, batchID).Scan(&batchExpected); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT (expected_amount*100)::bigint FROM finance.cash_batch_method
			WHERE tenant_id=$1 AND batch_id=$2 AND method='pix'`, tenantID, batchID).Scan(&pixExpected); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal
			WHERE tenant_id=$1 AND payment_id=$2`, tenantID, paymentID).Scan(&reversals); err != nil {
			t.Fatal(err)
		}
		if itemExpected != 0 || batchExpected != 0 || pixExpected != 0 || reversals != 1 {
			t.Fatalf("valores persistidos inesperados: item=%d total=%d pix=%d reversals=%d",
				itemExpected, batchExpected, pixExpected, reversals)
		}
	})
}

func TestCashBatch_R2_MultiplasSessoesOrdenadas(t *testing.T) {
	baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))
	var wg sync.WaitGroup
	cleanupWaitGoroutines(t, &wg)

	var companyID uuid.UUID
	if err := adminPool.QueryRow(baseCtx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,'funeral','active') RETURNING id`,
		tenantID, "cnpj-r2multi-"+tenantID.String(), "R2 Multi").Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	ctx = testFinanceScope(db.WithCompany(db.WithTenant(baseCtx, tenantID), companyID))
	point, err := repository.CreateCashPoint(ctx, finance.CashPoint{CompanyID: companyID, Code: "r2-multi-ponto", Name: "R2 Multi", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	sessions := make([]uuid.UUID, 0, 2)
	for i := 1; i <= 2; i++ {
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
		label := fmt.Sprintf("multi-%d", i)
		session, err := repository.OpenCashSession(ctx, "r2-cash-open-"+label, finance.CashSession{
			UserID: user, OpeningAmountCents: 0, PointID: point.ID})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := repository.SettleInstallment(ctx, "r2-cash-settle-"+label, installment.ID, 100000,
			time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, session.ID); err != nil {
			t.Fatal(err)
		}
		if _, _, err := repository.CloseCashSession(ctx, session.ID, "r2-cash-close-"+label, finance.CashClosure{
			CountedCents: 0, UserID: user}); err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, session.ID)
	}

	lockTx, blockerPID := beginBlockerTx(t, baseCtx, adminPool)
	for _, sessionID := range sessions {
		if _, err := lockTx.Exec(baseCtx, `SELECT 1 FROM finance.cash_session WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, sessionID); err != nil {
			t.Fatal(err)
		}
	}
	errCh := make(chan error, 2)
	for i, order := range [][]uuid.UUID{{sessions[0], sessions[1]}, {sessions[1], sessions[0]}} {
		wg.Add(1)
		go func(idx int, sessionOrder []uuid.UUID) {
			defer wg.Done()
			_, createErr := repository.CreateCashBatch(ctx, fmt.Sprintf("r2-multi-batch-%d", idx), finance.CashBatchRequest{
				CompanyID: companyID, SessionIDs: sessionOrder})
			errCh <- createErr
		}(i, order)
	}
	waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%FROM finance.cash_session%FOR UPDATE%", 2)
	if err := lockTx.Rollback(baseCtx); err != nil {
		t.Fatal(err)
	}

	var success, ineligible int
	for i := 0; i < 2; i++ {
		createErr := waitResult(t, errCh, "criação do lote com múltiplas sessões")
		switch {
		case createErr == nil:
			success++
		case errors.Is(createErr, finance.ErrCashBatchSessionIneligible):
			ineligible++
		default:
			t.Fatalf("criação concorrente com sessões em ordem oposta falhou de forma inesperada: %v", createErr)
		}
	}
	if success != 1 || ineligible != 1 {
		t.Fatalf("sessões em ordem oposta: sucesso=%d inelegível=%d, esperado 1 e 1", success, ineligible)
	}
}

// --- P2: trilha (audit/outbox) e resposta com chaves completas, sem note ---

func TestReversePayment_R2_TrilhaCompletaSemNota(t *testing.T) {
	baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))

	title, err := repository.CreateTitle(ctx, finance.Title{Direction: "payable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 100000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	payment, settlement, err := repository.SettleInstallment(ctx, "r2-trilha-settle-001", installment.ID, 100000,
		time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	reverser := uuid.New()
	note := "nota-secreta-pii@example.com"
	reversal, err := repository.ReversePayment(ctx, "r2-trilha-rev-001", payment.ID, reverser, "duplicidade", note)
	if err != nil {
		t.Fatalf("estorno: %v", err)
	}

	var auditDetail, outboxPayload []byte
	if err := adminPool.QueryRow(baseCtx, `SELECT detail FROM audit.log
		WHERE tenant_id=$1 AND action='finance.payment.reversed' AND resource_id=$2 ORDER BY occurred_at DESC LIMIT 1`,
		tenantID, payment.ID).Scan(&auditDetail); err != nil {
		t.Fatal(err)
	}
	if err := adminPool.QueryRow(baseCtx, `SELECT payload FROM outbox.event
		WHERE tenant_id=$1 AND event_type='finance.payment.reversed' AND aggregate_id=$2 ORDER BY created_at DESC LIMIT 1`,
		tenantID, payment.ID).Scan(&outboxPayload); err != nil {
		t.Fatal(err)
	}
	var auditMap map[string]any
	if err := json.Unmarshal(auditDetail, &auditMap); err != nil {
		t.Fatalf("audit detail não é JSON válido: %v (%s)", err, auditDetail)
	}
	var outboxMap map[string]any
	if err := json.Unmarshal(outboxPayload, &outboxMap); err != nil {
		t.Fatalf("outbox payload não é JSON válido: %v (%s)", err, outboxPayload)
	}
	for _, key := range []string{"reversal_id", "payment_id", "settlement_id", "installment_id", "title_id", "company_id", "reason_code", "reversed_at"} {
		if _, ok := auditMap[key]; !ok {
			t.Fatalf("audit detail sem a chave %q: %s", key, auditDetail)
		}
	}
	if auditMap["reversal_id"] != reversal.ID.String() || auditMap["settlement_id"] != settlement.ID.String() {
		t.Fatalf("audit detail com ids divergentes: %s", auditDetail)
	}
	for _, key := range []string{"reversal_id", "payment_id", "settlement_id", "installment_id", "title_id", "company_id",
		"direction", "reversed_by", "reason_code", "reversed_at", "payment_amount_reversed_cents", "principal_restored_cents"} {
		if _, ok := outboxMap[key]; !ok {
			t.Fatalf("outbox payload sem a chave %q: %s", key, outboxPayload)
		}
	}
	if outboxMap["direction"] != "payable" || outboxMap["reversed_by"] != reverser.String() ||
		outboxMap["settlement_id"] != settlement.ID.String() {
		t.Fatalf("outbox payload com valores divergentes: %s", outboxPayload)
	}
	if strings.Contains(string(auditDetail), note) || strings.Contains(string(auditDetail), "nota") {
		t.Fatalf("audit detail vazou note: %s", auditDetail)
	}
	if strings.Contains(string(outboxPayload), note) || strings.Contains(string(outboxPayload), "nota") {
		t.Fatalf("outbox payload vazou note: %s", outboxPayload)
	}
}

// --- r3 bloqueante 1: ordem de locks entre baixa real e estorno no mesmo caixa ---

type r3CashFixture struct {
	ctx         context.Context
	companyID   uuid.UUID
	sessionID   uuid.UUID
	titleID     uuid.UUID
	installment finance.Installment
	payment     finance.Payment
}

func setupR3CashFixture(t *testing.T, baseCtx context.Context, repository *finance.Repository,
	adminPool *pgxpool.Pool, tenantID uuid.UUID, label string) r3CashFixture {
	t.Helper()
	var companyID uuid.UUID
	if err := adminPool.QueryRow(baseCtx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,'funeral','active') RETURNING id`,
		tenantID, "cnpj-r3-"+label+"-"+tenantID.String(), "R3 "+label).Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	ctx := testFinanceScope(db.WithCompany(db.WithTenant(baseCtx, tenantID), companyID))
	point, err := repository.CreateCashPoint(ctx, finance.CashPoint{CompanyID: companyID, Code: "r3-ponto-" + label, Name: "R3 Ponto", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	title, err := repository.CreateTitle(ctx, finance.Title{Direction: "receivable", AmountCents: 150000, CompanyID: companyID,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 150000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.New()
	session, err := repository.OpenCashSession(ctx, "r3-open-"+label, finance.CashSession{
		UserID: user, OpeningAmountCents: 0, PointID: point.ID})
	if err != nil {
		t.Fatal(err)
	}
	payment, _, err := repository.SettleInstallment(ctx, "r3-settle-"+label, installment.ID, 50000,
		time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, session.ID)
	if err != nil {
		t.Fatal(err)
	}
	return r3CashFixture{ctx: ctx, companyID: companyID, sessionID: session.ID, titleID: title.ID,
		installment: installment, payment: payment}
}

func assertNoDeadlock(t *testing.T, label string, err error) {
	t.Helper()
	if err != nil && (strings.Contains(err.Error(), "40P01") || strings.Contains(err.Error(), "deadlock")) {
		t.Fatalf("%s morreu por deadlock 40P01: %v", label, err)
	}
}

func TestReversePayment_R3_OrdemLocksBaixaEEstornoMesmoCaixa(t *testing.T) {
	t.Run("estorno em disputa vence sem deadlock e baixa segue no caixa aberto", func(t *testing.T) {
		baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
		fx := setupR3CashFixture(t, baseCtx, repository, adminPool, tenantID, "a")
		var wg sync.WaitGroup
		cleanupWaitGoroutines(t, &wg)

		lockTx, blockerPID := beginBlockerTx(t, baseCtx, adminPool)
		if _, err := lockTx.Exec(baseCtx, `SELECT 1 FROM finance.installment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, fx.installment.ID); err != nil {
			t.Fatal(err)
		}
		revDone := make(chan error, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, revErr := repository.ReversePayment(fx.ctx, "r3-cash-a-rev", fx.payment.ID, uuid.New(), "erro_operacional", "")
			revDone <- revErr
		}()
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%FROM finance.installment%FOR UPDATE%", 1)

		payDone := make(chan error, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, payErr := repository.SettleInstallment(fx.ctx, "r3-cash-a-pay2", fx.installment.ID, 50000,
				time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, fx.sessionID)
			payDone <- payErr
		}()
		// Com a ordem corrigida a baixa espera FOR SHARE na sessão (mantida
		// FOR UPDATE pelo estorno) antes de chegar à parcela; no código antigo
		// ela entrava na fila da parcela atrás do estorno e o ciclo 40P01
		// aparecia ao liberar. Em ambos os casos há duas sessões em espera,
		// ambas no fecho transitivo de bloqueados pelo PID do bloqueador.
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%finance.%", 2)
		if err := lockTx.Rollback(baseCtx); err != nil {
			t.Fatal(err)
		}

		revErr := waitResult(t, revDone, "estorno da mesma parcela/caixa")
		assertNoDeadlock(t, "estorno", revErr)
		if revErr != nil {
			t.Fatalf("estorno em disputa deveria vencer: %v", revErr)
		}
		payErr := waitResult(t, payDone, "baixa real no mesmo caixa")
		assertNoDeadlock(t, "baixa real", payErr)
		if payErr != nil {
			t.Fatalf("baixa após o estorno deveria ser aceita: %v", payErr)
		}

		var payments, reversals int
		var installmentStatus, titleStatus string
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND installment_id=$2`,
			tenantID, fx.installment.ID).Scan(&payments); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal WHERE tenant_id=$1 AND installment_id=$2`,
			tenantID, fx.installment.ID).Scan(&reversals); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT status FROM finance.installment WHERE tenant_id=$1 AND id=$2`,
			tenantID, fx.installment.ID).Scan(&installmentStatus); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT status FROM finance.title WHERE tenant_id=$1 AND id=$2`,
			tenantID, fx.titleID).Scan(&titleStatus); err != nil {
			t.Fatal(err)
		}
		balance, err := repository.GetTitleBalance(fx.ctx, fx.titleID)
		if err != nil {
			t.Fatal(err)
		}
		if payments != 2 || reversals != 1 || installmentStatus != "partially_paid" || titleStatus != "partially_paid" ||
			balance.PaidCents != 50000 || balance.BalanceCents != 100000 {
			t.Fatalf("estado persistido inesperado: payments=%d reversals=%d installment=%s title=%s paid=%d balance=%d",
				payments, reversals, installmentStatus, titleStatus, balance.PaidCents, balance.BalanceCents)
		}
	})

	t.Run("baixa em disputa vence e estorno recebe LIFO sem deadlock", func(t *testing.T) {
		baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
		fx := setupR3CashFixture(t, baseCtx, repository, adminPool, tenantID, "b")
		var wg sync.WaitGroup
		cleanupWaitGoroutines(t, &wg)

		lockTx, blockerPID := beginBlockerTx(t, baseCtx, adminPool)
		if _, err := lockTx.Exec(baseCtx, `SELECT 1 FROM finance.installment WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
			tenantID, fx.installment.ID); err != nil {
			t.Fatal(err)
		}
		payDone := make(chan error, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, payErr := repository.SettleInstallment(fx.ctx, "r3-cash-b-pay2", fx.installment.ID, 50000,
				time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, fx.sessionID)
			payDone <- payErr
		}()
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%FROM finance.installment%FOR UPDATE%", 1)

		revDone := make(chan error, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, revErr := repository.ReversePayment(fx.ctx, "r3-cash-b-rev", fx.payment.ID, uuid.New(), "erro_operacional", "")
			revDone <- revErr
		}()
		waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%finance.%", 2)
		if err := lockTx.Rollback(baseCtx); err != nil {
			t.Fatal(err)
		}

		payErr := waitResult(t, payDone, "baixa real no mesmo caixa")
		assertNoDeadlock(t, "baixa real", payErr)
		if payErr != nil {
			t.Fatalf("baixa em disputa deveria vencer: %v", payErr)
		}
		revErr := waitResult(t, revDone, "estorno da mesma parcela/caixa")
		assertNoDeadlock(t, "estorno", revErr)
		if !errors.Is(revErr, finance.ErrReversalNotLatest) {
			t.Fatalf("estorno após nova baixa deveria ser ErrReversalNotLatest, foi %v", revErr)
		}

		var payments, reversals int
		var installmentStatus, titleStatus string
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND installment_id=$2`,
			tenantID, fx.installment.ID).Scan(&payments); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal WHERE tenant_id=$1 AND installment_id=$2`,
			tenantID, fx.installment.ID).Scan(&reversals); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT status FROM finance.installment WHERE tenant_id=$1 AND id=$2`,
			tenantID, fx.installment.ID).Scan(&installmentStatus); err != nil {
			t.Fatal(err)
		}
		if err := adminPool.QueryRow(baseCtx, `SELECT status FROM finance.title WHERE tenant_id=$1 AND id=$2`,
			tenantID, fx.titleID).Scan(&titleStatus); err != nil {
			t.Fatal(err)
		}
		balance, err := repository.GetTitleBalance(fx.ctx, fx.titleID)
		if err != nil {
			t.Fatal(err)
		}
		if payments != 2 || reversals != 0 || installmentStatus != "partially_paid" || titleStatus != "partially_paid" ||
			balance.PaidCents != 100000 || balance.BalanceCents != 50000 {
			t.Fatalf("estado persistido inesperado: payments=%d reversals=%d installment=%s title=%s paid=%d balance=%d",
				payments, reversals, installmentStatus, titleStatus, balance.PaidCents, balance.BalanceCents)
		}
	})
}

// --- r3 bloqueante 2: status do título após estornos concorrentes em parcelas distintas ---

func TestReversePayment_R3_StatusTituloEstornosConcorrentes(t *testing.T) {
	baseCtx, repository, adminPool, tenantID := qa284Fixture(t)
	ctx := testFinanceScope(db.WithTenant(baseCtx, tenantID))
	var wg sync.WaitGroup
	cleanupWaitGoroutines(t, &wg)

	title, err := repository.CreateTitle(ctx, finance.Title{Direction: "receivable", AmountCents: 100000,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment1, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 50000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	installment2, err := repository.CreateInstallment(ctx, finance.Installment{TitleID: title.ID, Number: 2,
		AmountCents: 50000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	payment1, _, err := repository.SettleInstallment(ctx, "r3-title-settle-1", installment1.ID, 50000,
		time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	payment2, _, err := repository.SettleInstallment(ctx, "r3-title-settle-2", installment2.ID, 50000,
		time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC), "pix", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}

	lockTx, blockerPID := beginBlockerTx(t, baseCtx, adminPool)
	if _, err := lockTx.Exec(baseCtx, `SELECT 1 FROM finance.title WHERE tenant_id=$1 AND id=$2 FOR UPDATE`,
		tenantID, title.ID); err != nil {
		t.Fatal(err)
	}
	errCh := make(chan error, 2)
	for i, paymentID := range []uuid.UUID{payment1.ID, payment2.ID} {
		wg.Add(1)
		go func(idx int, payID uuid.UUID) {
			defer wg.Done()
			_, revErr := repository.ReversePayment(ctx, fmt.Sprintf("r3-title-rev-%d", idx), payID, uuid.New(), "duplicidade", "")
			errCh <- revErr
		}(i+1, paymentID)
	}
	waitForLockWaitersBlockedBy(t, baseCtx, adminPool, blockerPID, "%finance.title%", 2)
	if err := lockTx.Rollback(baseCtx); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		revErr := waitResult(t, errCh, "estorno concorrente em parcela distinta")
		assertNoDeadlock(t, "estorno concorrente no mesmo título", revErr)
		if revErr != nil {
			t.Fatalf("estorno concorrente deveria comitar: %v", revErr)
		}
	}

	var reversals, openInstallments, totalInstallments int
	var titleStatus string
	if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FROM finance.payment_reversal r
		JOIN finance.installment i ON i.tenant_id=r.tenant_id AND i.id=r.installment_id
		WHERE r.tenant_id=$1 AND i.title_id=$2`, tenantID, title.ID).Scan(&reversals); err != nil {
		t.Fatal(err)
	}
	if err := adminPool.QueryRow(baseCtx, `SELECT count(*) FILTER (WHERE status='open'), count(*)
		FROM finance.installment WHERE tenant_id=$1 AND title_id=$2`, tenantID, title.ID).Scan(&openInstallments, &totalInstallments); err != nil {
		t.Fatal(err)
	}
	if err := adminPool.QueryRow(baseCtx, `SELECT status FROM finance.title WHERE tenant_id=$1 AND id=$2`,
		tenantID, title.ID).Scan(&titleStatus); err != nil {
		t.Fatal(err)
	}
	balance, err := repository.GetTitleBalance(ctx, title.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reversals != 2 || openInstallments != 2 || totalInstallments != 2 || titleStatus != "open" ||
		balance.PaidCents != 0 || balance.BalanceCents != 100000 {
		t.Fatalf("estado persistido inesperado: reversals=%d open=%d/%d title=%s paid=%d balance=%d",
			reversals, openInstallments, totalInstallments, titleStatus, balance.PaidCents, balance.BalanceCents)
	}
}
