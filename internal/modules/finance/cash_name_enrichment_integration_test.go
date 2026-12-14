package finance_test

import (
	"bytes"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
)

// identityNameLookupFailureSeries é o nome exposto em /metrics; o teste lê o
// valor da série para provar que a falha do enriquecimento não fica invisível.
const identityNameLookupFailureSeries = "amparius_identity_name_lookup_failed_total"

// TestCashSessionEnriquecimentoOpcionalPostgres prova, contra Postgres real, o
// parecer do Analista sobre a008b0c: opened_by_name é complemento de exibição.
// Com o Identity falhando depois do commit, abertura, fechamento normal e
// fechamento acima da tolerância continuam entregando o resultado financeiro
// (inclusive o 409 com approval_id), com nome vazio, log estruturado sem PII e
// contador de falha. Replay por Idempotency-Key devolve os mesmos IDs e não
// duplica pedido.
func TestCashSessionEnriquecimentoOpcionalPostgres(t *testing.T) {
	dsnObrigatorio(t)
	f := setupCashA2(t)
	tenantID, companyID := f.tenant.TenantID, f.tenant.CompanyID
	ctx := cashCtx(tenantID, companyID, platformauth.FinanceCompanyScope{Global: true})

	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	metrics := observability.NewMetrics()
	outboxRepository, err := outbox.NewRepository(f.database)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := finance.NewRepository(f.database,
		finance.WithCashSessionObservability(logger, metrics),
		finance.WithAppUserNameResolver(failingAppUserNames{}),
		finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}

	failures := func() int {
		var exposed bytes.Buffer
		if err := metrics.WritePrometheus(&exposed); err != nil {
			t.Fatal(err)
		}
		const series = identityNameLookupFailureSeries
		for _, line := range strings.Split(exposed.String(), "\n") {
			if !strings.HasPrefix(line, series+" ") {
				continue
			}
			value, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, series+" ")))
			if err != nil {
				t.Fatalf("valor do contador ilegível: %q", line)
			}
			return value
		}
		return 0
	}

	newUser := func(name, email string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := f.pool.QueryRow(f.ctx, `INSERT INTO identity.app_user (tenant_id,email,name,status)
			VALUES ($1,$2,$3,'active') RETURNING id`, tenantID, email, name).Scan(&id); err != nil {
			t.Fatalf("usuário: %v", err)
		}
		return id
	}

	owner := newUser("Operador Secreto", "segredo-"+uuid.NewString()+"@teste.local")
	otherOwner := newUser("Outro Operador", "outro-"+uuid.NewString()+"@teste.local")

	// 1) Abertura: persistida, com nome vazio e sem erro.
	openKey := "enrich-open-" + uuid.NewString()
	opened, err := repo.OpenCashSession(ctx, openKey, finance.CashSession{
		UserID: owner, OpeningAmountCents: 10000, PointID: f.pointA,
	})
	if err != nil {
		t.Fatalf("abertura não pode falhar por causa do nome: %v", err)
	}
	if opened.ID == uuid.Nil || opened.Status != "open" {
		t.Fatalf("abertura sem ID ou status: %+v", opened)
	}
	if opened.OpenedByName != "" {
		t.Fatalf("nome deveria vir vazio com o Identity fora: %q", opened.OpenedByName)
	}
	if got := failures(); got != 1 {
		t.Fatalf("contador de falha do nome = %d após abertura, quer 1", got)
	}

	// 2) Replay da abertura: mesmos IDs, sem duplicar sessão.
	replayed, err := repo.OpenCashSession(ctx, openKey, finance.CashSession{
		UserID: owner, OpeningAmountCents: 10000, PointID: f.pointA,
	})
	if err != nil {
		t.Fatalf("replay da abertura: %v", err)
	}
	if replayed.ID != opened.ID {
		t.Fatalf("replay da abertura mudou o ID: %s != %s", replayed.ID, opened.ID)
	}
	var openCount int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM finance.cash_session
		WHERE tenant_id=$1 AND user_id=$2`, tenantID, owner).Scan(&openCount); err != nil {
		t.Fatal(err)
	}
	if openCount != 1 {
		t.Fatalf("replay duplicou a sessão: %d linhas", openCount)
	}

	// 3) Fechamento normal: 200-equivalente, sessão fechada, nome vazio.
	closed, _, err := repo.CloseCashSession(ctx, opened.ID, "enrich-close-"+uuid.NewString(),
		finance.CashClosure{CountedCents: 10000, UserID: owner})
	if err != nil {
		t.Fatalf("fechamento normal não pode falhar por causa do nome: %v", err)
	}
	if closed.ID != opened.ID || closed.Status != "closed" {
		t.Fatalf("fechamento normal devolveu %+v", closed)
	}
	if closed.OpenedByName != "" {
		t.Fatalf("fechamento normal com nome preenchido: %q", closed.OpenedByName)
	}

	// 4) Fechamento acima da tolerância: o 409 precisa carregar o approval_id
	// com a sessão e o pedido já persistidos, mesmo sem nome.
	second, err := repo.OpenCashSession(ctx, "enrich-open-2-"+uuid.NewString(), finance.CashSession{
		UserID: otherOwner, OpeningAmountCents: 10000, PointID: f.pointA,
	})
	if err != nil {
		t.Fatalf("abertura da segunda sessão: %v", err)
	}
	closeKey := "enrich-close-tolerance-" + uuid.NewString()
	pending, approval, err := repo.CloseCashSession(ctx, second.ID, closeKey,
		finance.CashClosure{CountedCents: 4000, UserID: otherOwner})
	if !errors.Is(err, finance.ErrCashToleranceExceeded) {
		t.Fatalf("diferença sem tolerância deveria exigir aprovação, veio %v", err)
	}
	if approval.ID == uuid.Nil {
		t.Fatalf("409 de tolerância sem approval_id")
	}
	if pending.ID != second.ID {
		t.Fatalf("409 devolveu outra sessão: %s != %s", pending.ID, second.ID)
	}
	if pending.OpenedByName != "" {
		t.Fatalf("409 com nome preenchido: %q", pending.OpenedByName)
	}
	var status, approvalID string
	var requiresApproval bool
	if err := f.pool.QueryRow(f.ctx, `SELECT status, requires_approval, COALESCE(approval_id::text,'')
		FROM finance.cash_session WHERE tenant_id=$1 AND id=$2`, tenantID, second.ID).
		Scan(&status, &requiresApproval, &approvalID); err != nil {
		t.Fatal(err)
	}
	if status != "open" || !requiresApproval || approvalID != approval.ID.String() {
		t.Fatalf("sessão acima da tolerância não ficou como esperado: status=%s requires=%t approval=%s (quer %s)",
			status, requiresApproval, approvalID, approval.ID)
	}

	// 5) Replay do fechamento acima da tolerância: mesmo desfecho (409), mesmos
	// IDs de sessão e pedido, sem novo pedido.
	replayedPending, replayedApproval, err := repo.CloseCashSession(ctx, second.ID, closeKey,
		finance.CashClosure{CountedCents: 4000, UserID: otherOwner})
	if !errors.Is(err, finance.ErrCashToleranceExceeded) {
		t.Fatalf("replay do fechamento acima da tolerância deveria repetir o 409, veio %v", err)
	}
	if replayedPending.ID != second.ID || replayedApproval.ID != approval.ID {
		t.Fatalf("replay mudou IDs: sessão %s approval %s (quer %s / %s)",
			replayedPending.ID, replayedApproval.ID, second.ID, approval.ID)
	}
	var approvalCount int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM finance.approval
		WHERE tenant_id=$1 AND subject_id=$2`, tenantID, second.ID).Scan(&approvalCount); err != nil {
		t.Fatal(err)
	}
	if approvalCount != 1 {
		t.Fatalf("replay duplicou o pedido de aprovação: %d", approvalCount)
	}

	// Log estruturado sem PII, com tenant, request_id, módulo e operação.
	logged := logs.String()
	for _, want := range []string{
		"finance_identity_name_lookup_failed",
		`"tenant_id":"` + tenantID.String() + `"`,
		`"operation":"cash_session_open"`,
		`"operation":"cash_session_close"`,
		`"module":"finance"`,
		`"request_id":"`,
	} {
		if !strings.Contains(logged, want) {
			t.Fatalf("log sem %s: %s", want, logged)
		}
	}
	for _, forbidden := range []string{"Operador Secreto", "segredo-", "Outro Operador", "outro-"} {
		if strings.Contains(logged, forbidden) {
			t.Fatalf("log vazou PII (%q): %s", forbidden, logged)
		}
	}
	if got := failures(); got != 6 {
		t.Fatalf("contador de falha do nome = %d, quer 6 (abertura, replay, fechamento, 2ª abertura, tolerância, replay)", got)
	}
}

// TestCashSessionSessaoLegadaSemUsuarioPostgres prova que sessão legada (sem
// usuário de abertura) responde com nome vazio e não consulta o Identity.
func TestCashSessionSessaoLegadaSemUsuarioPostgres(t *testing.T) {
	dsnObrigatorio(t)
	f := setupCashA2(t)
	tenantID, companyID := f.tenant.TenantID, f.tenant.CompanyID
	ctx := cashCtx(tenantID, companyID, platformauth.FinanceCompanyScope{Global: true})

	identities, err := identity.NewRepository(f.database)
	if err != nil {
		t.Fatal(err)
	}
	counter := &countingAppUserNames{inner: identities}
	repo, err := finance.NewRepository(f.database, finance.WithAppUserNameResolver(counter))
	if err != nil {
		t.Fatal(err)
	}

	items, _, err := repo.ListCashSessionPage(ctx, finance.CashSessionFilter{})
	if err != nil {
		t.Fatalf("lista: %v", err)
	}
	legacyFound := false
	for _, item := range items {
		if item.UserID != uuid.Nil {
			continue
		}
		legacyFound = true
		if item.OpenedByName != "" {
			t.Fatalf("sessão legada sem usuário veio com nome %q", item.OpenedByName)
		}
	}
	if !legacyFound {
		t.Fatalf("a fixture deveria ter uma sessão aberta sem usuário")
	}
	for _, id := range counter.lastIDs {
		if id == uuid.Nil {
			t.Fatalf("o Identity foi consultado com uuid nulo: %v", counter.lastIDs)
		}
	}
}
