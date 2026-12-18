package finance

import (
	"context"
	"os"
	"testing"
	"time"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Os testes deste arquivo são a prova discriminante da régua de dia civil
// America/Sao_Paulo (issue #182, ADR 0058 §2.2): cada caso falha com a régua
// UTC e passa com São Paulo. Os instantes são escritos em UTC de propósito —
// é o que chega do banco/JSON — e os comentários dizem a hora de Brasília.
// O Postgres real é obrigatório; sem os DSNs o teste faz SKIP antes de criar
// dados.

// Instantes de 10/03/2026 em Brasília, expressos em UTC (BRT = UTC-3):
// 21:00:00 BRT = 11/03 00:00Z; 21:00:01 = 11/03 00:00:01Z;
// 23:59:59 BRT = 11/03 02:59:59Z; 00:00:00 BRT de 11/03 = 11/03 03:00Z.
var (
	instant2100BRT = time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC)
	instant2101BRT = time.Date(2026, 3, 11, 0, 0, 1, 0, time.UTC)
	instant2359BRT = time.Date(2026, 3, 11, 2, 59, 59, 0, time.UTC)
	instant0000BRT = time.Date(2026, 3, 11, 3, 0, 0, 0, time.UTC)
)

// TestCashFlowStartDateUsesSaoPauloCivilDay prova que o dia 1 do horizonte do
// fluxo não salta às 21:00 BRT. Com time.Now().UTC() o início seria 11/03.
func TestCashFlowStartDateUsesSaoPauloCivilDay(t *testing.T) {
	cases := []struct {
		name    string
		instant time.Time
		want    time.Time
	}{
		{"21:00:00 BRT ainda é o dia local", instant2100BRT, time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)},
		{"21:00:01 BRT ainda é o dia local", instant2101BRT, time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)},
		{"23:59:59 BRT ainda é o dia local", instant2359BRT, time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)},
		{"00:00:00 BRT já é o dia seguinte", instant0000BRT, time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := cashFlowStartDate(tc.instant); !got.Equal(tc.want) {
				t.Fatalf("cashFlowStartDate(%s) = %s, esperado %s (o horizonte deve começar no dia civil de America/Sao_Paulo)",
					tc.instant.Format(time.RFC3339), got.Format("2006-01-02"), tc.want.Format("2006-01-02"))
			}
		})
	}
}

// financeTimezoneFixture abre o Postgres real como amparius_app e cria um
// tenant isolado, com cleanup administrativo.
func financeTimezoneFixture(t *testing.T) (context.Context, *Repository, *pgxpool.Pool, uuid.UUID) {
	t.Helper()
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido; sem cleanup administrativo não se cria dado")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	repository, err := NewRepository(database)
	if err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	tenantID := uuid.New()
	if _, err := adminPool.Exec(ctx,
		`INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,$4,$5)`,
		tenantID, "TZ182 "+tenantID.String(), "doc-"+tenantID.String(), "economic_group", "active"); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr != nil {
			t.Errorf("cleanup tz182: %v", cleanupErr)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		for _, statement := range []string{
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
		} {
			if _, cleanupErr = tx.Exec(cleanupCtx, statement); cleanupErr != nil {
				break
			}
		}
		if cleanupErr == nil {
			for _, statement := range []string{
				"DELETE FROM finance.settlement WHERE tenant_id = $1",
				"DELETE FROM finance.payment WHERE tenant_id = $1",
				"DELETE FROM finance.installment WHERE tenant_id = $1",
				"DELETE FROM finance.title WHERE tenant_id = $1",
				"DELETE FROM finance.charge_rule WHERE tenant_id = $1",
				"DELETE FROM finance.cash_tolerance WHERE tenant_id = $1",
				"DELETE FROM audit.log WHERE tenant_id = $1",
				"DELETE FROM identity.company WHERE tenant_id = $1",
				"DELETE FROM identity.tenant WHERE id = $1",
			} {
				if _, cleanupErr = tx.Exec(cleanupCtx, statement, tenantID); cleanupErr != nil {
					break
				}
			}
		}
		for _, statement := range []string{
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
		} {
			if _, cleanupErr = tx.Exec(cleanupCtx, statement); cleanupErr != nil {
				break
			}
		}
		if cleanupErr == nil {
			cleanupErr = tx.Commit(cleanupCtx)
		}
		if cleanupErr != nil {
			t.Errorf("cleanup tz182: %v", cleanupErr)
		}
	})
	return platformauth.WithFinanceScope(db.WithTenant(ctx, tenantID), platformauth.FinanceCompanyScope{Global: true}), repository, adminPool, tenantID
}

// TestResolveCashToleranceCentsUsesSaoPauloCivilDay prova que a tolerância
// vigente até 10/03 continua valendo às 21:00:00 e 21:00:01 BRT — quando o dia
// UTC já é 11/03 — e deixa de valer só às 00:00 BRT do dia 11.
func TestResolveCashToleranceCentsUsesSaoPauloCivilDay(t *testing.T) {
	ctx, repository, adminPool, tenantID := financeTimezoneFixture(t)
	if _, err := adminPool.Exec(ctx,
		`INSERT INTO finance.cash_tolerance (tenant_id, scope, amount, valid_from, valid_to)
		 VALUES ($1,'session',50.00,'2026-01-01','2026-03-10')`, tenantID); err != nil {
		t.Fatal(err)
	}
	resolve := func(at time.Time) int64 {
		t.Helper()
		var cents int64
		var err error
		if txErr := repository.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			cents, _, err = resolveCashToleranceCents(ctx, tx, tenantID, "session", at, uuid.Nil, uuid.Nil, false)
			return err
		}); txErr != nil {
			t.Fatalf("resolver tolerância em %s: %v", at.Format(time.RFC3339), txErr)
		}
		return cents
	}
	for _, tc := range []struct {
		name string
		at   time.Time
		want int64
	}{
		{"21:00:00 BRT do valid_to ainda vale", instant2100BRT, 5000},
		{"21:00:01 BRT do valid_to ainda vale", instant2101BRT, 5000},
		{"23:59:59 BRT do valid_to ainda vale", instant2359BRT, 5000},
		{"00:00:00 BRT do dia seguinte expirou", instant0000BRT, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolve(tc.at); got != tc.want {
				t.Fatalf("tolerância em %s = %d centavos, esperado %d (valid_to é inclusivo no dia civil de America/Sao_Paulo)",
					tc.at.Format(time.RFC3339), got, tc.want)
			}
		})
	}
}

// TestResolveChargeRuleUsesSaoPauloCivilDay prova que a baixa às 22:00 BRT de
// 10/03 — 01:00Z de 11/03 — usa a regra que vence em 10/03, não a que começa
// em 11/03: rule_id e rule_version mudam na virada de dia local.
func TestResolveChargeRuleUsesSaoPauloCivilDay(t *testing.T) {
	ctx, repository, _, _ := financeTimezoneFixture(t)

	lastDay := time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	ruleLastDay, err := repository.CreateChargeRule(ctx, ChargeRule{
		Direction: "receivable", PenaltyRateMicros: 20000, DailyInterestRateMicros: 1000,
		ValidFrom: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), ValidTo: &lastDay,
	})
	if err != nil {
		t.Fatalf("criar regra do dia 10: %v", err)
	}
	ruleNextDay, err := repository.CreateChargeRule(ctx, ChargeRule{
		Direction: "receivable", PenaltyRateMicros: 50000, DailyInterestRateMicros: 5000,
		ValidFrom: time.Date(2026, 3, 11, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("criar regra do dia 11: %v", err)
	}

	title, err := repository.CreateTitle(ctx, Title{
		Direction: "receivable", AmountCents: 100000,
		DueDate: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual",
	})
	if err != nil {
		t.Fatal(err)
	}
	installment, err := repository.CreateInstallment(ctx, Installment{
		TitleID: title.ID, Number: 1, AmountCents: 100000, DueDate: title.DueDate, Status: "open",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 22:00 BRT de 10/03 = 01:00Z de 11/03. O instante vai em UTC (como chega
	// do banco/JSON); a régua antiga usava o dia UTC gravado no time.Time.
	paidAt := time.Date(2026, 3, 11, 1, 0, 0, 0, time.UTC)
	// Confirma que a régua UTC discriminaria: neste instante o dia UTC já é 11.
	if utcDay := paidAt.UTC().Format("2006-01-02"); utcDay != "2026-03-11" {
		t.Fatalf("instante de teste deveria cair em 11/03 UTC, caiu em %s", utcDay)
	}
	_, settlement, err := repository.SettleInstallment(ctx, "tz182-settle", installment.ID, 100000, paidAt,
		"cash", "", uuid.Nil, uuid.Nil)
	if err != nil {
		t.Fatalf("baixa em %s: %v", paidAt.Format(time.RFC3339), err)
	}
	if settlement.RuleID != ruleLastDay.ID {
		t.Fatalf("baixa usou rule_id %s (regra do dia 11), esperado %s (regra vigente em 10/03 BRT)",
			settlement.RuleID, ruleLastDay.ID)
	}
	if settlement.RuleVersion != ruleLastDay.Version {
		t.Fatalf("rule_version = %d, esperado %d", settlement.RuleVersion, ruleLastDay.Version)
	}
	if ruleNextDay.ID == ruleLastDay.ID {
		t.Fatal("fixture inválida: as duas regras deveriam ter ids diferentes")
	}
}
