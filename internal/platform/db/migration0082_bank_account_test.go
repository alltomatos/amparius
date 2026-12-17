package db_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func createDisposableMigrationDB(t *testing.T, adminDSN, appBaseDSN, prefix string) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatalf("conectar admin para criar banco descartável: %v", err)
	}
	defer func() { _ = admin.Close(ctx) }()
	name := prefix + "_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
	if _, err := admin.Exec(ctx, fmt.Sprintf(`CREATE DATABASE %s`, pgx.Identifier{name}.Sanitize())); err != nil {
		t.Fatalf("criar banco descartável %s: %v", name, err)
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), time.Minute)
		defer stop()
		conn, connectErr := pgx.Connect(cleanupCtx, adminDSN)
		if connectErr != nil {
			t.Errorf("conectar para dropar %s: %v", name, connectErr)
			return
		}
		defer func() { _ = conn.Close(cleanupCtx) }()
		if _, dropErr := conn.Exec(cleanupCtx, fmt.Sprintf(`DROP DATABASE IF EXISTS %s WITH (FORCE)`, pgx.Identifier{name}.Sanitize())); dropErr != nil {
			t.Errorf("dropar banco descartável %s: %v", name, dropErr)
		}
	})
	return dsnForDatabase(t, adminDSN, name), dsnForDatabase(t, appBaseDSN, name)
}

func verifyBankAccount0082Schema(t *testing.T, ctx context.Context, conn *pgx.Conn) {
	t.Helper()
	var dataType, isNullable string
	if err := conn.QueryRow(ctx, `SELECT data_type, is_nullable FROM information_schema.columns
		WHERE table_schema='finance' AND table_name='bank_account' AND column_name='idempotency_key'`).Scan(&dataType, &isNullable); err != nil {
		t.Fatalf("coluna idempotency_key ausente: %v", err)
	}
	if dataType != "text" || isNullable != "YES" {
		t.Fatalf("idempotency_key = %s nullable=%s; esperado text/YES", dataType, isNullable)
	}
	indexes := map[string]string{}
	rows, err := conn.Query(ctx, `SELECT indexname, indexdef FROM pg_indexes
		WHERE schemaname='finance' AND tablename='bank_account'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name, def string
		if err := rows.Scan(&name, &def); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		indexes[name] = def
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	idem, ok := indexes["bank_account_tenant_idempotency_uq"]
	if !ok || !strings.Contains(idem, "UNIQUE INDEX") || !strings.Contains(idem, "(tenant_id, idempotency_key)") || !strings.Contains(idem, "idempotency_key IS NOT NULL") {
		t.Fatalf("índice de idempotência incorreto: %q", idem)
	}
	identifier, ok := indexes["bank_account_creation_identifier_uq"]
	if !ok || !strings.Contains(identifier, "UNIQUE INDEX") || !strings.Contains(identifier, "NULLIF(btrim(bank_code)") ||
		!strings.Contains(identifier, "NULLIF(btrim(branch)") || !strings.Contains(identifier, "NULLIF(btrim(account_number)") ||
		!strings.Contains(identifier, "idempotency_key IS NOT NULL") || !strings.Contains(identifier, "company_id IS NOT NULL") {
		t.Fatalf("índice de identificador bancário incorreto: %q", identifier)
	}
	var checkDef string
	if err := conn.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid='finance.bank_account'::regclass AND conname='bank_account_company_required_on_key_ck'`).Scan(&checkDef); err != nil {
		t.Fatalf("CHECK condicional ausente: %v", err)
	}
	if !strings.Contains(checkDef, "idempotency_key IS NULL") || !strings.Contains(checkDef, "company_id IS NOT NULL") {
		t.Fatalf("CHECK condicional inesperado: %s", checkDef)
	}
	var selectGrants, insertGrants, updateGrants, deleteGrants bool
	if err := conn.QueryRow(ctx, `SELECT has_table_privilege('amparius_app','finance.bank_account','SELECT'),
		has_table_privilege('amparius_app','finance.bank_account','INSERT'),
		has_table_privilege('amparius_app','finance.bank_account','UPDATE'),
		has_table_privilege('amparius_app','finance.bank_account','DELETE')`).Scan(&selectGrants, &insertGrants, &updateGrants, &deleteGrants); err != nil {
		t.Fatal(err)
	}
	if !selectGrants || !insertGrants || updateGrants || deleteGrants {
		t.Fatalf("grants de amparius_app inesperados: select=%v insert=%v update=%v delete=%v", selectGrants, insertGrants, updateGrants, deleteGrants)
	}
}

func verifyAppRoleAndInsert(t *testing.T, ctx context.Context, app *pgx.Conn, tenantID, companyID uuid.UUID, key, bankCode, branch, number string) uuid.UUID {
	t.Helper()
	var role string
	var super, bypass bool
	if err := app.QueryRow(ctx, `SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&role, &super, &bypass); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || super || bypass {
		t.Fatalf("runtime precisa ser amparius_app sem SUPERUSER/BYPASSRLS; role=%s super=%v bypass=%v", role, super, bypass)
	}
	tx, err := app.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID.String()); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO finance.bank_account
		(tenant_id, company_id, name, kind, bank_code, branch, account_number, status, opening_balance, opening_balance_at, idempotency_key)
		VALUES ($1,$2,'Conta App','checking',$3,$4,$5,'active',0,'2026-12-16',$6) RETURNING id`,
		tenantID, companyID, bankCode, branch, number, key).Scan(&id); err != nil {
		t.Fatalf("amparius_app deveria inserir conta com idempotency_key: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return id
}

func expectAppUpdateDenied(t *testing.T, ctx context.Context, app *pgx.Conn, tenantID, id uuid.UUID) error {
	t.Helper()
	tx, err := app.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID.String()); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE finance.bank_account SET name='negado' WHERE id=$1`, id)
	if err == nil {
		t.Fatal("amparius_app não pode ter UPDATE em finance.bank_account")
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("UPDATE deveria falhar por permissão (42501), falhou com %v", err)
	}
	return nil
}

func TestMigration0082FinanceBankAccountCleanInstall(t *testing.T) {
	adminDSN, appBaseDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN"), os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if adminDSN == "" || appBaseDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN e AMPA_TEST_POSTGRES_DSN são necessários")
	}
	root := repositoryRoot(t)
	adminTargetDSN, appTargetDSN := createDisposableMigrationDB(t, adminDSN, appBaseDSN, "amparius_clean_0082")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	runGoose(t, root, adminTargetDSN, "up")
	admin, err := pgx.Connect(ctx, adminTargetDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if version := gooseVersionApplied(t, ctx, admin); version < 82 || version != latestMigrationVersion(t, root) {
		t.Fatalf("instalação limpa aplicou versão %d; esperado %d", version, latestMigrationVersion(t, root))
	}
	verifyBankAccount0082Schema(t, ctx, admin)

	tenantID := uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,'economic_group','active')`,
		tenantID, "Clean 0082 "+tenantID.String(), "clean-0082-"+tenantID.String()); err != nil {
		t.Fatal(err)
	}
	var companyID uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id,document,name,kind,status)
		VALUES ($1,$2,$3,'funeral','active') RETURNING id`, tenantID, "clean-cnpj-"+uuid.NewString(), "Empresa Clean").Scan(&companyID); err != nil {
		t.Fatal(err)
	}
	app, err := pgx.Connect(ctx, appTargetDSN)
	if err != nil {
		t.Fatalf("conectar como amparius_app no banco limpo: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()
	id := verifyAppRoleAndInsert(t, ctx, app, tenantID, companyID, "clean-key", "001", "0001", "123")
	var storedKey string
	if err := admin.QueryRow(ctx, `SELECT idempotency_key FROM finance.bank_account WHERE id=$1`, id).Scan(&storedKey); err != nil || storedKey != "clean-key" {
		t.Fatalf("linha inserida pela app não persistiu: key=%q err=%v", storedKey, err)
	}
	if err := expectAppUpdateDenied(t, ctx, app, tenantID, id); err != nil {
		t.Fatal(err)
	}
}

func TestMigration0082FinanceBankAccountUpgradeAndPreflight(t *testing.T) {
	adminDSN, appBaseDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN"), os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if adminDSN == "" || appBaseDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN e AMPA_TEST_POSTGRES_DSN são necessários")
	}
	root := repositoryRoot(t)
	adminTargetDSN, appTargetDSN := createDisposableMigrationDB(t, adminDSN, appBaseDSN, "amparius_up_0082")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	runGoose(t, root, adminTargetDSN, "up-to", "81")
	admin, err := pgx.Connect(ctx, adminTargetDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if version := gooseVersionApplied(t, ctx, admin); version != 81 {
		t.Fatalf("versão após up-to 81 = %d", version)
	}

	tenantA, tenantB := uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,'economic_group','active')`,
			tenant, "Upgrade 0082 "+tenant.String(), "upgrade-0082-"+tenant.String()); err != nil {
			t.Fatal(err)
		}
	}
	newCompany := func(tenant uuid.UUID, label string) uuid.UUID {
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id,document,name,kind,status)
			VALUES ($1,$2,$3,'funeral','active') RETURNING id`, tenant, "up-"+label+"-"+uuid.NewString(), "Empresa "+label).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	companyA1 := newCompany(tenantA, "A1")
	companyA2 := newCompany(tenantA, "A2")
	companyB := newCompany(tenantB, "B")

	type legacyRow struct {
		id                           uuid.UUID
		tenant, company              *uuid.UUID
		name, kind, status           string
		bankCode, branch, accountNum *string
		balance, openingAt           *string
	}
	str := func(v string) *string { return &v }
	legacyRows := []legacyRow{
		{id: uuid.New(), tenant: &tenantA, company: nil, name: "Sem CNPJ", kind: "checking", status: "active", balance: str("100.00"), openingAt: str("2026-01-01")},
		{id: uuid.New(), tenant: &tenantA, company: &companyA1, name: "Caixa Legado", kind: "cash", status: "active", balance: str("250.00"), openingAt: str("2026-01-01")},
		{id: uuid.New(), tenant: &tenantA, company: &companyA1, name: "Sem Data", kind: "checking", status: "active", balance: str("50.00")},
		{id: uuid.New(), tenant: &tenantA, company: &companyA1, name: "Data Futura", kind: "savings", status: "active", balance: str("150.00"), openingAt: str("2090-01-15")},
		{id: uuid.New(), tenant: &tenantA, company: &companyA1, name: "Inativa Saldo", kind: "checking", status: "inactive", balance: str("75.00"), openingAt: str("2026-01-01")},
		{id: uuid.New(), tenant: &tenantA, company: &companyA1, name: "Acima Sem Data", kind: "checking", status: "active", balance: str("90071992547410.00")},
		{id: uuid.New(), tenant: &tenantA, company: &companyA1, name: "Acima Futura", kind: "savings", status: "active", balance: str("90071992547410.00"), openingAt: str("2090-01-15")},
		{id: uuid.New(), tenant: &tenantA, company: &companyA1, name: "Dup Um", kind: "checking", status: "active", bankCode: str(" 001 "), branch: str(" 1234 "), accountNum: str(" 0001 "), balance: str("0.00"), openingAt: str("2026-01-01")},
		{id: uuid.New(), tenant: &tenantA, company: &companyA1, name: "Dup Dois", kind: "checking", status: "active", bankCode: str("001"), branch: str("1234"), accountNum: str("0001"), balance: str("0.00"), openingAt: str("2026-01-01")},
		{id: uuid.New(), tenant: &tenantA, company: &companyA1, name: "Legado Limpo", kind: "checking", status: "active", bankCode: str("777"), branch: str("888"), accountNum: str("999"), balance: str("10.00"), openingAt: str("2026-01-01")},
		{id: uuid.New(), tenant: &tenantB, company: &companyB, name: "Tenant B Legado", kind: "checking", status: "active", bankCode: str("555"), branch: str("555"), accountNum: str("555"), balance: str("1.00"), openingAt: str("2026-01-01")},
	}
	for _, row := range legacyRows {
		if _, err := admin.Exec(ctx, `INSERT INTO finance.bank_account
			(id,tenant_id,company_id,name,kind,bank_code,branch,account_number,status,opening_balance,opening_balance_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::numeric,$11::date)`,
			row.id, *row.tenant, row.company, row.name, row.kind, row.bankCode, row.branch, row.accountNum, row.status, row.balance, row.openingAt); err != nil {
			t.Fatalf("inserir legado %s: %v", row.name, err)
		}
	}
	snapshot := func() string {
		var value string
		if err := admin.QueryRow(ctx, `SELECT count(*)::text || ':' || md5(string_agg(
			id::text || ':' || coalesce(opening_balance::text,'') || ':' || coalesce(company_id::text,'') || ':' || coalesce(bank_code,''),
			',' ORDER BY id)) FROM finance.bank_account`).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	before := snapshot()

	preflightSQL, err := os.ReadFile(filepath.Join(root, "scripts", "finance", "bank_account_legacy_preflight.sql"))
	if err != nil {
		t.Fatal(err)
	}
	rows := runPreflightScript(t, ctx, admin, string(preflightSQL))
	if after := snapshot(); after != before {
		t.Fatalf("preflight alterou dados: %s -> %s", before, after)
	}
	allCells := strings.Join(flattenRows(rows), "\n")
	for i, row := range legacyRows {
		present := strings.Contains(allCells, row.id.String())
		if i == len(legacyRows)-1 || row.name == "Legado Limpo" {
			if present {
				t.Fatalf("preflight listou conta limpa %s", row.name)
			}
		} else if !present {
			t.Fatalf("preflight não listou legado %s (%s):\n%s", row.name, row.id, allCells)
		}
	}

	runGoose(t, root, adminTargetDSN, "up-to", "82")
	if version := gooseVersionApplied(t, ctx, admin); version != 82 {
		t.Fatalf("versão após upgrade 0081→0082 = %d", version)
	}
	verifyBankAccount0082Schema(t, ctx, admin)
	if after := snapshot(); after != before {
		t.Fatalf("upgrade 0082 alterou linhas legadas: %s -> %s", before, after)
	}
	var aboveBalance string
	var aboveNullDate bool
	if err := admin.QueryRow(ctx, `SELECT opening_balance::text, opening_balance_at IS NULL FROM finance.bank_account WHERE id=$1`, legacyRows[5].id).Scan(&aboveBalance, &aboveNullDate); err != nil {
		t.Fatal(err)
	}
	if aboveBalance != "90071992547410.00" || !aboveNullDate {
		t.Fatalf("saldo legado acima do limite mudou: balance=%s null_date=%v", aboveBalance, aboveNullDate)
	}

	app, err := pgx.Connect(ctx, appTargetDSN)
	if err != nil {
		t.Fatalf("conectar como amparius_app: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()
	// O índice parcial ignora as duplicidades legadas (idempotency_key NULL):
	// a app consegue inserir uma nova conta com a mesma tupla normalizada.
	insertedID := verifyAppRoleAndInsert(t, ctx, app, tenantA, companyA1, "app-key-1", "001", "1234", "0001")
	var count int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.bank_account WHERE id=$1`, insertedID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("insert da app não persistiu: %v count=%d", err, count)
	}
	if err := expectAppUpdateDenied(t, ctx, app, tenantA, insertedID); err != nil {
		t.Fatal(err)
	}
	insertAsApp := func(tenant, company uuid.UUID, name, key, bankCode, branch, number string) error {
		t.Helper()
		tx, err := app.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant.String()); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO finance.bank_account
			(tenant_id,company_id,name,kind,bank_code,branch,account_number,status,opening_balance,opening_balance_at,idempotency_key)
			VALUES ($1,$2,$3,'checking',$4,$5,$6,'active',0,'2026-12-16',$7)`,
			tenant, company, name, bankCode, branch, number, key); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	expectPGError := func(err error, code, constraint string) {
		t.Helper()
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != code || (constraint != "" && pgErr.ConstraintName != constraint) {
			t.Fatalf("esperado erro %s %s, veio %v", code, constraint, err)
		}
	}
	// Duas linhas novas com a mesma tupla normalizada violam o índice único.
	expectPGError(insertAsApp(tenantA, companyA1, "Dup Nova", "app-key-2", " 001 ", "1234", "0001"), "23505", "bank_account_creation_identifier_uq")
	// Zeros à esquerda são preservados: "001" não é "1".
	if err := insertAsApp(tenantA, companyA1, "Zero Distinto", "app-key-zero", "1", "1234", "0001"); err != nil {
		t.Fatalf("zeros à esquerda deveriam distinguir a tupla: %v", err)
	}
	// Chave de idempotência é única por tenant, mesmo com corpo/empresa diferentes.
	expectPGError(insertAsApp(tenantA, companyA2, "Mesma Chave", "app-key-1", "", "", ""), "23505", "bank_account_tenant_idempotency_uq")
	// Em outro tenant a mesma chave é independente.
	if err := insertAsApp(tenantB, companyB, "Outro Tenant", "app-key-1", "", "", ""); err != nil {
		t.Fatalf("mesma chave em outro tenant deveria ser aceita: %v", err)
	}
	// CHECK condicional: chave preenchida exige company_id.
	_, err = admin.Exec(ctx, `INSERT INTO finance.bank_account (tenant_id,company_id,name,kind,status,idempotency_key)
		VALUES ($1,NULL,'Sem Empresa','checking','active','sem-empresa')`, tenantA)
	expectPGError(err, "23514", "bank_account_company_required_on_key_ck")

	// Rollback Down do 0082 em banco descartável.
	runGoose(t, root, adminTargetDSN, "down")
	if version := gooseVersionApplied(t, ctx, admin); version != 81 {
		t.Fatalf("versão após Down = %d, esperado 81", version)
	}
	var columnCount int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema='finance' AND table_name='bank_account' AND column_name='idempotency_key'`).Scan(&columnCount); err != nil {
		t.Fatal(err)
	}
	if columnCount != 0 {
		t.Fatal("Down deixou idempotency_key")
	}
	var indexCount int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM pg_indexes WHERE schemaname='finance' AND tablename='bank_account'
		AND indexname IN ('bank_account_tenant_idempotency_uq','bank_account_creation_identifier_uq')`).Scan(&indexCount); err != nil {
		t.Fatal(err)
	}
	if indexCount != 0 {
		t.Fatalf("Down deixou índices: %d", indexCount)
	}
	var constraintCount int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM pg_constraint WHERE conrelid='finance.bank_account'::regclass
		AND conname='bank_account_company_required_on_key_ck'`).Scan(&constraintCount); err != nil {
		t.Fatal(err)
	}
	if constraintCount != 0 {
		t.Fatal("Down deixou CHECK condicional")
	}
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.bank_account WHERE id=$1`, legacyRows[0].id).Scan(&count); err != nil || count != 1 {
		t.Fatalf("Down removeu linha legada: err=%v count=%d", err, count)
	}
}

func runPreflightScript(t *testing.T, ctx context.Context, conn *pgx.Conn, sql string) [][]string {
	t.Helper()
	mrr := conn.PgConn().Exec(ctx, sql)
	var rows [][]string
	for mrr.NextResult() {
		rr := mrr.ResultReader()
		for rr.NextRow() {
			values := rr.Values()
			row := make([]string, len(values))
			for i, value := range values {
				if value == nil {
					row[i] = ""
				} else {
					row[i] = string(value)
				}
			}
			rows = append(rows, row)
		}
		if _, err := rr.Close(); err != nil {
			_ = mrr.Close()
			t.Fatalf("ler resultado do preflight: %v", err)
		}
	}
	if err := mrr.Close(); err != nil {
		t.Fatalf("executar preflight: %v", err)
	}
	return rows
}

func flattenRows(rows [][]string) []string {
	var cells []string
	for _, row := range rows {
		cells = append(cells, row...)
	}
	return cells
}
