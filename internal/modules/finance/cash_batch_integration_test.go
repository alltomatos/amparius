package finance_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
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

// TestCashBatch_CAIXA02 exercita pontos de caixa, lote de conferência,
// contagem cega, tolerância e importação contra PostgreSQL real, com o papel
// amparius_app sem BYPASSRLS (AC-21..AC-26, AC-33 e AC-34 do ADR 0058 §13).
func TestCashBatch_CAIXA02(t *testing.T) {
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
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status)
			VALUES ($1,$2,$3,$4,$5)`, id, "CAIXA02 "+id.String(), "doc-"+id.String(), "economic_group", "active"); err != nil {
			t.Fatal(err)
		}
	}
	var companyA, companyB uuid.UUID
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenantA, "cnpj-caixa02-a-"+tenantA.String(), "CAIXA02 A", "funeral", "active").Scan(&companyA); err != nil {
		t.Fatal(err)
	}
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenantB, "cnpj-caixa02-b-"+tenantB.String(), "CAIXA02 B", "funeral", "active").Scan(&companyB); err != nil {
		t.Fatal(err)
	}
	var companyA2 uuid.UUID
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenantA, "cnpj-caixa02-a2-"+tenantA.String(), "CAIXA02 A2", "funeral", "active").Scan(&companyA2); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr != nil {
			t.Error(cleanupErr)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		triggers := []string{
			"finance.cash_batch_item", "finance.cash_batch_method", "finance.cash_batch",
			"finance.cash_session_count", "finance.cash_point", "finance.cash_movement", "finance.payment",
			"finance.cash_session", "finance.approval_decision", "finance.approval",
			"outbox.event", "audit.log",
		}
		for _, table := range triggers {
			if _, err := tx.Exec(cleanupCtx, "ALTER TABLE "+table+" DISABLE TRIGGER USER"); err != nil {
				t.Logf("disable trigger %s: %v", table, err)
			}
		}
		ids := []uuid.UUID{tenantA, tenantB}
		for _, statement := range []string{
			"DELETE FROM finance.cash_batch_item WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch_method WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_session_count WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_movement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_session WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_tolerance WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_point WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.approval_decision WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.approval WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
		} {
			if _, err := tx.Exec(cleanupCtx, statement, ids); err != nil {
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

	ctxA := testFinanceScope(db.WithCompany(db.WithTenant(ctx, tenantA), companyA))
	ctxA2 := testFinanceScope(db.WithCompany(db.WithTenant(ctx, tenantA), companyA2))
	ctxB := testFinanceScope(db.WithCompany(db.WithTenant(ctx, tenantB), companyB))

	// AC-21: ponto por CNPJ com código único e troca de ponto fechando a
	// sessão anterior; continua uma sessão aberta por usuário.
	pointA1, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
		CompanyID: companyA, Code: "loja-01", Name: "Loja 01", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto: %v", err)
	}
	if _, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
		CompanyID: companyA, Code: "loja-01", Name: "Duplicado", Status: "active"}); !errors.Is(err, finance.ErrCashPointCodeConflict) {
		t.Fatalf("código duplicado deveria conflitar, veio %v", err)
	}
	pointA2, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
		CompanyID: companyA, Code: "recepcao", Name: "Recepção", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto recepção: %v", err)
	}
	if _, err := repository.CreateCashPoint(ctxB, finance.CashPoint{
		CompanyID: companyB, Code: "loja-01", Name: "Loja B", Status: "active"}); err != nil {
		t.Fatalf("mesmo código em outro tenant/empresa deve ser aceito: %v", err)
	}
	pointsA, err := repository.ListCashPoints(ctxA)
	if err != nil {
		t.Fatal(err)
	}
	for _, point := range pointsA {
		if point.CompanyID == companyB {
			t.Fatal("listagem do tenant A vazou ponto do tenant B")
		}
	}

	// Sessões fechadas com diferença são a base das divergências do lote. Esta
	// tolerância de sessão ampla permite criá-las; ela é expirada antes do
	// bloco AC-17, que exige tolerância zero para cobrir o 409 de fechamento.
	if _, err := adminPool.Exec(ctx, `INSERT INTO finance.cash_tolerance (tenant_id, scope, amount, valid_from)
		VALUES ($1,'session',100000.00,'2020-01-01')`, tenantA); err != nil {
		t.Fatal(err)
	}

	u1 := uuid.New()
	first, err := repository.OpenCashSession(ctxA, "open-u1-1", finance.CashSession{
		UserID: u1, OpeningAmountCents: 10000, PointID: pointA1.ID})
	if err != nil {
		t.Fatalf("abrir sessão: %v", err)
	}
	if first.PointID != pointA1.ID {
		t.Fatal("sessão deveria registrar o ponto")
	}
	if _, err := repository.OpenCashSession(ctxA, "open-u1-2", finance.CashSession{
		UserID: u1, OpeningAmountCents: 10000, PointID: pointA1.ID}); !errors.Is(err, finance.ErrCashSessionAlreadyOpen) {
		t.Fatalf("duas sessões no mesmo ponto deveriam conflitar, veio %v", err)
	}
	switchRepository, err := finance.NewRepository(database, finance.WithOutboxEvents(outboxRepository), finance.WithCashToleranceGranularEnabled(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO finance.cash_tolerance(tenant_id,company_id,point_id,scope,amount,valid_from)
		VALUES ($1,$2,$3,'session',0,'2020-01-01'), ($1,$2,$4,'session',2,'2020-01-01')`, tenantA, companyA, pointA1.ID, pointA2.ID); err != nil {
		t.Fatal(err)
	}
	second, err := switchRepository.OpenCashSession(ctxA, "open-u1-3", finance.CashSession{
		UserID: u1, OpeningAmountCents: 5000, PointID: pointA2.ID})
	if err != nil {
		t.Fatalf("trocar de ponto deveria abrir nova sessão: %v", err)
	}
	previous, err := repository.GetCashSessionByID(ctxA, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if previous.Status != "closed" || previous.DifferenceAmountCents == nil || *previous.DifferenceAmountCents != 0 {
		t.Fatalf("sessão anterior deveria fechar sem diferença: %+v", previous)
	}
	if previous.ToleranceAppliedCents == nil || *previous.ToleranceAppliedCents != 0 ||
		previous.ToleranceAppliedLevel == nil || *previous.ToleranceAppliedLevel != "point" {
		t.Fatalf("point switch should preserve the old point's explicit zero tolerance: %+v", previous)
	}
	openSessions, _, err := repository.ListCashSessionPage(ctxA, finance.CashSessionFilter{Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	openForU1 := 0
	for _, session := range openSessions {
		if session.UserID == u1 {
			openForU1++
		}
	}
	if openForU1 != 1 || openSessions[0].ID != second.ID {
		t.Fatalf("uma sessão aberta por usuário esperada, veio %d", openForU1)
	}

	// Helpers: sessão fechada com esperado/contado controlados.
	openClosed := func(user uuid.UUID, key string, pointID uuid.UUID, opening, movement int64, counted int64) finance.CashSession {
		t.Helper()
		session, err := repository.OpenCashSession(ctxA, key, finance.CashSession{
			UserID: user, OpeningAmountCents: opening, PointID: pointID})
		if err != nil {
			t.Fatalf("abrir sessão %s: %v", key, err)
		}
		if movement > 0 {
			if _, err := repository.RecordCashMovement(ctxA, key+"-mov", finance.CashMovement{
				SessionID: session.ID, Kind: "in", AmountCents: movement, Reason: "suprimento", ActorUserID: user}); err != nil {
				t.Fatalf("movimento: %v", err)
			}
		}
		closed, _, err := repository.CloseCashSession(ctxA, session.ID, key+"-close", finance.CashClosure{
			CountedCents: counted, UserID: user})
		if err != nil {
			t.Fatalf("fechar sessão %s: %v", key, err)
		}
		return closed
	}

	closedSession := openClosed(uuid.New(), "s-closed", pointA1.ID, 10000, 2000, 12000)

	// AC-09/ADR §9: o fechamento publica finance.cash_session.closed v1 na
	// outbox, na mesma transação, com UUIDs/centavos e sem PII.
	var closedEventType, closedEventKey string
	var closedPayload []byte
	if err := adminPool.QueryRow(ctx, `SELECT event_type, idempotency_key, payload::text
		FROM outbox.event WHERE tenant_id=$1 AND aggregate_id=$2 AND event_type='finance.cash_session.closed'`,
		tenantA, closedSession.ID).Scan(&closedEventType, &closedEventKey, &closedPayload); err != nil {
		t.Fatalf("evento finance.cash_session.closed ausente: %v", err)
	}
	if want := "finance.cash_session.closed:" + closedSession.ID.String(); closedEventKey != want {
		t.Fatalf("chave do evento = %q, esperado %q", closedEventKey, want)
	}
	var closedEvent map[string]any
	if err := json.Unmarshal(closedPayload, &closedEvent); err != nil {
		t.Fatalf("payload do evento inválido: %v (%s)", err, closedPayload)
	}
	for _, field := range []string{"session_id", "point_id", "expected_cents", "counted_cents", "difference_cents", "requires_approval"} {
		if _, ok := closedEvent[field]; !ok {
			t.Fatalf("payload do evento sem %s: %s", field, closedPayload)
		}
	}
	if closedEvent["expected_cents"] != float64(12000) || closedEvent["counted_cents"] != float64(12000) || closedEvent["difference_cents"] != float64(0) {
		t.Fatalf("payload do evento com totais divergentes: %s", closedPayload)
	}

	// AC-22: lote só aceita sessão fechada, do mesmo tenant e da empresa do
	// ponto; sessão em outro lote ativo (ou de outra empresa) é recusada.
	if _, err := repository.CreateCashBatch(ctxA, "batch-open", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{second.ID}}); !errors.Is(err, finance.ErrCashBatchSessionIneligible) {
		t.Fatalf("sessão aberta deveria ser inelegível, veio %v", err)
	}
	batch1, err := repository.CreateCashBatch(ctxA, "batch-1", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{closedSession.ID}})
	if err != nil {
		t.Fatalf("criar lote: %v", err)
	}
	if _, err := repository.CreateCashBatch(ctxA, "batch-duplicate", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{closedSession.ID}}); !errors.Is(err, finance.ErrCashBatchSessionIneligible) {
		t.Fatalf("sessão já em lote ativo deveria ser recusada, veio %v", err)
	}
	if _, err := repository.CreateCashBatch(ctxA2, "batch-other-company", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{closedSession.ID}}); !errors.Is(err, finance.ErrCashBatchSessionIneligible) {
		t.Fatalf("empresa diferente deveria ser recusada, veio %v", err)
	}
	if _, err := repository.GetCashBatch(ctxB, batch1.ID); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("RLS deveria esconder lote de outro tenant, veio %v", err)
	}

	// AC-23: antes da contagem, nenhuma forma tem contado/diferença.
	loaded, err := repository.GetCashBatch(ctxA, batch1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Methods) == 0 || loaded.Methods[0].CountedCents != nil {
		t.Fatalf("contagem cega: nenhum método deveria estar contado: %+v", loaded.Methods)
	}

	// AC-33: totais do lote calculados no servidor; contagem igual fecha sem
	// aprovação.
	counted, err := repository.CountCashBatch(ctxA, batch1.ID, loaded.Version,
		[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 12000}}, nil)
	if err != nil {
		t.Fatalf("contar lote: %v", err)
	}
	if counted.ExpectedCents == nil || *counted.ExpectedCents != 12000 || counted.CountedCents == nil || *counted.CountedCents != 12000 {
		t.Fatalf("totais do lote incorretos: %+v", counted)
	}
	closedBatch, _, err := repository.CloseCashBatch(ctxA, batch1.ID, counted.Version, uuid.New())
	if err != nil {
		t.Fatalf("fechar lote sem diferença: %v", err)
	}
	if closedBatch.Status != "closed" || closedBatch.DifferenceCents == nil || *closedBatch.DifferenceCents != 0 {
		t.Fatalf("lote deveria fechar: %+v", closedBatch)
	}

	// AC-24 (fail-closed): sem tolerância de lote vigente, qualquer diferença
	// exige aprovação; a contagem da tesouraria não explicada pelos itens
	// exige justificativa por método.
	diffSession := openClosed(uuid.New(), "s-diff", pointA1.ID, 5000, 0, 5100)
	diffBatch, err := repository.CreateCashBatch(ctxA, "batch-diff", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{diffSession.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.CountCashBatch(ctxA, diffBatch.ID, diffBatch.Version,
		[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 5100}}, nil); err != nil {
		t.Fatal(err)
	}
	loadedDiff, err := repository.GetCashBatch(ctxA, diffBatch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repository.CloseCashBatch(ctxA, diffBatch.ID, loadedDiff.Version, uuid.New()); !errors.Is(err, finance.ErrCashBatchJustificationRequired) {
		t.Fatalf("diferença sem justificativa deveria falhar, veio %v", err)
	}
	countedDiff, err := repository.CountCashBatch(ctxA, diffBatch.ID, loadedDiff.Version,
		[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 5100, Justification: "sobra de troco"}},
		[]finance.CashBatchItemJustification{{SessionID: diffSession.ID, Justification: "sobra de troco"}})
	if err != nil {
		t.Fatal(err)
	}
	pending, approval, err := repository.CloseCashBatch(ctxA, diffBatch.ID, countedDiff.Version, uuid.New())
	if !errors.Is(err, finance.ErrCashToleranceExceeded) {
		t.Fatalf("sem tolerância deveria exigir aprovação, veio %v", err)
	}
	if pending.Status != "pending_approval" || approval.ExpectedAmountCents == nil || *approval.ExpectedAmountCents != 5000 ||
		approval.CountedAmountCents == nil || *approval.CountedAmountCents != 5100 ||
		approval.DifferenceAmountCents == nil || *approval.DifferenceAmountCents != 100 {
		t.Fatalf("snapshot da aprovação incorreto: %+v / %+v", pending, approval)
	}
	requesterID, deciderID := uuid.New(), uuid.New()
	if _, err := adminPool.Exec(ctx, `INSERT INTO finance.cash_tolerance(tenant_id, scope, amount, valid_from)
		VALUES ($1,'batch',5,'2020-01-01')`, tenantA); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repository.DecideApproval(ctxA, approval.ID, approval.RequestedBy, companyA, "approved", ""); err == nil {
		t.Fatal("segregação: requisitante não decide a própria aprovação")
	}
	if _, _, err := repository.DecideApproval(ctxA, approval.ID, deciderID, companyA, "approved", ""); err != nil {
		t.Fatalf("aprovação por outro usuário: %v", err)
	}
	approvedBatch, err := repository.GetCashBatch(ctxA, diffBatch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if approvedBatch.Status != "closed" || approvedBatch.ToleranceAppliedCents == nil || *approvedBatch.ToleranceAppliedCents != 0 ||
		approvedBatch.ToleranceAppliedLevel == nil || *approvedBatch.ToleranceAppliedLevel != "none" {
		t.Fatalf("aprovação deveria fechar o lote: %+v", approvedBatch)
	}
	if _, err := adminPool.Exec(ctx, `DELETE FROM finance.cash_tolerance WHERE tenant_id=$1 AND scope='batch'`, tenantA); err != nil {
		t.Fatal(err)
	}
	_ = requesterID

	// AC-34: rejeição volta a draft, limpa aprovação, libera itens e
	// preserva o histórico; a sessão pode entrar em outro lote.
	rejectSession := openClosed(uuid.New(), "s-reject", pointA1.ID, 7000, 0, 6800)
	rejectBatch, err := repository.CreateCashBatch(ctxA, "batch-reject", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{rejectSession.ID}})
	if err != nil {
		t.Fatal(err)
	}
	countedReject, err := repository.CountCashBatch(ctxA, rejectBatch.ID, rejectBatch.Version,
		[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 6800, Justification: "falta"}},
		[]finance.CashBatchItemJustification{{SessionID: rejectSession.ID, Justification: "falta"}})
	if err != nil {
		t.Fatal(err)
	}
	_, rejectApproval, err := repository.CloseCashBatch(ctxA, rejectBatch.ID, countedReject.Version, uuid.New())
	if !errors.Is(err, finance.ErrCashToleranceExceeded) {
		t.Fatalf("diferença deveria exigir aprovação: %v", err)
	}
	if _, _, err := repository.DecideApproval(ctxA, rejectApproval.ID, deciderID, companyA, "rejected", "contagem errada"); err != nil {
		t.Fatalf("rejeitar lote: %v", err)
	}
	rejected, err := repository.GetCashBatch(ctxA, rejectBatch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rejected.Status != "draft" || rejected.ApprovalID != uuid.Nil || rejected.RequiresApproval {
		t.Fatalf("rejeição deveria voltar a draft e limpar aprovação: %+v", rejected)
	}
	released := true
	for _, item := range rejected.Items {
		if item.ReleasedAt == nil {
			released = false
		}
	}
	if !released || len(rejected.Items) == 0 {
		t.Fatal("rejeição deveria liberar todos os itens sem apagá-los")
	}
	if _, err := repository.CreateCashBatch(ctxA, "batch-after-reject", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{rejectSession.ID}}); err != nil {
		t.Fatalf("sessão liberada deveria entrar em outro lote: %v", err)
	}

	// Tolerância vigente de lote (R$ 5,00): diferença de R$ 1,00 fecha direto.
	if _, err := adminPool.Exec(ctx, `INSERT INTO finance.cash_tolerance (tenant_id, scope, amount, valid_from)
		VALUES ($1,'batch',5.00,'2020-01-01')`, tenantA); err != nil {
		t.Fatal(err)
	}
	toleranceSession := openClosed(uuid.New(), "s-tol", pointA1.ID, 3000, 0, 3100)
	toleranceBatch, err := repository.CreateCashBatch(ctxA, "batch-tolerance", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{toleranceSession.ID}})
	if err != nil {
		t.Fatal(err)
	}
	countedTolerance, err := repository.CountCashBatch(ctxA, toleranceBatch.ID, toleranceBatch.Version,
		[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 3100, Justification: "troco"}},
		[]finance.CashBatchItemJustification{{SessionID: toleranceSession.ID, Justification: "troco"}})
	if err != nil {
		t.Fatal(err)
	}
	if result, _, err := repository.CloseCashBatch(ctxA, toleranceBatch.ID, countedTolerance.Version, uuid.New()); err != nil || result.Status != "closed" || result.ToleranceAppliedCents == nil || *result.ToleranceAppliedCents != 500 ||
		result.ToleranceAppliedLevel == nil || *result.ToleranceAppliedLevel != "tenant" {
		t.Fatalf("dentro da tolerância deveria fechar direto: %v / %+v", err, result)
	}

	// B1 (AC-24/AC-33, invariante 10): forma contada na sessão sem
	// baixa/esperado entra no lote com expected_amount=0 e não pode sumir dos
	// totais. cash=0 e card=1000, sem baixa em cartão: o lote tem de ir a
	// pending_approval com diferença +1000, nunca fechar com zero.
	cardUser := uuid.New()
	cardSession, err := repository.OpenCashSession(ctxA, "s-card-only", finance.CashSession{
		UserID: cardUser, OpeningAmountCents: 0, PointID: pointA1.ID})
	if err != nil {
		t.Fatal(err)
	}
	cardClosed, _, err := repository.CloseCashSession(ctxA, cardSession.ID, "s-card-only-close", finance.CashClosure{
		CountedCents: 0, UserID: cardUser, Counts: map[string]int64{"card": 1000}})
	if err != nil {
		t.Fatalf("fechar sessão cash=0/card=1000: %v", err)
	}
	if cardClosed.DifferenceAmountCents == nil || *cardClosed.DifferenceAmountCents != 0 {
		t.Fatalf("diferença da sessão deveria ser zero (só dinheiro): %+v", cardClosed)
	}
	cardBatch, err := repository.CreateCashBatch(ctxA, "batch-card-only", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{cardClosed.ID}})
	if err != nil {
		t.Fatal(err)
	}
	cardMethodFound := false
	for _, method := range cardBatch.Methods {
		if method.Method == "card" {
			cardMethodFound = true
			if method.ExpectedCents != 0 {
				t.Fatalf("cartão sem esperado deveria entrar com expected 0: %+v", method)
			}
		}
	}
	if !cardMethodFound {
		t.Fatalf("forma card contada na sessão deveria existir no lote para a tesouraria contar: %+v", cardBatch.Methods)
	}
	cardCounted, err := repository.CountCashBatch(ctxA, cardBatch.ID, cardBatch.Version,
		[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 0}, {Method: "card", CountedCents: 1000}},
		[]finance.CashBatchItemJustification{{SessionID: cardClosed.ID, Justification: "cartão sem baixa"}})
	if err != nil {
		t.Fatalf("contar cash e card no lote: %v", err)
	}
	if cardCounted.ExpectedCents == nil || *cardCounted.ExpectedCents != 0 ||
		cardCounted.CountedCents == nil || *cardCounted.CountedCents != 1000 ||
		cardCounted.DifferenceCents == nil || *cardCounted.DifferenceCents != 1000 {
		t.Fatalf("totais do lote perderam o cartão conferido: %+v", cardCounted)
	}
	cardPending, cardApproval, err := repository.CloseCashBatch(ctxA, cardBatch.ID, cardCounted.Version, uuid.New())
	if !errors.Is(err, finance.ErrCashToleranceExceeded) {
		t.Fatalf("diferença +1000 deveria exigir aprovação, veio %v / %+v", err, cardPending)
	}
	if cardPending.Status != "pending_approval" || cardPending.DifferenceCents == nil || *cardPending.DifferenceCents != 1000 ||
		cardApproval.DifferenceAmountCents == nil || *cardApproval.DifferenceAmountCents != 1000 {
		t.Fatalf("lote deveria ficar pending_approval com diferença +1000: %+v / %+v", cardPending, cardApproval)
	}

	// B2 (AC-23/ADR §8): contagem cega por método no HTTP real. Sessão com
	// cash=5000 e pix=3000; contar só cash não pode revelar o esperado de pix
	// nem os totais do cabeçalho.
	blindUser := uuid.New()
	blindSession, err := repository.OpenCashSession(ctxA, "s-blind", finance.CashSession{
		UserID: blindUser, OpeningAmountCents: 5000, PointID: pointA1.ID})
	if err != nil {
		t.Fatal(err)
	}
	blindClosed, _, err := repository.CloseCashSession(ctxA, blindSession.ID, "s-blind-close", finance.CashClosure{
		CountedCents: 5000, UserID: blindUser, Counts: map[string]int64{"pix": 3000}})
	if err != nil {
		t.Fatalf("fechar sessão cash=5000/pix=3000: %v", err)
	}
	blindBatch, err := repository.CreateCashBatch(ctxA, "batch-blind", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{blindClosed.ID}})
	if err != nil {
		t.Fatal(err)
	}
	blindHandler := cashTestHandler(repository, cashTestGate{
		"Bearer blind": {Subject: "blind", TenantID: tenantA, UserID: uuid.New(), CompanyID: companyA, MFAAuthenticated: true},
	})
	blindPath := "/v1/finance/cash-batches/" + blindBatch.ID.String()
	type blindMethodView struct {
		Method     string `json:"method"`
		Status     string `json:"status"`
		Expected   *int64 `json:"expected_amount_cents"`
		Counted    *int64 `json:"counted_amount_cents"`
		Difference *int64 `json:"difference_amount_cents"`
	}
	type blindBatchView struct {
		Version    int               `json:"version"`
		Expected   *int64            `json:"expected_amount_cents"`
		Counted    *int64            `json:"counted_amount_cents"`
		Difference *int64            `json:"difference_amount_cents"`
		Methods    []blindMethodView `json:"methods"`
	}
	blindGET := func() blindBatchView {
		t.Helper()
		res := cashHTTPRequest(context.Background(), blindHandler, http.MethodGet, blindPath, "blind", "", "")
		assertCashHTTP(t, res, http.StatusOK, "")
		var view blindBatchView
		if err := json.Unmarshal(res.Body.Bytes(), &view); err != nil {
			t.Fatalf("resposta do lote inválida: %v (%s)", err, res.Body)
		}
		return view
	}
	methodByCode := func(view blindBatchView, code string) blindMethodView {
		t.Helper()
		for _, method := range view.Methods {
			if method.Method == code {
				return method
			}
		}
		t.Fatalf("método %s ausente da resposta: %+v", code, view.Methods)
		return blindMethodView{}
	}
	countHTTP := func(version int, body string) blindBatchView {
		t.Helper()
		res := cashHTTPRequest(context.Background(), blindHandler, http.MethodPost, blindPath+"/count", "blind", "",
			fmt.Sprintf(`{"expected_version":%d,%s`, version, body))
		assertCashHTTP(t, res, http.StatusOK, "")
		var view blindBatchView
		if err := json.Unmarshal(res.Body.Bytes(), &view); err != nil {
			t.Fatalf("resposta da contagem inválida: %v (%s)", err, res.Body)
		}
		return view
	}

	before := blindGET()
	if before.Expected != nil || before.Counted != nil || before.Difference != nil {
		t.Fatalf("sem contagem o cabeçalho não pode trazer totais: %+v", before)
	}
	if cashMethod := methodByCode(before, "cash"); cashMethod.Expected != nil {
		t.Fatalf("sem contagem nem cash pode trazer esperado: %+v", cashMethod)
	}

	afterCash := countHTTP(blindBatch.Version, `"methods":[{"method":"cash","counted_amount_cents":5000}]}`)
	if afterCash.Expected != nil || afterCash.Counted != nil || afterCash.Difference != nil {
		t.Fatalf("com só cash contado o cabeçalho não pode revelar totais: %+v", afterCash)
	}
	if cashMethod := methodByCode(afterCash, "cash"); cashMethod.Expected == nil || *cashMethod.Expected != 5000 {
		t.Fatalf("cash contado deveria revelar o esperado 5000: %+v", cashMethod)
	}
	if pixMethod := methodByCode(afterCash, "pix"); pixMethod.Expected != nil || pixMethod.Counted != nil || pixMethod.Difference != nil || pixMethod.Status != "counting" {
		t.Fatalf("pix ainda não contado não pode revelar esperado/contado/diferença: %+v", pixMethod)
	}

	afterPix := countHTTP(afterCash.Version, `"methods":[{"method":"pix","counted_amount_cents":3000}]}`)
	if afterPix.Expected == nil || *afterPix.Expected != 5000 ||
		afterPix.Counted == nil || *afterPix.Counted != 8000 ||
		afterPix.Difference == nil || *afterPix.Difference != 3000 {
		t.Fatalf("com todas as formas contadas o cabeçalho deveria revelar 5000/8000/3000: %+v", afterPix)
	}
	if pixMethod := methodByCode(afterPix, "pix"); pixMethod.Expected == nil || *pixMethod.Expected != 0 ||
		pixMethod.Counted == nil || *pixMethod.Counted != 3000 {
		t.Fatalf("pix contado deveria revelar esperado 0 e contado 3000: %+v", pixMethod)
	}

	// B3 (ADR §6.1/§10): o relay sincroniza a sessão closed + requires_approval
	// sem approval_id. O estado precisa ser aceito, mas a sessão fica fora do
	// lote até o pedido cash_close ser aprovado e vinculado pelo caminho de
	// servidor (RequestCashCloseApproval -> DecideApproval), não por SQL cru.
	offlineUser := uuid.New()
	offlineSession, err := repository.OpenCashSession(ctxA, "s-offline", finance.CashSession{
		UserID: offlineUser, OpeningAmountCents: 2000, PointID: pointA1.ID})
	if err != nil {
		t.Fatal(err)
	}
	// Sincronização simulada pela conexão da aplicação (amparius_app sob RLS).
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE finance.cash_session SET
			status='closed', closed_at=statement_timestamp(), closed_by=$3,
			expected_amount=2000, counted_amount=1800, difference_amount=-200,
			requires_approval=true, approval_id=NULL
			WHERE tenant_id=$1 AND id=$2`, tenantA, offlineSession.ID, offlineUser)
		return err
	}); err != nil {
		t.Fatalf("estado offline closed+requires_approval sem approval_id deveria ser aceito (B3): %v", err)
	}
	if _, err := repository.CreateCashBatch(ctxA, "batch-offline", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{offlineSession.ID}}); !errors.Is(err, finance.ErrCashBatchSessionIneligible) {
		t.Fatalf("sessão com aprovação de fechamento pendente deveria ficar fora do lote, veio %v", err)
	}
	offlineRequester, offlineDecider := uuid.New(), uuid.New()
	offlineApprovalID := seedLegacyCashCloseApproval(t, adminPool, tenantA, companyA, offlineSession.ID, offlineRequester, "offline-close-"+offlineSession.ID.String())
	// ADR 0068 D5.1: autoria indeterminada no fluxo offline/relay é sempre
	// bloqueada nesta fatia, antes do INSERT da decisão — a sessão
	// sincronizada 'closed' nunca está no estado 'open'/vinculado que a
	// guarda exige, então a decisão não é aceita de ninguém.
	if _, _, err := repository.DecideApproval(ctxA, offlineApprovalID, offlineDecider, companyA, "approved", ""); !errors.Is(err, finance.ErrCashCloseAuthorIndeterminate) {
		t.Fatalf("decisão offline deveria ser ErrCashCloseAuthorIndeterminate, veio %v", err)
	}
	linked, err := repository.GetCashSessionByID(ctxA, offlineSession.ID)
	if err != nil {
		t.Fatal(err)
	}
	if linked.ApprovalID != uuid.Nil {
		t.Fatalf("decisão bloqueada não deveria vincular approval_id à sessão: %+v", linked)
	}
	if _, err := repository.CreateCashBatch(ctxA, "batch-offline-blocked", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{offlineSession.ID}}); !errors.Is(err, finance.ErrCashBatchSessionIneligible) {
		t.Fatalf("sessão sem decisão aceita deveria continuar fora do lote, veio %v", err)
	}

	// AC-25/AC-26: importação cria no máximo um movimento 'in' com o dinheiro
	// conferido, é idempotente, valida o destino e torna o lote imutável.
	destination, err := repository.OpenCashSession(ctxA, "dest-open", finance.CashSession{
		UserID: uuid.New(), OpeningAmountCents: 0, PointID: pointA2.ID})
	if err != nil {
		t.Fatal(err)
	}
	imported, err := repository.ImportCashBatch(ctxA, batch1.ID, destination.ID, uuid.New())
	if err != nil {
		t.Fatalf("importar lote: %v", err)
	}
	if imported.Status != "imported" {
		t.Fatalf("lote deveria estar importado: %+v", imported)
	}
	reconciliation, err := repository.GetCashReconciliation(ctxA, destination.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reconciliation.MovementInCents != 12000 {
		t.Fatalf("movimento de importação esperado 12000, veio %d", reconciliation.MovementInCents)
	}
	if _, err := repository.ImportCashBatch(ctxA, batch1.ID, destination.ID, uuid.New()); err != nil {
		t.Fatalf("reimportar deveria ser idempotente: %v", err)
	}
	var movements int
	if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.cash_movement
		WHERE tenant_id=$1 AND idempotency_key=$2`, tenantA, "cash-batch-import:"+batch1.ID.String()).Scan(&movements); err != nil {
		t.Fatal(err)
	}
	if movements != 1 {
		t.Fatalf("importação deveria criar exatamente um movimento, veio %d", movements)
	}
	if _, err := repository.AddCashBatchSession(ctxA, batch1.ID, imported.Version, closedSession.ID, uuid.New()); !errors.Is(err, finance.ErrCashBatchInvalidState) {
		t.Fatalf("lote importado não aceita item, veio %v", err)
	}
	if _, err := repository.CancelCashBatch(ctxA, batch1.ID, imported.Version); !errors.Is(err, finance.ErrCashBatchInvalidState) {
		t.Fatalf("lote importado não pode ser cancelado, veio %v", err)
	}
	if _, err := adminPool.Exec(ctx, `UPDATE finance.cash_batch SET status='cancelled' WHERE tenant_id=$1 AND id=$2`, tenantA, batch1.ID); err == nil {
		t.Fatal("gatilho deveria impedir alteração de lote importado")
	}

	// Lote só com PIX (dinheiro zero) não cria movimento.
	electronic := openClosed(uuid.New(), "s-pix", pointA1.ID, 0, 0, 0)
	pixBatch, err := repository.CreateCashBatch(ctxA, "batch-pix", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{electronic.ID}})
	if err != nil {
		t.Fatal(err)
	}
	// Contagem de PIX explicada pela própria sessão (sem baixa): a diferença
	// fica no item e exige justificativa própria.
	pixCounted, err := repository.CountCashBatch(ctxA, pixBatch.ID, pixBatch.Version,
		[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 0}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pixBatch, _, err = repository.CloseCashBatch(ctxA, pixBatch.ID, pixCounted.Version, uuid.New()); err != nil {
		t.Fatalf("lote zerado deveria fechar: %v", err)
	}
	pixDestination, err := repository.OpenCashSession(ctxA, "pix-dest-open", finance.CashSession{
		UserID: uuid.New(), OpeningAmountCents: 0, PointID: pointA2.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ImportCashBatch(ctxA, pixBatch.ID, pixDestination.ID, uuid.New()); err != nil {
		t.Fatalf("importar lote sem dinheiro: %v", err)
	}
	if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.cash_movement
		WHERE tenant_id=$1 AND session_id=$2`, tenantA, pixDestination.ID).Scan(&movements); err != nil {
		t.Fatal(err)
	}
	if movements != 0 {
		t.Fatalf("lote sem dinheiro não deveria criar movimento, veio %d", movements)
	}

	// Destino inválido: sessão conferida ou fechada.
	invalidSession := openClosed(uuid.New(), "s-invalid-dest", pointA1.ID, 100, 0, 100)
	invalidBatch, err := repository.CreateCashBatch(ctxA, "batch-invalid-dest", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{invalidSession.ID}})
	if err != nil {
		t.Fatal(err)
	}
	invalidCounted, err := repository.CountCashBatch(ctxA, invalidBatch.ID, invalidBatch.Version,
		[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 100}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repository.CloseCashBatch(ctxA, invalidBatch.ID, invalidCounted.Version, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.ImportCashBatch(ctxA, invalidBatch.ID, invalidSession.ID, uuid.New()); !errors.Is(err, finance.ErrCashBatchInvalidState) {
		t.Fatalf("destino sendo uma sessão conferida deveria falhar, veio %v", err)
	}
	closedDestination := openClosed(uuid.New(), "closed-dest", pointA1.ID, 0, 0, 0)
	if _, err := repository.ImportCashBatch(ctxA, invalidBatch.ID, closedDestination.ID, uuid.New()); !errors.Is(err, finance.ErrCashBatchInvalidState) {
		t.Fatalf("destino fechado deveria falhar, veio %v", err)
	}

	// AC-26: cancelar é aceito a partir de draft ou closed (nunca de
	// imported) e libera as sessões.
	cancelSession := openClosed(uuid.New(), "s-cancel", pointA1.ID, 900, 0, 900)
	cancelBatch, err := repository.CreateCashBatch(ctxA, "batch-cancel-draft", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{cancelSession.ID}})
	if err != nil {
		t.Fatal(err)
	}
	cancelledBatch, err := repository.CancelCashBatch(ctxA, cancelBatch.ID, cancelBatch.Version)
	if err != nil {
		t.Fatalf("cancelar rascunho: %v", err)
	}
	if cancelledBatch.Status != "cancelled" || cancelledBatch.ExpectedCents != nil || cancelledBatch.DifferenceCents != nil {
		t.Fatalf("cancelamento deveria limpar os totais: %+v", cancelledBatch)
	}
	if len(cancelledBatch.Items) != 1 || cancelledBatch.Items[0].ReleasedAt == nil {
		t.Fatal("cancelamento deveria liberar o item sem apagá-lo")
	}
	if _, err := repository.CancelCashBatch(ctxA, invalidBatch.ID, 3); err != nil {
		t.Fatalf("cancelar lote fechado: %v", err)
	}

	// AC-17 (fechamento de sessão acima da tolerância): 409 com snapshot,
	// aprovação por outro usuário e revalidação do número aprovado. A
	// A tolerância ampla usada para criar as sessões com diferença expira aqui.
	// O corte é no dia civil de America/Sao_Paulo: CURRENT_DATE é o dia UTC e,
	// entre 21:00 e 24:00 BRT, ainda seria o próprio dia local.
	if _, err := adminPool.Exec(ctx, `UPDATE finance.cash_tolerance
		SET valid_to = (now() AT TIME ZONE 'America/Sao_Paulo')::date - 1
		WHERE tenant_id=$1 AND scope='session'`, tenantA); err != nil {
		t.Fatal(err)
	}
	toleranceUser := uuid.New()
	toleranceCash, err := repository.OpenCashSession(ctxA, "s-close-tol", finance.CashSession{
		UserID: toleranceUser, OpeningAmountCents: 10000, PointID: pointA1.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repository.CloseCashSession(ctxA, toleranceCash.ID, "s-close-tol-key", finance.CashClosure{
		CountedCents: 9000, UserID: toleranceUser}); !errors.Is(err, finance.ErrCashToleranceExceeded) {
		t.Fatalf("diferença acima da tolerância deveria exigir aprovação, veio %v", err)
	}
	pendingSession, err := repository.GetCashSessionByID(ctxA, toleranceCash.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pendingSession.Status != "open" || !pendingSession.RequiresApproval || pendingSession.ApprovalID == uuid.Nil {
		t.Fatalf("sessão deveria continuar aberta aguardando aprovação: %+v", pendingSession)
	}
	if _, _, err := repository.CloseCashSession(ctxA, toleranceCash.ID, "s-close-tol-2", finance.CashClosure{
		CountedCents: 9100, UserID: toleranceUser, ApprovalID: pendingSession.ApprovalID}); !errors.Is(err, finance.ErrApprovalNotGranted) {
		t.Fatalf("contagem diferente do snapshot deveria invalidar a aprovação, veio %v", err)
	}
	if _, _, err := repository.DecideApproval(ctxA, pendingSession.ApprovalID, deciderID, companyA, "approved", ""); err != nil {
		t.Fatalf("aprovar fechamento de sessão: %v", err)
	}
	closedWithApproval, _, err := repository.CloseCashSession(ctxA, toleranceCash.ID, "s-close-tol-3", finance.CashClosure{
		CountedCents: 9000, UserID: toleranceUser, ApprovalID: pendingSession.ApprovalID})
	if err != nil {
		t.Fatalf("fechar com aprovação: %v", err)
	}
	if closedWithApproval.Status != "closed" || closedWithApproval.DifferenceAmountCents == nil || *closedWithApproval.DifferenceAmountCents != -1000 {
		t.Fatalf("sessão deveria fechar com a diferença aprovada: %+v", closedWithApproval)
	}
	if _, _, err := repository.CloseCashSession(ctxA, toleranceCash.ID, "s-close-tol-4", finance.CashClosure{
		CountedCents: 9000, UserID: toleranceUser, ApprovalID: pendingSession.ApprovalID}); err == nil {
		t.Fatal("reutilizar a aprovação deveria falhar")
	}
}

var _ = time.Now
