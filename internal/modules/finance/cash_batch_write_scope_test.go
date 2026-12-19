package finance_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCashBatchWriteScopeCompanyMismatchPostgres prova o P1 do parecer da
// #277 (docs/qa/financeiro-277-desenho-parecer-2026-12-19.md): as mutações de
// um lote existente (adicionar/liberar sessão, contagem, fechamento,
// cancelamento e importação, inclusive replay) exigem a empresa ativa igual
// à empresa do lote, não só visibilidade — perfil com escopo global (visível
// em duas empresas) e empresa ativa diferente da empresa do lote deve ser
// recusado em toda mutação, sem alterar lote/sessão/movimento, e o controle
// positivo na empresa autorizada deve prosseguir.
func TestCashBatchWriteScopeCompanyMismatchPostgres(t *testing.T) {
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

	tenant, otherTenant := uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{tenant, otherTenant} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status)
			VALUES ($1,$2,$3,$4,$5)`, id, "CWS277 "+id.String(), "doc-"+id.String(), "economic_group", "active"); err != nil {
			t.Fatal(err)
		}
	}
	var companyA, companyA2, companyOther uuid.UUID
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenant, "cnpj-cws277-a-"+tenant.String(), "CWS277 A", "funeral", "active").Scan(&companyA); err != nil {
		t.Fatal(err)
	}
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenant, "cnpj-cws277-a2-"+tenant.String(), "CWS277 A2", "funeral", "active").Scan(&companyA2); err != nil {
		t.Fatal(err)
	}
	if err := adminPool.QueryRow(ctx, `INSERT INTO identity.company (tenant_id, document, name, kind, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		otherTenant, "cnpj-cws277-other-"+otherTenant.String(), "CWS277 Other", "funeral", "active").Scan(&companyOther); err != nil {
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
		ids := []uuid.UUID{tenant, otherTenant}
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

	// Escopo global (visível nas duas empresas do mesmo tenant e na do outro
	// tenant via RLS) — a lacuna do P1 só aparece quando a visibilidade não é
	// o fator limitante; quem só vê uma empresa já cai no 404 existente.
	ctxA := testFinanceScope(db.WithCompany(db.WithTenant(ctx, tenant), companyA))
	ctxA2 := testFinanceScope(db.WithCompany(db.WithTenant(ctx, tenant), companyA2))
	ctxOther := testFinanceScope(db.WithCompany(db.WithTenant(ctx, otherTenant), companyOther))

	if _, err := adminPool.Exec(ctx, `INSERT INTO finance.cash_tolerance (tenant_id, scope, amount, valid_from)
		VALUES ($1,'session',100000.00,'2020-01-01')`, tenant); err != nil {
		t.Fatal(err)
	}

	pointA, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
		CompanyID: companyA, Code: "cws277-loja", Name: "Loja CWS277", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto: %v", err)
	}
	if _, err := repository.CreateCashPoint(ctxA2, finance.CashPoint{
		CompanyID: companyA2, Code: "cws277-loja", Name: "Loja CWS277 A2", Status: "active"}); err != nil {
		t.Fatalf("criar ponto A2: %v", err)
	}

	openClosed := func(sessionCtx context.Context, key string, pointID uuid.UUID, counted int64) finance.CashSession {
		t.Helper()
		session, err := repository.OpenCashSession(sessionCtx, key, finance.CashSession{
			UserID: uuid.New(), OpeningAmountCents: 10000, PointID: pointID})
		if err != nil {
			t.Fatalf("abrir sessão %s: %v", key, err)
		}
		closed, _, err := repository.CloseCashSession(sessionCtx, session.ID, key+"-close", finance.CashClosure{
			CountedCents: counted, UserID: session.UserID})
		if err != nil {
			t.Fatalf("fechar sessão %s: %v", key, err)
		}
		return closed
	}

	sessionA1 := openClosed(ctxA, "cws277-s1", pointA.ID, 10000)
	sessionA2 := openClosed(ctxA, "cws277-s2", pointA.ID, 10000)
	extraSessionA := openClosed(ctxA, "cws277-s3", pointA.ID, 10000)
	destinationA, err := repository.OpenCashSession(ctxA, "cws277-dest", finance.CashSession{
		UserID: uuid.New(), OpeningAmountCents: 0, PointID: pointA.ID})
	if err != nil {
		t.Fatalf("abrir sessão destino: %v", err)
	}

	batch, err := repository.CreateCashBatch(ctxA, "cws277-batch", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{sessionA1.ID, sessionA2.ID}})
	if err != nil {
		t.Fatalf("criar lote: %v", err)
	}
	if batch.CompanyID != companyA {
		t.Fatalf("lote deveria pertencer à empresa A, veio %s", batch.CompanyID)
	}

	assertMismatch := func(t *testing.T, label string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: deveria recusar com empresa ativa divergente, veio nil", label)
		}
		if !errors.Is(err, finance.ErrFinanceCompanyMismatch) {
			t.Fatalf("%s: deveria recusar com FINANCE_COMPANY_MISMATCH, veio %v", label, err)
		}
	}

	// Empresa ativa A2, mesma tenant, lote visível (escopo global) mas de
	// outra empresa (A): toda mutação deve recusar por FINANCE_COMPANY_MISMATCH.
	assertMismatch(t, "AddCashBatchSession(A2)", func() error {
		_, err := repository.AddCashBatchSession(ctxA2, batch.ID, batch.Version, extraSessionA.ID, uuid.New())
		return err
	}())
	assertMismatch(t, "ReleaseCashBatchSession(A2)", func() error {
		_, err := repository.ReleaseCashBatchSession(ctxA2, batch.ID, batch.Version, sessionA1.ID)
		return err
	}())
	assertMismatch(t, "CountCashBatch(A2)", func() error {
		_, err := repository.CountCashBatch(ctxA2, batch.ID, batch.Version,
			[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 20000}}, nil)
		return err
	}())
	assertMismatch(t, "CloseCashBatch(A2)", func() error {
		_, _, err := repository.CloseCashBatch(ctxA2, batch.ID, batch.Version, uuid.New())
		return err
	}())
	assertMismatch(t, "CancelCashBatch(A2)", func() error {
		_, err := repository.CancelCashBatch(ctxA2, batch.ID, batch.Version)
		return err
	}())
	assertMismatch(t, "ImportCashBatch(A2)", func() error {
		_, err := repository.ImportCashBatch(ctxA2, batch.ID, destinationA.ID, uuid.New())
		return err
	}())

	// Outro tenant: RLS já barra a visibilidade, mantendo o 404 opaco
	// existente (não é o caso que o P1 corrige, é o controle de que a
	// correção não regrediu a barreira de tenant).
	if _, err := repository.AddCashBatchSession(ctxOther, batch.ID, batch.Version, extraSessionA.ID, uuid.New()); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("outro tenant deveria ver 404 opaco, veio %v", err)
	}

	// Nada mudou no lote após as tentativas negadas.
	reread, err := repository.GetCashBatch(ctxA, batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reread.Version != batch.Version || reread.Status != "draft" {
		t.Fatalf("lote não deveria ter sido alterado pelas tentativas negadas: %+v", reread)
	}
	if len(reread.Items) != 2 {
		t.Fatalf("lote deveria continuar com as 2 sessões originais, veio %d", len(reread.Items))
	}

	// Controle positivo: mesma mutação com a empresa ativa correta (A)
	// prossegue normalmente.
	added, err := repository.AddCashBatchSession(ctxA, batch.ID, batch.Version, extraSessionA.ID, uuid.New())
	if err != nil {
		t.Fatalf("empresa ativa correta deveria conseguir adicionar sessão: %v", err)
	}
	if len(added.Items) != 3 {
		t.Fatalf("lote deveria ter 3 sessões após adicionar na empresa correta, veio %d", len(added.Items))
	}

	// #277 P2c: criação com mistura de sessão elegível (empresa A) e sessão de
	// outra empresa (A2) identifica a sessão específica recusada no erro, já
	// que a ambiguidade só existe aqui (várias sessões na mesma chamada).
	pointA2b, err := repository.CreateCashPoint(ctxA2, finance.CashPoint{
		CompanyID: companyA2, Code: "cws277-loja-b", Name: "Loja CWS277 A2b", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto A2b: %v", err)
	}
	sessionA2Foreign := openClosed(ctxA2, "cws277-s2f", pointA2b.ID, 10000)
	sessionA3 := openClosed(ctxA, "cws277-s3b", pointA.ID, 10000)
	_, err = repository.CreateCashBatch(ctxA, "cws277-batch-mixed", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{sessionA3.ID, sessionA2Foreign.ID}})
	if !errors.Is(err, finance.ErrCashBatchSessionIneligible) {
		t.Fatalf("criação com sessão de outra empresa deveria recusar com CASH_BATCH_SESSION_INELIGIBLE, veio %v", err)
	}
	var rejected interface{ SessionID() uuid.UUID }
	if errors.As(err, &rejected) {
		if rejected.SessionID() != sessionA2Foreign.ID {
			t.Fatalf("sessão recusada deveria ser %s, veio %s", sessionA2Foreign.ID, rejected.SessionID())
		}
	} else {
		t.Fatalf("erro deveria identificar a sessão recusada: %v", err)
	}

	// #277 P3: replay de ImportCashBatch (lote já 'imported') com a empresa
	// ativa errada deve recusar por FINANCE_COMPANY_MISMATCH, reexaminando a
	// empresa a cada chamada em vez de aceitar o replay sem checagem.
	sessionA4 := openClosed(ctxA, "cws277-s4", pointA.ID, 10000)
	destinationA2, err := repository.OpenCashSession(ctxA, "cws277-dest2", finance.CashSession{
		UserID: uuid.New(), OpeningAmountCents: 0, PointID: pointA.ID})
	if err != nil {
		t.Fatalf("abrir sessão destino2: %v", err)
	}
	importBatch, err := repository.CreateCashBatch(ctxA, "cws277-batch-import", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{sessionA4.ID}})
	if err != nil {
		t.Fatalf("criar lote para import: %v", err)
	}
	counted, err := repository.CountCashBatch(ctxA, importBatch.ID, importBatch.Version,
		[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 10000}}, nil)
	if err != nil {
		t.Fatalf("contar lote para import: %v", err)
	}
	closedBatch, _, err := repository.CloseCashBatch(ctxA, importBatch.ID, counted.Version, uuid.New())
	if err != nil {
		t.Fatalf("fechar lote para import: %v", err)
	}
	imported, err := repository.ImportCashBatch(ctxA, closedBatch.ID, destinationA2.ID, uuid.New())
	if err != nil {
		t.Fatalf("importar lote: %v", err)
	}
	if imported.Status != "imported" {
		t.Fatalf("lote deveria estar importado, veio %s", imported.Status)
	}
	if _, err := repository.ImportCashBatch(ctxA2, imported.ID, destinationA2.ID, uuid.New()); !errors.Is(err, finance.ErrFinanceCompanyMismatch) {
		t.Fatalf("replay de import com empresa ativa errada deveria recusar com FINANCE_COMPANY_MISMATCH, veio %v", err)
	}
	rereadImported, err := repository.GetCashBatch(ctxA, imported.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rereadImported.Status != "imported" || rereadImported.Version != imported.Version {
		t.Fatalf("lote importado não deveria mudar com o replay negado: %+v", rereadImported)
	}

	// #277 P2b: contagem incremental — segunda chamada sem a forma/justificativa
	// preserva a contagem e a justificativa gravadas na primeira chamada.
	sessionA5 := openClosed(ctxA, "cws277-s5", pointA.ID, 10000)
	incrementalBatch, err := repository.CreateCashBatch(ctxA, "cws277-batch-incremental", finance.CashBatchRequest{
		SessionIDs: []uuid.UUID{sessionA5.ID}})
	if err != nil {
		t.Fatalf("criar lote incremental: %v", err)
	}
	firstCount, err := repository.CountCashBatch(ctxA, incrementalBatch.ID, incrementalBatch.Version,
		[]finance.CashBatchCountInput{{Method: "cash", CountedCents: 10500, Justification: "sobra de caixa"}}, nil)
	if err != nil {
		t.Fatalf("primeira contagem: %v", err)
	}
	var cashMethod finance.CashBatchMethod
	for _, method := range firstCount.Methods {
		if method.Method == "cash" {
			cashMethod = method
		}
	}
	if cashMethod.CountedCents == nil || *cashMethod.CountedCents != 10500 || cashMethod.Justification != "sobra de caixa" {
		t.Fatalf("primeira contagem deveria gravar contado=10500 e justificativa, veio %+v", cashMethod)
	}
	secondCount, err := repository.CountCashBatch(ctxA, incrementalBatch.ID, firstCount.Version, nil, nil)
	if err != nil {
		t.Fatalf("segunda contagem (omissão): %v", err)
	}
	var cashMethodAfter finance.CashBatchMethod
	for _, method := range secondCount.Methods {
		if method.Method == "cash" {
			cashMethodAfter = method
		}
	}
	if cashMethodAfter.CountedCents == nil || *cashMethodAfter.CountedCents != 10500 || cashMethodAfter.Justification != "sobra de caixa" {
		t.Fatalf("omissão na segunda chamada deveria preservar contado e justificativa, veio %+v", cashMethodAfter)
	}

	// #277 (follow-up ao parecer sobre 53acc37): recusa por sessão durante o
	// REPLAY da criação (mesma idempotency key) também identifica a sessão em
	// details.session_id, não só a criação original. A sessão é elegível na
	// criação e passa a ser inelegível (ponto movido para outra empresa)
	// antes do replay — o mesmo caso de "destino gravado deixou de ser
	// compatível" já coberto para o destino, agora para o item do lote.
	pointReplay, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
		CompanyID: companyA, Code: "cws277-loja-replay", Name: "Loja CWS277 Replay", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto replay: %v", err)
	}
	sessionReplay := openClosed(ctxA, "cws277-s-replay", pointReplay.ID, 10000)
	replayRequest := finance.CashBatchRequest{SessionIDs: []uuid.UUID{sessionReplay.ID}}
	if _, err := repository.CreateCashBatch(ctxA, "cws277-batch-replay", replayRequest); err != nil {
		t.Fatalf("criar lote para replay: %v", err)
	}
	if _, err := adminPool.Exec(ctx, `UPDATE finance.cash_point SET company_id=$2 WHERE tenant_id=$1 AND id=$3`,
		tenant, companyA2, pointReplay.ID); err != nil {
		t.Fatalf("mover ponto replay para outra empresa: %v", err)
	}
	_, err = repository.CreateCashBatch(ctxA, "cws277-batch-replay", replayRequest)
	if !errors.Is(err, finance.ErrCashBatchSessionIneligible) {
		t.Fatalf("replay com sessão que deixou de ser elegível deveria recusar com CASH_BATCH_SESSION_INELIGIBLE, veio %v", err)
	}
	var rejectedReplay interface{ SessionID() uuid.UUID }
	if errors.As(err, &rejectedReplay) {
		if rejectedReplay.SessionID() != sessionReplay.ID {
			t.Fatalf("replay deveria identificar a sessão %s, veio %s", sessionReplay.ID, rejectedReplay.SessionID())
		}
	} else {
		t.Fatalf("replay deveria identificar a sessão recusada: %v", err)
	}

	// #277 P2 (follow-up ao parecer sobre 6e47fa3): replay com corpo
	// diferente da mesma chave não pode identificar sessão alguma — o
	// conflito de idempotência tem que vencer antes de qualquer reexame de
	// sessão. Usa uma chave nova com lote e sessões próprias, sem o ponto já
	// movido de empresa acima.
	pointBodyMismatch, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
		CompanyID: companyA, Code: "cws277-loja-bodymismatch", Name: "Loja CWS277 Body Mismatch", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto body-mismatch: %v", err)
	}
	sessionBodyMismatchFirst := openClosed(ctxA, "cws277-s-bm1", pointBodyMismatch.ID, 10000)
	sessionBodyMismatchSecond := openClosed(ctxA, "cws277-s-bm2", pointBodyMismatch.ID, 10000)
	if _, err := repository.CreateCashBatch(ctxA, "cws277-batch-bodymismatch",
		finance.CashBatchRequest{SessionIDs: []uuid.UUID{sessionBodyMismatchFirst.ID}}); err != nil {
		t.Fatalf("criar lote original body-mismatch: %v", err)
	}
	_, err = repository.CreateCashBatch(ctxA, "cws277-batch-bodymismatch",
		finance.CashBatchRequest{SessionIDs: []uuid.UUID{sessionBodyMismatchSecond.ID}})
	if !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("replay com corpo diferente deveria recusar com conflito de idempotência, veio %v", err)
	}
	var rejectedBodyMismatch interface{ SessionID() uuid.UUID }
	if errors.As(err, &rejectedBodyMismatch) {
		t.Fatalf("replay com corpo diferente não pode identificar sessão, veio %s", rejectedBodyMismatch.SessionID())
	}

	// #277 P2: replay da mesma chave/corpo com a empresa ativa diferente da
	// empresa do lote original também não pode identificar sessão — tem que
	// recusar com FINANCE_COMPANY_MISMATCH antes de qualquer reexame.
	pointCompanyMismatch, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
		CompanyID: companyA, Code: "cws277-loja-companymismatch", Name: "Loja CWS277 Company Mismatch", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto company-mismatch: %v", err)
	}
	sessionCompanyMismatch := openClosed(ctxA, "cws277-s-cm", pointCompanyMismatch.ID, 10000)
	companyMismatchRequest := finance.CashBatchRequest{SessionIDs: []uuid.UUID{sessionCompanyMismatch.ID}}
	if _, err := repository.CreateCashBatch(ctxA, "cws277-batch-companymismatch", companyMismatchRequest); err != nil {
		t.Fatalf("criar lote original company-mismatch: %v", err)
	}
	_, err = repository.CreateCashBatch(ctxA2, "cws277-batch-companymismatch", companyMismatchRequest)
	if !errors.Is(err, finance.ErrFinanceCompanyMismatch) {
		t.Fatalf("replay com empresa ativa diferente deveria recusar com FINANCE_COMPANY_MISMATCH, veio %v", err)
	}
	var rejectedCompanyMismatch interface{ SessionID() uuid.UUID }
	if errors.As(err, &rejectedCompanyMismatch) {
		t.Fatalf("replay com empresa ativa diferente não pode identificar sessão, veio %s", rejectedCompanyMismatch.SessionID())
	}

	// #277 P2 (parecer sobre c24d1ea, linha ~239): IDs repetidos no corpo do
	// replay não podem mascarar uma sessão omitida. O lote original tem 3
	// sessões (X, Y, Z); o replay repete X no lugar de Z, mantendo o mesmo
	// tamanho bruto de SessionIDs que o lote gravado tinha — sem a comparação
	// por conjunto isso passava como "mesmo corpo" e podia chegar a
	// identificar sessão. Tem que recusar como corpo diferente, sem
	// session_id.
	pointDuplicate, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
		CompanyID: companyA, Code: "cws277-loja-duplicate", Name: "Loja CWS277 Duplicate", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto duplicate: %v", err)
	}
	sessionDupX := openClosed(ctxA, "cws277-s-dupx", pointDuplicate.ID, 10000)
	sessionDupY := openClosed(ctxA, "cws277-s-dupy", pointDuplicate.ID, 10000)
	sessionDupZ := openClosed(ctxA, "cws277-s-dupz", pointDuplicate.ID, 10000)
	if _, err := repository.CreateCashBatch(ctxA, "cws277-batch-duplicate",
		finance.CashBatchRequest{SessionIDs: []uuid.UUID{sessionDupX.ID, sessionDupY.ID, sessionDupZ.ID}}); err != nil {
		t.Fatalf("criar lote original duplicate: %v", err)
	}
	_, err = repository.CreateCashBatch(ctxA, "cws277-batch-duplicate",
		finance.CashBatchRequest{SessionIDs: []uuid.UUID{sessionDupX.ID, sessionDupX.ID, sessionDupY.ID}})
	if !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("replay com repetição mascarando sessão omitida deveria recusar com conflito de idempotência, veio %v", err)
	}
	var rejectedDuplicate interface{ SessionID() uuid.UUID }
	if errors.As(err, &rejectedDuplicate) {
		t.Fatalf("replay com repetição mascarando sessão omitida não pode identificar sessão, veio %s", rejectedDuplicate.SessionID())
	}

	// Controle: replay legítimo com o mesmo conjunto de sessões (ordem ou
	// repetição irrelevante) continua devolvendo o lote.
	if _, err := repository.CreateCashBatch(ctxA, "cws277-batch-duplicate",
		finance.CashBatchRequest{SessionIDs: []uuid.UUID{sessionDupZ.ID, sessionDupY.ID, sessionDupX.ID}}); err != nil {
		t.Fatalf("replay legítimo com mesmo conjunto de sessões deveria devolver o lote, veio %v", err)
	}
}
