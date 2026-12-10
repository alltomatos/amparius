package identity_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// TestCompany286RevocationOrder cobre a ordem verificável entre revogação e
// escrita (#286, reteste 49afb94): trava do tenant antes da leitura de
// permissão, FOR SHARE nas linhas que fundamentam a decisão, escopo igual ao
// autorizador HTTP.
func TestCompany286RevocationOrder(t *testing.T) {
	t.Run("revogação confirmada enquanto a escrita espera a trava", func(t *testing.T) {
		f := newLoginFixture(t)
		tenant, _ := provisionCompany02ATenant(t, f, "company286-order-a")
		assertCompany286RevocationBeforeInsert(t, f, tenant)
	})

	t.Run("reconcessão durante a espera na trava", func(t *testing.T) {
		f := newLoginFixture(t)
		tenant, _ := provisionCompany02ATenant(t, f, "company286-order-b")
		assertCompany286RegrantDuringWait(t, f, tenant)
	})

	t.Run("revogação concorrente durante a escrita", func(t *testing.T) {
		f := newLoginFixture(t)
		for i := 0; i < 8; i++ {
			tenant, _ := provisionCompany02ATenant(t, f, "company286-order-c")
			assertCompany286RevocationDuringWrite(t, f, tenant, time.Duration(i)*time.Millisecond)
		}
	})

	t.Run("duas filiais concorrentes criam dois estabelecimentos e eventos", func(t *testing.T) {
		f := newLoginFixture(t)
		tenant, _ := provisionCompany02ATenant(t, f, "company286-order-d")
		assertCompany286ConcurrentBranches(t, f, tenant)
	})

	t.Run("concessão apenas own é negada como no HTTP", func(t *testing.T) {
		f := newLoginFixture(t)
		tenant, _ := provisionCompany02ATenant(t, f, "company286-order-e")
		assertCompany286OwnScopeDenied(t, f, tenant)
	})
}

// assertCompany286RevocationBeforeInsert: a escrita fica bloqueada na trava do
// tenant; a revogação confirma; ao liberar, a leitura de permissão vê a
// revogação e a escrita retorna ErrCompanyWriteDenied sem nenhuma mutação.
func assertCompany286RevocationBeforeInsert(t *testing.T, f *loginFixture, tenant identity.TenantProvisionResult) {
	t.Helper()
	ctxTenant := db.WithTenant(f.ctx, tenant.TenantID)
	lockTx, err := f.adminPool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockTx.Exec(f.ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, tenant.TenantID.String()); err != nil {
		_ = lockTx.Rollback(f.ctx)
		t.Fatal(err)
	}
	resultCh := make(chan error, 1)
	go func() {
		_, err := f.repo.RegisterCompany(ctxTenant, "company286-order-a-"+uuid.NewString(), identity.RegisterCompanyInput{
			Document: "11.222.333/0001-81", Name: "Empresa Ordem A", Kind: "funeral",
			ActingUserID: tenant.OwnerUserID, Origin: identity.AuditOriginAPI,
		})
		resultCh <- err
	}()
	waitForBlockedAdvisoryLock(t, f)
	if _, err := f.adminPool.Exec(f.ctx, `
		DELETE FROM identity.group_permission gp
		 USING identity.access_group ag
		 WHERE gp.tenant_id = ag.tenant_id AND gp.group_id = ag.id
		   AND ag.tenant_id = $1 AND ag.code = 'owner'
		   AND gp.module_code = 'identity.company' AND gp.action = 'write'`, tenant.TenantID); err != nil {
		_ = lockTx.Rollback(f.ctx)
		t.Fatal(err)
	}
	if err := lockTx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-resultCh:
		if !errors.Is(err, identity.ErrCompanyWriteDenied) {
			t.Fatalf("esperava ErrCompanyWriteDenied, obteve %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("escrita não terminou")
	}
	assertCompany286Counts(t, f, tenant.TenantID, 0, 0, 0)
}

// assertCompany286RegrantDuringWait: revogação e reconcessão confirmam antes
// da leitura transacional; a escrita enxerga o estado final (concedido) e
// conclui. Resultado determinístico: a última transação confirmada antes da
// leitura decide.
func assertCompany286RegrantDuringWait(t *testing.T, f *loginFixture, tenant identity.TenantProvisionResult) {
	t.Helper()
	ctxTenant := db.WithTenant(f.ctx, tenant.TenantID)
	lockTx, err := f.adminPool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lockTx.Exec(f.ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, tenant.TenantID.String()); err != nil {
		_ = lockTx.Rollback(f.ctx)
		t.Fatal(err)
	}
	resultCh := make(chan error, 1)
	go func() {
		_, err := f.repo.RegisterCompany(ctxTenant, "company286-order-b-"+uuid.NewString(), identity.RegisterCompanyInput{
			Document: "11.222.333/0001-81", Name: "Empresa Ordem B", Kind: "funeral",
			ActingUserID: tenant.OwnerUserID, Origin: identity.AuditOriginAPI,
		})
		resultCh <- err
	}()
	waitForBlockedAdvisoryLock(t, f)
	// Revoga e reconcede na mesma transação administrativa.
	adminTx, err := f.adminPool.Begin(f.ctx)
	if err != nil {
		_ = lockTx.Rollback(f.ctx)
		t.Fatal(err)
	}
	if _, err := adminTx.Exec(f.ctx, `
		DELETE FROM identity.group_permission gp
		 USING identity.access_group ag
		 WHERE gp.tenant_id = ag.tenant_id AND gp.group_id = ag.id
		   AND ag.tenant_id = $1 AND ag.code = 'owner'
		   AND gp.module_code = 'identity.company' AND gp.action = 'write'`, tenant.TenantID); err != nil {
		_ = adminTx.Rollback(f.ctx)
		_ = lockTx.Rollback(f.ctx)
		t.Fatal(err)
	}
	if _, err := adminTx.Exec(f.ctx, `
		INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
		SELECT $1, g.id, 'identity.company', 'write', NULL, 'all'
		  FROM identity.access_group g
		 WHERE g.tenant_id = $1 AND g.code = 'owner'`, tenant.TenantID); err != nil {
		_ = adminTx.Rollback(f.ctx)
		_ = lockTx.Rollback(f.ctx)
		t.Fatal(err)
	}
	if err := adminTx.Commit(f.ctx); err != nil {
		_ = lockTx.Rollback(f.ctx)
		t.Fatal(err)
	}
	if err := lockTx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-resultCh:
		if err != nil {
			t.Fatalf("reconcessão antes da leitura deveria permitir a escrita, obteve %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("escrita não terminou")
	}
	assertCompany286Counts(t, f, tenant.TenantID, 1, 1, 1)
}

// assertCompany286RevocationDuringWrite dispara a revogação concorrente sem
// sincronização. Os dois desfechos são válidos, desde que coerentes: escrita
// concluída com empresa/evento, ou negada sem nenhuma mutação.
func assertCompany286RevocationDuringWrite(t *testing.T, f *loginFixture, tenant identity.TenantProvisionResult, delay time.Duration) {
	t.Helper()
	ctxTenant := db.WithTenant(f.ctx, tenant.TenantID)
	resultCh := make(chan error, 1)
	go func() {
		_, err := f.repo.RegisterCompany(ctxTenant, "company286-order-c-"+uuid.NewString(), identity.RegisterCompanyInput{
			Document: "11.222.333/0001-81", Name: "Empresa Ordem C", Kind: "funeral",
			ActingUserID: tenant.OwnerUserID, Origin: identity.AuditOriginAPI,
		})
		resultCh <- err
	}()
	time.Sleep(delay)
	if _, err := f.adminPool.Exec(f.ctx, `
		DELETE FROM identity.group_permission gp
		 USING identity.access_group ag
		 WHERE gp.tenant_id = ag.tenant_id AND gp.group_id = ag.id
		   AND ag.tenant_id = $1 AND ag.code = 'owner'
		   AND gp.module_code = 'identity.company' AND gp.action = 'write'`, tenant.TenantID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-resultCh:
		switch {
		case err == nil:
			assertCompany286Counts(t, f, tenant.TenantID, 1, 1, 1)
		case errors.Is(err, identity.ErrCompanyWriteDenied):
			assertCompany286Counts(t, f, tenant.TenantID, 0, 0, 0)
		default:
			t.Fatalf("erro inesperado: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("escrita não terminou")
	}
}

func assertCompany286ConcurrentBranches(t *testing.T, f *loginFixture, tenant identity.TenantProvisionResult) {
	t.Helper()
	ctxTenant := db.WithTenant(f.ctx, tenant.TenantID)
	company, err := f.repo.RegisterCompany(ctxTenant, "company286-order-d-matriz-"+uuid.NewString(), identity.RegisterCompanyInput{
		Document: "11.222.333/0001-81", Name: "Empresa Ordem D", Kind: "funeral",
		ActingUserID: tenant.OwnerUserID, Origin: identity.AuditOriginAPI,
	})
	if err != nil {
		t.Fatal(err)
	}
	branches := []struct {
		document string
		name     string
	}{
		{"11.222.333/0002-62", "Filial Um"},
		{"11.222.333/0003-43", "Filial Dois"},
	}
	errs := make(chan error, len(branches))
	var wg sync.WaitGroup
	for _, branch := range branches {
		wg.Add(1)
		go func(branch struct {
			document string
			name     string
		}) {
			defer wg.Done()
			_, err := f.repo.RegisterBranch(ctxTenant, "company286-order-d-"+uuid.NewString(), identity.RegisterBranchInput{
				CompanyID: company.CompanyID, Document: branch.document, Name: branch.name,
				ActingUserID: tenant.OwnerUserID, Origin: identity.AuditOriginAPI,
			})
			errs <- err
		}(branch)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("filial concorrente: %v", err)
		}
	}
	var establishments, events, distinctCorrelations int
	if err := f.adminPool.QueryRow(f.ctx, `
		SELECT (SELECT count(*) FROM identity.establishment WHERE tenant_id=$1 AND company_id=$2 AND NOT is_headquarters),
		       (SELECT count(*) FROM identity.company_registration_audit WHERE tenant_id=$1 AND operation='register_branch'),
		       (SELECT count(DISTINCT correlation_id) FROM identity.company_registration_audit WHERE tenant_id=$1 AND operation='register_branch')`,
		tenant.TenantID, company.CompanyID).Scan(&establishments, &events, &distinctCorrelations); err != nil {
		t.Fatal(err)
	}
	if establishments != 2 || events != 2 || distinctCorrelations != 2 {
		t.Fatalf("esperava 2 filiais/eventos/correlações, veio %d/%d/%d", establishments, events, distinctCorrelations)
	}
}

func assertCompany286OwnScopeDenied(t *testing.T, f *loginFixture, tenant identity.TenantProvisionResult) {
	t.Helper()
	ctxTenant := db.WithTenant(f.ctx, tenant.TenantID)
	company, err := f.repo.RegisterCompany(ctxTenant, "company286-order-e-matriz-"+uuid.NewString(), identity.RegisterCompanyInput{
		Document: "11.222.333/0001-81", Name: "Empresa Ordem E", Kind: "funeral",
		ActingUserID: tenant.OwnerUserID, Origin: identity.AuditOriginAPI,
	})
	if err != nil {
		t.Fatal(err)
	}
	userID := createCompany02AUser(t, f, tenant.TenantID, "auditor-own-"+uuid.NewString()+"@company286.invalid", "auditor")
	groupID := uuid.Must(uuid.NewV7())
	if _, err := f.adminPool.Exec(f.ctx, `
		INSERT INTO identity.access_group (id, tenant_id, code, name, system_group)
		VALUES ($1,$2,$3,'Grupo own',false)`, groupID, tenant.TenantID, "own_"+uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.adminPool.Exec(f.ctx, `
		INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
		VALUES ($1,$2,'identity.company','write',$3,'own')`,
		tenant.TenantID, groupID, company.CompanyID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.adminPool.Exec(f.ctx, `
		INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id) VALUES ($1,$2,$3,NULL)`,
		tenant.TenantID, userID, groupID); err != nil {
		t.Fatal(err)
	}
	before := company286BranchAuditCount(t, f, tenant.TenantID)
	_, err = f.repo.RegisterBranch(ctxTenant, "company286-order-e-"+uuid.NewString(), identity.RegisterBranchInput{
		CompanyID: company.CompanyID, Document: "11.222.333/0002-62", Name: "Filial Own",
		ActingUserID: userID, Origin: identity.AuditOriginAPI,
	})
	if !errors.Is(err, identity.ErrCompanyWriteScopeUnsupported) {
		t.Fatalf("esperava ErrCompanyWriteScopeUnsupported, obteve %v", err)
	}
	if after := company286BranchAuditCount(t, f, tenant.TenantID); after != before {
		t.Fatalf("negativa por escopo own gerou evento: %d -> %d", before, after)
	}
	var establishments int
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT count(*) FROM identity.establishment WHERE tenant_id=$1 AND company_id=$2 AND NOT is_headquarters`,
		tenant.TenantID, company.CompanyID).Scan(&establishments); err != nil {
		t.Fatal(err)
	}
	if establishments != 0 {
		t.Fatalf("negativa por escopo own criou estabelecimento: %d", establishments)
	}
}

func company286BranchAuditCount(t *testing.T, f *loginFixture, tenantID uuid.UUID) int {
	t.Helper()
	var count int
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT count(*) FROM identity.company_registration_audit WHERE tenant_id=$1 AND operation='register_branch'`,
		tenantID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

// waitForBlockedAdvisoryLock espera a escrita ficar bloqueada na trava do
// tenant, para que a revogação/reconcessão aconteça antes da liberação.
func waitForBlockedAdvisoryLock(t *testing.T, f *loginFixture) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		if err := f.adminPool.QueryRow(context.Background(), `
			SELECT count(*) FROM pg_locks
			 WHERE locktype = 'advisory' AND NOT granted`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("escrita não ficou bloqueada na trava do tenant")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// assertCompany286Counts confere empresa, evento e chave de idempotência.
func assertCompany286Counts(t *testing.T, f *loginFixture, tenantID uuid.UUID, wantCompanies, wantAudits, wantIdempotency int) {
	t.Helper()
	var companies, audits, keys int
	if err := f.adminPool.QueryRow(f.ctx, `
		SELECT (SELECT count(*) FROM identity.company WHERE tenant_id=$1),
		       (SELECT count(*) FROM identity.company_registration_audit WHERE tenant_id=$1),
		       (SELECT count(*) FROM identity.group_mutation_idempotency WHERE tenant_id=$1)`,
		tenantID).Scan(&companies, &audits, &keys); err != nil {
		t.Fatal(err)
	}
	if companies != wantCompanies || audits != wantAudits || keys != wantIdempotency {
		t.Fatalf("contagens empresa/evento/chave = %d/%d/%d, esperava %d/%d/%d",
			companies, audits, keys, wantCompanies, wantAudits, wantIdempotency)
	}
}
