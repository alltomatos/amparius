package finance_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestTitleCostCenterReclassify prova a opcao B da issue #147 (FIN-01D,
// decisao de Ronaldo): reclassificacao de centro de custo em titulo existente
// com amparius_app NOSUPERUSER/NOBYPASSRLS, grant restrito a
// (cost_center_id, cost_center_reclass_idempotency_key, updated_at, version),
// auditoria em audit.log, idempotencia e controle de concorrencia por versao.
func TestTitleCostCenterReclassify(t *testing.T) {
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

	// Grant restrito: nenhuma outra coluna de finance.title aceita UPDATE.
	var updatableColumns []string
	if err := database.WithTenantTx(db.WithTenant(ctx, uuid.New()), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT column_name FROM information_schema.column_privileges
			WHERE grantee = current_user AND table_schema = 'finance' AND table_name = 'title' AND privilege_type = 'UPDATE'
			ORDER BY column_name`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var column string
			if err := rows.Scan(&column); err != nil {
				return err
			}
			updatableColumns = append(updatableColumns, column)
		}
		return rows.Err()
	}); err != nil {
		t.Fatal(err)
	}
	// status entrou na migration 0059 (FIN-03B, issue #159): a baixa
	// determinística precisa transicionar open -> partially_paid -> paid.
	// category_id e category_reclass_idempotency_key entraram na migration 0079
	// (#272): o grant continua sendo mínimo, só com as colunas das duas
	// reclassificações e o núcleo de versão/status.
	want := []string{"category_id", "category_reclass_idempotency_key", "cost_center_id", "cost_center_reclass_idempotency_key", "status", "updated_at", "version"}
	if len(updatableColumns) != len(want) {
		t.Fatalf("grant de UPDATE em finance.title deveria ter %d colunas, tem %v", len(want), updatableColumns)
	}
	for i, column := range want {
		if updatableColumns[i] != column {
			t.Fatalf("grant de UPDATE em finance.title inesperado: %v", updatableColumns)
		}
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
	// amparius_app só tem GRANT SELECT em identity.tenant/identity.company
	// (migration 0009): o fixture usa o pool admin, como em
	// cash_session_http_test.go.
	if _, err := adminPool.Exec(ctx,
		`INSERT INTO identity.tenant (id, name, document, regime, status) VALUES ($1, $2, $3, $4, $5)`,
		tenantID, "FIN-01D "+tenantID.String(), "fin01d-"+tenantID.String(), "economic_group", "active"); err != nil {
		t.Fatalf("criar tenant: %v", err)
	}

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr != nil {
			t.Errorf("abrir cleanup FIN-01D: %v", cleanupErr)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		statements := []struct {
			sql  string
			args []any
		}{
			{"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve", nil},
			{"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only", nil},
			{"DELETE FROM audit.log WHERE tenant_id = $1", []any{tenantID}},
			{"DELETE FROM finance.title WHERE tenant_id = $1", []any{tenantID}},
			{"DELETE FROM finance.cost_center WHERE tenant_id = $1", []any{tenantID}},
			{"DELETE FROM identity.company WHERE tenant_id = $1", []any{tenantID}},
			{"DELETE FROM identity.tenant WHERE id = $1", []any{tenantID}},
			{"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only", nil},
			{"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve", nil},
		}
		for _, statement := range statements {
			if _, cleanupErr = tx.Exec(cleanupCtx, statement.sql, statement.args...); cleanupErr != nil {
				break
			}
		}
		if cleanupErr == nil {
			cleanupErr = tx.Commit(cleanupCtx)
		}
		if cleanupErr != nil {
			t.Errorf("cleanup FIN-01D: %v", cleanupErr)
		}
	})

	var companyA, companyB uuid.UUID
	if err := adminPool.QueryRow(ctx,
		`INSERT INTO identity.company (tenant_id, document, name, kind, status, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		tenantID, "cnpj-a-"+tenantID.String(), "Empresa A", "funeral", "active", time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).Scan(&companyA); err != nil {
		t.Fatalf("criar empresas: %v", err)
	}
	if err := adminPool.QueryRow(ctx,
		`INSERT INTO identity.company (tenant_id, document, name, kind, status, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		tenantID, "cnpj-b-"+tenantID.String(), "Empresa B", "funeral", "active", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)).Scan(&companyB); err != nil {
		t.Fatalf("criar empresas: %v", err)
	}

	ctxA := testFinanceScope(db.WithCompany(tenantScope, companyA))
	ctxB := testFinanceScope(db.WithCompany(tenantScope, companyB))

	var centerA1, centerA2, centerB uuid.UUID
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			tenantID, companyA, "atendimento", "Atendimento", "active").Scan(&centerA1); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			tenantID, companyA, "transporte", "Transporte", "active").Scan(&centerA2)
	}); err != nil {
		t.Fatalf("criar centros da empresa A: %v", err)
	}
	if err := database.WithTenantTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			tenantID, companyB, "floricultura", "Floricultura", "active").Scan(&centerB)
	}); err != nil {
		t.Fatalf("criar centro da empresa B: %v", err)
	}

	repository, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	// Criação própria da empresa: título sem centro continua válido, título
	// com centro da própria empresa grava o vínculo.
	titleNoCenter, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", AmountCents: 10000, DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("criar título sem centro: %v", err)
	}
	if titleNoCenter.CostCenterID != uuid.Nil {
		t.Fatal("título sem centro deveria ficar com cost_center_id nulo")
	}

	title, err := repository.CreateTitle(ctxA, finance.Title{Direction: "receivable", CostCenterID: centerA1, AmountCents: 20000, DueDate: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("criar título com centro próprio: %v", err)
	}
	if title.CostCenterID != centerA1 || title.Version != 1 {
		t.Fatalf("título criado inesperado: %+v", title)
	}

	// Rejeição cross-company na criação (trigger da 0047, já coberto por
	// TestCostCenterCompanyIsolation; aqui confirma-se que persiste).
	if _, err := repository.CreateTitle(ctxB, finance.Title{Direction: "receivable", CostCenterID: centerA1, AmountCents: 100, DueDate: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"}); err == nil {
		t.Fatal("criação de título com centro de outra empresa deveria falhar")
	} else if !strings.Contains(err.Error(), "centro de custo de outra empresa ou tenant") {
		t.Fatalf("erro inesperado: %v", err)
	}

	// Reclassificação auditada: troca para outro centro da mesma empresa.
	reclassified, err := repository.ReclassifyTitleCostCenter(ctxA, "reclass-key-1", title.ID, centerA2, title.Version, "correcao_centro_custo")
	if err != nil {
		t.Fatalf("reclassificar título: %v", err)
	}
	if reclassified.CostCenterID != centerA2 || reclassified.Version != title.Version+1 {
		t.Fatalf("reclassificação não aplicou o esperado: %+v", reclassified)
	}

	var auditCount int
	var detail string
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*), max(detail::text) FROM audit.log
			WHERE tenant_id=$1 AND resource_id=$2 AND action='finance.title.cost_center_reclassified'`,
			tenantID, title.ID).Scan(&auditCount, &detail)
	}); err != nil {
		t.Fatalf("consultar auditoria: %v", err)
	}
	if auditCount != 1 {
		t.Fatalf("esperava 1 entrada de auditoria, teve %d", auditCount)
	}
	if !strings.Contains(detail, centerA1.String()) || !strings.Contains(detail, centerA2.String()) || !strings.Contains(detail, "correcao_centro_custo") {
		t.Fatalf("detalhe de auditoria não registra antes/depois/motivo: %s", detail)
	}

	// Idempotência: repetir a mesma chave com o mesmo destino devolve o mesmo
	// resultado sem gerar segunda entrada de auditoria.
	replay, err := repository.ReclassifyTitleCostCenter(ctxA, "reclass-key-1", title.ID, centerA2, title.Version, "correcao_centro_custo")
	if err != nil {
		t.Fatalf("repetir reclassificação idempotente: %v", err)
	}
	if replay.CostCenterID != centerA2 || replay.Version != reclassified.Version {
		t.Fatalf("replay idempotente divergiu: %+v", replay)
	}
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND resource_id=$2 AND action='finance.title.cost_center_reclassified'`,
			tenantID, title.ID).Scan(&auditCount)
	}); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("replay idempotente não deveria gerar nova auditoria, tem %d", auditCount)
	}

	// Mesma chave com destino diferente é conflito.
	if _, err := repository.ReclassifyTitleCostCenter(ctxA, "reclass-key-1", title.ID, centerA1, reclassified.Version, "correcao_centro_custo"); !errors.Is(err, finance.ErrIdempotencyConflict) {
		t.Fatalf("chave reutilizada com destino diferente deveria ser ErrIdempotencyConflict, foi %v", err)
	}

	// Versão divergente é rejeitada (concorrência otimista).
	if _, err := repository.ReclassifyTitleCostCenter(ctxA, "reclass-key-2", title.ID, centerA1, title.Version, "correcao_centro_custo"); !errors.Is(err, finance.ErrVersionConflict) {
		t.Fatalf("versão divergente deveria ser ErrVersionConflict, foi %v", err)
	}

	// Centro de outra empresa é rejeitado na reclassificação pelo mesmo trigger.
	if _, err := repository.ReclassifyTitleCostCenter(ctxA, "reclass-key-3", title.ID, centerB, reclassified.Version, "correcao_centro_custo"); err == nil {
		t.Fatal("reclassificar para centro de outra empresa deveria falhar")
	} else if !strings.Contains(err.Error(), "centro de custo de outra empresa ou tenant") {
		t.Fatalf("erro inesperado na reclassificação cross-company: %v", err)
	}

	// Motivo fora do vocabulário controlado é rejeitado antes de tocar o banco.
	if _, err := repository.ReclassifyTitleCostCenter(ctxA, "reclass-key-4", title.ID, centerA1, reclassified.Version, "Motivo com espaço e PII@x.com"); !errors.Is(err, finance.ErrInvalidReasonCode) {
		t.Fatalf("motivo inválido deveria ser ErrInvalidReasonCode, foi %v", err)
	}

	// Concorrência: duas reclassificações simultâneas com a mesma versão
	// esperada — só uma pode vencer, a outra recebe ErrVersionConflict.
	final := reclassified
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, resultErr := repository.ReclassifyTitleCostCenter(ctxA, "reclass-concurrent-"+string(rune('a'+i)), final.ID, centerA1, final.Version, "correcao_centro_custo")
			results[i] = resultErr
		}(i)
	}
	wg.Wait()
	successCount, conflictCount := 0, 0
	for _, resultErr := range results {
		switch {
		case resultErr == nil:
			successCount++
		case errors.Is(resultErr, finance.ErrVersionConflict):
			conflictCount++
		default:
			t.Fatalf("resultado inesperado na concorrência: %v", resultErr)
		}
	}
	if successCount != 1 || conflictCount != 1 {
		t.Fatalf("concorrência deveria ter 1 sucesso e 1 conflito, teve %d sucessos e %d conflitos", successCount, conflictCount)
	}
}
