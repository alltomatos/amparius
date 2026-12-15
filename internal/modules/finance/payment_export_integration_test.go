package finance_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/modules/party"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var paymentExportExpectedHeader = []string{
	"id", "installment_id", "title_id", "company_id", "direction", "party_id", "party_name",
	"amount_cents", "principal_amount_cents", "paid_at", "method", "reference",
	"bank_account_id", "cash_session_id", "settlement_id", "payment_amount_cents",
	"principal_before_cents", "principal_after_cents", "penalty_total_cents", "interest_total_cents",
	"discount_total_cents", "penalty_paid_cents", "interest_paid_cents", "principal_paid_cents",
	"principal_written_off_cents", "charges_paid_cents", "total_due_cents", "days_late", "grace_days",
	"rule_id", "rule_version", "interest_from", "computed_at", "reversed",
	"reversal_id", "reversal_reason_code", "reversed_cents", "principal_restored_cents", "reversed_at",
}

type parsedPaymentCSV struct {
	header []string
	rows   [][]string
	index  map[string]int
}

func parsePaymentCSV(t *testing.T, body []byte) parsedPaymentCSV {
	t.Helper()
	if !bytes.HasPrefix(body, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatalf("CSV sem BOM UTF-8: primeiros bytes %x", body[:minInt(8, len(body))])
	}
	reader := csv.NewReader(strings.NewReader(string(body[3:])))
	reader.Comma = ';'
	reader.FieldsPerRecord = 0
	records, err := reader.ReadAll()
	if err != nil {
		t.Fatalf("CSV inválido: %v\n%s", err, body)
	}
	if len(records) == 0 {
		t.Fatal("CSV sem cabeçalho")
	}
	header := records[0]
	if len(header) != len(paymentExportExpectedHeader) {
		t.Fatalf("cabeçalho com %d colunas, esperado %d: %v", len(header), len(paymentExportExpectedHeader), header)
	}
	for i, want := range paymentExportExpectedHeader {
		if header[i] != want {
			t.Fatalf("coluna %d = %q, esperado %q (header=%v)", i, header[i], want, header)
		}
	}
	index := make(map[string]int, len(header))
	for i, name := range header {
		index[name] = i
	}
	return parsedPaymentCSV{header: header, rows: records[1:], index: index}
}

func (p parsedPaymentCSV) byID(t *testing.T) map[string][]string {
	t.Helper()
	result := make(map[string][]string, len(p.rows))
	for _, row := range p.rows {
		id := row[p.index["id"]]
		if _, exists := result[id]; exists {
			t.Fatalf("id duplicado no CSV: %s", id)
		}
		result[id] = row
	}
	return result
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

type paymentExportScopeResolver struct {
	scopes map[uuid.UUID]platformauth.FinanceCompanyScope
}

func (r paymentExportScopeResolver) ResolveFinanceCompanyScope(_ context.Context, _ uuid.UUID, userID uuid.UUID) (platformauth.FinanceCompanyScope, error) {
	scope, ok := r.scopes[userID]
	if !ok {
		return platformauth.FinanceCompanyScope{}, errors.New("escopo não configurado")
	}
	return scope, nil
}

func TestFinancePaymentsExportCSVPostgres(t *testing.T) {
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
	if err := admin.Ping(ctx); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	parties, err := party.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	outboxRepo, err := outbox.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := finance.NewRepository(database,
		finance.WithPartyNameResolver(parties), finance.WithPartyExistenceResolver(parties),
		finance.WithOutboxEvents(outboxRepo))
	if err != nil {
		t.Fatal(err)
	}

	tenantT := uuid.Must(uuid.NewV7())
	tenantOther := uuid.Must(uuid.NewV7())
	tenantsToClean := []uuid.UUID{tenantT, tenantOther}
	for _, tenantID := range []uuid.UUID{tenantT, tenantOther} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
			tenantID, "EXP270 "+tenantID.String(), "exp270-"+tenantID.String(), "economic_group", "active"); err != nil {
			t.Fatalf("criar tenant: %v", err)
		}
	}
	newCompany := func(tenantID uuid.UUID, label string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id,document,name,kind,status)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			tenantID, "cnpj-exp270-"+label+"-"+uuid.NewString(), "EXP270 "+label, "funeral", "active").Scan(&id); err != nil {
			t.Fatalf("criar empresa: %v", err)
		}
		return id
	}
	companyA := newCompany(tenantT, "A")
	companyB := newCompany(tenantT, "B")
	companyD := newCompany(tenantOther, "D")

	ownerUserID := uuid.Must(uuid.NewV7())
	restrictedUserID := uuid.Must(uuid.NewV7())
	noReadUserID := uuid.Must(uuid.NewV7())
	otherUserID := uuid.Must(uuid.NewV7())
	for _, user := range []struct {
		id     uuid.UUID
		tenant uuid.UUID
		sub    string
	}{
		{ownerUserID, tenantT, "exp270-owner"},
		{restrictedUserID, tenantT, "exp270-restricted"},
		{noReadUserID, tenantT, "exp270-noread"},
		{otherUserID, tenantOther, "exp270-other"},
	} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.app_user
			(id,tenant_id,email,name,status,mfa_enabled,auth_subject,finance_scope)
			VALUES ($1,$2,$3,$4,'active',true,$5,'global')`,
			user.id, user.tenant, user.sub+"@example.test", "Usuário "+user.sub, user.sub); err != nil {
			t.Fatalf("criar app_user: %v", err)
		}
	}

	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		disable := []string{
			"ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.payment_reversal DISABLE TRIGGER payment_reversal_append_only",
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
		}
		enable := []string{
			"ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.payment_reversal ENABLE TRIGGER payment_reversal_append_only",
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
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
		for _, statement := range []string{
			"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment_reversal WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.charge_rule WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM party.party WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_finance_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
		} {
			if _, err := tx.Exec(cleanupCtx, statement, tenantsToClean); err != nil {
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

	baseT := db.WithTenant(ctx, tenantT)
	globalT := platformauth.WithFinanceScope(baseT, platformauth.FinanceCompanyScope{Global: true})
	baseOther := db.WithTenant(ctx, tenantOther)
	globalOther := platformauth.WithFinanceScope(baseOther, platformauth.FinanceCompanyScope{Global: true})

	partnerName := `=SOMA(A1;B1);"Teste"`
	partnerID := uuid.Must(uuid.NewV7())
	if err := database.WithTenantTx(baseT, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'person',$3,'active')`,
			partnerID, tenantT, partnerName)
		return err
	}); err != nil {
		t.Fatalf("criar contraparte: %v", err)
	}
	if _, err := repo.CreateChargeRule(globalT, finance.ChargeRule{
		Direction: "payable", CompanyID: companyA,
		DailyInterestRateMicros: 1000, PenaltyRateMicros: 20000, DiscountRateMicros: 0, GraceDays: 0,
		ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("criar regra: %v", err)
	}

	newTitleAndInstallment := func(scopeCtx context.Context, companyID, partyID uuid.UUID, direction string, amountCents int64, dueDate time.Time) (finance.Title, finance.Installment) {
		t.Helper()
		title, err := repo.CreateTitle(scopeCtx, finance.Title{Direction: direction, PartyID: partyID, CompanyID: companyID,
			AmountCents: amountCents, DueDate: dueDate, Status: "open", Origin: "manual"})
		if err != nil {
			t.Fatalf("criar título: %v", err)
		}
		inst, err := repo.CreateInstallment(scopeCtx, finance.Installment{TitleID: title.ID, Number: 1,
			AmountCents: amountCents, DueDate: dueDate, Status: "open"})
		if err != nil {
			t.Fatalf("criar parcela: %v", err)
		}
		return title, inst
	}
	settle := func(scopeCtx context.Context, key string, instID uuid.UUID, amount int64, paidAt time.Time, method, reference string) (finance.Payment, finance.Settlement) {
		t.Helper()
		payment, settlement, err := repo.SettleInstallment(scopeCtx, key, instID, amount, paidAt, method, reference, uuid.Nil, uuid.Nil)
		if err != nil {
			t.Fatalf("baixar %s: %v", key, err)
		}
		return payment, settlement
	}

	// p1: 2026-12-04 23:59:59 BRT (= 2026-12-05 02:59:59 UTC); reference e
	// party_name com fórmulas/ponto-e-vírgula/aspas.
	_, p1Inst := newTitleAndInstallment(globalT, companyA, partnerID, "receivable", 10000,
		time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
	p1Payment, p1Settlement := settle(globalT, "exp270-settle-p1", p1Inst.ID, 10000,
		time.Date(2026, 12, 5, 2, 59, 59, 0, time.UTC), "pix", "=1+1")

	// p2: meia-noite civil de 2026-12-05 em SP, a pagar com multa/juros.
	p2Title, p2Inst := newTitleAndInstallment(globalT, companyA, partnerID, "payable", 25000,
		time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	p2PaidAt := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
	p2Preview, _, err := repo.PreviewInstallmentSettlement(globalT, p2Title.ID, p2Inst.ID, nil, p2PaidAt)
	if err != nil || p2Preview.PenaltyTotal <= 0 || p2Preview.InterestTotal <= 0 {
		t.Fatalf("prévia p2 inesperada: %+v err=%v", p2Preview, err)
	}
	p2Payment, p2Settlement := settle(globalT, "exp270-settle-p2", p2Inst.ID, p2Preview.TotalDue, p2PaidAt, "cash", "")

	// p3: companyB, sem contraparte, referência com ; e aspas.
	_, p3Inst := newTitleAndInstallment(globalT, companyB, uuid.Nil, "receivable", 5000,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	p3Payment, _ := settle(globalT, "exp270-settle-p3", p3Inst.ID, 5000,
		time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC), "bank_transfer", `PIX; "A"`)

	// p4: companyA, recebível e depois estornado (colunas de estorno).
	_, p4Inst := newTitleAndInstallment(globalT, companyA, partnerID, "receivable", 4000,
		time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC))
	p4Payment, p4Settlement := settle(globalT, "exp270-settle-p4", p4Inst.ID, 4000,
		time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC), "card", "")
	p4Reversal, err := repo.ReversePayment(globalT, "exp270-rev-p4", p4Payment.ID, ownerUserID, "duplicidade", "nota-export-pii@example.com")
	if err != nil {
		t.Fatalf("estornar p4: %v", err)
	}

	// p5: legado sem CNPJ e sem settlement.
	_, p5Inst := newTitleAndInstallment(globalT, uuid.Nil, partnerID, "payable", 7000,
		time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC))
	p5Payment, err := repo.CreatePaymentIdempotent(globalT, "exp270-legacy-p5", finance.Payment{
		InstallmentID: p5Inst.ID, AmountCents: 7000,
		PaidAt: time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC), Method: "boleto", Reference: "LEGADO-270",
	})
	if err != nil {
		t.Fatalf("criar legado p5: %v", err)
	}

	// outro tenant: nunca pode aparecer.
	_, otherInst := newTitleAndInstallment(globalOther, companyD, uuid.Nil, "receivable", 9900,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	otherPayment, _ := settle(globalOther, "exp270-settle-other", otherInst.ID, 9900,
		time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC), "pix", "")

	// Borda HTTP real com RequireFinanceScope e permissões.
	owner := platformauth.Principal{Subject: "owner", UserID: ownerUserID, TenantID: tenantT, CompanyID: companyA, MFAAuthenticated: true}
	restricted := platformauth.Principal{Subject: "restricted", UserID: restrictedUserID, TenantID: tenantT, CompanyID: companyB, MFAAuthenticated: true}
	restrictedOutside := restricted
	restrictedOutside.Subject = "restricted-outside"
	restrictedOutside.CompanyID = companyA
	noRead := platformauth.Principal{Subject: "no-read", UserID: noReadUserID, TenantID: tenantT, CompanyID: companyA, MFAAuthenticated: true}
	other := platformauth.Principal{Subject: "other", UserID: otherUserID, TenantID: tenantOther, CompanyID: companyD, MFAAuthenticated: true}
	gate := permissionGate{
		principals: map[string]platformauth.Principal{
			"Bearer owner": owner, "Bearer restricted": restricted, "Bearer restricted-outside": restrictedOutside,
			"Bearer no-read": noRead, "Bearer other": other,
		},
		allowed: map[string]map[platformauth.Permission]bool{
			"owner":              {platformauth.PermissionFinanceRead: true, platformauth.PermissionFinanceWrite: true},
			"restricted":         {platformauth.PermissionFinanceRead: true},
			"restricted-outside": {platformauth.PermissionFinanceRead: true},
			"no-read":            {platformauth.PermissionPartyRead: true},
			"other":              {platformauth.PermissionFinanceRead: true},
		},
	}
	resolver := paymentExportScopeResolver{scopes: map[uuid.UUID]platformauth.FinanceCompanyScope{
		ownerUserID:      {Global: true},
		restrictedUserID: {CompanyIDs: []uuid.UUID{companyB}},
		noReadUserID:     {Global: true},
		otherUserID:      {Global: true},
	}}
	routes := finance.AuthenticatedRoutes(repo)
	for i := range routes {
		routes[i].Handler = platformauth.RequireFinanceScope(resolver)(routes[i].Handler)
	}
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator: gate, AuthenticatedRoutes: routes,
	}).Handler()
	noScopeHandler := httpserver.New(slog.New(slog.NewJSONHandler(io.Discard, nil)), httpserver.Options{
		Authenticator: gate, AuthenticatedRoutes: finance.AuthenticatedRoutes(repo),
	}).Handler()

	do := func(h http.Handler, path, token string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	exportPath := "/v1/finance/payments/export.csv"

	// 401/403/400/403 de escopo/503 sem escopo: nada de CSV nem auditoria.
	for _, tc := range []struct {
		name, path, token, code string
		status                  int
		h                       http.Handler
	}{
		{"sem token", exportPath, "", "AUTHENTICATION_REQUIRED", http.StatusUnauthorized, handler},
		{"sem finance:read", exportPath, "no-read", "PERMISSION_DENIED", http.StatusForbidden, handler},
		{"empresa ativa fora do escopo", exportPath, "restricted-outside", "FINANCE_SCOPE_DENIED", http.StatusForbidden, handler},
		{"limit rejeitado", exportPath + "?limit=10", "owner", "VALIDATION_ERROR", http.StatusBadRequest, handler},
		{"method inválido", exportPath + "?method=cheque", "owner", "VALIDATION_ERROR", http.StatusBadRequest, handler},
		{"company_id inválido", exportPath + "?company_id=nao-uuid", "owner", "VALIDATION_ERROR", http.StatusBadRequest, handler},
		{"parâmetro desconhecido", exportPath + "?unknown=1", "owner", "VALIDATION_ERROR", http.StatusBadRequest, handler},
		{"sem escopo financeiro", exportPath, "owner", "FINANCE_SCOPE_UNAVAILABLE", http.StatusServiceUnavailable, noScopeHandler},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := do(tc.h, tc.path, tc.token)
			assertCashHTTP(t, res, tc.status, tc.code)
			if got := res.Header().Get("Content-Disposition"); got != "" {
				t.Fatalf("erro não deveria emitir CSV: %q", got)
			}
		})
	}
	var exportAuditCount int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payments.exported'`,
		tenantT).Scan(&exportAuditCount); err != nil || exportAuditCount != 0 {
		t.Fatalf("erros não podem auditar exportação: count=%d err=%v", exportAuditCount, err)
	}

	assertExportHeaders := func(t *testing.T, res *httptest.ResponseRecorder) time.Time {
		t.Helper()
		if res.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", res.Code, res.Body)
		}
		if got := res.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
			t.Fatalf("Content-Type = %q", got)
		}
		generatedRaw := res.Header().Get("X-Export-Generated-At")
		generatedAt, err := time.Parse(time.RFC3339Nano, generatedRaw)
		if err != nil || !strings.HasSuffix(generatedRaw, "Z") {
			t.Fatalf("X-Export-Generated-At inválido: %q err=%v", generatedRaw, err)
		}
		loc, err := time.LoadLocation("America/Sao_Paulo")
		if err != nil {
			t.Fatal(err)
		}
		wantDisposition := `attachment; filename="pagamentos-` + generatedAt.In(loc).Format("2006-01-02") + `.csv"`
		if got := res.Header().Get("Content-Disposition"); got != wantDisposition {
			t.Fatalf("Content-Disposition = %q, esperado %q", got, wantDisposition)
		}
		return generatedAt
	}

	// --- Exportação global completa: conteúdo, ordem, centavos, quoting e
	// neutralização de fórmulas; coerência com a lista (#269). ---------------
	globalList := do(handler, "/v1/finance/payments", "owner")
	if globalList.Code != http.StatusOK {
		t.Fatalf("GET lista: %d %s", globalList.Code, globalList.Body)
	}
	var listBody struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(globalList.Body.Bytes(), &listBody); err != nil {
		t.Fatal(err)
	}
	var listSum int64
	for _, item := range listBody.Items {
		listSum += int64(item["amount_cents"].(float64))
	}
	outboxBeforeExport := countTableRows(t, ctx, admin, "outbox.event", tenantT)

	globalRes := do(handler, exportPath, "owner")
	assertExportHeaders(t, globalRes)
	globalCSV := parsePaymentCSV(t, globalRes.Body.Bytes())
	if len(globalCSV.rows) != len(listBody.Items) || len(globalCSV.rows) != 5 {
		t.Fatalf("CSV global: %d linhas, lista %d linhas, esperado 5", len(globalCSV.rows), len(listBody.Items))
	}
	globalByID := globalCSV.byID(t)
	for _, forbidden := range []string{otherPayment.ID.String()} {
		if _, ok := globalByID[forbidden]; ok {
			t.Fatalf("CSV global vazou pagamento de outro tenant: %s", forbidden)
		}
	}
	var csvSum int64
	for _, row := range globalCSV.rows {
		var amount int64
		if _, err := fmt.Sscan(row[globalCSV.index["amount_cents"]], &amount); err != nil {
			t.Fatalf("amount_cents inválido: %q", row[globalCSV.index["amount_cents"]])
		}
		csvSum += amount
	}
	if csvSum != listSum {
		t.Fatalf("soma dos amount_cents do CSV = %d, lista = %d", csvSum, listSum)
	}
	wantOrder := []uuid.UUID{p1Payment.ID, p2Payment.ID, p3Payment.ID, p4Payment.ID, p5Payment.ID}
	for i, wantID := range wantOrder {
		if globalCSV.rows[i][globalCSV.index["id"]] != wantID.String() {
			t.Fatalf("ordem CSV posição %d = %s, esperado %s", i, globalCSV.rows[i][globalCSV.index["id"]], wantID)
		}
	}

	cell := func(row []string, column string) string { return row[globalCSV.index[column]] }
	p1Row := globalByID[p1Payment.ID.String()]
	if cell(p1Row, "paid_at") != "2026-12-05T02:59:59Z" || cell(p1Row, "direction") != "receivable" ||
		cell(p1Row, "method") != "pix" || cell(p1Row, "reference") != "'=1+1" ||
		cell(p1Row, "party_name") != "'="+partnerName[1:] || cell(p1Row, "party_id") != partnerID.String() ||
		cell(p1Row, "company_id") != companyA.String() || cell(p1Row, "amount_cents") != "10000" ||
		cell(p1Row, "settlement_id") != p1Settlement.ID.String() || cell(p1Row, "reversed") != "false" ||
		cell(p1Row, "reversal_id") != "" || cell(p1Row, "reversed_cents") != "0" ||
		cell(p1Row, "principal_restored_cents") != "0" || cell(p1Row, "reversed_at") != "" {
		t.Fatalf("linha p1 inesperada: %v", p1Row)
	}
	// O nome começa com '=' e contém ';' e aspas: o parser CSV devolve o valor
	// original precedido do apóstrofo de neutralização.
	if cell(p1Row, "party_name") != "'"+partnerName {
		t.Fatalf("party_name neutralizado = %q, esperado %q", cell(p1Row, "party_name"), "'"+partnerName)
	}

	p2Row := globalByID[p2Payment.ID.String()]
	for column, want := range map[string]string{
		"settlement_id":               p2Settlement.ID.String(),
		"payment_amount_cents":        fmt.Sprint(p2Settlement.PaymentAmountCents),
		"principal_before_cents":      fmt.Sprint(p2Settlement.PrincipalBeforeCents),
		"principal_after_cents":       fmt.Sprint(p2Settlement.PrincipalAfterCents),
		"penalty_total_cents":         fmt.Sprint(p2Settlement.PenaltyTotalCents),
		"interest_total_cents":        fmt.Sprint(p2Settlement.InterestTotalCents),
		"discount_total_cents":        fmt.Sprint(p2Settlement.DiscountTotalCents),
		"penalty_paid_cents":          fmt.Sprint(p2Settlement.PenaltyPaidCents),
		"interest_paid_cents":         fmt.Sprint(p2Settlement.InterestPaidCents),
		"principal_paid_cents":        fmt.Sprint(p2Settlement.PrincipalPaidCents),
		"principal_written_off_cents": fmt.Sprint(p2Settlement.PrincipalWrittenOffCents),
		"charges_paid_cents":          fmt.Sprint(p2Settlement.ChargesPaidCents),
		"total_due_cents":             fmt.Sprint(p2Settlement.TotalDueCents),
		"days_late":                   fmt.Sprint(p2Settlement.DaysLate),
		"grace_days":                  fmt.Sprint(p2Settlement.GraceDays),
		"rule_id":                     p2Settlement.RuleID.String(),
		"rule_version":                fmt.Sprint(p2Settlement.RuleVersion),
		"computed_at":                 p2Settlement.ComputedAt.UTC().Format(time.RFC3339Nano),
		"reference":                   "",
		"party_name":                  "'" + partnerName,
		"paid_at":                     "2026-12-05T03:00:00Z",
		"direction":                   "payable",
		"method":                      "cash",
	} {
		if got := cell(p2Row, column); got != want {
			t.Fatalf("p2 %s = %q, esperado %q (linha=%v)", column, got, want, p2Row)
		}
	}
	if cell(p2Row, "interest_from") == "" {
		t.Fatalf("p2 interest_from deveria estar preenchido: %v", p2Row)
	}

	p3Row := globalByID[p3Payment.ID.String()]
	if cell(p3Row, "party_id") != "" || cell(p3Row, "party_name") != "" || cell(p3Row, "reference") != `PIX; "A"` ||
		cell(p3Row, "company_id") != companyB.String() || cell(p3Row, "method") != "bank_transfer" ||
		cell(p3Row, "direction") != "receivable" || cell(p3Row, "amount_cents") != "5000" {
		t.Fatalf("linha p3 inesperada: %v", p3Row)
	}

	p4Row := globalByID[p4Payment.ID.String()]
	if cell(p4Row, "reversed") != "true" || cell(p4Row, "reversal_id") != p4Reversal.ID.String() ||
		cell(p4Row, "reversal_reason_code") != "duplicidade" || cell(p4Row, "reversed_cents") != "4000" ||
		cell(p4Row, "principal_restored_cents") != "4000" ||
		cell(p4Row, "reversed_at") != p4Reversal.ReversedAt.UTC().Format(time.RFC3339Nano) ||
		cell(p4Row, "settlement_id") != p4Settlement.ID.String() {
		t.Fatalf("linha p4 estornada inesperada: %v", p4Row)
	}

	p5Row := globalByID[p5Payment.ID.String()]
	for column, want := range map[string]string{
		"company_id": "", "settlement_id": "", "rule_id": "", "rule_version": "", "interest_from": "",
		"computed_at": "", "amount_cents": "7000", "principal_amount_cents": "7000",
		"payment_amount_cents": "7000", "principal_paid_cents": "7000", "total_due_cents": "7000",
		"principal_before_cents": "0", "principal_after_cents": "0", "reference": "LEGADO-270",
		"method": "boleto", "direction": "payable", "reversed": "false",
	} {
		if got := cell(p5Row, column); got != want {
			t.Fatalf("p5 legado %s = %q, esperado %q (linha=%v)", column, got, want, p5Row)
		}
	}
	if strings.Contains(globalRes.Body.String(), "nota-export-pii@example.com") {
		t.Fatal("CSV vazou note do estorno")
	}

	// Filtro civil inclusivo de 2026-12-04 pega p1 (UTC já era dia 5).
	day4Res := do(handler, exportPath+"?paid_from=2026-12-04&paid_to=2026-12-04", "owner")
	assertExportHeaders(t, day4Res)
	day4CSV := parsePaymentCSV(t, day4Res.Body.Bytes())
	if len(day4CSV.rows) != 1 || day4CSV.rows[0][day4CSV.index["id"]] != p1Payment.ID.String() {
		t.Fatalf("filtro civil 2026-12-04 inesperado: %v", day4CSV.rows)
	}

	// Filtros combinados => apenas p2; auditoria com ator, filtros, escopo e
	// contagem, sem party_name/reference/note/PII.
	combinedQuery := "paid_from=2026-12-05&paid_to=2026-12-05&direction=payable&method=cash&company_id=" + companyA.String()
	combinedRes := do(handler, exportPath+"?"+combinedQuery, "owner")
	assertExportHeaders(t, combinedRes)
	combinedCSV := parsePaymentCSV(t, combinedRes.Body.Bytes())
	if len(combinedCSV.rows) != 1 || combinedCSV.rows[0][combinedCSV.index["id"]] != p2Payment.ID.String() {
		t.Fatalf("filtros combinados inesperados: %v", combinedCSV.rows)
	}

	var auditDetail []byte
	var actorID *uuid.UUID
	var actorKind, resourceType string
	var resourceID *uuid.UUID
	if err := admin.QueryRow(ctx, `SELECT detail, actor_user_id, actor_kind, resource_type, resource_id
		FROM audit.log WHERE tenant_id=$1 AND action='finance.payments.exported'
		ORDER BY occurred_at DESC, id DESC LIMIT 1`, tenantT).Scan(&auditDetail, &actorID, &actorKind, &resourceType, &resourceID); err != nil {
		t.Fatalf("ler auditoria de exportação: %v", err)
	}
	if actorID == nil || *actorID != ownerUserID || actorKind != "user" || resourceType != "finance.payment" || resourceID != nil {
		t.Fatalf("auditoria ator/recurso inesperado: actor=%v kind=%s type=%s resource=%v", actorID, actorKind, resourceType, resourceID)
	}
	var auditMap map[string]any
	if err := json.Unmarshal(auditDetail, &auditMap); err != nil {
		t.Fatalf("detail não é JSON: %s err=%v", auditDetail, err)
	}
	for key, want := range map[string]any{
		"paid_from": "2026-12-05", "paid_to": "2026-12-05", "method": "cash", "direction": "payable",
		"company_id": companyA.String(), "scope": "global", "row_count": float64(1),
	} {
		if auditMap[key] != want {
			t.Fatalf("auditoria %s = %v, esperado %v (detail=%s)", key, auditMap[key], want, auditDetail)
		}
	}
	if _, ok := auditMap["generated_at"].(string); !ok {
		t.Fatalf("auditoria sem generated_at: %s", auditDetail)
	}
	for _, forbiddenKey := range []string{"party_name", "reference", "note", "messages"} {
		if _, ok := auditMap[forbiddenKey]; ok {
			t.Fatalf("auditoria não pode conter %q: %s", forbiddenKey, auditDetail)
		}
	}
	for _, forbiddenValue := range []string{partnerName, "PIX;", "=1+1", "LEGADO-270", "nota-export-pii@example.com", "example.test"} {
		if strings.Contains(string(auditDetail), forbiddenValue) {
			t.Fatalf("auditoria vazou valor livre %q: %s", forbiddenValue, auditDetail)
		}
	}

	// Escopo restrito B: só p3; company_id fora do escopo => CSV vazio (só
	// cabeçalho) com auditoria row_count=0 e escopo restricted.
	restrictedRes := do(handler, exportPath, "restricted")
	assertExportHeaders(t, restrictedRes)
	restrictedCSV := parsePaymentCSV(t, restrictedRes.Body.Bytes())
	if len(restrictedCSV.rows) != 1 || restrictedCSV.rows[0][restrictedCSV.index["id"]] != p3Payment.ID.String() {
		t.Fatalf("CSV restrito B inesperado: %v", restrictedCSV.rows)
	}
	restrictedEmptyRes := do(handler, exportPath+"?company_id="+companyA.String(), "restricted")
	assertExportHeaders(t, restrictedEmptyRes)
	restrictedEmptyCSV := parsePaymentCSV(t, restrictedEmptyRes.Body.Bytes())
	if len(restrictedEmptyCSV.rows) != 0 {
		t.Fatalf("restrito com company_id fora do escopo deveria ser vazio: %v", restrictedEmptyCSV.rows)
	}
	if err := admin.QueryRow(ctx, `SELECT detail FROM audit.log WHERE tenant_id=$1 AND action='finance.payments.exported'
		ORDER BY occurred_at DESC, id DESC LIMIT 1`, tenantT).Scan(&auditDetail); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(auditDetail, &auditMap); err != nil {
		t.Fatal(err)
	}
	if auditMap["scope"] != "restricted" || auditMap["row_count"] != float64(0) || auditMap["company_id"] != companyA.String() {
		t.Fatalf("auditoria do restrito inesperada: %s", auditDetail)
	}

	// Outro tenant exporta só o próprio pagamento.
	otherRes := do(handler, exportPath, "other")
	assertExportHeaders(t, otherRes)
	otherCSV := parsePaymentCSV(t, otherRes.Body.Bytes())
	if len(otherCSV.rows) != 1 || otherCSV.rows[0][otherCSV.index["id"]] != otherPayment.ID.String() {
		t.Fatalf("CSV outro tenant inesperado: %v", otherCSV.rows)
	}
	if otherCSV.rows[0][otherCSV.index["direction"]] != "receivable" {
		t.Fatalf("linha outro tenant inesperada: %v", otherCSV.rows[0])
	}

	// Exportação não publica evento de outbox.
	if outboxAfterExport := countTableRows(t, ctx, admin, "outbox.event", tenantT); outboxAfterExport != outboxBeforeExport {
		t.Fatalf("exportação gerou evento de outbox: %d -> %d", outboxBeforeExport, outboxAfterExport)
	}
	// Logs de requisição não podem vazar dados livres do CSV.
	logs := logBuffer.String()
	for _, forbiddenValue := range []string{partnerName, "PIX;", "=1+1", "LEGADO-270", "nota-export-pii@example.com"} {
		if strings.Contains(logs, forbiddenValue) {
			t.Fatalf("log de requisição vazou %q: %s", forbiddenValue, logs)
		}
	}
}

// TestFinancePaymentsExportCSVLoneCRPostgres prova a ressalva P3 do parecer
// r1 da #270: um '\r' isolado (sem '\n' logo depois) em reference/party_name
// não pode ser descartado pelo serializador CSV. encoding/csv, com UseCRLF,
// elimina um '\r' solto; o conteúdo precisa ser preservado, citado conforme
// RFC 4180.
func TestFinancePaymentsExportCSVLoneCRPostgres(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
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
	if err := admin.Ping(ctx); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	parties, err := party.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := finance.NewRepository(database, finance.WithPartyNameResolver(parties), finance.WithPartyExistenceResolver(parties))
	if err != nil {
		t.Fatal(err)
	}

	tenantID := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
		tenantID, "EXP270CR "+tenantID.String(), "exp270cr-"+tenantID.String(), "economic_group", "active"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		disable := []string{
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
		}
		for _, s := range disable {
			_, _ = admin.Exec(cleanupCtx, s)
		}
		for _, s := range []string{
			"DELETE FROM audit.log WHERE tenant_id=$1",
			"DELETE FROM finance.settlement WHERE tenant_id=$1",
			"DELETE FROM finance.payment WHERE tenant_id=$1",
			"DELETE FROM finance.installment WHERE tenant_id=$1",
			"DELETE FROM finance.title WHERE tenant_id=$1",
			"DELETE FROM party.party WHERE tenant_id=$1",
			"DELETE FROM identity.tenant WHERE id=$1",
		} {
			if _, err := admin.Exec(cleanupCtx, s, tenantID); err != nil {
				t.Errorf("cleanup lone-cr %q: %v", s, err)
			}
		}
		for _, s := range []string{
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
		} {
			_, _ = admin.Exec(cleanupCtx, s)
		}
	})

	tenantCtx := platformauth.WithFinanceScope(db.WithTenant(ctx, tenantID), platformauth.FinanceCompanyScope{Global: true})
	partyID := uuid.Must(uuid.NewV7())
	// Nome com CR isolado seguido de LF isolado, sem par CRLF.
	loneCRName := "Fulano\rde Tal\nSilva"
	if err := database.WithTenantTx(tenantCtx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'person',$3,'active')`,
			partyID, tenantID, loneCRName)
		return err
	}); err != nil {
		t.Fatalf("criar contraparte: %v", err)
	}
	title, err := repo.CreateTitle(tenantCtx, finance.Title{Direction: "receivable", PartyID: partyID,
		AmountCents: 1000, DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repo.CreateInstallment(tenantCtx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 1000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	loneCRReference := "ref\rlivre"
	payment, _, err := repo.SettleInstallment(tenantCtx, "exp270-cr-settle", installment.ID, 1000,
		time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC), "pix", loneCRReference, uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixar: %v", err)
	}

	var output bytes.Buffer
	if _, err := repo.ExportPaymentsCSV(tenantCtx, finance.PaymentListFilter{}, &output, time.Now().UTC()); err != nil {
		t.Fatalf("exportar: %v", err)
	}
	parsed := parsePaymentCSV(t, output.Bytes())
	if len(parsed.rows) != 1 || parsed.rows[0][parsed.index["id"]] != payment.ID.String() {
		t.Fatalf("linha inesperada: %v", parsed.rows)
	}
	row := parsed.rows[0]
	// Exato, não só "contém": parecer r2 (#270, P3) rejeitou a normalização
	// do CR isolado para CRLF. O byte precisa chegar ao cliente exatamente
	// como gravado, sem converter \r em \r\n nem perder o \n isolado.
	if got := row[parsed.index["reference"]]; got != loneCRReference {
		t.Fatalf("reference = %q, esperado exatamente %q (CR isolado não pode virar CRLF)", got, loneCRReference)
	}
	if got := row[parsed.index["party_name"]]; got != loneCRName {
		t.Fatalf("party_name = %q, esperado exatamente %q (CR isolado não pode virar CRLF)", got, loneCRName)
	}
	// Confirma no byte bruto da resposta (antes do round-trip do csv.Reader de
	// teste) que o campo foi citado com o CR isolado literal, sem CRLF extra:
	// a serialização não pode inserir um \n sintético para "completar" o \r.
	if !bytes.Contains(output.Bytes(), []byte(`"ref`+"\r"+`livre"`)) {
		t.Fatalf("CSV bruto não contém reference citado com CR isolado literal: %q", output.Bytes())
	}
	if bytes.Contains(output.Bytes(), []byte("ref\r\nlivre")) {
		t.Fatalf("CSV bruto normalizou o CR isolado de reference para CRLF: %q", output.Bytes())
	}
}

func countTableRows(t *testing.T, ctx context.Context, admin *pgxpool.Pool, table string, tenantID uuid.UUID) int {
	t.Helper()
	var count int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE tenant_id=$1`, tenantID).Scan(&count); err != nil {
		t.Fatalf("contar %s: %v", table, err)
	}
	return count
}

type failingWriter struct {
	remaining int
}

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.remaining <= 0 {
		return 0, io.ErrClosedPipe
	}
	if len(p) > w.remaining {
		n := w.remaining
		w.remaining = 0
		return n, io.ErrClosedPipe
	}
	w.remaining -= len(p)
	return len(p), nil
}

// TestFinancePaymentsExportCSVStreamingPostgres exercita mais de um chunk
// (205 pagamentos > paymentExportChunkSize=200) e o corte de streaming quando
// o writer falha antes do fim: o serviço não processa todos os chunks nem
// grava auditoria de uma exportação incompleta.
func TestFinancePaymentsExportCSVStreamingPostgres(t *testing.T) {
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
	if err := admin.Ping(ctx); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	repo, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	tenantID := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
		tenantID, "EXP270STREAM "+tenantID.String(), "exp270stream-"+tenantID.String(), "economic_group", "active"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		statements := []string{
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
		}
		for _, s := range statements {
			_, _ = admin.Exec(cleanupCtx, s)
		}
		for _, s := range []string{
			"DELETE FROM audit.log WHERE tenant_id=$1",
			"DELETE FROM finance.payment WHERE tenant_id=$1",
			"DELETE FROM finance.installment WHERE tenant_id=$1",
			"DELETE FROM finance.title WHERE tenant_id=$1",
			"DELETE FROM identity.tenant WHERE id=$1",
		} {
			if _, err := admin.Exec(cleanupCtx, s, tenantID); err != nil {
				t.Errorf("cleanup stream %q: %v", s, err)
			}
		}
		for _, s := range []string{
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
		} {
			_, _ = admin.Exec(cleanupCtx, s)
		}
	})

	tenantCtx := platformauth.WithFinanceScope(db.WithTenant(ctx, tenantID), platformauth.FinanceCompanyScope{Global: true})
	title, err := repo.CreateTitle(tenantCtx, finance.Title{Direction: "receivable", AmountCents: 20500,
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repo.CreateInstallment(tenantCtx, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 20500, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `
		INSERT INTO finance.payment (tenant_id,installment_id,amount,principal_amount,paid_at,method,idempotency_key)
		SELECT $1,$2,1.00,1.00,timestamptz '2026-12-01 00:00:00+00' + (g || ' seconds')::interval,'pix','exp270-stream-' || g
		FROM generate_series(1,205) g`, tenantID, installment.ID); err != nil {
		t.Fatalf("semear 205 pagamentos: %v", err)
	}

	// Falha do writer no meio do primeiro chunk: para antes dos 205 e não
	// grava auditoria de exportação incompleta.
	failedWriter := &failingWriter{remaining: 1024}
	failedCount, failedErr := repo.ExportPaymentsCSV(tenantCtx, finance.PaymentListFilter{}, failedWriter, time.Now().UTC())
	if !errors.Is(failedErr, io.ErrClosedPipe) {
		t.Fatalf("writer com falha deveria propagar io.ErrClosedPipe, veio %v (count=%d)", failedErr, failedCount)
	}
	if failedCount >= 205 {
		t.Fatalf("streaming deveria interromper antes do fim dos 205, count=%d", failedCount)
	}
	var streamAudit int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payments.exported'`,
		tenantID).Scan(&streamAudit); err != nil || streamAudit != 0 {
		t.Fatalf("exportação falha não pode auditar: count=%d err=%v", streamAudit, err)
	}

	var output bytes.Buffer
	count, err := repo.ExportPaymentsCSV(tenantCtx, finance.PaymentListFilter{}, &output, time.Now().UTC())
	if err != nil {
		t.Fatalf("exportação completa: %v", err)
	}
	if count != 205 {
		t.Fatalf("count = %d, esperado 205", count)
	}
	parsed := parsePaymentCSV(t, output.Bytes())
	if len(parsed.rows) != 205 {
		t.Fatalf("linhas CSV = %d, esperado 205", len(parsed.rows))
	}
	prevPaidAt := ""
	for i, row := range parsed.rows {
		paidAt := row[parsed.index["paid_at"]]
		if i > 0 && paidAt <= prevPaidAt {
			t.Fatalf("ordem paid_at não crescente na linha %d: %s <= %s", i, paidAt, prevPaidAt)
		}
		prevPaidAt = paidAt
		if row[parsed.index["amount_cents"]] != "100" {
			t.Fatalf("amount_cents inesperado na linha %d: %v", i, row)
		}
	}
	if streamAudit = countTableRows(t, ctx, admin, "audit.log", tenantID); streamAudit != 1 {
		t.Fatalf("exportação completa deveria gravar 1 auditoria, total=%d", streamAudit)
	}

	// Bloqueante 1 (parecer r1, #270): falha na PRIMEIRA consulta (antes do
	// primeiro chunk) não pode escrever BOM/cabeçalho nem auditar sucesso.
	cancelledCtx, cancelNow := context.WithCancel(tenantCtx)
	cancelNow()
	var firstFailureOutput bytes.Buffer
	firstFailureCount, firstFailureErr := repo.ExportPaymentsCSV(cancelledCtx, finance.PaymentListFilter{}, &firstFailureOutput, time.Now().UTC())
	if firstFailureErr == nil {
		t.Fatal("consulta com contexto cancelado deveria falhar")
	}
	if errors.Is(firstFailureErr, finance.ErrExportAborted) {
		t.Fatalf("falha ANTES do primeiro lote não pode ser ErrExportAborted: %v", firstFailureErr)
	}
	if firstFailureCount != 0 {
		t.Fatalf("count = %d, esperado 0", firstFailureCount)
	}
	if firstFailureOutput.Len() != 0 {
		t.Fatalf("nenhum byte deveria ser escrito antes do primeiro lote: %q", firstFailureOutput.String())
	}
	var firstFailureAudit int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payments.exported'`,
		tenantID).Scan(&firstFailureAudit); err != nil || firstFailureAudit != 1 {
		t.Fatalf("falha inicial não pode gerar nova auditoria: count=%d err=%v", firstFailureAudit, err)
	}
}
