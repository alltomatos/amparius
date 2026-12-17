package finance_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestBankAccountPaymentApproval274Postgres(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	var role string
	var super, bypass bool
	if err := database.WithTenantTx(db.WithTenant(ctx, uuid.New()), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&role, &super, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || super || bypass {
		t.Fatalf("teste precisa usar amparius_app sem SUPERUSER/BYPASSRLS; role=%s super=%v bypass=%v", role, super, bypass)
	}

	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,'economic_group','active')`,
			tenant, "274 pagto "+tenant.String(), "p274-"+tenant.String()); err != nil {
			t.Fatal(err)
		}
	}
	newCompany := func(tenant uuid.UUID, label string) uuid.UUID {
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id,document,name,kind,status)
			VALUES ($1,$2,$3,'funeral','active') RETURNING id`, tenant, "p274-"+label+"-"+uuid.NewString(), "Empresa "+label).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	companyA := newCompany(tenantA, "A")
	companyA2 := newCompany(tenantA, "A2")
	companyB := newCompany(tenantB, "B")
	requesterID, deciderID, otherID := uuid.New(), uuid.New(), uuid.New()
	for id, email := range map[uuid.UUID]string{
		requesterID: "requester274@teste.invalid",
		deciderID:   "decider274@teste.invalid",
		otherID:     "other274@teste.invalid",
	} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.app_user (id,tenant_id,email,name,status) VALUES ($1,$2,$3,$3,'active')`,
			id, tenantA, email); err != nil {
			t.Fatal(err)
		}
	}

	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		disable := []string{
			"ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.approval_decision DISABLE TRIGGER approval_decision_append_only",
			"ALTER TABLE finance.approval DISABLE TRIGGER approval_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
		}
		enable := []string{
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.approval ENABLE TRIGGER approval_append_only",
			"ALTER TABLE finance.approval_decision ENABLE TRIGGER approval_decision_append_only",
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve",
		}
		for _, statement := range disable {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Logf("desabilitar trigger: %v", err)
			}
		}
		tx, err := admin.Begin(cleanupCtx)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		ids := []uuid.UUID{tenantA, tenantB}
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
			"DELETE FROM finance.bank_account WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
		} {
			if _, err := tx.Exec(cleanupCtx, statement, ids); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
				return
			}
		}
		if err := tx.Commit(cleanupCtx); err != nil {
			t.Error(err)
		}
		for _, statement := range enable {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Logf("reabilitar trigger: %v", err)
			}
		}
	})

	outboxRepo, err := outbox.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := finance.NewRepository(database, finance.WithOutboxEvents(outboxRepo))
	if err != nil {
		t.Fatal(err)
	}
	requester := auth.Principal{Subject: "requester", TenantID: tenantA, UserID: requesterID, CompanyID: companyA, MFAAuthenticated: true}
	decider := auth.Principal{Subject: "decider", TenantID: tenantA, UserID: deciderID, CompanyID: companyA, MFAAuthenticated: true}
	other := auth.Principal{Subject: "other", TenantID: tenantA, UserID: otherID, CompanyID: companyA, MFAAuthenticated: true}
	gate := cashTestGate{
		"Bearer requester": requester,
		"Bearer decider":   decider,
		"Bearer other":     other,
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator:       gate,
		AuthenticatedRoutes: append(scopedAuthenticatedRoutes(repo), scopedApprovalRoutes(repo)...),
	}).Handler()

	centsToReais := func(cents int64) string { return fmt.Sprintf("%d.%02d", cents/100, cents%100) }
	newInstallment := func(direction string, company *uuid.UUID, amountCents int64) uuid.UUID {
		t.Helper()
		titleID, installmentID := uuid.New(), uuid.New()
		var companyValue any
		if company != nil {
			companyValue = *company
		}
		if _, err := admin.Exec(ctx, `INSERT INTO finance.title (id,tenant_id,direction,amount,due_date,status,origin,company_id)
			VALUES ($1,$2,$3,$4::numeric,$5::date,'open','manual',$6)`,
			titleID, tenantA, direction, centsToReais(amountCents), time.Now().Format("2006-01-02"), companyValue); err != nil {
			t.Fatal(err)
		}
		if _, err := admin.Exec(ctx, `INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
			VALUES ($1,$2,$3,1,$4::numeric,$5::date,'open')`,
			installmentID, tenantA, titleID, centsToReais(amountCents), time.Now().Format("2006-01-02")); err != nil {
			t.Fatal(err)
		}
		return installmentID
	}
	newBank := func(tenant, company *uuid.UUID, name, status string) uuid.UUID {
		t.Helper()
		var companyValue any
		if company != nil {
			companyValue = *company
		}
		// tenant sempre tenantA neste teste (company nil = legado sem CNPJ).
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO finance.bank_account
			(tenant_id,company_id,name,kind,status,opening_balance,opening_balance_at)
			VALUES ($1,$2,$3,'checking',$4,0,'2026-12-16') RETURNING id`,
			*tenant, companyValue, name, status).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	setBankStatus := func(id uuid.UUID, status string) {
		t.Helper()
		if _, err := admin.Exec(ctx, `UPDATE finance.bank_account SET status=$2 WHERE tenant_id=$1 AND id=$3`, tenantA, status, id); err != nil {
			t.Fatal(err)
		}
	}
	// Teto vigente inicial: R$ 1.000,00 (100000 centavos).
	if _, err := admin.Exec(ctx, `INSERT INTO finance.payment_threshold (tenant_id,company_id,amount,valid_from)
		VALUES ($1,$2,1000.00,'2000-01-01')`, tenantA, companyA); err != nil {
		t.Fatal(err)
	}
	setThreshold := func(cents int64) {
		t.Helper()
		if _, err := admin.Exec(ctx, `UPDATE finance.payment_threshold SET amount=$3::numeric WHERE tenant_id=$1 AND company_id=$2`,
			tenantA, companyA, centsToReais(cents)); err != nil {
			t.Fatal(err)
		}
	}
	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := admin.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("contar (%s): %v", query, err)
		}
		return n
	}
	request := func(method, path, token, key, body string) *httptest.ResponseRecorder {
		t.Helper()
		return cashHTTPRequest(ctx, handler, method, path, token, key, body)
	}
	decode := func(rec *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		var result map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatalf("resposta inválida: %s (%v)", rec.Body, err)
		}
		return result
	}

	bankA1 := newBank(&tenantA, &companyA, "Conta A1", "active")
	bankA2 := newBank(&tenantA, &companyA, "Conta A2", "active")
	bankA3 := newBank(&tenantA, &companyA, "Conta A3", "active")
	bankA4 := newBank(&tenantA, &companyA, "Conta A4", "active")
	bankInactive := newBank(&tenantA, &companyA, "Conta Inativa", "inactive")
	bankWrongCompany := newBank(&tenantA, &companyA2, "Conta A2empresa", "active")
	bankLegacy := newBank(&tenantA, nil, "Conta Sem Empresa", "active")
	bankOtherTenant := newBank(&tenantB, &companyB, "Conta Outro Tenant", "active")

	t.Run("AC-31/36: POST/GET/decisão de aprovação com bank_account_id e rejeições de referência", func(t *testing.T) {
		installment := newInstallment("payable", &companyA, 200000)
		approvalBody := func(bank any) string {
			if bank == nil {
				return fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"company_id":%q}`, installment, companyA)
			}
			return fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"company_id":%q,"bank_account_id":%q}`, installment, companyA, bank)
		}
		created := request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-a1", approvalBody(bankA1.String()))
		assertCashHTTP(t, created, http.StatusCreated, "")
		body := decode(created)
		approvalID, _ := uuid.Parse(fmt.Sprint(body["approval_id"]))
		if approvalID == uuid.Nil || body["bank_account_id"] != bankA1.String() {
			t.Fatalf("aprovação sem bank_account_id persistido: %v", body)
		}
		if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1 AND id=$2 AND bank_account_id=$3`, tenantA, approvalID, bankA1); got != 1 {
			t.Fatalf("bank_account_id não persistiu no banco: %d", got)
		}
		// Replay idêntico devolve o mesmo pedido e não audita de novo.
		replay := request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-a1", approvalBody(bankA1.String()))
		assertCashHTTP(t, replay, http.StatusCreated, "")
		if decode(replay)["approval_id"] != body["approval_id"] {
			t.Fatalf("replay mudou approval_id: %s", replay.Body)
		}
		if got := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_requested' AND resource_id=$2`, tenantA, approvalID); got != 1 {
			t.Fatalf("replay duplicou auditoria: %d", got)
		}
		// Replay com conta divergente conflita.
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-a1", approvalBody(bankA2.String())), http.StatusConflict, "IDEMPOTENCY_CONFLICT")
		// Replay com conta desativada depois não revalida status.
		setBankStatus(bankA1, "inactive")
		replayInactive := request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-a1", approvalBody(bankA1.String()))
		assertCashHTTP(t, replayInactive, http.StatusCreated, "")
		if decode(replayInactive)["approval_id"] != body["approval_id"] {
			t.Fatalf("replay de pedido com conta inativa deveria devolver o original: %s", replayInactive.Body)
		}
		setBankStatus(bankA1, "active")

		beforeApprovals := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`, tenantA)
		beforeAudit := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_requested'`, tenantA)
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-inactive",
			approvalBody(bankInactive.String())), http.StatusConflict, "BANK_ACCOUNT_INACTIVE")
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-cross",
			approvalBody(bankOtherTenant.String())), http.StatusNotFound, "FINANCE_REFERENCE_NOT_FOUND")
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-wrong-company",
			approvalBody(bankWrongCompany.String())), http.StatusForbidden, "FINANCE_SCOPE_DENIED")
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-legacy-account",
			approvalBody(bankLegacy.String())), http.StatusForbidden, "FINANCE_SCOPE_DENIED")
		if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`, tenantA); got != beforeApprovals {
			t.Fatalf("pedidos negados gravaram approval: %d → %d", beforeApprovals, got)
		}
		if got := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_requested'`, tenantA); got != beforeAudit {
			t.Fatalf("pedidos negados gravaram auditoria: %d → %d", beforeAudit, got)
		}
		// Título legado (sem empresa) com conta → COMPANY_REQUIRED.
		legacyInstallment := newInstallment("payable", nil, 200000)
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-legacy-title",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"company_id":%q,"bank_account_id":%q}`, legacyInstallment, companyA, bankA2)),
			http.StatusConflict, "BANK_ACCOUNT_COMPANY_REQUIRED")
		// null/ausente permitido; cash_session_id + bank_account_id invalid.
		nullApproval := request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-null",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"company_id":%q,"bank_account_id":null}`, newInstallment("payable", &companyA, 200000), companyA))
		assertCashHTTP(t, nullApproval, http.StatusCreated, "")
		if decode(nullApproval)["bank_account_id"] != nil {
			t.Fatalf("bank_account_id null deveria voltar null: %s", nullApproval.Body)
		}
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-invalid-bank",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"bank_account_id":"x"}`, installment)), http.StatusBadRequest, "VALIDATION_ERROR")
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals", "requester", "apr-cash-bank",
			fmt.Sprintf(`{"cash_session_id":%q,"bank_account_id":%q}`, uuid.New(), bankA1)), http.StatusBadRequest, "VALIDATION_ERROR")

		// GET lista, GET detalhe e decisão devolvem bank_account_id.
		list := request(http.MethodGet, "/v1/finance/approvals?kind=payment_release&subject_id="+installment.String(), "requester", "", "")
		assertCashHTTP(t, list, http.StatusOK, "")
		if !strings.Contains(list.Body.String(), `"bank_account_id":"`+bankA1.String()+`"`) {
			t.Fatalf("GET /approvals não devolveu bank_account_id: %s", list.Body)
		}
		detail := request(http.MethodGet, "/v1/finance/approvals/"+approvalID.String(), "requester", "", "")
		assertCashHTTP(t, detail, http.StatusOK, "")
		if decode(detail)["bank_account_id"] != bankA1.String() {
			t.Fatalf("GET /approvals/{id} sem bank_account_id: %s", detail.Body)
		}
		decided := request(http.MethodPost, "/v1/finance/approvals/"+approvalID.String()+"/decision", "decider", "", `{"decision":"approved"}`)
		assertCashHTTP(t, decided, http.StatusOK, "")
		if decode(decided)["bank_account_id"] != bankA1.String() || decode(decided)["status"] != "approved" {
			t.Fatalf("decisão sem bank_account_id/status: %s", decided.Body)
		}
	})

	t.Run("AC-20/21/22: baixa nova recusa conta inativa/legado e replay preserva conta desativada", func(t *testing.T) {
		setThreshold(100000)
		arInstallment := newInstallment("receivable", &companyA, 50000)
		createAR := func(key string, installment uuid.UUID, bank *uuid.UUID) *httptest.ResponseRecorder {
			bankField := ""
			if bank != nil {
				bankField = fmt.Sprintf(`,"bank_account_id":%q`, bank.String())
			}
			return request(http.MethodPost, financePayments, "requester", key,
				fmt.Sprintf(`{"installment_id":%q,"amount_cents":50000,"method":"pix"%s}`, installment, bankField))
		}
		created := createAR("ar-active", arInstallment, &bankA1)
		assertCashHTTP(t, created, http.StatusCreated, "")
		paymentBody := decode(created)
		if paymentBody["bank_account_id"] != bankA1.String() {
			t.Fatalf("payment AR sem bank_account_id: %v", paymentBody)
		}
		paymentID, _ := uuid.Parse(fmt.Sprint(paymentBody["id"]))
		// Desativa a conta depois da baixa: replay idêntico continua 201.
		setBankStatus(bankA1, "inactive")
		replay := createAR("ar-active", arInstallment, &bankA1)
		assertCashHTTP(t, replay, http.StatusCreated, "")
		if decode(replay)["id"] != paymentBody["id"] {
			t.Fatalf("replay AR após desativar conta mudou payment: %s", replay.Body)
		}
		// Nova chave com conta inativa → 409 sem payment.
		inactiveInst := newInstallment("receivable", &companyA, 50000)
		assertCashHTTP(t, createAR("ar-inactive-new", inactiveInst, &bankA1), http.StatusConflict, "BANK_ACCOUNT_INACTIVE")
		if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND installment_id=$2`, tenantA, inactiveInst); got != 0 {
			t.Fatalf("baixa AR com conta inativa gravou payment: %d", got)
		}
		if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND id=$2 AND bank_account_id=$3`, tenantA, paymentID, bankA1); got != 1 {
			t.Fatalf("payment original não manteve bank_account_id: %d", got)
		}
		// Conta inativa também em AP nova e primeira tentativa acima do teto.
		setThreshold(100000)
		apInactive := newInstallment("payable", &companyA, 200000)
		beforeApproval := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`, tenantA)
		assertCashHTTP(t, request(http.MethodPost, financePayments, "requester", "ap-inactive-first",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix","bank_account_id":%q}`, apInactive, bankInactive)),
			http.StatusConflict, "BANK_ACCOUNT_INACTIVE")
		if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`, tenantA); got != beforeApproval {
			t.Fatalf("conta inativa criou pedido de aprovação na primeira tentativa: %d → %d", beforeApproval, got)
		}
		// Título legado sem empresa + conta ativa → 409 COMPANY_REQUIRED (AR e AP).
		legacyAR := newInstallment("receivable", nil, 50000)
		assertCashHTTP(t, createAR("ar-legacy-title", legacyAR, &bankA2), http.StatusConflict, "BANK_ACCOUNT_COMPANY_REQUIRED")
		// Conta legada sem empresa com título com empresa → 403 existente.
		assertCashHTTP(t, createAR("ar-legacy-account", newInstallment("receivable", &companyA, 50000), &bankLegacy), http.StatusForbidden, "FINANCE_SCOPE_DENIED")
		assertCashHTTP(t, createAR("ar-cross-tenant", newInstallment("receivable", &companyA, 50000), &bankOtherTenant), http.StatusNotFound, "FINANCE_REFERENCE_NOT_FOUND")
		assertCashHTTP(t, createAR("ar-wrong-company", newInstallment("receivable", &companyA, 50000), &bankWrongCompany), http.StatusForbidden, "FINANCE_SCOPE_DENIED")
		// Título legado sem conta continua baixando.
		legacyNoBank := newInstallment("receivable", nil, 50000)
		assertCashHTTP(t, createAR("ar-legacy-no-bank", legacyNoBank, nil), http.StatusCreated, "")
		// AP abaixo do teto com conta ativa guarda bank_account_id.
		apBelow := newInstallment("payable", &companyA, 50000)
		below := request(http.MethodPost, financePayments, "requester", "ap-below-bank",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":50000,"method":"pix","bank_account_id":%q}`, apBelow, bankA2))
		assertCashHTTP(t, below, http.StatusCreated, "")
		if decode(below)["bank_account_id"] != bankA2.String() {
			t.Fatalf("payment AP abaixo do teto sem bank_account_id: %s", below.Body)
		}
	})

	t.Run("AC-30/34: replay AP antes do teto, pendente com conta inativa, retomada e requester", func(t *testing.T) {
		setThreshold(100000)
		apInstallment := newInstallment("payable", &companyA, 200000)
		firstBody := func(bank *uuid.UUID) string {
			field := ""
			if bank != nil {
				field = fmt.Sprintf(`,"bank_account_id":%q`, bank.String())
			}
			return fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix"%s}`, apInstallment, field)
		}
		first := request(http.MethodPost, financePayments, "requester", "ap274-k1", firstBody(&bankA2))
		assertCashHTTP(t, first, http.StatusConflict, "APPROVAL_REQUIRED")
		firstEnvelope := decode(first)
		approvalID, _ := uuid.Parse(fmt.Sprint(firstEnvelope["approval_id"]))
		details, _ := firstEnvelope["details"].(map[string]any)
		if approvalID == uuid.Nil || details["bank_account_id"] != bankA2.String() {
			t.Fatalf("APPROVAL_REQUIRED sem approval_id/bank_account_id: %v", firstEnvelope)
		}
		if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1 AND id=$2 AND bank_account_id=$3`, tenantA, approvalID, bankA2); got != 1 {
			t.Fatalf("pedido automático não persistiu bank_account_id: %d", got)
		}
		approvalsBefore := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`, tenantA)
		auditBefore := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_requested'`, tenantA)
		paymentsBefore := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`, tenantA)
		// Desativa conta e aumenta o teto: retry idêntico da mesma chave retorna
		// o approval_id original, sem aprovar/pagar nem consultar teto.
		setBankStatus(bankA2, "inactive")
		setThreshold(300000)
		retry := request(http.MethodPost, financePayments, "requester", "ap274-k1", firstBody(&bankA2))
		assertCashHTTP(t, retry, http.StatusConflict, "APPROVAL_REQUIRED")
		if decode(retry)["approval_id"] != firstEnvelope["approval_id"] {
			t.Fatalf("replay de aprovação pendente mudou approval_id: %s", retry.Body)
		}
		if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`, tenantA); got != approvalsBefore {
			t.Fatalf("replay pendente criou approval nova: %d → %d", approvalsBefore, got)
		}
		if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`, tenantA); got != paymentsBefore {
			t.Fatalf("replay pendente criou payment: %d → %d", paymentsBefore, got)
		}
		if got := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_requested'`, tenantA); got != auditBefore {
			t.Fatalf("replay pendente duplicou auditoria: %d → %d", auditBefore, got)
		}
		// Corpo divergente na mesma chave (valor diverge do pedido pendente) → conflito.
		divergent := request(http.MethodPost, financePayments, "requester", "ap274-k1",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":250000,"method":"pix","bank_account_id":%q}`, apInstallment, bankA2))
		assertCashHTTP(t, divergent, http.StatusConflict, "IDEMPOTENCY_CONFLICT")
		// Chave nova com a conta ainda inativa → 409, sem pedido/pagamento.
		assertCashHTTP(t, request(http.MethodPost, financePayments, "requester", "ap274-k2-inactive",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix","bank_account_id":%q}`, apInstallment, bankA2)),
			http.StatusConflict, "BANK_ACCOUNT_INACTIVE")
		// Aprova o pedido X.
		decision := request(http.MethodPost, "/v1/finance/approvals/"+approvalID.String()+"/decision", "decider", "", `{"decision":"approved"}`)
		assertCashHTTP(t, decision, http.StatusOK, "")
		if decode(decision)["bank_account_id"] != bankA2.String() {
			t.Fatalf("decisão não retornou bank_account_id: %s", decision.Body)
		}
		// Replay do pedido já aprovado devolve 409 APPROVAL_REQUIRED com o
		// approval_id original e o status atual, sem criar payment nem consultar teto.
		afterDecision := request(http.MethodPost, financePayments, "requester", "ap274-k1", firstBody(&bankA2))
		assertCashHTTP(t, afterDecision, http.StatusConflict, "APPROVAL_REQUIRED")
		afterDecisionEnvelope := decode(afterDecision)
		afterDecisionDetails, _ := afterDecisionEnvelope["details"].(map[string]any)
		if afterDecisionEnvelope["approval_id"] != firstEnvelope["approval_id"] || afterDecisionDetails["status"] != "approved" ||
			afterDecisionDetails["bank_account_id"] != bankA2.String() {
			t.Fatalf("replay de pedido aprovado divergente: %s", afterDecision.Body)
		}
		if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND installment_id=$2`, tenantA, apInstallment); got != 0 {
			t.Fatalf("replay de pedido aprovado não deveria gravar payment: %d", got)
		}
		// Retomada com conta ainda inativa no corpo → 409 sem consumir.
		assertCashHTTP(t, request(http.MethodPost, financePayments, "requester", "ap274-k3-inactive",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix","approval_id":%q,"bank_account_id":%q}`, apInstallment, approvalID, bankA2)),
			http.StatusConflict, "BANK_ACCOUNT_INACTIVE")
		// Retomada com conta ativa substituta → 201 e persiste a conta escolhida.
		resumeBody := fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix","approval_id":%q,"bank_account_id":%q}`, apInstallment, approvalID, bankA3)
		resumed := request(http.MethodPost, financePayments, "requester", "ap274-k4-resume", resumeBody)
		assertCashHTTP(t, resumed, http.StatusCreated, "")
		resumedBody := decode(resumed)
		if resumedBody["bank_account_id"] != bankA3.String() || resumedBody["approval_id"] != approvalID.String() {
			t.Fatalf("retomada não persistiu conta/aprovação: %s", resumed.Body)
		}
		paymentID := resumedBody["id"]
		// Replay idêntico após desativar a conta e baixar o teto devolve o mesmo payment.
		setBankStatus(bankA3, "inactive")
		setThreshold(1)
		replay := request(http.MethodPost, financePayments, "requester", "ap274-k4-resume", resumeBody)
		assertCashHTTP(t, replay, http.StatusCreated, "")
		if decode(replay)["id"] != paymentID {
			t.Fatalf("replay de pagamento aprovado mudou payment: %s", replay.Body)
		}
		// Outro usuário com a mesma chave/corpo: APPROVAL_REQUESTER_MISMATCH sem detalhes.
		otherAttempt := request(http.MethodPost, financePayments, "other", "ap274-k4-resume", resumeBody)
		assertCashHTTP(t, otherAttempt, http.StatusForbidden, "APPROVAL_REQUESTER_MISMATCH")
		otherBody := decode(otherAttempt)
		if otherBody["id"] != nil || strings.Contains(otherAttempt.Body.String(), fmt.Sprint(paymentID)) {
			t.Fatalf("erro de requerente vazou dados do pagamento: %s", otherAttempt.Body)
		}
		// Corpo divergente na mesma chave do solicitante → conflito.
		assertCashHTTP(t, request(http.MethodPost, financePayments, "requester", "ap274-k4-resume",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"card","approval_id":%q,"bank_account_id":%q}`, apInstallment, approvalID, bankA3)),
			http.StatusConflict, "IDEMPOTENCY_CONFLICT")
		if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND installment_id=$2`, tenantA, apInstallment); got != 1 {
			t.Fatalf("retomada/replay deveria manter 1 payment: %d", got)
		}

		// Retomada escolhendo explicitamente "sem conta": aprovação persistiu A4,
		// conta A4 é desativada antes da retomada e o corpo omite bank_account_id.
		setThreshold(1)
		apNoAccount := newInstallment("payable", &companyA, 200000)
		requestNoAccount := request(http.MethodPost, financePayments, "requester", "ap274-k5",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix","bank_account_id":%q}`, apNoAccount, bankA4))
		assertCashHTTP(t, requestNoAccount, http.StatusConflict, "APPROVAL_REQUIRED")
		approvalNoAccount := uuid.MustParse(fmt.Sprint(decode(requestNoAccount)["approval_id"]))
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals/"+approvalNoAccount.String()+"/decision", "decider", "", `{"decision":"approved"}`), http.StatusOK, "")
		setBankStatus(bankA4, "inactive")
		resumeNoAccount := request(http.MethodPost, financePayments, "requester", "ap274-k6-resume",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix","approval_id":%q}`, apNoAccount, approvalNoAccount))
		assertCashHTTP(t, resumeNoAccount, http.StatusCreated, "")
		if decode(resumeNoAccount)["bank_account_id"] != nil {
			t.Fatalf("retomada sem conta deveria gravar bank_account_id null: %s", resumeNoAccount.Body)
		}
	})

	t.Run("AC-35: cross-route, concorrência e rollback de auditoria", func(t *testing.T) {
		// Teto alto para o pagamento vencer sem criar aprovação.
		setBankStatus(bankA1, "active")
		setThreshold(300000)
		installmentA := newInstallment("payable", &companyA, 100000)
		paymentBody := fmt.Sprintf(`{"installment_id":%q,"amount_cents":100000,"method":"pix","bank_account_id":%q}`, installmentA, bankA1)
		approvalBody := fmt.Sprintf(`{"installment_id":%q,"amount_cents":100000,"company_id":%q,"bank_account_id":%q}`, installmentA, companyA, bankA1)
		// Ordem 1: payment vence; POST /approvals com a mesma chave conflita.
		paid := request(http.MethodPost, financePayments, "requester", "xroute-1", paymentBody)
		assertCashHTTP(t, paid, http.StatusCreated, "")
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals", "requester", "xroute-1", approvalBody), http.StatusConflict, "IDEMPOTENCY_CONFLICT")
		if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1 AND idempotency_key='xroute-1'`, tenantA); got != 0 {
			t.Fatalf("payment vencedor deveria impedir approval: %d", got)
		}
		if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND idempotency_key='xroute-1'`, tenantA); got != 1 {
			t.Fatalf("payment vencedor deveria existir: %d", got)
		}

		// Ordem 2: approval vence; POST /payments idêntico devolve o approval_id original.
		installmentB := newInstallment("payable", &companyA, 100000)
		approvalB := fmt.Sprintf(`{"installment_id":%q,"amount_cents":100000,"company_id":%q,"bank_account_id":%q}`, installmentB, companyA, bankA1)
		paymentB := fmt.Sprintf(`{"installment_id":%q,"amount_cents":100000,"method":"pix","bank_account_id":%q}`, installmentB, bankA1)
		aprB := request(http.MethodPost, "/v1/finance/approvals", "requester", "xroute-2", approvalB)
		assertCashHTTP(t, aprB, http.StatusCreated, "")
		approvalBID := decode(aprB)["approval_id"]
		payB := request(http.MethodPost, financePayments, "requester", "xroute-2", paymentB)
		assertCashHTTP(t, payB, http.StatusConflict, "APPROVAL_REQUIRED")
		if decode(payB)["approval_id"] != approvalBID {
			t.Fatalf("payments após approval deveria devolver approval_id original: %s", payB.Body)
		}
		if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND idempotency_key='xroute-2'`, tenantA); got != 0 {
			t.Fatalf("approval vencedor não deveria gerar payment: %d", got)
		}
		if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1 AND idempotency_key='xroute-2'`, tenantA); got != 1 {
			t.Fatalf("approval vencedor deveria ser único: %d", got)
		}
		if got := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_requested' AND resource_id=$2`, tenantA, approvalBID); got != 1 {
			t.Fatalf("approval vencedor deveria ter 1 auditoria: %d", got)
		}

		// Concorrência cross-route com a mesma chave/corpo (teto alto): um único
		// desfecho (payment OU approval), nunca ambos, com uma auditoria.
		installmentC := newInstallment("payable", &companyA, 100000)
		approvalC := fmt.Sprintf(`{"installment_id":%q,"amount_cents":100000,"company_id":%q,"bank_account_id":%q}`, installmentC, companyA, bankA1)
		paymentC := fmt.Sprintf(`{"installment_id":%q,"amount_cents":100000,"method":"pix","bank_account_id":%q}`, installmentC, bankA1)
		var wg sync.WaitGroup
		var responses [2]*httptest.ResponseRecorder
		wg.Add(2)
		go func() {
			defer wg.Done()
			responses[0] = request(http.MethodPost, financePayments, "requester", "xroute-conc", paymentC)
		}()
		go func() {
			defer wg.Done()
			responses[1] = request(http.MethodPost, "/v1/finance/approvals", "requester", "xroute-conc", approvalC)
		}()
		wg.Wait()
		paymentsC := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND idempotency_key='xroute-conc'`, tenantA)
		approvalsC := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1 AND idempotency_key='xroute-conc'`, tenantA)
		if paymentsC+approvalsC != 1 {
			t.Fatalf("cross-route concorrente deveria ter 1 desfecho: payments=%d approvals=%d respostas=%d/%s %d/%s",
				paymentsC, approvalsC, responses[0].Code, responses[0].Body, responses[1].Code, responses[1].Body)
		}
		if paymentsC == 1 {
			assertCashHTTP(t, responses[0], http.StatusCreated, "")
			assertCashHTTP(t, responses[1], http.StatusConflict, "IDEMPOTENCY_CONFLICT")
		} else {
			assertCashHTTP(t, responses[1], http.StatusCreated, "")
			assertCashHTTP(t, responses[0], http.StatusConflict, "APPROVAL_REQUIRED")
		}

		// Retries concorrentes da mesma chave no mesmo endpoint (acima do teto):
		// mesmas respostas/approval_id, uma approval e uma auditoria.
		setThreshold(1)
		installmentD := newInstallment("payable", &companyA, 200000)
		bodyD := fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix","bank_account_id":%q}`, installmentD, bankA1)
		responses = [2]*httptest.ResponseRecorder{}
		wg.Add(2)
		for i := 0; i < 2; i++ {
			go func(i int) {
				defer wg.Done()
				responses[i] = request(http.MethodPost, financePayments, "requester", "ap274-conc-appr", bodyD)
			}(i)
		}
		wg.Wait()
		assertCashHTTP(t, responses[0], http.StatusConflict, "APPROVAL_REQUIRED")
		assertCashHTTP(t, responses[1], http.StatusConflict, "APPROVAL_REQUIRED")
		id0 := decode(responses[0])["approval_id"]
		if id0 == nil || id0 != decode(responses[1])["approval_id"] {
			t.Fatalf("retries concorrentes divergiram: %s / %s", responses[0].Body, responses[1].Body)
		}
		if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1 AND idempotency_key='ap274-conc-appr'`, tenantA); got != 1 {
			t.Fatalf("retries concorrentes criaram %d approvals", got)
		}
		if got := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_requested' AND resource_id=$2`, tenantA, id0); got != 1 {
			t.Fatalf("retries concorrentes criaram %d auditorias", got)
		}

		// Retries concorrentes abaixo do teto: um payment/uma auditoria; ambos 201 mesmo ID.
		setThreshold(300000)
		installmentE := newInstallment("payable", &companyA, 100000)
		bodyE := fmt.Sprintf(`{"installment_id":%q,"amount_cents":100000,"method":"pix","bank_account_id":%q}`, installmentE, bankA1)
		responses = [2]*httptest.ResponseRecorder{}
		wg.Add(2)
		for i := 0; i < 2; i++ {
			go func(i int) {
				defer wg.Done()
				responses[i] = request(http.MethodPost, financePayments, "requester", "ap274-conc-pay", bodyE)
			}(i)
		}
		wg.Wait()
		assertCashHTTP(t, responses[0], http.StatusCreated, "")
		assertCashHTTP(t, responses[1], http.StatusCreated, "")
		if decode(responses[0])["id"] != decode(responses[1])["id"] {
			t.Fatalf("retries concorrentes criaram payments diferentes: %s / %s", responses[0].Body, responses[1].Body)
		}
		if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND idempotency_key='ap274-conc-pay'`, tenantA); got != 1 {
			t.Fatalf("retries concorrentes criaram %d payments", got)
		}
		if got := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.installment.settled' AND resource_id=$2`, tenantA, installmentE); got != 1 {
			t.Fatalf("retries concorrentes criaram %d auditorias de baixa", got)
		}

		// Falha forçada de auditoria nos dois ramos (pedido e baixa) faz rollback total.
		dropFail := func() {
			if _, err := admin.Exec(context.Background(), `DROP TRIGGER IF EXISTS force_274_audit_fail ON audit.log;
				DROP FUNCTION IF EXISTS audit.force_274_audit_fail()`); err != nil {
				t.Error(err)
			}
		}
		dropFail()
		if _, err := admin.Exec(ctx, `CREATE FUNCTION audit.force_274_audit_fail() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN RAISE EXCEPTION 'fail audit 274' USING ERRCODE='23514'; END $$;
			CREATE TRIGGER force_274_audit_fail BEFORE INSERT ON audit.log FOR EACH ROW
			WHEN (NEW.tenant_id='`+tenantA.String()+`'::uuid AND NEW.action IN ('finance.payment.approval_requested','finance.installment.settled'))
			EXECUTE FUNCTION audit.force_274_audit_fail()`); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(dropFail)
		setThreshold(1)
		approvalFailInstallment := newInstallment("payable", &companyA, 200000)
		approvalFailBody := fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix","bank_account_id":%q}`, approvalFailInstallment, bankA1)
		beforeFailApprovals := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`, tenantA)
		failedApproval := request(http.MethodPost, financePayments, "requester", "ap274-audit-appr", approvalFailBody)
		if failedApproval.Code < 400 {
			t.Fatalf("falha de auditoria em aprovação retornou sucesso: %d %s", failedApproval.Code, failedApproval.Body)
		}
		if got := count(`SELECT count(*) FROM finance.approval WHERE tenant_id=$1`, tenantA); got != beforeFailApprovals {
			t.Fatalf("rollback de aprovação falhou: %d → %d", beforeFailApprovals, got)
		}
		dropFail()
		retriedApproval := request(http.MethodPost, financePayments, "requester", "ap274-audit-appr", approvalFailBody)
		assertCashHTTP(t, retriedApproval, http.StatusConflict, "APPROVAL_REQUIRED")

		if _, err := admin.Exec(ctx, `CREATE FUNCTION audit.force_274_audit_fail() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN RAISE EXCEPTION 'fail audit 274' USING ERRCODE='23514'; END $$;
			CREATE TRIGGER force_274_audit_fail BEFORE INSERT ON audit.log FOR EACH ROW
			WHEN (NEW.tenant_id='`+tenantA.String()+`'::uuid AND NEW.action IN ('finance.payment.approval_requested','finance.installment.settled'))
			EXECUTE FUNCTION audit.force_274_audit_fail()`); err != nil {
			t.Fatal(err)
		}
		setThreshold(300000)
		paymentFailInstallment := newInstallment("payable", &companyA, 100000)
		paymentFailBody := fmt.Sprintf(`{"installment_id":%q,"amount_cents":100000,"method":"pix","bank_account_id":%q}`, paymentFailInstallment, bankA1)
		beforeFailPayments := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`, tenantA)
		failedPayment := request(http.MethodPost, financePayments, "requester", "ap274-audit-pay", paymentFailBody)
		if failedPayment.Code < 400 {
			t.Fatalf("falha de auditoria em baixa retornou sucesso: %d %s", failedPayment.Code, failedPayment.Body)
		}
		if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1`, tenantA); got != beforeFailPayments {
			t.Fatalf("rollback de baixa falhou: %d → %d", beforeFailPayments, got)
		}
		if got := count(`SELECT count(*) FROM finance.settlement WHERE tenant_id=$1 AND installment_id=$2`, tenantA, paymentFailInstallment); got != 0 {
			t.Fatalf("rollback de baixa deixou settlement: %d", got)
		}
		// Recria trigger só para baixa e testa retomada aprovada com falha de auditoria.
		dropFail()
		setThreshold(1)
		resumeInstallment := newInstallment("payable", &companyA, 200000)
		reqApproval := request(http.MethodPost, financePayments, "requester", "ap274-audit-resume-req",
			fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix","bank_account_id":%q}`, resumeInstallment, bankA1))
		assertCashHTTP(t, reqApproval, http.StatusConflict, "APPROVAL_REQUIRED")
		resumeApprovalID := uuid.MustParse(fmt.Sprint(decode(reqApproval)["approval_id"]))
		assertCashHTTP(t, request(http.MethodPost, "/v1/finance/approvals/"+resumeApprovalID.String()+"/decision", "decider", "", `{"decision":"approved"}`), http.StatusOK, "")
		if _, err := admin.Exec(ctx, `CREATE FUNCTION audit.force_274_audit_fail() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN RAISE EXCEPTION 'fail audit 274' USING ERRCODE='23514'; END $$;
			CREATE TRIGGER force_274_audit_fail BEFORE INSERT ON audit.log FOR EACH ROW
			WHEN (NEW.tenant_id='`+tenantA.String()+`'::uuid AND NEW.action='finance.installment.settled')
			EXECUTE FUNCTION audit.force_274_audit_fail()`); err != nil {
			t.Fatal(err)
		}
		resumeBody := fmt.Sprintf(`{"installment_id":%q,"amount_cents":200000,"method":"pix","approval_id":%q,"bank_account_id":%q}`, resumeInstallment, resumeApprovalID, bankA1)
		if failed := request(http.MethodPost, financePayments, "requester", "ap274-audit-resume", resumeBody); failed.Code < 400 {
			t.Fatalf("falha de auditoria na retomada retornou sucesso: %d %s", failed.Code, failed.Body)
		}
		if got := count(`SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND installment_id=$2`, tenantA, resumeInstallment); got != 0 {
			t.Fatalf("rollback da retomada deixou payment: %d", got)
		}
		dropFail()
		assertCashHTTP(t, request(http.MethodPost, financePayments, "requester", "ap274-audit-resume", resumeBody), http.StatusCreated, "")
	})
}
