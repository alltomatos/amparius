package finance_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCostCenterCompanyIsolation prova o contrato da ADR 0054 / INV-01A:
// centro de custo pertence ao CNPJ, o codigo e unico por empresa e titulo so
// aceita centro da empresa do contexto. Usa amparius_app sem BYPASSRLS.
func TestCostCenterCompanyIsolation(t *testing.T) {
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

	var role string
	var bypass bool
	if err := database.WithTenantTx(db.WithTenant(ctx, uuid.New()), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&role, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || bypass {
		t.Fatalf("teste precisa usar amparius_app sem BYPASSRLS; role=%s bypass=%v", role, bypass)
	}

	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}

	tenantID := uuid.New()
	tenantScope := testFinanceScope(db.WithTenant(ctx, tenantID))
	// amparius_app s? tem GRANT SELECT em identity.tenant/identity.company
	// (migration 0009): o fixture usa o pool admin para criar os dois, como
	// em cash_session_http_test.go.
	if _, err := adminPool.Exec(ctx,
		`INSERT INTO identity.tenant (id, name, document, regime, status) VALUES ($1, $2, $3, $4, $5)`,
		tenantID, "INV-01A "+tenantID.String(), "inv01a-"+tenantID.String(), "economic_group", "active"); err != nil {
		t.Fatalf("criar tenant: %v", err)
	}

	createCompany := func(name string, createdAt time.Time) uuid.UUID {
		var companyID uuid.UUID
		if err := adminPool.QueryRow(ctx,
			`INSERT INTO identity.company (tenant_id, document, name, kind, status, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			tenantID, "cnpj-"+name+"-"+tenantID.String(), name, "funeral", "active", createdAt).Scan(&companyID); err != nil {
			t.Fatalf("criar empresa %s: %v", name, err)
		}
		return companyID
	}
	companyA := createCompany("Empresa A", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	companyB := createCompany("Empresa B", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr != nil {
			t.Errorf("abrir cleanup INV-01A: %v", cleanupErr)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		for _, statement := range []string{
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
			"DELETE FROM finance.title WHERE tenant_id = $1",
			"DELETE FROM finance.cost_center WHERE tenant_id = $1",
			"DELETE FROM identity.company WHERE tenant_id = $1",
			"DELETE FROM identity.tenant WHERE id = $1",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
		} {
			var args []any
			if strings.Contains(statement, "$1") {
				args = []any{tenantID}
			}
			if _, cleanupErr = tx.Exec(cleanupCtx, statement, args...); cleanupErr != nil {
				break
			}
		}
		if cleanupErr == nil {
			cleanupErr = tx.Commit(cleanupCtx)
		}
		if cleanupErr != nil {
			t.Errorf("cleanup INV-01A: %v", cleanupErr)
		}
	})

	ctxA := testFinanceScope(db.WithCompany(tenantScope, companyA))
	ctxB := testFinanceScope(db.WithCompany(tenantScope, companyB))

	createCostCenter := func(tenantCtx context.Context, code string) uuid.UUID {
		var id uuid.UUID
		if err := database.WithTenantTx(tenantCtx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status)
				 VALUES ($1, $2, $3, $4, $5) RETURNING id`,
				tenantID, companyIDFromCtx(t, tenantCtx), code, "Centro "+code, "active").Scan(&id)
		}); err != nil {
			t.Fatalf("criar centro %q: %v", code, err)
		}
		return id
	}

	// (a) o mesmo codigo em duas empresas do mesmo tenant e aceito.
	centerA := createCostCenter(ctxA, "atendimento")
	centerB := createCostCenter(ctxB, "atendimento")
	if centerA == centerB || centerA == uuid.Nil || centerB == uuid.Nil {
		t.Fatalf("centros das duas empresas devem ser distintos: A=%s B=%s", centerA, centerB)
	}

	// O codigo continua unico dentro da mesma empresa.
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status) VALUES ($1, $2, $3, $4, $5)`,
			tenantID, companyA, "atendimento", "Duplicado", "active")
		return err
	}); err == nil {
		t.Fatal("codigo repetido na mesma empresa deveria violar a unicidade")
	}

	// (b) centro da empresa A e invisivel e rejeitado no contexto da empresa B.
	if err := database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
		var visible int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM finance.cost_center`).Scan(&visible); err != nil {
			return err
		}
		if visible != 1 {
			t.Fatalf("contexto da empresa B deveria ver 1 centro, viu %d", visible)
		}
		var found int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM finance.cost_center WHERE id = $1`, centerA).Scan(&found); err != nil {
			return err
		}
		if found != 0 {
			t.Fatalf("centro da empresa A visivel para a empresa B")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status) VALUES ($1, $2, $3, $4, $5)`,
			tenantID, companyA, "transporte", "Invasao", "active")
		return err
	}); err == nil {
		t.Fatal("empresa B nao pode criar centro para a empresa A")
	} else if !isRLSViolation(err) {
		t.Fatalf("insercao cross-company deveria falhar por RLS, falhou com %v", err)
	}

	// (c) titulo com centro de outra empresa e recusado pelo trigger.
	if err := database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO finance.title (tenant_id, direction, amount, due_date, status, origin, cost_center_id, company_id)
			 VALUES ($1, 'receivable', 100.00, '2026-12-10', 'open', 'manual', $2,$3)`,
			tenantID, centerB, companyA)
		return err
	}); err == nil {
		t.Fatal("titulo com centro de outra empresa deveria falhar")
	} else if !strings.Contains(err.Error(), "centro de custo de outra empresa ou tenant") {
		t.Fatalf("erro inesperado no titulo cross-company: %v", err)
	}

	// (d) titulo sem centro continua valido e titulo com centro da propria
	// empresa grava o vinculo.
	var titleWithoutCenter, titleWithCenter uuid.UUID
	if err := database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO finance.title (tenant_id, direction, amount, due_date, status, origin)
			 VALUES ($1, 'receivable', 50.00, '2026-12-11', 'open', 'manual') RETURNING id`,
			tenantID).Scan(&titleWithoutCenter); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO finance.title (tenant_id, direction, amount, due_date, status, origin, cost_center_id, company_id)
			 VALUES ($1, 'payable', 80.00, '2026-12-12', 'open', 'manual', $2,$3) RETURNING id`,
			tenantID, centerB, companyB).Scan(&titleWithCenter); err != nil {
			return err
		}
		var stored uuid.UUID
		return tx.QueryRow(ctx, `SELECT cost_center_id FROM finance.title WHERE id = $1`, titleWithCenter).Scan(&stored)
	}); err != nil {
		t.Fatalf("titulo sem centro ou com centro da propria empresa: %v", err)
	}
	if titleWithoutCenter == uuid.Nil || titleWithCenter == uuid.Nil {
		t.Fatal("titulos validos deveriam ser criados")
	}

	// Sem empresa no contexto, titulo com centro falha fechado.
	if err := database.WithTenantTx(tenantScope, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO finance.title (tenant_id, direction, amount, due_date, status, origin, cost_center_id, company_id)
			 VALUES ($1, 'receivable', 10.00, '2026-12-13', 'open', 'manual', $2,$3)`,
			tenantID, centerB, companyB)
		return err
	}); err == nil {
		t.Fatal("titulo com centro sem app.company_id deveria falhar")
	} else if !strings.Contains(err.Error(), "centro de custo de outra empresa ou tenant") {
		t.Fatalf("erro inesperado sem empresa no contexto: %v", err)
	}
}

func companyIDFromCtx(t *testing.T, ctx context.Context) uuid.UUID {
	t.Helper()
	companyID, err := db.CompanyFromContext(ctx)
	if err != nil {
		t.Fatalf("empresa no contexto: %v", err)
	}
	return companyID
}

func isRLSViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	return errors.As(err, &pgErr) && pgErr.SQLState() == "42501"
}
