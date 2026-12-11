package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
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

// TestFinancePaymentThresholdsHTTP_FIN03G cobre a vigência inclusiva do teto
// (FIN-03G) e os seis casos HTTP que faltavam no parecer da FIN-03F:
//
//	a) configurar teto exige finance:configure_approval_threshold e não
//	   concede aprovar; aprovar exige finance:approve_payment e não configura;
//	b) PATCH de id inexistente → 404 (não 500);
//	c) usuário de outro tenant com permissão válida no próprio tenant → 404
//	   sem vazar nem alterar o dado alheio;
//	d) teto tenant-wide (company_id nulo) e precedência do teto da empresa;
//	e) valid_to inclusivo: vale durante todo o dia e deixa de valer no dia
//	   seguinte;
//	f) corrida de sobreposição de vigência: um 201 e um 409, nunca dois.
//
// Roda o handler HTTP real contra Postgres como amparius_app
// (NOSUPERUSER/NOBYPASSRLS); sem os DSNs de teste, faz SKIP antes de criar
// qualquer dado.
func TestFinancePaymentThresholdsHTTP_FIN03G(t *testing.T) {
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
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if _, err := adminPool.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,'economic_group','active')`,
			tenant, "FIN03G-"+tenant.String(), "doc-"+tenant.String()); err != nil {
			t.Fatalf("criar tenant de teste: %v", err)
		}
	}

	// O papel de aplicação precisa ser sem SUPERUSER/BYPASSRLS para o teste
	// valer como prova de RLS.
	var role string
	var superuser, bypass bool
	if err := database.WithTenantTx(db.WithTenant(ctx, tenantA), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&role, &superuser, &bypass)
	}); err != nil || role != "amparius_app" || superuser || bypass {
		t.Fatalf("papel de teste: %s superuser=%v bypass=%v err=%v", role, superuser, bypass, err)
	}

	// Uma empresa por cenário evita que o EXCLUDE de vigência de um caso
	// interfira no outro.
	companies := map[string]uuid.UUID{"A": uuid.New(), "B": uuid.New(), "C": uuid.New(), "D": uuid.New(), "BT": uuid.New()}
	for code, company := range companies {
		tenant := tenantA
		if code == "BT" {
			tenant = tenantB
		}
		if _, err := adminPool.Exec(ctx, `
			INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
			VALUES ($1,$2,$3,$4,'funeral','active')`,
			company, tenant, "cnpj-fin03g-"+code+"-"+company.String(), "FIN03G Empresa "+code); err != nil {
			t.Fatalf("criar empresa %s: %v", code, err)
		}
	}
	companyA, companyB, companyC, companyD, companyBT := companies["A"], companies["B"], companies["C"], companies["D"], companies["BT"]

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr != nil {
			t.Errorf("cleanup FIN-03G: %v", cleanupErr)
			return
		}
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
		if cleanupErr != nil {
			t.Errorf("cleanup FIN-03G: %v", cleanupErr)
		}
	})

	ctxA := testFinanceScope(db.WithTenant(ctx, tenantA))
	requesterID, approverID, configurerID, outsiderID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.app_user (id,tenant_id,email,name,status) VALUES
		($1,$2,'requester@fin03g.teste','requester','active'),
		($3,$2,'approver@fin03g.teste','approver','active'),
		($4,$2,'configurer@fin03g.teste','configurer','active')`,
		requesterID, tenantA, approverID, configurerID); err != nil {
		t.Fatal(err)
	}
	if _, err := adminPool.Exec(ctx, `INSERT INTO identity.app_user (id,tenant_id,email,name,status) VALUES
		($1,$2,'outsider@fin03g.teste','outsider','active')`, outsiderID, tenantB); err != nil {
		t.Fatal(err)
	}

	// Grupos com permissões estritamente separadas: nenhum usuário acumula
	// configurar e aprovar, para provar que as duas permissões são
	// independentes.
	groupPermissions := map[string][]string{
		"fin03g-requester":  {"finance:read", "finance:write"},
		"fin03g-approver":   {"finance:read", "finance:write", "finance:approve_payment"},
		"fin03g-configurer": {"finance:read", "finance:write", "finance:configure_approval_threshold"},
		"fin03g-outsider":   {"finance:read", "finance:write", "finance:approve_payment", "finance:configure_approval_threshold"},
	}
	userByGroup := map[string]uuid.UUID{
		"fin03g-requester":  requesterID,
		"fin03g-approver":   approverID,
		"fin03g-configurer": configurerID,
		"fin03g-outsider":   outsiderID,
	}
	for code, permissions := range groupPermissions {
		tenant := tenantA
		if code == "fin03g-outsider" {
			tenant = tenantB
		}
		var groupID uuid.UUID
		if err := adminPool.QueryRow(ctx, `
			INSERT INTO identity.access_group (tenant_id, code, name, system_group)
			VALUES ($1,$2,$2,false) RETURNING id`, tenant, code).Scan(&groupID); err != nil {
			t.Fatalf("criar grupo %s: %v", code, err)
		}
		for _, permission := range permissions {
			moduleCode, action, _ := strings.Cut(permission, ":")
			if _, err := adminPool.Exec(ctx, `
				INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
				VALUES ($1,$2,$3,$4,NULL,'all')`, tenant, groupID, moduleCode, action); err != nil {
				t.Fatalf("conceder %s: %v", permission, err)
			}
		}
		if _, err := adminPool.Exec(ctx, `
			INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
			VALUES ($1,$2,$3,NULL)`, tenant, userByGroup[code], groupID); err != nil {
			t.Fatalf("vincular grupo %s: %v", code, err)
		}
	}

	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	requesterPrincipal := auth.Principal{Subject: "requester", TenantID: tenantA, UserID: requesterID, CompanyID: companyA, MFAAuthenticated: true}
	// A empresa ativa do principal define o escopo do teto consultado na baixa;
	// um token por empresa cobre os cenários de vigência sem misturar escopos.
	requesterBPrincipal := requesterPrincipal
	requesterBPrincipal.Subject, requesterBPrincipal.CompanyID = "requester-b", companyB
	requesterCPrincipal := requesterPrincipal
	requesterCPrincipal.Subject, requesterCPrincipal.CompanyID = "requester-c", companyC
	approverPrincipal := requesterPrincipal
	approverPrincipal.Subject, approverPrincipal.UserID = "approver", approverID
	configurerPrincipal := requesterPrincipal
	configurerPrincipal.Subject, configurerPrincipal.UserID = "configurer", configurerID
	outsiderPrincipal := auth.Principal{Subject: "outsider", TenantID: tenantB, UserID: outsiderID, CompanyID: companyBT, MFAAuthenticated: true}
	gate := thresholdTestGate{
		cashTestGate: cashTestGate{
			"Bearer requester":   requesterPrincipal,
			"Bearer requester-b": requesterBPrincipal,
			"Bearer requester-c": requesterCPrincipal,
			"Bearer approver":    approverPrincipal,
			"Bearer configurer":  configurerPrincipal,
			"Bearer outsider":    outsiderPrincipal,
		},
		resolver: identities,
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator:       gate,
		AuthenticatedRoutes: append(scopedAuthenticatedRoutes(repository, identities), scopedApprovalRoutes(repository)...),
	}).Handler()
	const thresholds = "/v1/finance/payment-thresholds"

	type thresholdResponse struct {
		ID        uuid.UUID `json:"id"`
		CompanyID *string   `json:"company_id"`
		Version   int       `json:"version"`
		ValidFrom string    `json:"valid_from"`
		ValidTo   *string   `json:"valid_to"`
	}
	createThreshold := func(token, companyID, amount, from string, validTo *string, status int, code string) thresholdResponse {
		t.Helper()
		body := `{"amount_cents":` + amount + `,"valid_from":"` + from + `"`
		if companyID != "" {
			body += `,"company_id":"` + companyID + `"`
		}
		if validTo != nil {
			body += `,"valid_to":"` + *validTo + `"`
		}
		body += "}"
		res := cashHTTPRequest(ctx, handler, "POST", thresholds, token, "", body)
		assertCashHTTP(t, res, status, code)
		var item thresholdResponse
		if status == 201 {
			if err := json.Unmarshal(res.Body.Bytes(), &item); err != nil || item.ID == uuid.Nil || item.Version != 1 {
				t.Fatalf("teto criado: %s (%v)", res.Body, err)
			}
		}
		return item
	}
	endThreshold := func(token, id string, validTo string, expectedVersion, status int, code string) {
		t.Helper()
		assertCashHTTP(t, cashHTTPRequest(ctx, handler, "PATCH", thresholds+"/"+id, token, "",
			`{"valid_to":"`+validTo+`","expected_version":`+strconv.Itoa(expectedVersion)+`}`), status, code)
	}
	newPayable := func(amountCents int64) uuid.UUID {
		t.Helper()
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
	pay := func(token, key string, installmentID uuid.UUID, amountCents int64, paidAt string) *httptest.ResponseRecorder {
		t.Helper()
		body := `{"installment_id":"` + installmentID.String() + `","amount_cents":` + strconv.FormatInt(amountCents, 10) + `,"method":"pix"`
		if paidAt != "" {
			body += `,"paid_at":"` + paidAt + `"`
		}
		body += "}"
		return cashHTTPRequest(ctx, handler, "POST", financePayments, token, key, body)
	}
	decide := func(token, approvalID, decision string, status int, code string) {
		t.Helper()
		assertCashHTTP(t, cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+approvalID+"/decision",
			token, "", `{"decision":"`+decision+`"}`), status, code)
	}

	// (a) Separação configurar × aprovar.
	configured := createThreshold("configurer", companyA.String(), "50000", "2026-06-01", nil, 201, "")
	createThreshold("approver", companyA.String(), "60000", "2026-07-01", nil, 403, "PERMISSION_DENIED")
	endThreshold("approver", configured.ID.String(), "2026-06-30", 1, 403, "PERMISSION_DENIED")
	endThreshold("configurer", configured.ID.String(), "2026-06-30", 1, 200, "")

	// (b) PATCH de id inexistente → 404 (não 500).
	endThreshold("configurer", uuid.New().String(), "2026-06-30", 1, 404, "FINANCE_REFERENCE_NOT_FOUND")

	// (c) Outro tenant, com permissão válida no próprio tenant, tenta encerrar
	// o teto alheio: 404 e nada muda.
	endThreshold("outsider", configured.ID.String(), "2026-06-20", 2, 404, "FINANCE_REFERENCE_NOT_FOUND")
	var preservedValidTo time.Time
	var preservedVersion int
	if err := adminPool.QueryRow(ctx, `SELECT valid_to, version FROM finance.payment_threshold WHERE id=$1`, configured.ID).
		Scan(&preservedValidTo, &preservedVersion); err != nil {
		t.Fatal(err)
	}
	if preservedValidTo.Format("2006-01-02") != "2026-06-30" || preservedVersion != 2 {
		t.Fatalf("teto de outro tenant foi alterado: valid_to=%s version=%d", preservedValidTo.Format("2006-01-02"), preservedVersion)
	}

	// Aprovação de pagamento acima do teto: o configurador não decide; o
	// aprovador decide.
	aboveThreshold := newPayable(200000)
	res := pay("requester", "fin03g-above", aboveThreshold, 200000, "2026-06-15T12:00:00Z")
	assertCashHTTP(t, res, 409, "APPROVAL_REQUIRED")
	var approvalBody struct {
		ApprovalID string `json:"approval_id"`
	}
	if err := json.Unmarshal(res.Body.Bytes(), &approvalBody); err != nil || approvalBody.ApprovalID == "" {
		t.Fatalf("resposta 409 sem approval_id: %s (%v)", res.Body, err)
	}
	decide("configurer", approvalBody.ApprovalID, "approved", 403, "PERMISSION_DENIED")
	decide("approver", approvalBody.ApprovalID, "approved", 200, "")

	// (e) valid_to inclusivo no dia civil de America/Sao_Paulo: vale até
	// 23:59:59 BRT do próprio dia e deixa de valer às 00:00 BRT do dia
	// seguinte, mesmo quando em UTC já é o dia seguinte.
	singleDay := "2026-03-10"
	createThreshold("configurer", companyB.String(), "50000", singleDay, &singleDay, 201, "")
	// 23:59:59 BRT do próprio valid_to ainda vale (limite inclusivo local).
	res = pay("requester-b", "fin03g-last-second", newPayable(50000), 50000, "2026-03-10T23:59:59-03:00")
	assertCashHTTP(t, res, 201, "")
	// 2026-03-11T02:00Z já é dia 11 em UTC, mas ainda é 23:00 BRT do dia 10:
	// continua valendo — o fuso local não antecipa o corte.
	res = pay("requester-b", "fin03g-utc-next-day", newPayable(50000), 50000, "2026-03-11T02:00:00Z")
	assertCashHTTP(t, res, 201, "")
	// 00:00:00 BRT do dia seguinte: o teto deixa de valer (fail-closed).
	res = pay("requester-b", "fin03g-next-day", newPayable(50000), 50000, "2026-03-11T00:00:00-03:00")
	assertCashHTTP(t, res, 409, "APPROVAL_REQUIRED")

	// (d) Teto tenant-wide (company_id nulo) e precedência do teto da empresa.
	tenantWide := createThreshold("configurer", "", "10000", "2026-04-01", stringPtr("2026-04-30"), 201, "")
	if tenantWide.CompanyID != nil {
		t.Fatalf("teto tenant-wide deveria ter company_id nulo: %+v", tenantWide)
	}
	companyThreshold := createThreshold("configurer", companyC.String(), "100000", "2026-04-01", stringPtr("2026-04-30"), 201, "")
	res = pay("requester-c", "fin03g-precedence-company", newPayable(50000), 50000, "2026-04-15T09:00:00Z")
	assertCashHTTP(t, res, 201, "")
	endThreshold("configurer", companyThreshold.ID.String(), "2026-04-14", 1, 200, "")
	res = pay("requester-c", "fin03g-precedence-tenant", newPayable(50000), 50000, "2026-04-15T09:00:00Z")
	assertCashHTTP(t, res, 409, "APPROVAL_REQUIRED")

	// (f) Corrida de sobreposição: duas criações simultâneas no mesmo escopo
	// → um 201 e um 409, nunca dois vigentes.
	type raceResult struct {
		status int
		code   string
	}
	results := make(chan raceResult, 2)
	var wg sync.WaitGroup
	for _, amount := range []string{"60000", "70000"} {
		wg.Add(1)
		go func(amount string) {
			defer wg.Done()
			body := `{"company_id":"` + companyD.String() + `","amount_cents":` + amount + `,"valid_from":"2026-05-01","valid_to":"2026-05-31"}`
			response := cashHTTPRequest(ctx, handler, "POST", thresholds, "configurer", "", body)
			var parsed struct {
				Code string `json:"code"`
			}
			_ = json.Unmarshal(response.Body.Bytes(), &parsed)
			results <- raceResult{status: response.Code, code: parsed.Code}
		}(amount)
	}
	wg.Wait()
	close(results)
	var statuses []int
	var codes []string
	for result := range results {
		statuses = append(statuses, result.status)
		if result.code != "" {
			codes = append(codes, result.code)
		}
	}
	sort.Ints(statuses)
	if len(statuses) != 2 || statuses[0] != 201 || statuses[1] != 409 {
		t.Fatalf("corrida deveria dar 201 e 409, obteve %v (códigos %v)", statuses, codes)
	}
	if len(codes) != 1 || codes[0] != "PAYMENT_THRESHOLD_OVERLAP" {
		t.Fatalf("409 da corrida deveria ser PAYMENT_THRESHOLD_OVERLAP, obteve %v", codes)
	}
	var active int
	if err := adminPool.QueryRow(ctx, `SELECT count(*) FROM finance.payment_threshold WHERE tenant_id=$1 AND company_id=$2`, tenantA, companyD).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if active != 1 {
		t.Fatalf("corrida deixou %d tetos vigentes para a empresa D, esperado 1", active)
	}
}

func stringPtr(value string) *string { return &value }
