package db_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func verifyApproval0083Schema(t *testing.T, ctx context.Context, conn *pgx.Conn) {
	t.Helper()
	var dataType, isNullable string
	if err := conn.QueryRow(ctx, `SELECT data_type, is_nullable FROM information_schema.columns
		WHERE table_schema='finance' AND table_name='approval' AND column_name='bank_account_id'`).Scan(&dataType, &isNullable); err != nil {
		t.Fatalf("coluna approval.bank_account_id ausente: %v", err)
	}
	if dataType != "uuid" || isNullable != "YES" {
		t.Fatalf("approval.bank_account_id = %s nullable=%s; esperado uuid/YES", dataType, isNullable)
	}
	var constraintDef string
	if err := conn.QueryRow(ctx, `SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid='finance.approval'::regclass AND conname='approval_tenant_bank_account_fk'`).Scan(&constraintDef); err != nil {
		t.Fatalf("FK approval_tenant_bank_account_fk ausente: %v", err)
	}
	if !strings.Contains(constraintDef, "FOREIGN KEY (tenant_id, bank_account_id)") ||
		!strings.Contains(constraintDef, "REFERENCES finance.bank_account(tenant_id, id)") {
		t.Fatalf("FK composta inesperada: %s", constraintDef)
	}
	var triggerCount int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_trigger
		WHERE tgrelid='finance.approval'::regclass AND tgname='approval_append_only' AND tgenabled <> 'D'`).Scan(&triggerCount); err != nil {
		t.Fatal(err)
	}
	if triggerCount != 1 {
		t.Fatalf("trigger approval_append_only ausente/desabilitado: %d", triggerCount)
	}
	var selectGrants, insertGrants, updateGrants, deleteGrants bool
	if err := conn.QueryRow(ctx, `SELECT has_table_privilege('amparius_app','finance.approval','SELECT'),
		has_table_privilege('amparius_app','finance.approval','INSERT'),
		has_table_privilege('amparius_app','finance.approval','UPDATE'),
		has_table_privilege('amparius_app','finance.approval','DELETE')`).Scan(&selectGrants, &insertGrants, &updateGrants, &deleteGrants); err != nil {
		t.Fatal(err)
	}
	if !selectGrants || !insertGrants || updateGrants || deleteGrants {
		t.Fatalf("grants de amparius_app em approval inesperados: select=%v insert=%v update=%v delete=%v", selectGrants, insertGrants, updateGrants, deleteGrants)
	}
}

func seedApprovalOwners(t *testing.T, ctx context.Context, admin *pgx.Conn) (tenantA, tenantB, companyA, companyB, bankA, bankB uuid.UUID) {
	t.Helper()
	tenantA, tenantB = uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{tenantA, tenantB} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$3,'economic_group','active')`,
			tenant, "Migration 0083 "+tenant.String(), "mig0083-"+tenant.String()); err != nil {
			t.Fatal(err)
		}
	}
	newCompany := func(tenant uuid.UUID, label string) uuid.UUID {
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id,document,name,kind,status)
			VALUES ($1,$2,$3,'funeral','active') RETURNING id`, tenant, "mig0083-"+label+"-"+uuid.NewString(), "Empresa "+label).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	companyA, companyB = newCompany(tenantA, "A"), newCompany(tenantB, "B")
	newBank := func(tenant, company uuid.UUID, label string) uuid.UUID {
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO finance.bank_account (tenant_id,company_id,name,kind,status,opening_balance,opening_balance_at)
			VALUES ($1,$2,$3,'checking','active',0,'2026-12-16') RETURNING id`, tenant, company, "Conta "+label).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	bankA, bankB = newBank(tenantA, companyA, "A"), newBank(tenantB, companyB, "B")
	return
}

func TestMigration0083FinanceApprovalBankAccountCleanInstall(t *testing.T) {
	adminDSN, appBaseDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN"), os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if adminDSN == "" || appBaseDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN e AMPA_TEST_POSTGRES_DSN são necessários")
	}
	root := repositoryRoot(t)
	adminTargetDSN, appTargetDSN := createDisposableMigrationDB(t, adminDSN, appBaseDSN, "amparius_clean_0083")
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	runGoose(t, root, adminTargetDSN, "up")
	admin, err := pgx.Connect(ctx, adminTargetDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if version := gooseVersionApplied(t, ctx, admin); version != latestMigrationVersion(t, root) {
		t.Fatalf("instalação limpa versão %d; esperado %d", version, latestMigrationVersion(t, root))
	}
	verifyApproval0083Schema(t, ctx, admin)
	tenantA, _, companyA, _, bankA, _ := seedApprovalOwners(t, ctx, admin)

	app, err := pgx.Connect(ctx, appTargetDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Close(ctx) }()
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
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantA.String()); err != nil {
		t.Fatal(err)
	}
	var approvalID uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO finance.approval
		(tenant_id,company_id,bank_account_id,kind,subject_type,subject_id,amount,reason_code,requested_by,idempotency_key)
		VALUES ($1,$2,$3,'payment_release','installment',$4,100.00,'above_threshold',$5,$6) RETURNING id`,
		tenantA, companyA, bankA, uuid.New(), uuid.New(), "clean-0083-"+uuid.NewString()).Scan(&approvalID); err != nil {
		t.Fatalf("amparius_app deveria inserir approval com bank_account_id: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `UPDATE finance.approval SET bank_account_id=NULL WHERE id=$1`, approvalID); err == nil {
		t.Fatal("approval deve continuar append-only (UPDATE proibido)")
	}
}

func TestMigration0083FinanceApprovalBankAccountUpgrade(t *testing.T) {
	adminDSN, appBaseDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN"), os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if adminDSN == "" || appBaseDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN e AMPA_TEST_POSTGRES_DSN são necessários")
	}
	root := repositoryRoot(t)
	adminTargetDSN, appTargetDSN := createDisposableMigrationDB(t, adminDSN, appBaseDSN, "amparius_up_0083")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	runGoose(t, root, adminTargetDSN, "up-to", "82")
	admin, err := pgx.Connect(ctx, adminTargetDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(ctx) }()
	if version := gooseVersionApplied(t, ctx, admin); version != 82 {
		t.Fatalf("versão após up-to 82 = %d", version)
	}
	tenantA, _, companyA, _, bankA, bankB := seedApprovalOwners(t, ctx, admin)
	var legacyID uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO finance.approval
		(tenant_id,company_id,kind,subject_type,subject_id,amount,reason_code,requested_by,idempotency_key)
		VALUES ($1,$2,'payment_release','installment',$3,100.00,'above_threshold',$4,'legacy-0083') RETURNING id`,
		tenantA, companyA, uuid.New(), uuid.New()).Scan(&legacyID); err != nil {
		t.Fatal(err)
	}

	runGoose(t, root, adminTargetDSN, "up-to", "83")
	if version := gooseVersionApplied(t, ctx, admin); version != 83 {
		t.Fatalf("versão após upgrade 0082→0083 = %d", version)
	}
	verifyApproval0083Schema(t, ctx, admin)
	var legacyBank *uuid.UUID
	if err := admin.QueryRow(ctx, `SELECT bank_account_id FROM finance.approval WHERE id=$1`, legacyID).Scan(&legacyBank); err != nil {
		t.Fatal(err)
	}
	if legacyBank != nil {
		t.Fatalf("pedido legado deveria ficar com bank_account_id NULL, veio %s", *legacyBank)
	}
	if _, err := admin.Exec(ctx, `UPDATE finance.approval SET bank_account_id=$2 WHERE id=$1`, legacyID, bankA); err == nil {
		t.Fatal("approval append-only deveria recusar UPDATE após 0083")
	}

	app, err := pgx.Connect(ctx, appTargetDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = app.Close(ctx) }()
	insertAsApp := func(tenant, company, bank uuid.UUID, key string) (uuid.UUID, error) {
		t.Helper()
		tx, err := app.Begin(ctx)
		if err != nil {
			return uuid.Nil, err
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenant.String()); err != nil {
			return uuid.Nil, err
		}
		var id uuid.UUID
		if err := tx.QueryRow(ctx, `INSERT INTO finance.approval
			(tenant_id,company_id,bank_account_id,kind,subject_type,subject_id,amount,reason_code,requested_by,idempotency_key)
			VALUES ($1,$2,$3,'payment_release','installment',$4,100.00,'above_threshold',$5,$6) RETURNING id`,
			tenant, company, bank, uuid.New(), uuid.New(), key).Scan(&id); err != nil {
			return uuid.Nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return uuid.Nil, err
		}
		return id, nil
	}
	createdID, err := insertAsApp(tenantA, companyA, bankA, "app-0083-a")
	if err != nil {
		t.Fatalf("app deveria inserir approval com conta do próprio tenant/empresa: %v", err)
	}
	var storedBank *uuid.UUID
	if err := admin.QueryRow(ctx, `SELECT bank_account_id FROM finance.approval WHERE id=$1`, createdID).Scan(&storedBank); err != nil || storedBank == nil || *storedBank != bankA {
		t.Fatalf("bank_account_id não persistiu: %v (%v)", storedBank, err)
	}
	var pgErr *pgconn.PgError
	if _, err := insertAsApp(tenantA, companyA, bankB, "app-0083-cross"); !errors.As(err, &pgErr) || pgErr.Code != "23503" || pgErr.ConstraintName != "approval_tenant_bank_account_fk" {
		t.Fatalf("FK composta deveria rejeitar conta de outro tenant (23503), veio %v", err)
	}
	// Também por INSERT direto administrativo (cross-tenant e mesma tenant/empresa errada).
	if _, err := admin.Exec(ctx, `INSERT INTO finance.approval
		(tenant_id,company_id,bank_account_id,kind,subject_type,subject_id,amount,reason_code,requested_by,idempotency_key)
		VALUES ($1,$2,$3,'payment_release','installment',$4,100.00,'above_threshold',$5,'admin-0083-cross-tenant')`,
		tenantA, companyA, bankB, uuid.New(), uuid.New()); err == nil {
		t.Fatal("INSERT direto cross-tenant com bank_account_id deveria violar FK")
	} else {
		var pgErr2 *pgconn.PgError
		if !errors.As(err, &pgErr2) || pgErr2.Code != "23503" {
			t.Fatalf("INSERT direto cross-tenant deveria ser 23503, veio %v", err)
		}
	}
	if _, err := admin.Exec(ctx, `INSERT INTO finance.approval
		(tenant_id,company_id,bank_account_id,kind,subject_type,subject_id,amount,reason_code,requested_by,idempotency_key)
		VALUES ($1,$2,$3,'payment_release','installment',$4,100.00,'above_threshold',$5,'admin-0083-wrong-company')`,
		tenantA, companyA, func() uuid.UUID {
			var other uuid.UUID
			if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id,document,name,kind,status)
				VALUES ($1,$2,'Empresa A2','funeral','active') RETURNING id`, tenantA, "mig0083-a2-"+uuid.NewString()).Scan(&other); err != nil {
				t.Fatal(err)
			}
			var b uuid.UUID
			if err := admin.QueryRow(ctx, `INSERT INTO finance.bank_account (tenant_id,company_id,name,kind,status,opening_balance,opening_balance_at)
				VALUES ($1,$2,'Conta A2','checking','active',0,'2026-12-16') RETURNING id`, tenantA, other).Scan(&b); err != nil {
				t.Fatal(err)
			}
			return b
		}(), uuid.New(), uuid.New()); err != nil {
		t.Fatalf("FK composta (tenant,conta) permite mesma tenant/empresa divergente no banco; erro inesperado: %v", err)
	}
	// Down em banco descartável preserva pedidos legados.
	runGoose(t, root, adminTargetDSN, "down")
	if version := gooseVersionApplied(t, ctx, admin); version != 82 {
		t.Fatalf("versão após Down = %d, esperado 82", version)
	}
	var columnCount int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema='finance' AND table_name='approval' AND column_name='bank_account_id'`).Scan(&columnCount); err != nil || columnCount != 0 {
		t.Fatalf("Down deixou coluna bank_account_id: count=%d err=%v", columnCount, err)
	}
	var constraintCount int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM pg_constraint
		WHERE conrelid='finance.approval'::regclass AND conname='approval_tenant_bank_account_fk'`).Scan(&constraintCount); err != nil || constraintCount != 0 {
		t.Fatalf("Down deixou FK: count=%d err=%v", constraintCount, err)
	}
	var legacyCount int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.approval WHERE id=$1`, legacyID).Scan(&legacyCount); err != nil || legacyCount != 1 {
		t.Fatalf("Down removeu pedido legado: count=%d err=%v", legacyCount, err)
	}
}
