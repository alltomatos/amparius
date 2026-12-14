package finance_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/modules/party"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type paymentReadFixture struct {
	name           string
	id             uuid.UUID
	titleID        uuid.UUID
	installmentID  uuid.UUID
	companyID      uuid.UUID
	direction      string
	partyID        uuid.UUID
	amountCents    int64
	principalCents int64
	paidAt         time.Time
	method         string
	reference      string
	settlementID   uuid.UUID
}

// TestFinancePaymentReadPostgres cobre a F2-2 (#269) em PostgreSQL real como
// amparius_app (NOSUPERUSER/NOBYPASSRLS): listagem/detalhe read-only de
// pagamentos com RLS, escopo por CNPJ, cursor (paid_at,id), filtros civis em
// America/Sao_Paulo, legado sem settlement e sem CNPJ, composição do
// settlement, party_name pelo serviço Party, 404/503 e regressão de
// POST /v1/finance/payments e GET /titles/{id}/settlements.
func TestFinancePaymentReadPostgres(t *testing.T) {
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
	repo, err := finance.NewRepository(database,
		finance.WithPartyNameResolver(parties), finance.WithPartyExistenceResolver(parties))
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	tenantT := uuid.Must(uuid.NewV7())
	tenantOther := uuid.Must(uuid.NewV7())
	for _, tenantID := range []uuid.UUID{tenantT, tenantOther} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
			tenantID, "PAG269 "+tenantID.String(), "pag269-"+tenantID.String(), "economic_group", "active"); err != nil {
			t.Fatalf("criar tenant: %v", err)
		}
	}
	newCompany := func(tenantID uuid.UUID, label string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `
			INSERT INTO identity.company (tenant_id,document,name,kind,status)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			tenantID, "cnpj-pag269-"+label+"-"+uuid.NewString(), "PAG269 "+label, "funeral", "active").Scan(&id); err != nil {
			t.Fatalf("criar empresa %s: %v", label, err)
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
		id      uuid.UUID
		tenant  uuid.UUID
		subject string
		scope   string
	}{
		{ownerUserID, tenantT, "pag269-owner", "global"},
		{restrictedUserID, tenantT, "pag269-restricted", "restricted"},
		{noReadUserID, tenantT, "pag269-no-read", "global"},
		{otherUserID, tenantOther, "pag269-other", "global"},
	} {
		if _, err := admin.Exec(ctx, `
			INSERT INTO identity.app_user (id,tenant_id,email,name,status,mfa_enabled,auth_subject,finance_scope)
			VALUES ($1,$2,$3,$4,'active',true,$5,$6)`,
			user.id, user.tenant, user.subject+"@example.test", "Usuário "+user.subject, user.subject, user.scope); err != nil {
			t.Fatalf("criar app_user %s: %v", user.subject, err)
		}
	}
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.user_finance_company (tenant_id,user_id,company_id)
		VALUES ($1,$2,$3)`, tenantT, restrictedUserID, companyB); err != nil {
		t.Fatalf("fixar escopo restrito: %v", err)
	}

	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		disable := []string{
			"ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
		}
		enable := []string{
			"ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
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
		ids := []uuid.UUID{tenantT, tenantOther}
		for _, statement := range []string{
			"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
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

	// O papel de aplicação precisa ser NOSUPERUSER/NOBYPASSRLS: a prova de
	// isolamento abaixo só vale com RLS efetiva.
	var role string
	var superuser, bypassRLS bool
	if err := database.WithTenantTx(db.WithTenant(ctx, tenantT), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname=current_user`).
			Scan(&role, &superuser, &bypassRLS)
	}); err != nil || role != "amparius_app" || superuser || bypassRLS {
		t.Fatalf("papel de teste = %q superuser=%v bypassrls=%v err=%v", role, superuser, bypassRLS, err)
	}

	partyName := "Contraparte Pagamentos Fictícia"
	partyT := uuid.Must(uuid.NewV7())
	if err := database.WithTenantTx(db.WithTenant(ctx, tenantT), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO party.party (id,tenant_id,kind,name,status) VALUES ($1,$2,'person',$3,'active')`,
			partyT, tenantT, partyName)
		return err
	}); err != nil {
		t.Fatalf("criar contraparte: %v", err)
	}

	baseT := db.WithTenant(ctx, tenantT)
	globalT := platformauth.WithFinanceScope(baseT, platformauth.FinanceCompanyScope{Global: true})
	restrictedA := platformauth.WithFinanceScope(baseT, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyA}})
	restrictedB := platformauth.WithFinanceScope(baseT, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{companyB}})
	restrictedEmpty := platformauth.WithFinanceScope(baseT, platformauth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}})
	absentScope := baseT
	baseOther := db.WithTenant(ctx, tenantOther)
	globalOther := platformauth.WithFinanceScope(baseOther, platformauth.FinanceCompanyScope{Global: true})

	if _, err := repo.CreateChargeRule(globalT, finance.ChargeRule{
		Direction: "payable", CompanyID: companyA,
		DailyInterestRateMicros: 1000, PenaltyRateMicros: 20000, DiscountRateMicros: 0, GraceDays: 0,
		ValidFrom: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}); err != nil {
		t.Fatalf("criar regra de encargo: %v", err)
	}

	newTitleAndInstallment := func(scopeCtx context.Context, companyID uuid.UUID, partyID uuid.UUID, direction string, amountCents int64, dueDate time.Time) (finance.Title, finance.Installment) {
		t.Helper()
		title, err := repo.CreateTitle(scopeCtx, finance.Title{
			Direction: direction, PartyID: partyID, CompanyID: companyID,
			AmountCents: amountCents, DueDate: dueDate, Status: "open", Origin: "manual",
		})
		if err != nil {
			t.Fatalf("criar título %s/%s: %v", direction, companyID, err)
		}
		installment, err := repo.CreateInstallment(scopeCtx, finance.Installment{
			TitleID: title.ID, Number: 1, AmountCents: amountCents, DueDate: dueDate, Status: "open",
		})
		if err != nil {
			t.Fatalf("criar parcela: %v", err)
		}
		return title, installment
	}
	settle := func(scopeCtx context.Context, key string, installmentID uuid.UUID, amountCents int64, paidAt time.Time, method, reference string) (finance.Payment, finance.Settlement) {
		t.Helper()
		payment, settlement, err := repo.SettleInstallment(scopeCtx, key, installmentID, amountCents, paidAt, method, reference, uuid.Nil, uuid.Nil)
		if err != nil {
			t.Fatalf("baixar parcela %s: %v", key, err)
		}
		return payment, settlement
	}

	fixtures := map[string]paymentReadFixture{}
	record := func(name string, title finance.Title, installment finance.Installment, payment finance.Payment, settlement *finance.Settlement) {
		t.Helper()
		item := paymentReadFixture{
			name: name, id: payment.ID, titleID: title.ID, installmentID: installment.ID,
			companyID: title.CompanyID, direction: title.Direction, partyID: title.PartyID,
			amountCents: payment.AmountCents, principalCents: payment.PrincipalAmountCents,
			paidAt: payment.PaidAt.UTC(), method: payment.Method, reference: payment.Reference,
		}
		if settlement != nil {
			item.settlementID = settlement.ID
		}
		fixtures[name] = item
	}

	// p1: 2026-12-04 23:59:59 em America/Sao_Paulo (UTC já é 2026-12-05).
	p1Title, p1Inst := newTitleAndInstallment(globalT, companyA, partyT, "receivable", 10000,
		time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC))
	p1Payment, p1Settlement := settle(globalT, "pag269-settle-p1", p1Inst.ID, 10000,
		time.Date(2026, 12, 5, 2, 59, 59, 0, time.UTC), "pix", "PIX-269")
	record("p1", p1Title, p1Inst, p1Payment, &p1Settlement)

	// p2: 2026-12-05 00:00:00 em America/Sao_Paulo, a pagar com multa/juros.
	p2Title, p2Inst := newTitleAndInstallment(globalT, companyA, partyT, "payable", 25000,
		time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	p2PaidAt := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
	p2Preview, _, err := repo.PreviewInstallmentSettlement(globalT, p2Title.ID, p2Inst.ID, nil, p2PaidAt)
	if err != nil {
		t.Fatalf("prévia p2: %v", err)
	}
	if p2Preview.PenaltyTotal <= 0 || p2Preview.InterestTotal <= 0 || p2Preview.RuleID == nil {
		t.Fatalf("prévia p2 deveria ter multa/juros/regra: %+v", p2Preview)
	}
	p2Payment, p2Settlement := settle(globalT, "pag269-settle-p2", p2Inst.ID, p2Preview.TotalDue, p2PaidAt, "cash", "")
	if p2Settlement.PenaltyTotalCents <= 0 || p2Settlement.InterestTotalCents <= 0 {
		t.Fatalf("settlement p2 deveria ter multa/juros: %+v", p2Settlement)
	}
	record("p2", p2Title, p2Inst, p2Payment, &p2Settlement)

	// p3/p3b: mesma data/hora em companyB (empate de paid_at para o cursor).
	p3Title, p3Inst := newTitleAndInstallment(globalT, companyB, uuid.Nil, "receivable", 5000,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	p3PaidAt := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	p3Payment, p3Settlement := settle(globalT, "pag269-settle-p3", p3Inst.ID, 5000, p3PaidAt, "bank_transfer", "")
	record("p3", p3Title, p3Inst, p3Payment, &p3Settlement)
	p3bTitle, p3bInst := newTitleAndInstallment(globalT, companyB, uuid.Nil, "receivable", 3000,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	p3bPayment, p3bSettlement := settle(globalT, "pag269-settle-p3b", p3bInst.ID, 3000, p3PaidAt, "bank_transfer", "")
	record("p3b", p3bTitle, p3bInst, p3bPayment, &p3bSettlement)

	// p4: 2026-12-06 em companyA, cartão.
	p4Title, p4Inst := newTitleAndInstallment(globalT, companyA, partyT, "receivable", 4000,
		time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC))
	p4Payment, p4Settlement := settle(globalT, "pag269-settle-p4", p4Inst.ID, 4000,
		time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC), "card", "")
	record("p4", p4Title, p4Inst, p4Payment, &p4Settlement)

	// p5: legado sem CNPJ e sem settlement (caminho CreatePaymentIdempotent).
	p5Title, p5Inst := newTitleAndInstallment(globalT, uuid.Nil, partyT, "payable", 7000,
		time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC))
	p5Payment, err := repo.CreatePaymentIdempotent(globalT, "pag269-legacy-p5", finance.Payment{
		InstallmentID: p5Inst.ID, AmountCents: 7000,
		PaidAt: time.Date(2026, 12, 7, 15, 0, 0, 0, time.UTC), Method: "boleto", Reference: "LEGADO-269",
	})
	if err != nil {
		t.Fatalf("criar pagamento legado: %v", err)
	}
	record("p5", p5Title, p5Inst, p5Payment, nil)

	// pOther: outro tenant, nunca pode aparecer no tenant T.
	otherTitle, otherInst := newTitleAndInstallment(globalOther, companyD, uuid.Nil, "receivable", 9900,
		time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	otherPayment, otherSettlement := settle(globalOther, "pag269-settle-other", otherInst.ID, 9900,
		time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC), "pix", "")
	record("other", otherTitle, otherInst, otherPayment, &otherSettlement)

	// Sanidade do legado: sem linha em finance.settlement.
	var legacySettlements int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.settlement WHERE tenant_id=$1 AND payment_id=$2`,
		tenantT, fixtures["p5"].id).Scan(&legacySettlements); err != nil || legacySettlements != 0 {
		t.Fatalf("legado p5 deveria ter 0 settlements, obteve %d (err=%v)", legacySettlements, err)
	}

	date := func(year int, month time.Month, day int) *time.Time {
		value := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
		return &value
	}
	expectedIDs := func(names ...string) []uuid.UUID {
		items := make([]paymentReadFixture, 0, len(names))
		for _, name := range names {
			items = append(items, fixtures[name])
		}
		sort.Slice(items, func(i, j int) bool {
			if !items[i].paidAt.Equal(items[j].paidAt) {
				return items[i].paidAt.Before(items[j].paidAt)
			}
			return items[i].id.String() < items[j].id.String()
		})
		ids := make([]uuid.UUID, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.id)
		}
		return ids
	}
	expectedSum := func(names ...string) int64 {
		var total int64
		for _, name := range names {
			total += fixtures[name].amountCents
		}
		return total
	}
	idsOf := func(items []finance.PaymentListItem) []uuid.UUID {
		ids := make([]uuid.UUID, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		return ids
	}
	assertIDs := func(label string, got, want []uuid.UUID) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: %d itens (%v), esperado %d (%v)", label, len(got), got, len(want), want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: posição %d = %s, esperado %s (got=%v want=%v)", label, i, got[i], want[i], got, want)
			}
		}
	}
	sumOf := func(items []finance.PaymentListItem) int64 {
		var total int64
		for _, item := range items {
			total += item.AmountCents
		}
		return total
	}
	list := func(scopeCtx context.Context, filter finance.PaymentListFilter) ([]finance.PaymentListItem, *finance.PaymentListPosition) {
		t.Helper()
		items, next, err := repo.ListPaymentPage(scopeCtx, filter)
		if err != nil {
			t.Fatalf("ListPaymentPage: %v", err)
		}
		return items, next
	}

	// --- Repositório: global, filtros combinados, data civil e cursor -----
	allMain := []string{"p1", "p2", "p3", "p3b", "p4", "p5"}
	items, next := list(globalT, finance.PaymentListFilter{})
	assertIDs("global todos", idsOf(items), expectedIDs(allMain...))
	if next != nil {
		t.Fatalf("lista completa não deveria ter próxima página: %+v", next)
	}
	if got, want := sumOf(items), expectedSum(allMain...); got != want {
		t.Fatalf("soma global = %d, esperado %d", got, want)
	}

	items, _ = list(globalT, finance.PaymentListFilter{PaidFrom: date(2026, 12, 5), PaidTo: date(2026, 12, 5)})
	day5 := []string{"p2", "p3", "p3b"}
	assertIDs("dia civil 2026-12-05", idsOf(items), expectedIDs(day5...))
	if got, want := sumOf(items), expectedSum(day5...); got != want {
		t.Fatalf("soma dia 2026-12-05 = %d, esperado %d", got, want)
	}
	items, _ = list(globalT, finance.PaymentListFilter{PaidFrom: date(2026, 12, 4), PaidTo: date(2026, 12, 4)})
	assertIDs("dia civil 2026-12-04 (UTC já é dia 5)", idsOf(items), expectedIDs("p1"))

	items, _ = list(globalT, finance.PaymentListFilter{Direction: "payable"})
	assertIDs("direction payable", idsOf(items), expectedIDs("p2", "p5"))
	items, _ = list(globalT, finance.PaymentListFilter{Method: "pix"})
	assertIDs("method pix", idsOf(items), expectedIDs("p1"))
	items, _ = list(globalT, finance.PaymentListFilter{CompanyID: companyA})
	assertIDs("company_id A", idsOf(items), expectedIDs("p1", "p2", "p4"))
	items, _ = list(globalT, finance.PaymentListFilter{
		PaidFrom: date(2026, 12, 5), PaidTo: date(2026, 12, 6),
		Direction: "receivable", Method: "bank_transfer", CompanyID: companyB,
	})
	assertIDs("filtros combinados", idsOf(items), expectedIDs("p3", "p3b"))
	if got, want := sumOf(items), expectedSum("p3", "p3b"); got != want || len(items) != 2 {
		t.Fatalf("combinado: contagem=%d soma=%d, esperado 2 e %d", len(items), got, want)
	}

	// Cursor paginado em limit=2 percorre todos sem pular nem duplicar.
	var walked []uuid.UUID
	var filter finance.PaymentListFilter
	filter.Limit = 2
	pages := 0
	for {
		pageItems, pageNext := list(globalT, filter)
		walked = append(walked, idsOf(pageItems)...)
		pages++
		if pageNext == nil {
			break
		}
		if pages > 10 {
			t.Fatal("paginação não terminou")
		}
		filter.After = pageNext
	}
	assertIDs("cursor limit=2", walked, expectedIDs(allMain...))

	// Composição do settlement com encargos e party_name pelo serviço Party.
	p2Detail, err := repo.GetPaymentByID(globalT, fixtures["p2"].id)
	if err != nil {
		t.Fatalf("detalhe p2: %v", err)
	}
	if p2Detail.Settlement == nil || p2Detail.Settlement.ID != p2Settlement.ID {
		t.Fatalf("detalhe p2 deveria trazer settlement %s: %+v", p2Settlement.ID, p2Detail)
	}
	if p2Detail.PartyName != partyName || p2Detail.TitleID != p2Title.ID || p2Detail.InstallmentID != p2Inst.ID ||
		p2Detail.CompanyID != companyA || p2Detail.Direction != "payable" || p2Detail.Payment.Method != "cash" ||
		p2Detail.Settlement.PenaltyPaidCents != p2Settlement.PenaltyPaidCents ||
		p2Detail.Settlement.InterestPaidCents != p2Settlement.InterestPaidCents ||
		p2Detail.Settlement.PrincipalPaidCents != p2Settlement.PrincipalPaidCents ||
		p2Detail.Settlement.TotalDueCents != p2Settlement.TotalDueCents ||
		p2Detail.Settlement.ChargesPaidCents != p2Settlement.ChargesPaidCents {
		t.Fatalf("detalhe p2 inesperado: %+v / settlement=%+v", p2Detail, p2Settlement)
	}

	// Legado sem settlement e sem CNPJ: global vê, restrito não.
	p5Detail, err := repo.GetPaymentByID(globalT, fixtures["p5"].id)
	if err != nil {
		t.Fatalf("detalhe p5 legado no global: %v", err)
	}
	if p5Detail.Settlement != nil || p5Detail.CompanyID != uuid.Nil || p5Detail.PrincipalAmountCents != 7000 ||
		p5Detail.AmountCents != 7000 || p5Detail.PartyName != partyName || p5Detail.TitleID != p5Title.ID {
		t.Fatalf("detalhe p5 legado inesperado: %+v", p5Detail)
	}

	// --- Repositório: escopo restrito, vazio, ausente e outro tenant -------
	items, _ = list(restrictedB, finance.PaymentListFilter{})
	assertIDs("restrito B", idsOf(items), expectedIDs("p3", "p3b"))
	items, _ = list(restrictedB, finance.PaymentListFilter{CompanyID: companyB})
	assertIDs("restrito B com company_id B", idsOf(items), expectedIDs("p3", "p3b"))
	items, _ = list(restrictedB, finance.PaymentListFilter{CompanyID: companyA})
	if len(items) != 0 {
		t.Fatalf("restrito B com company_id A deveria ser vazio, obteve %v", idsOf(items))
	}
	if _, err := repo.GetPaymentByID(restrictedB, fixtures["p3"].id); err != nil {
		t.Fatalf("restrito B deveria ver p3: %v", err)
	}
	for _, name := range []string{"p1", "p2", "p5"} {
		if _, err := repo.GetPaymentByID(restrictedB, fixtures[name].id); !errors.Is(err, finance.ErrNotFound) {
			t.Fatalf("restrito B em %s deveria ser ErrNotFound, obteve %v", name, err)
		}
	}
	items, _ = list(restrictedA, finance.PaymentListFilter{})
	assertIDs("restrito A", idsOf(items), expectedIDs("p1", "p2", "p4"))
	items, _ = list(restrictedEmpty, finance.PaymentListFilter{})
	if len(items) != 0 {
		t.Fatalf("restrito vazio deveria listar vazio: %v", idsOf(items))
	}
	if _, err := repo.GetPaymentByID(restrictedEmpty, fixtures["p3"].id); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("restrito vazio no detalhe deveria ser ErrNotFound, obteve %v", err)
	}
	if _, _, err := repo.ListPaymentPage(absentScope, finance.PaymentListFilter{}); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo na lista deveria ser ErrFinanceScopeUnavailable, obteve %v", err)
	}
	if _, err := repo.GetPaymentByID(absentScope, fixtures["p3"].id); !errors.Is(err, finance.ErrFinanceScopeUnavailable) {
		t.Fatalf("sem escopo no detalhe deveria ser ErrFinanceScopeUnavailable, obteve %v", err)
	}

	items, _ = list(globalOther, finance.PaymentListFilter{})
	assertIDs("outro tenant", idsOf(items), expectedIDs("other"))
	if _, err := repo.GetPaymentByID(globalOther, fixtures["p3"].id); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("outro tenant não deveria ver p3, obteve %v", err)
	}
	if _, err := repo.GetPaymentByID(globalT, fixtures["other"].id); !errors.Is(err, finance.ErrNotFound) {
		t.Fatalf("tenant T não deveria ver pagamento de outro tenant, obteve %v", err)
	}

	// --- Borda HTTP real com RequireFinanceScope ---------------------------
	withScope := func(routes []httpserver.AuthenticatedRoute, resolver platformauth.FinanceScopeResolver) []httpserver.AuthenticatedRoute {
		for i := range routes {
			routes[i].Handler = platformauth.RequireFinanceScope(resolver)(routes[i].Handler)
		}
		return routes
	}
	owner := platformauth.Principal{Subject: "owner", UserID: ownerUserID, TenantID: tenantT, CompanyID: companyA, MFAAuthenticated: true}
	restricted := platformauth.Principal{Subject: "restricted", UserID: restrictedUserID, TenantID: tenantT, CompanyID: companyB, MFAAuthenticated: true}
	restrictedOutside := restricted
	restrictedOutside.Subject = "restricted-outside"
	restrictedOutside.CompanyID = companyA
	noRead := platformauth.Principal{Subject: "no-read", UserID: noReadUserID, TenantID: tenantT, CompanyID: companyA, MFAAuthenticated: true}
	other := platformauth.Principal{Subject: "other", UserID: otherUserID, TenantID: tenantOther, CompanyID: companyD, MFAAuthenticated: true}
	gate := permissionGate{
		principals: map[string]platformauth.Principal{
			"Bearer owner":              owner,
			"Bearer restricted":         restricted,
			"Bearer restricted-outside": restrictedOutside,
			"Bearer no-read":            noRead,
			"Bearer other":              other,
		},
		allowed: map[string]map[platformauth.Permission]bool{
			"owner":              {platformauth.PermissionFinanceRead: true, platformauth.PermissionFinanceWrite: true},
			"restricted":         {platformauth.PermissionFinanceRead: true},
			"restricted-outside": {platformauth.PermissionFinanceRead: true},
			"no-read":            {platformauth.PermissionPartyRead: true},
			"other":              {platformauth.PermissionFinanceRead: true, platformauth.PermissionFinanceWrite: true},
		},
	}
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator:       gate,
		AuthenticatedRoutes: withScope(finance.AuthenticatedRoutes(repo), identities),
	}).Handler()
	noScopeHandler := httpserver.New(slog.New(slog.NewJSONHandler(io.Discard, nil)), httpserver.Options{
		Authenticator:       gate,
		AuthenticatedRoutes: finance.AuthenticatedRoutes(repo),
	}).Handler()

	do := func(h http.Handler, method, path, token, key, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	getJSON := func(h http.Handler, path, token string, status int) map[string]any {
		t.Helper()
		rec := do(h, http.MethodGet, path, token, "", "")
		if rec.Code != status {
			t.Fatalf("GET %s (%s): status=%d body=%s, esperado %d", path, token, rec.Code, rec.Body, status)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("GET %s: JSON inválido %s: %v", path, rec.Body, err)
		}
		return body
	}
	assertError := func(h http.Handler, method, path, token, code string, status int) {
		t.Helper()
		rec := do(h, method, path, token, "", "")
		if rec.Code != status || !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
			t.Fatalf("%s %s (%s): status=%d body=%s, esperado %d %s", method, path, token, rec.Code, rec.Body, status, code)
		}
	}
	itemsFromBody := func(body map[string]any) []map[string]any {
		t.Helper()
		raw, ok := body["items"].([]any)
		if !ok {
			t.Fatalf("items ausente ou não é array: %v", body)
		}
		result := make([]map[string]any, 0, len(raw))
		for _, entry := range raw {
			item, ok := entry.(map[string]any)
			if !ok {
				t.Fatalf("item inválido: %v", entry)
			}
			result = append(result, item)
		}
		return result
	}
	idsFromItems := func(items []map[string]any) []uuid.UUID {
		t.Helper()
		ids := make([]uuid.UUID, 0, len(items))
		for _, item := range items {
			id, err := uuid.Parse(fmt.Sprint(item["id"]))
			if err != nil {
				t.Fatalf("item sem id uuid: %v", item)
			}
			ids = append(ids, id)
		}
		return ids
	}
	byID := func(items []map[string]any) map[string]map[string]any {
		result := map[string]map[string]any{}
		for _, item := range items {
			result[fmt.Sprint(item["id"])] = item
		}
		return result
	}
	assertCents := func(item map[string]any, field string, want int64) {
		t.Helper()
		got, ok := item[field].(float64)
		if !ok || got != float64(want) {
			t.Fatalf("%s = %v, esperado %d (item=%v)", field, item[field], want, item)
		}
	}

	countTenantRows := func(table string) int {
		t.Helper()
		var count int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE tenant_id=$1`, tenantT).Scan(&count); err != nil {
			t.Fatalf("contar %s: %v", table, err)
		}
		return count
	}
	auditBeforeGET := countTenantRows("audit.log")
	outboxBeforeGET := countTenantRows("outbox.event")

	// Autenticação/permissão
	assertError(handler, http.MethodGet, "/v1/finance/payments", "", "AUTHENTICATION_REQUIRED", http.StatusUnauthorized)
	assertError(handler, http.MethodGet, "/v1/finance/payments", "no-read", "PERMISSION_DENIED", http.StatusForbidden)
	assertError(handler, http.MethodGet, "/v1/finance/payments/"+fixtures["p3"].id.String(), "no-read", "PERMISSION_DENIED", http.StatusForbidden)

	// Lista global com payload completo e ordenação.
	body := getJSON(handler, "/v1/finance/payments", "owner", http.StatusOK)
	listItems := itemsFromBody(body)
	assertIDs("HTTP global", idsFromItems(listItems), expectedIDs(allMain...))
	httpByID := byID(listItems)
	if len(listItems) != len(allMain) {
		t.Fatalf("HTTP global deveria trazer %d itens, trouxe %d", len(allMain), len(listItems))
	}
	if _, hasNext := body["next_cursor"]; hasNext {
		t.Fatalf("lista completa não deveria ter next_cursor: %v", body)
	}
	for _, item := range listItems {
		if item["reversed"] != false || item["reversal"] != nil {
			t.Fatalf("campos aditivos de estorno inesperados: %v", item)
		}
	}
	p2HTTP := httpByID[fixtures["p2"].id.String()]
	for field, want := range map[string]string{
		"title_id":       p2Title.ID.String(),
		"installment_id": p2Inst.ID.String(),
		"company_id":     companyA.String(),
		"direction":      "payable",
		"party_id":       partyT.String(),
		"party_name":     partyName,
		"method":         "cash",
		"paid_at":        p2PaidAt.UTC().Format(time.RFC3339Nano),
		"settlement_id":  p2Settlement.ID.String(),
		"rule_id":        p2Settlement.RuleID.String(),
	} {
		if p2HTTP[field] != want {
			t.Fatalf("p2 %s = %v, esperado %q (item=%v)", field, p2HTTP[field], want, p2HTTP)
		}
	}
	assertCents(p2HTTP, "amount_cents", p2Settlement.PaymentAmountCents)
	assertCents(p2HTTP, "principal_amount_cents", p2Settlement.PrincipalPaidCents+p2Settlement.PrincipalWrittenOffCents)
	assertCents(p2HTTP, "payment_amount_cents", p2Settlement.PaymentAmountCents)
	assertCents(p2HTTP, "principal_before_cents", p2Settlement.PrincipalBeforeCents)
	assertCents(p2HTTP, "principal_after_cents", p2Settlement.PrincipalAfterCents)
	assertCents(p2HTTP, "penalty_total_cents", p2Settlement.PenaltyTotalCents)
	assertCents(p2HTTP, "interest_total_cents", p2Settlement.InterestTotalCents)
	assertCents(p2HTTP, "discount_total_cents", p2Settlement.DiscountTotalCents)
	assertCents(p2HTTP, "penalty_paid_cents", p2Settlement.PenaltyPaidCents)
	assertCents(p2HTTP, "interest_paid_cents", p2Settlement.InterestPaidCents)
	assertCents(p2HTTP, "principal_paid_cents", p2Settlement.PrincipalPaidCents)
	assertCents(p2HTTP, "principal_written_off_cents", p2Settlement.PrincipalWrittenOffCents)
	assertCents(p2HTTP, "charges_paid_cents", p2Settlement.ChargesPaidCents)
	assertCents(p2HTTP, "total_due_cents", p2Settlement.TotalDueCents)
	if p2HTTP["rule_version"] != float64(p2Settlement.RuleVersion) ||
		p2HTTP["reference"] != nil || p2HTTP["bank_account_id"] != nil || p2HTTP["cash_session_id"] != nil {
		t.Fatalf("p2 metadados inesperados: %v", p2HTTP)
	}
	if p2HTTP["interest_from"] == nil || p2HTTP["computed_at"] != p2Settlement.ComputedAt.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("p2 regra/computed_at inesperados: %v", p2HTTP)
	}

	p5HTTP := httpByID[fixtures["p5"].id.String()]
	for _, field := range []string{"company_id", "settlement_id", "rule_id", "rule_version", "interest_from", "computed_at"} {
		if p5HTTP[field] != nil {
			t.Fatalf("p5 legado %s deveria ser null: %v", field, p5HTTP[field])
		}
	}
	if p5HTTP["party_name"] != partyName || p5HTTP["method"] != "boleto" || p5HTTP["reference"] != "LEGADO-269" ||
		p5HTTP["direction"] != "payable" || p5HTTP["reversed"] != false || p5HTTP["reversal"] != nil {
		t.Fatalf("p5 legado metadados inesperados: %v", p5HTTP)
	}
	for field, want := range map[string]int64{
		"amount_cents":                7000,
		"principal_amount_cents":      7000,
		"payment_amount_cents":        7000,
		"principal_paid_cents":        7000,
		"total_due_cents":             7000,
		"principal_before_cents":      0,
		"principal_after_cents":       0,
		"penalty_total_cents":         0,
		"interest_total_cents":        0,
		"discount_total_cents":        0,
		"penalty_paid_cents":          0,
		"interest_paid_cents":         0,
		"principal_written_off_cents": 0,
		"charges_paid_cents":          0,
		"days_late":                   0,
		"grace_days":                  0,
	} {
		assertCents(p5HTTP, field, want)
	}
	p3HTTP := httpByID[fixtures["p3"].id.String()]
	if p3HTTP["party_id"] != nil || p3HTTP["party_name"] != nil {
		t.Fatalf("p3 sem contraparte deveria ter party_id/party_name null: %v", p3HTTP)
	}

	// Filtros combinados e página vazia pela borda HTTP.
	body = getJSON(handler, "/v1/finance/payments?paid_from=2026-12-05&paid_to=2026-12-05", "owner", http.StatusOK)
	day5Items := itemsFromBody(body)
	assertIDs("HTTP dia 2026-12-05", idsFromItems(day5Items), expectedIDs(day5...))
	var day5Sum int64
	for _, item := range day5Items {
		day5Sum += int64(item["amount_cents"].(float64))
	}
	if day5Sum != expectedSum(day5...) {
		t.Fatalf("HTTP soma dia 2026-12-05 = %d, esperado %d", day5Sum, expectedSum(day5...))
	}
	body = getJSON(handler, "/v1/finance/payments?method=pix&direction=payable", "owner", http.StatusOK)
	if len(itemsFromBody(body)) != 0 {
		t.Fatalf("página vazia deveria trazer items vazio: %v", body)
	}
	if _, hasNext := body["next_cursor"]; hasNext {
		t.Fatalf("página vazia não deveria ter next_cursor: %v", body)
	}
	body = getJSON(handler, "/v1/finance/payments?paid_from=2026-12-05&paid_to=2026-12-06&direction=receivable&method=bank_transfer&company_id="+companyB.String(), "owner", http.StatusOK)
	combinedItems := itemsFromBody(body)
	assertIDs("HTTP filtros combinados", idsFromItems(combinedItems), expectedIDs("p3", "p3b"))
	var combinedSum int64
	for _, item := range combinedItems {
		combinedSum += int64(item["amount_cents"].(float64))
	}
	if len(combinedItems) != 2 || combinedSum != expectedSum("p3", "p3b") {
		t.Fatalf("HTTP combinado: n=%d soma=%d, esperado 2/%d", len(combinedItems), combinedSum, expectedSum("p3", "p3b"))
	}
	body = getJSON(handler, "/v1/finance/payments?company_id="+companyA.String(), "owner", http.StatusOK)
	assertIDs("HTTP company_id A", idsFromItems(itemsFromBody(body)), expectedIDs("p1", "p2", "p4"))

	// Cursor HTTP limit=2.
	var httpWalked []uuid.UUID
	nextCursor := ""
	for page := 0; page < 10; page++ {
		path := "/v1/finance/payments?limit=2"
		if nextCursor != "" {
			path += "&cursor=" + nextCursor
		}
		body = getJSON(handler, path, "owner", http.StatusOK)
		httpWalked = append(httpWalked, idsFromItems(itemsFromBody(body))...)
		if raw, ok := body["next_cursor"].(string); ok {
			nextCursor = raw
			continue
		}
		nextCursor = ""
		break
	}
	if nextCursor != "" {
		t.Fatal("cursor HTTP não terminou")
	}
	assertIDs("HTTP cursor limit=2", httpWalked, expectedIDs(allMain...))

	// Validação de filtros inválidos na borda.
	for _, path := range []string{
		"/v1/finance/payments?limit=0",
		"/v1/finance/payments?cursor=!!!",
		"/v1/finance/payments?paid_from=2026-12-06&paid_to=2026-12-05",
		"/v1/finance/payments?company_id=nao-uuid",
		"/v1/finance/payments?unknown=1",
		"/v1/finance/payments/nao-uuid",
	} {
		assertError(handler, http.MethodGet, path, "owner", "VALIDATION_ERROR", http.StatusBadRequest)
	}

	// Escopo restrito pela borda HTTP: lista, filtro de empresa e detalhe.
	body = getJSON(handler, "/v1/finance/payments", "restricted", http.StatusOK)
	assertIDs("HTTP restrito B", idsFromItems(itemsFromBody(body)), expectedIDs("p3", "p3b"))
	body = getJSON(handler, "/v1/finance/payments?company_id="+companyA.String(), "restricted", http.StatusOK)
	if len(itemsFromBody(body)) != 0 {
		t.Fatalf("HTTP restrito com company_id A deveria ser vazio: %v", body)
	}
	body = getJSON(handler, "/v1/finance/payments?company_id="+companyB.String(), "restricted", http.StatusOK)
	assertIDs("HTTP restrito company_id B", idsFromItems(itemsFromBody(body)), expectedIDs("p3", "p3b"))
	if detail := getJSON(handler, "/v1/finance/payments/"+fixtures["p3"].id.String(), "restricted", http.StatusOK); detail["id"] != fixtures["p3"].id.String() {
		t.Fatalf("detalhe restrito p3 inesperado: %v", detail)
	}
	for _, name := range []string{"p1", "p2", "p5"} {
		assertError(handler, http.MethodGet, "/v1/finance/payments/"+fixtures[name].id.String(), "restricted", "FINANCE_REFERENCE_NOT_FOUND", http.StatusNotFound)
	}
	assertError(handler, http.MethodGet, "/v1/finance/payments/"+fixtures["other"].id.String(), "restricted", "FINANCE_REFERENCE_NOT_FOUND", http.StatusNotFound)
	assertError(handler, http.MethodGet, "/v1/finance/payments", "restricted-outside", "FINANCE_SCOPE_DENIED", http.StatusForbidden)

	// Detalhe global: próprio, legado e alheio/inexistente.
	if detail := getJSON(handler, "/v1/finance/payments/"+fixtures["p2"].id.String(), "owner", http.StatusOK); detail["settlement_id"] != p2Settlement.ID.String() {
		t.Fatalf("detalhe global p2 inesperado: %v", detail)
	}
	if detail := getJSON(handler, "/v1/finance/payments/"+fixtures["p5"].id.String(), "owner", http.StatusOK); detail["settlement_id"] != nil || detail["company_id"] != nil {
		t.Fatalf("detalhe global p5 legado inesperado: %v", detail)
	}
	assertError(handler, http.MethodGet, "/v1/finance/payments/"+fixtures["other"].id.String(), "owner", "FINANCE_REFERENCE_NOT_FOUND", http.StatusNotFound)
	assertError(handler, http.MethodGet, "/v1/finance/payments/"+uuid.NewString(), "owner", "FINANCE_REFERENCE_NOT_FOUND", http.StatusNotFound)

	// Outro tenant só vê o próprio pagamento.
	body = getJSON(handler, "/v1/finance/payments", "other", http.StatusOK)
	assertIDs("HTTP outro tenant", idsFromItems(itemsFromBody(body)), expectedIDs("other"))
	assertError(handler, http.MethodGet, "/v1/finance/payments/"+fixtures["p3"].id.String(), "other", "FINANCE_REFERENCE_NOT_FOUND", http.StatusNotFound)

	// Sem escopo financeiro resolvido: 503 fail-closed em lista e detalhe.
	assertError(noScopeHandler, http.MethodGet, "/v1/finance/payments", "owner", "FINANCE_SCOPE_UNAVAILABLE", http.StatusServiceUnavailable)
	assertError(noScopeHandler, http.MethodGet, "/v1/finance/payments/"+fixtures["p3"].id.String(), "owner", "FINANCE_SCOPE_UNAVAILABLE", http.StatusServiceUnavailable)

	// GET é somente leitura: nenhuma auditoria/evento novo e nenhuma PII no log.
	if auditAfter, outboxAfter := countTenantRows("audit.log"), countTenantRows("outbox.event"); auditAfter != auditBeforeGET || outboxAfter != outboxBeforeGET {
		t.Fatalf("leituras geraram auditoria/evento: audit %d->%d, outbox %d->%d",
			auditBeforeGET, auditAfter, outboxBeforeGET, outboxAfter)
	}
	if logs := logBuffer.String(); strings.Contains(logs, partyName) || strings.Contains(logs, "LEGADO-269") {
		t.Fatalf("log de requisição vazou PII/dado livre: %s", logs)
	}

	// Regressão: POST /v1/finance/payments e GET /titles/{id}/settlements.
	regTitle, regInst := newTitleAndInstallment(globalT, companyA, partyT, "receivable", 10000,
		time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC))
	regBody := fmt.Sprintf(`{"installment_id":"%s","amount_cents":10000,"method":"pix","reference":"REG-269"}`, regInst.ID)
	regKey := "pag269-regressao-" + uuid.NewString()
	postPayment := func() map[string]any {
		t.Helper()
		rec := do(handler, http.MethodPost, "/v1/finance/payments", "owner", regKey, regBody)
		if rec.Code != http.StatusCreated {
			t.Fatalf("POST /v1/finance/payments: status=%d body=%s", rec.Code, rec.Body)
		}
		var result map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatalf("POST pagamento JSON inválido: %s", rec.Body)
		}
		return result
	}
	createdPayment := postPayment()
	replayedPayment := postPayment()
	if createdPayment["id"] == "" || createdPayment["id"] != replayedPayment["id"] {
		t.Fatalf("replay do POST deveria devolver o mesmo id: %v vs %v", createdPayment, replayedPayment)
	}
	if createdPayment["installment_id"] != regInst.ID.String() || createdPayment["amount_cents"] != float64(10000) ||
		createdPayment["method"] != "pix" || createdPayment["reference"] != "REG-269" ||
		createdPayment["idempotency_key"] != regKey || createdPayment["cash_session_id"] != nil ||
		createdPayment["bank_account_id"] != nil || createdPayment["paid_at"] == nil {
		t.Fatalf("resposta do POST de pagamento mudou: %v", createdPayment)
	}
	paymentID := fmt.Sprint(createdPayment["id"])

	settlements := getJSON(handler, "/v1/finance/titles/"+regTitle.ID.String()+"/settlements", "owner", http.StatusOK)
	settlementItems := itemsFromBody(settlements)
	if len(settlementItems) != 1 {
		t.Fatalf("GET settlements deveria trazer 1 baixa, trouxe %d: %v", len(settlementItems), settlements)
	}
	settlementItem := settlementItems[0]
	if settlementItem["payment_id"] != paymentID || settlementItem["method"] != "pix" ||
		settlementItem["reference"] != "REG-269" || settlementItem["bank_account_id"] != nil ||
		settlementItem["cash_session_id"] != nil {
		t.Fatalf("GET settlements mudou: %v", settlementItem)
	}
	assertCents(settlementItem, "principal_paid_cents", 10000)
	assertCents(settlementItem, "total_due_cents", 10000)
	assertCents(settlementItem, "payment_amount_cents", 10000)

	detail := getJSON(handler, "/v1/finance/payments/"+paymentID, "owner", http.StatusOK)
	if detail["settlement_id"] != settlementItem["id"] || detail["title_id"] != regTitle.ID.String() ||
		detail["party_name"] != partyName || detail["reversed"] != false || detail["reversal"] != nil {
		t.Fatalf("detalhe do pagamento recém-criado inesperado: %v", detail)
	}
	assertCents(detail, "principal_paid_cents", 10000)
}
