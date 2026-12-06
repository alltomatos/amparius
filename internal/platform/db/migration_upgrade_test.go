package db_test

// Teste de upgrade real (issue #169): a migration 0059 faz backfill de
// finance.payment.principal_amount numa tabela append-only. Em base vazia o
// trigger nao tem linha para avaliar e a migration passa; so uma base com
// pagamentos historicos prova o caminho de upgrade. Por isso este teste cria
// um banco descartavel, migra ate a 0058, insere pagamentos como a base de
// hml tem, roda a 0059 (e o restante ate a ultima versao) e verifica o
// backfill e a permanencia do append-only.

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const gooseVersion = "v3.24.3"

// repositoryRoot sobe a partir do diretorio do teste ate achar migrations/.
func repositoryRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("diretorio atual: %v", err)
	}
	for {
		if info, statErr := os.Stat(filepath.Join(dir, "migrations", "0059_finance_charge_rule_settlement.sql")); statErr == nil && !info.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("raiz do repositorio nao encontrada a partir de %s", dir)
		}
		dir = parent
	}
}

// gooseCommand devolve o comando do goose: binario do PATH (CI) e, se nao
// houver, `go run` pinado na mesma versao usada pelos scripts de deploy.
func gooseCommand(t *testing.T) []string {
	t.Helper()
	if bin := os.Getenv("AMPA_GOOSE_BIN"); bin != "" {
		return []string{bin}
	}
	if bin, err := exec.LookPath("goose"); err == nil {
		return []string{bin}
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("goose nao encontrado no PATH e go indisponivel; teste de upgrade exige o goose")
	}
	return []string{goBin, "run", "github.com/pressly/goose/v3/cmd/goose@" + gooseVersion}
}

func runGoose(t *testing.T, root, dsn string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	command := append(gooseCommand(t), "-dir", filepath.Join(root, "migrations"), "postgres", dsn)
	command = append(command, args...)
	cmd := exec.CommandContext(ctx, command[0], command[1:]...)
	cmd.Dir = root
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("goose %s falhou: %v\n%s", strings.Join(args, " "), err, output)
	}
	return string(output)
}

func dsnForDatabase(t *testing.T, baseDSN, database string) string {
	t.Helper()
	parsed, err := url.Parse(baseDSN)
	if err != nil {
		t.Fatalf("DSN administrativo invalido: %v", err)
	}
	parsed.Path = "/" + database
	return parsed.String()
}

var migrationFileVersion = regexp.MustCompile(`^(\d+)_`)

// latestMigrationVersion le migrations/ e devolve o maior numero de versao
// presente no repositorio, sem fixar um valor que fica defasado a cada nova
// migration (issue #169, QA-0059: o teste esperava 64 e quebrou ao chegar 66).
func latestMigrationVersion(t *testing.T, root string) int64 {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "migrations"))
	if err != nil {
		t.Fatalf("listar migrations/: %v", err)
	}
	var latest int64 = -1
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		match := migrationFileVersion.FindStringSubmatch(entry.Name())
		if match == nil {
			continue
		}
		version, err := strconv.ParseInt(match[1], 10, 64)
		if err != nil {
			continue
		}
		if version > latest {
			latest = version
		}
	}
	if latest < 59 {
		t.Fatalf("maior versao de migration encontrada = %d, quer >= 59 (0059 deve existir)", latest)
	}
	return latest
}

func gooseVersionApplied(t *testing.T, ctx context.Context, conn *pgx.Conn) int64 {
	t.Helper()
	var version int64
	if err := conn.QueryRow(ctx, `SELECT COALESCE(max(version_id), 0) FROM public.goose_db_version WHERE is_applied`).Scan(&version); err != nil {
		t.Fatalf("ler versao goose: %v", err)
	}
	return version
}

func TestMigration0059BackfillsAppendOnlyPaymentTable(t *testing.T) {
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN nao definido; teste de upgrade 0059 exige papel administrativo")
	}
	root := repositoryRoot(t)
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatalf("conectar como administrador: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()

	database := "amparius_ug_0059_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	if _, err := admin.Exec(ctx, fmt.Sprintf(`CREATE DATABASE %s`, pgx.Identifier{database}.Sanitize())); err != nil {
		t.Fatalf("criar banco descartavel %s: %v", database, err)
	}
	upgradeDSN := dsnForDatabase(t, adminDSN, database)

	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_, _ = admin.Exec(cleanupCtx, fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, pgx.Identifier{database}.Sanitize()))
	})

	// 1. Base na versao anterior a correcao (0058), como hml esta hoje.
	runGoose(t, root, upgradeDSN, "up-to", "58")

	conn, err := pgx.Connect(ctx, upgradeDSN)
	if err != nil {
		t.Fatalf("conectar no banco de upgrade: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if version := gooseVersionApplied(t, ctx, conn); version != 58 {
		t.Fatalf("versao apos up-to 58 = %d, quer 58", version)
	}

	// 2. Historico financeiro anterior a fatia: tenant, titulo, parcelas e
	// pagamentos. Os valores respeitam o trigger de saldo vigente na 0058.
	tenantID := uuid.New()
	titleID := uuid.New()
	installmentFull := uuid.New()
	installmentPartial := uuid.New()
	paymentFull := uuid.New()
	paymentPartial := uuid.New()

	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatalf("iniciar fixture: %v", err)
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID.String()); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatalf("fixar tenant no contexto: %v", err)
	}
	for _, statement := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO identity.tenant (id, name, document, regime, status) VALUES ($1, $2, $3, $4, $5)`,
			[]any{tenantID, "UG 0059 " + tenantID.String(), "doc-" + tenantID.String(), "economic_group", "active"}},
		{`INSERT INTO finance.title (id, tenant_id, direction, amount, due_date, status, origin) VALUES ($1, $2, 'receivable', 1400.00, '2026-12-01', 'open', 'manual')`,
			[]any{titleID, tenantID}},
		{`INSERT INTO finance.installment (id, tenant_id, title_id, number, amount, due_date, status) VALUES ($1, $2, $3, 1, 1000.00, '2026-12-01', 'open')`,
			[]any{installmentFull, tenantID, titleID}},
		{`INSERT INTO finance.installment (id, tenant_id, title_id, number, amount, due_date, status) VALUES ($1, $2, $3, 2, 400.00, '2027-01-01', 'open')`,
			[]any{installmentPartial, tenantID, titleID}},
		{`INSERT INTO finance.payment (id, tenant_id, installment_id, amount, paid_at, method) VALUES ($1, $2, $3, 1000.00, '2026-11-20T15:00:00Z', 'pix')`,
			[]any{paymentFull, tenantID, installmentFull}},
		{`INSERT INTO finance.payment (id, tenant_id, installment_id, amount, paid_at, method) VALUES ($1, $2, $3, 150.00, '2026-11-25T15:00:00Z', 'cash')`,
			[]any{paymentPartial, tenantID, installmentPartial}},
	} {
		if _, err := tx.Exec(ctx, statement.sql, statement.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatalf("fixture historica: %v\nSQL: %s", err, statement.sql)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit da fixture: %v", err)
	}

	var hasColumn bool
	if err := conn.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			 WHERE table_schema = 'finance' AND table_name = 'payment' AND column_name = 'principal_amount'
		)`).Scan(&hasColumn); err != nil {
		t.Fatalf("checar coluna antes da 0059: %v", err)
	}
	if hasColumn {
		t.Fatal("finance.payment.principal_amount ja existia na versao 58")
	}

	// 3. Upgrade: 0059 roda com pagamentos na tabela e o restante segue
	// ate a ultima migration presente no repositorio (nao fixar o numero:
	// ele muda a cada nova fatia).
	wantVersion := latestMigrationVersion(t, root)
	runGoose(t, root, upgradeDSN, "up")
	if version := gooseVersionApplied(t, ctx, conn); version != wantVersion {
		t.Fatalf("versao final = %d, quer %d", version, wantVersion)
	}

	type paymentRow struct {
		id        uuid.UUID
		amount    string
		principal string
	}
	rows, err := conn.Query(ctx, `
		SELECT id, amount::text, principal_amount::text
		  FROM finance.payment
		 WHERE tenant_id = $1
		 ORDER BY paid_at`, tenantID)
	if err != nil {
		t.Fatalf("ler pagamentos backfillados: %v", err)
	}
	var payments []paymentRow
	for rows.Next() {
		var row paymentRow
		if err := rows.Scan(&row.id, &row.amount, &row.principal); err != nil {
			rows.Close()
			t.Fatalf("ler linha de payment: %v", err)
		}
		payments = append(payments, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatalf("iterar payments: %v", err)
	}
	if len(payments) != 2 {
		t.Fatalf("pagamentos historicos = %d, quer 2", len(payments))
	}
	for _, payment := range payments {
		if payment.principal != payment.amount {
			t.Fatalf("backfill de %s: principal_amount=%s amount=%s, quer iguais", payment.id, payment.principal, payment.amount)
		}
	}

	// Coluna obrigatoria, constraint de faixa e trigger de saldo novo ativos.
	var isNullable string
	var checkCount int
	if err := conn.QueryRow(ctx, `
		SELECT is_nullable FROM information_schema.columns
		 WHERE table_schema = 'finance' AND table_name = 'payment' AND column_name = 'principal_amount'`).Scan(&isNullable); err != nil {
		t.Fatalf("checar NOT NULL de principal_amount: %v", err)
	}
	if isNullable != "NO" {
		t.Fatalf("principal_amount is_nullable=%s, quer NO", isNullable)
	}
	if err := conn.QueryRow(ctx, `
		SELECT count(*) FROM pg_constraint
		 WHERE conrelid = 'finance.payment'::regclass AND conname = 'payment_principal_amount_ck'`).Scan(&checkCount); err != nil {
		t.Fatalf("checar constraint de principal_amount: %v", err)
	}
	if checkCount != 1 {
		t.Fatalf("constraint payment_principal_amount_ck ausente")
	}

	// 4. Append-only continua valendo depois da migration, inclusive para o
	// papel dono/superusuario que rodou o backfill: o trigger volta ativo.
	var triggerEnabled string
	if err := conn.QueryRow(ctx, `
		SELECT tgenabled::text FROM pg_trigger
		 WHERE tgrelid = 'finance.payment'::regclass AND tgname = 'payment_append_only' AND NOT tgisinternal`).Scan(&triggerEnabled); err != nil {
		t.Fatalf("checar trigger payment_append_only: %v", err)
	}
	if triggerEnabled != "O" {
		t.Fatalf("payment_append_only tgenabled=%s, quer O (ativo)", triggerEnabled)
	}

	_, updateErr := conn.Exec(ctx, `UPDATE finance.payment SET amount = amount WHERE id = $1`, paymentFull)
	assertAppendOnlyRejected(t, "UPDATE", updateErr)
	_, deleteErr := conn.Exec(ctx, `DELETE FROM finance.payment WHERE id = $1`, paymentFull)
	assertAppendOnlyRejected(t, "DELETE", deleteErr)

	// O backfill nao pode ter sido aplicado a custo de apagar a protecao em
	// outras tabelas historicas.
	for _, table := range []string{"ledger_entry", "cash_movement"} {
		var enabled string
		if err := conn.QueryRow(ctx, `
			SELECT tgenabled::text FROM pg_trigger
			 WHERE tgrelid = ('finance.' || $1)::regclass AND tgname = ($1 || '_append_only') AND NOT tgisinternal`, table).Scan(&enabled); err != nil {
			t.Fatalf("checar trigger append-only de finance.%s: %v", table, err)
		}
		if enabled != "O" {
			t.Fatalf("trigger append-only de finance.%s tgenabled=%s, quer O", table, enabled)
		}
	}
}

func assertAppendOnlyRejected(t *testing.T, operation string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("%s em finance.payment deveria ser recusado pelo append-only", operation)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("%s em finance.payment: erro inesperado %v", operation, err)
	}
	if pgErr.Code != "P0001" || !strings.Contains(pgErr.Message, "append-only") {
		t.Fatalf("%s em finance.payment: quer P0001 append-only, recebido %s: %s", operation, pgErr.Code, pgErr.Message)
	}
}
