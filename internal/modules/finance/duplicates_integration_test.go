package finance_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/party"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFinanceTitleDuplicatesPostgres cobre o aviso consultivo da #264 em
// PostgreSQL real como amparius_app: mesmo CNPJ, outro CNPJ do mesmo tenant,
// outro tenant, restrito vazio, legado sem CNPJ, limite de resultado,
// cancelado (fora), pago/baixado (dentro, decisão de 11/12/2026) e direção
// divergente. A consulta nunca bloqueia a criação.
func TestFinanceTitleDuplicatesPostgres(t *testing.T) {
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
	repo, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	tenantA, tenantB := uuid.New(), uuid.New()
	t.Cleanup(func() { cleanupDuplicateFixture(t, admin, tenantA, tenantB) })
	for id, name := range map[uuid.UUID]string{tenantA: "FIN264 A", tenantB: "FIN264 B"} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,'economic_group','active')`, id, name, "doc-"+id.String()); err != nil {
			t.Fatal(err)
		}
	}
	companyA, companyB, companyC, companyD := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, item := range []struct {
		id       uuid.UUID
		tenantID uuid.UUID
		name     string
	}{
		{companyA, tenantA, "Empresa A"},
		{companyB, tenantA, "Empresa B"},
		{companyC, tenantA, "Empresa C"},
		{companyD, tenantB, "Empresa D externa"},
	} {
		if _, err := admin.Exec(ctx, `
			INSERT INTO identity.company (id,tenant_id,document,name,kind,status)
			VALUES ($1,$2,$3,$4,'funeral','active')`,
			item.id, item.tenantID, "cnpj-"+item.id.String(), item.name); err != nil {
			t.Fatal(err)
		}
	}
	partyA, partyOther := uuid.New(), uuid.New()
	for _, item := range []struct {
		id       uuid.UUID
		tenantID uuid.UUID
		name     string
	}{{partyA, tenantA, "Fornecedor A"}, {partyOther, tenantA, "Fornecedor outro"}} {
		if _, err := admin.Exec(ctx, `
			INSERT INTO party.party (id,tenant_id,kind,name,status)
			VALUES ($1,$2,'company',$3,'active')`, item.id, item.tenantID, item.name); err != nil {
			t.Fatal(err)
		}
	}

	amountCents := int64(10000)
	due := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	insertTitle := func(tenantID uuid.UUID, companyID *uuid.UUID, partyID uuid.UUID, direction string, amount int64, dueDate time.Time, status string) uuid.UUID {
		t.Helper()
		id := uuid.Must(uuid.NewV7())
		var company any
		if companyID != nil {
			company = *companyID
		}
		if _, err := admin.Exec(ctx, `
			INSERT INTO finance.title (id,tenant_id,company_id,party_id,direction,amount,due_date,status,origin)
			VALUES ($1,$2,$3,$4,$5,($6::bigint / 100.0)::numeric(18,2),$7,$8,'manual')`,
			id, tenantID, company, partyID, direction, amount, dueDate.Format("2006-01-02"), status); err != nil {
			t.Fatalf("inserir título: %v", err)
		}
		return id
	}

	titleA1 := insertTitle(tenantA, &companyA, partyA, "payable", amountCents, due, "open")
	titleA2 := insertTitle(tenantA, &companyA, partyA, "payable", amountCents, due, "open")
	titleB1 := insertTitle(tenantA, &companyB, partyA, "payable", amountCents, due, "open")
	titleC1 := insertTitle(tenantA, &companyC, partyA, "payable", amountCents, due, "open")
	insertTitle(tenantA, &companyA, partyA, "payable", amountCents+100, due, "open")                   // valor diferente
	insertTitle(tenantA, &companyA, partyA, "payable", amountCents, due.AddDate(0, 0, 1), "open")      // vencimento diferente
	insertTitle(tenantA, &companyA, partyA, "payable", amountCents, due, "cancelled")                  // cancelado
	titlePaid := insertTitle(tenantA, &companyA, partyA, "payable", amountCents, due, "paid")          // pago entra no aviso (decisão 11/12/2026)
	titleReceivable := insertTitle(tenantA, &companyA, partyA, "receivable", amountCents, due, "open") // direção divergente
	titleLegacy := insertTitle(tenantA, nil, partyA, "payable", amountCents, due, "open")              // legado sem CNPJ
	insertTitle(tenantB, &companyD, partyA, "payable", amountCents, due, "open")                       // outro tenant
	insertTitle(tenantA, &companyA, partyOther, "payable", amountCents, due, "open")                   // outra contraparte

	// Mais 11 duplicatas no CNPJ A para provar o corte de resultado; o total do
	// CNPJ A passa a 14 títulos elegíveis (13 + o pago).
	limitIDs := map[uuid.UUID]bool{titleA1: true, titleA2: true, titlePaid: true}
	for i := 0; i < 11; i++ {
		limitIDs[insertTitle(tenantA, &companyA, partyA, "payable", amountCents, due, "open")] = true
	}

	baseCtx := db.WithTenant(ctx, tenantA)
	globalCtx := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{Global: true})
	restrictedA := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyA}})
	restrictedB := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyB}})
	restrictedAB := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyA, companyB}})
	restrictedEmpty := platformauth.WithFinanceScope(baseCtx, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}})

	query := finance.TitleDuplicateFilter{PartyID: partyA, AmountCents: amountCents, DueDate: due, Direction: "payable"}
	find := func(t *testing.T, ctx context.Context) finance.TitleDuplicateResult {
		t.Helper()
		result, err := repo.FindDuplicateTitles(ctx, query)
		if err != nil {
			t.Fatalf("consultar duplicatas: %v", err)
		}
		return result
	}

	global := find(t, globalCtx)
	if global.Count != 17 {
		t.Fatalf("global deveria contar 17 títulos elegíveis (14 em A, B, C e legado), obteve %d", global.Count)
	}
	if !global.Truncated || len(global.TitleIDs) != 10 {
		t.Fatalf("global deveria truncar em 10 ids com truncated=true, obteve %d ids truncated=%v", len(global.TitleIDs), global.Truncated)
	}
	for _, id := range global.TitleIDs {
		if !limitIDs[id] && id != titleB1 && id != titleC1 && id != titleLegacy {
			t.Fatalf("id fora do conjunto esperado no global: %s", id)
		}
	}

	if got := find(t, restrictedA); got.Count != 14 || len(got.TitleIDs) != 10 || !got.Truncated {
		t.Fatalf("restrito a A deveria contar 14 e devolver 10 ids truncados, obteve count=%d ids=%d truncated=%v", got.Count, len(got.TitleIDs), got.Truncated)
	}
	if got := find(t, restrictedB); got.Count != 1 || len(got.TitleIDs) != 1 || got.TitleIDs[0] != titleB1 {
		t.Fatalf("restrito a B deveria ver só o título B, obteve %+v", got)
	}
	if got := find(t, restrictedAB); got.Count != 15 {
		t.Fatalf("restrito a A+B deveria contar 15, obteve %d", got.Count)
	}
	if got := find(t, restrictedEmpty); got.Count != 0 || len(got.TitleIDs) != 0 || got.Truncated {
		t.Fatalf("restrito vazio não pode ver nada, obteve %+v", got)
	}
	if _, err := repo.FindDuplicateTitles(baseCtx, query); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo deveria falhar fechado, obteve %v", err)
	}

	receivableQuery := query
	receivableQuery.Direction = "receivable"
	receivable, err := repo.FindDuplicateTitles(globalCtx, receivableQuery)
	if err != nil {
		t.Fatal(err)
	}
	if receivable.Count != 1 || len(receivable.TitleIDs) != 1 || receivable.TitleIDs[0] != titleReceivable {
		t.Fatalf("direção receivable deveria encontrar só o título receivable, obteve %+v", receivable)
	}

	wrongAmount := query
	wrongAmount.AmountCents = amountCents + 1
	if got, err := repo.FindDuplicateTitles(globalCtx, wrongAmount); err != nil || got.Count != 0 {
		t.Fatalf("valor divergente não deveria casar, obteve %+v err=%v", got, err)
	}
	wrongDue := query
	wrongDue.DueDate = due.AddDate(0, 0, -1)
	if got, err := repo.FindDuplicateTitles(globalCtx, wrongDue); err != nil || got.Count != 0 {
		t.Fatalf("vencimento divergente não deveria casar, obteve %+v err=%v", got, err)
	}
	wrongParty := query
	wrongParty.PartyID = partyOther
	if got, err := repo.FindDuplicateTitles(globalCtx, wrongParty); err != nil || got.Count != 1 {
		t.Fatalf("outra contraparte deveria casar só o próprio título, obteve %+v err=%v", got, err)
	}

	// Defesa do repositório: sem os três campos mínimos a consulta é inválida.
	if _, err := repo.FindDuplicateTitles(globalCtx, finance.TitleDuplicateFilter{Direction: "payable"}); !errors.Is(err, finance.ErrInvalidDuplicateQuery) {
		t.Fatalf("consulta sem campos mínimos deveria ser inválida, obteve %v", err)
	}
	if _, err := repo.FindDuplicateTitles(globalCtx, finance.TitleDuplicateFilter{PartyID: partyA, AmountCents: 1, DueDate: due, Direction: "sale"}); !errors.Is(err, finance.ErrInvalidDuplicateQuery) {
		t.Fatalf("direção inválida deveria ser recusada, obteve %v", err)
	}
}

// TestFinanceTitleCreateValidatesPartyPostgres prova que a criação de título
// valida a contraparte no tenant do contexto e falha fechado sem resolvedor.
func TestFinanceTitleCreateValidatesPartyPostgres(t *testing.T) {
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
	parties, err := party.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := finance.NewRepository(database, finance.WithPartyExistenceResolver(parties))
	if err != nil {
		t.Fatal(err)
	}
	tenantA, tenantB := uuid.New(), uuid.New()
	t.Cleanup(func() { cleanupDuplicateFixture(t, admin, tenantA, tenantB) })
	for id, name := range map[uuid.UUID]string{tenantA: "FIN264 cria A", tenantB: "FIN264 cria B"} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,'economic_group','active')`, id, name, "doc-"+id.String()); err != nil {
			t.Fatal(err)
		}
	}
	companyA := uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO identity.company (id,tenant_id,document,name,kind,status) VALUES ($1,$2,$3,'Empresa A','funeral','active')`, companyA, tenantA, "cnpj-"+companyA.String()); err != nil {
		t.Fatal(err)
	}
	partyA, partyB := uuid.New(), uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'company','Fornecedor A','active')`, partyA, tenantA); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'company','Fornecedor B','active')`, partyB, tenantB); err != nil {
		t.Fatal(err)
	}

	ctxA := platformauth.WithFinanceScope(db.WithTenant(ctx, tenantA), platformauth.FinanceCompanyScope{Global: true})
	count := func() int {
		t.Helper()
		var n int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.title WHERE tenant_id=$1`, tenantA).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	base := finance.Title{Direction: "payable", AmountCents: 15000, DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "purchase", CompanyID: companyA}

	created, err := repo.CreateTitle(ctxA, finance.Title{PartyID: partyA, Direction: base.Direction, AmountCents: base.AmountCents, DueDate: base.DueDate, Status: base.Status, Origin: base.Origin, CompanyID: base.CompanyID})
	if err != nil {
		t.Fatalf("contraparte do tenant deveria ser aceita: %v", err)
	}
	if created.PartyID != partyA || created.CompanyID != companyA {
		t.Fatalf("título criado com contraparte/empresa incorretas: %+v", created)
	}
	before := count()

	fromOtherTenant := base
	fromOtherTenant.PartyID = partyB
	if _, err := repo.CreateTitle(ctxA, fromOtherTenant); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("contraparte de outro tenant deveria ser ErrNotFound, obteve %v", err)
	}
	if got := count(); got != before {
		t.Fatalf("contraparte inválida não pode gravar título: %d -> %d", before, got)
	}

	unknown := base
	unknown.PartyID = uuid.New()
	if _, err := repo.CreateTitle(ctxA, unknown); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("contraparte inexistente deveria ser ErrNotFound, obteve %v", err)
	}
	if got := count(); got != before {
		t.Fatalf("contraparte inexistente não pode gravar título: %d -> %d", before, got)
	}

	// Sem contraparte continua permitido (título legado/sem fornecedor).
	if _, err := repo.CreateTitle(ctxA, base); err != nil {
		t.Fatalf("título sem contraparte deveria ser aceito: %v", err)
	}

	// Replay idempotente com contraparte válida mantém um único título.
	key := "fin264-party-" + uuid.NewString()
	first, err := repo.CreateTitleIdempotent(ctxA, key, finance.Title{PartyID: partyA, Direction: base.Direction, AmountCents: base.AmountCents, DueDate: base.DueDate, Status: base.Status, Origin: base.Origin, CompanyID: base.CompanyID})
	if err != nil {
		t.Fatalf("criar título idempotente com contraparte: %v", err)
	}
	replay, err := repo.CreateTitleIdempotent(ctxA, key, finance.Title{PartyID: partyA, Direction: base.Direction, AmountCents: base.AmountCents, DueDate: base.DueDate, Status: base.Status, Origin: base.Origin, CompanyID: base.CompanyID})
	if err != nil || replay.ID != first.ID {
		t.Fatalf("replay deveria devolver o mesmo título: %s vs %s err=%v", replay.ID, first.ID, err)
	}

	// Falha fechada: sem resolvedor configurado, party_id não pode ser gravado
	// sem validação.
	unwired, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := unwired.CreateTitle(ctxA, fromOtherTenant); !errors.Is(err, finance.ErrPartyValidationUnavailable) {
		t.Fatalf("sem resolvedor, party_id deveria falhar fechado, obteve %v", err)
	}
	if _, err := unwired.CreateTitle(ctxA, base); err != nil {
		t.Fatalf("sem resolvedor, título sem party_id segue permitido: %v", err)
	}
}

// TestFinanceTitleCreateIdempotentValidatesPartyPostgres fecha o P2 do parecer
// da #264. O POST /v1/finance/titles exige Idempotency-Key, então o caminho real
// da criação é CreateTitle → CreateTitleIdempotent: é nesta função que a
// validação de contraparte precisa acontecer. Remover requireExistingParty só
// de CreateTitleIdempotent mantém toda a suíte anterior verde; este teste falha
// porque prova, com PostgreSQL real, que nada é gravado (título nem parcela) e
// que o replay não troca de resultado quando a contraparte do corpo é inválida.
func TestFinanceTitleCreateIdempotentValidatesPartyPostgres(t *testing.T) {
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
	parties, err := party.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := finance.NewRepository(database, finance.WithPartyExistenceResolver(parties))
	if err != nil {
		t.Fatal(err)
	}
	tenantA, tenantB := uuid.New(), uuid.New()
	t.Cleanup(func() { cleanupDuplicateFixture(t, admin, tenantA, tenantB) })
	for id, name := range map[uuid.UUID]string{tenantA: "FIN264 idem A", tenantB: "FIN264 idem B"} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,'economic_group','active')`, id, name, "doc-"+id.String()); err != nil {
			t.Fatal(err)
		}
	}
	companyA := uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO identity.company (id,tenant_id,document,name,kind,status) VALUES ($1,$2,$3,'Empresa A','funeral','active')`, companyA, tenantA, "cnpj-"+companyA.String()); err != nil {
		t.Fatal(err)
	}
	partyA, partyB := uuid.New(), uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'company','Fornecedor A','active')`, partyA, tenantA); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'company','Fornecedor B','active')`, partyB, tenantB); err != nil {
		t.Fatal(err)
	}

	ctxA := platformauth.WithFinanceScope(db.WithTenant(ctx, tenantA), platformauth.FinanceCompanyScope{Global: true})
	counts := func() (titles, installments int) {
		t.Helper()
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.title WHERE tenant_id=$1`, tenantA).Scan(&titles); err != nil {
			t.Fatal(err)
		}
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.installment WHERE tenant_id=$1`, tenantA).Scan(&installments); err != nil {
			t.Fatal(err)
		}
		return titles, installments
	}
	titlesForKey := func(key string) int {
		t.Helper()
		var n int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.title WHERE tenant_id=$1 AND idempotency_key=$2`, tenantA, key).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	base := finance.Title{Direction: "payable", AmountCents: 15000, DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "purchase", CompanyID: companyA}
	body := base
	body.PartyID = partyA
	key := "fin264-idem-" + uuid.NewString()
	body.IdempotencyKey = key

	// Chave nova com contraparte de outro tenant: ErrNotFound e zero gravação.
	titlesBefore, installmentsBefore := counts()
	fromOtherTenant := body
	fromOtherTenant.IdempotencyKey = key + "-outro-tenant"
	fromOtherTenant.PartyID = partyB
	if _, err := repo.CreateTitle(ctxA, fromOtherTenant); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("chave nova com contraparte de outro tenant deveria ser ErrNotFound, obteve %v", err)
	}
	if gotTitles, gotInstallments := counts(); gotTitles != titlesBefore || gotInstallments != installmentsBefore {
		t.Fatalf("contraparte de outro tenant não pode gravar nada: títulos %d->%d parcelas %d->%d", titlesBefore, gotTitles, installmentsBefore, gotInstallments)
	}
	if n := titlesForKey(fromOtherTenant.IdempotencyKey); n != 0 {
		t.Fatalf("chave recusada não pode deixar título gravado, obteve %d", n)
	}

	// Chave nova com contraparte inexistente: mesmo resultado, nada gravado.
	unknown := body
	unknown.IdempotencyKey = key + "-inexistente"
	unknown.PartyID = uuid.New()
	if _, err := repo.CreateTitle(ctxA, unknown); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("chave nova com contraparte inexistente deveria ser ErrNotFound, obteve %v", err)
	}
	if gotTitles, gotInstallments := counts(); gotTitles != titlesBefore || gotInstallments != installmentsBefore {
		t.Fatalf("contraparte inexistente não pode gravar nada: títulos %d->%d parcelas %d->%d", titlesBefore, gotTitles, installmentsBefore, gotInstallments)
	}
	if n := titlesForKey(unknown.IdempotencyKey); n != 0 {
		t.Fatalf("chave recusada não pode deixar título gravado, obteve %d", n)
	}

	// Criação válida no caminho real (Idempotency-Key obrigatória na rota).
	first, err := repo.CreateTitle(ctxA, body)
	if err != nil {
		t.Fatalf("criar título idempotente com contraparte válida: %v", err)
	}
	afterCreateTitles, afterCreateInstallments := counts()

	// Replay da chave existente com contraparte inválida no corpo: a validação
	// antecede a comparação de idempotência, então responde ErrNotFound (404) e
	// não devolve o título gravado nem grava outro.
	for name, badParty := range map[string]uuid.UUID{"outro tenant": partyB, "inexistente": uuid.New()} {
		replayBad := body
		replayBad.PartyID = badParty
		if _, err := repo.CreateTitle(ctxA, replayBad); !errors.Is(err, finance.ErrNotFound) {
			t.Fatalf("replay com contraparte %s deveria ser ErrNotFound, obteve %v", name, err)
		}
		if gotTitles, gotInstallments := counts(); gotTitles != afterCreateTitles || gotInstallments != afterCreateInstallments {
			t.Fatalf("replay com contraparte %s não pode gravar nem ler como criação: títulos %d->%d parcelas %d->%d", name, afterCreateTitles, gotTitles, afterCreateInstallments, gotInstallments)
		}
		if n := titlesForKey(key); n != 1 {
			t.Fatalf("replay com contraparte %s não pode duplicar o título da chave, obteve %d", name, n)
		}
	}

	// Replay legítimo continua devolvendo o mesmo título (o caso acima não pode
	// passar por acidente: o corpo válido da mesma chave é idempotente).
	replay, err := repo.CreateTitle(ctxA, body)
	if err != nil || replay.ID != first.ID {
		t.Fatalf("replay com o mesmo corpo deveria devolver o mesmo título: %s vs %s err=%v", replay.ID, first.ID, err)
	}

	// Contraparte apagada depois da criação: replay responde 404 (fail-closed) e
	// o título continua único. Decisão documentada no contrato, não é bug.
	if _, err := admin.Exec(ctx, `DELETE FROM party.party WHERE id=$1`, partyA); err != nil {
		t.Fatalf("apagar contraparte: %v", err)
	}
	if _, err := repo.CreateTitle(ctxA, body); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("replay com contraparte removida deveria ser ErrNotFound, obteve %v", err)
	}
	if n := titlesForKey(key); n != 1 {
		t.Fatalf("replay com contraparte removida não pode duplicar o título da chave, obteve %d", n)
	}
	if gotTitles, gotInstallments := counts(); gotTitles != afterCreateTitles || gotInstallments != afterCreateInstallments {
		t.Fatalf("replay com contraparte removida não pode gravar: títulos %d->%d parcelas %d->%d", afterCreateTitles, gotTitles, afterCreateInstallments, gotInstallments)
	}
}

func cleanupDuplicateFixture(t *testing.T, admin *pgxpool.Pool, tenants ...uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	defer admin.Close()
	tx, err := admin.Begin(ctx)
	if err != nil {
		t.Errorf("cleanup FIN264: %v", err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve`); err != nil {
		t.Errorf("cleanup FIN264 (trigger): %v", err)
		return
	}
	for _, statement := range []string{
		`DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])`,
		`DELETE FROM party.party WHERE tenant_id = ANY($1::uuid[])`,
		`DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])`,
		`DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])`,
	} {
		if _, err := tx.Exec(ctx, statement, tenants); err != nil {
			t.Errorf("cleanup FIN264 (%s): %v", statement, err)
			return
		}
	}
	if _, err := tx.Exec(ctx, `ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve`); err != nil {
		t.Errorf("cleanup FIN264 (reenable): %v", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		t.Errorf("cleanup FIN264 (commit): %v", err)
	}
}
