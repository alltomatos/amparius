package identity_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestCompany286AuditTrail cobre a issue #286 no repositório: trilha sem PII,
// correlação gerada pelo servidor, origin do sistema, integridade do par
// empresa/estabelecimento, replay sem duplicar e revalidação transacional.
func TestCompany286AuditTrail(t *testing.T) {
	f := newLoginFixture(t)
	provisioned, _ := provisionCompany02ATenant(t, f, "company286")
	ctxTenant := db.WithTenant(f.ctx, provisioned.TenantID)

	result, err := f.repo.RegisterCompany(ctxTenant, "company286-matriz-"+uuid.NewString(), identity.RegisterCompanyInput{
		Document:     "11.222.333/0001-81",
		Name:         "Empresa Auditada Sigilosa",
		Kind:         "funeral",
		Street:       "Rua Sigilosa",
		Number:       "987",
		City:         "Fortaleza",
		State:        "CE",
		Zip:          "60000-000",
		ActingUserID: provisioned.OwnerUserID,
		Origin:       identity.AuditOriginAPI,
	})
	if err != nil {
		t.Fatalf("cadastrar matriz: %v", err)
	}

	type auditRow struct {
		ID            uuid.UUID
		CorrelationID uuid.UUID
		Actor         uuid.UUID
		Operation     string
		Origin        string
		Company       uuid.UUID
		Establishment uuid.UUID
	}
	loadAudit := func(t *testing.T) []auditRow {
		t.Helper()
		rows, err := f.adminPool.Query(f.ctx, `
			SELECT id, correlation_id, actor_user_id, operation, origin, company_id, establishment_id
			  FROM identity.company_registration_audit
			 WHERE tenant_id = $1
			 ORDER BY created_at`, provisioned.TenantID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []auditRow
		for rows.Next() {
			var row auditRow
			if err := rows.Scan(&row.ID, &row.CorrelationID, &row.Actor, &row.Operation, &row.Origin, &row.Company, &row.Establishment); err != nil {
				t.Fatal(err)
			}
			out = append(out, row)
		}
		return out
	}

	audit := loadAudit(t)
	if len(audit) != 1 {
		t.Fatalf("esperava 1 evento de matriz, veio %d", len(audit))
	}
	event := audit[0]
	if event.Actor != provisioned.OwnerUserID || event.Operation != "register_company" ||
		event.Origin != identity.AuditOriginAPI || event.Company != result.CompanyID ||
		event.Establishment != result.EstablishmentID || event.CorrelationID == uuid.Nil {
		t.Fatalf("evento da matriz incompleto/incorreto: %+v", event)
	}

	// Sem PII: nem colunas dedicadas, nem valores no JSON da linha.
	var piiColumns int
	if err := f.adminPool.QueryRow(f.ctx, `
		SELECT count(*) FROM information_schema.columns
		 WHERE table_schema='identity' AND table_name='company_registration_audit'
		   AND column_name IN ('document','cnpj','name','street','number','city','state','zip','payload','body','request_body','request_id')`).
		Scan(&piiColumns); err != nil {
		t.Fatal(err)
	}
	if piiColumns != 0 {
		t.Fatalf("trilha não pode ter colunas de PII/correlação do cliente, encontrou %d", piiColumns)
	}
	var rowJSON string
	if err := f.adminPool.QueryRow(f.ctx, `
		SELECT row_to_json(a)::text FROM identity.company_registration_audit a WHERE tenant_id = $1`,
		provisioned.TenantID).Scan(&rowJSON); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"11222333000181", "11.222.333/0001-81", "Empresa Auditada Sigilosa", "Rua Sigilosa", "60000-000"} {
		if strings.Contains(rowJSON, forbidden) {
			t.Fatalf("trilha vazou PII (%q): %s", forbidden, rowJSON)
		}
	}

	// A aplicação não escreve direto na tabela.
	var appInsert bool
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT has_table_privilege('amparius_app','identity.company_registration_audit','INSERT')`).Scan(&appInsert); err != nil {
		t.Fatal(err)
	}
	if appInsert {
		t.Fatal("amparius_app não pode ter INSERT direto na trilha")
	}

	// Origem fora do enum do sistema é rejeitada antes de qualquer escrita.
	if _, err := f.repo.RegisterBranch(ctxTenant, "company286-origem-"+uuid.NewString(), identity.RegisterBranchInput{
		CompanyID:    result.CompanyID,
		Document:     "11.222.333/0002-62",
		Name:         "Filial Origem Inválida",
		ActingUserID: provisioned.OwnerUserID,
		Origin:       "texto-livre",
	}); !errors.Is(err, identity.ErrInvalidCompanyRequest) {
		t.Fatalf("origem livre deveria ser rejeitada, obteve %v", err)
	}
	if got := len(loadAudit(t)); got != 1 {
		t.Fatalf("origem inválida gerou evento: %d", got)
	}

	// Filial com trilha e identidade preservada.
	branchKey := "company286-filial-" + uuid.NewString()
	branchInput := identity.RegisterBranchInput{
		CompanyID:    result.CompanyID,
		Document:     "11.222.333/0002-62",
		Name:         "Filial Sigilosa",
		Street:       "Rua Filial Sigilosa",
		ActingUserID: provisioned.OwnerUserID,
		Origin:       identity.AuditOriginAPI,
	}
	branchID, err := f.repo.RegisterBranch(ctxTenant, branchKey, branchInput)
	if err != nil {
		t.Fatalf("cadastrar filial: %v", err)
	}
	audit = loadAudit(t)
	if len(audit) != 2 {
		t.Fatalf("esperava 2 eventos após a filial, veio %d", len(audit))
	}
	branchEvent := audit[1]
	if branchEvent.Operation != "register_branch" || branchEvent.Company != result.CompanyID ||
		branchEvent.Establishment != branchID {
		t.Fatalf("evento da filial incorreto: %+v", branchEvent)
	}

	// Replay preserva a identidade do evento original e não duplica.
	if _, err := f.repo.RegisterBranch(ctxTenant, branchKey, branchInput); err != nil {
		t.Fatalf("replay da filial: %v", err)
	}
	auditAfterReplay := loadAudit(t)
	if len(auditAfterReplay) != 2 || auditAfterReplay[1].ID != branchEvent.ID ||
		auditAfterReplay[1].CorrelationID != branchEvent.CorrelationID {
		t.Fatalf("replay alterou/duplicou o evento original: %+v", auditAfterReplay)
	}

	// Integridade: estabelecimento de outra empresa do mesmo tenant é recusado.
	otherCompany := uuid.Must(uuid.NewV7())
	if _, err := f.adminPool.Exec(f.ctx, `
		INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
		VALUES ($1,$2,'11.444.777/0001-61','Outra Empresa','funeral','active')`,
		otherCompany, provisioned.TenantID); err != nil {
		t.Fatal(err)
	}
	otherEstablishment := uuid.Must(uuid.NewV7())
	if _, err := f.adminPool.Exec(f.ctx, `
		INSERT INTO identity.establishment (id, tenant_id, company_id, document, name, is_headquarters, status)
		VALUES ($1,$2,$3,'11.444.777/0001-61','Outra Matriz',true,'active')`,
		otherEstablishment, provisioned.TenantID, otherCompany); err != nil {
		t.Fatal(err)
	}
	auditsBefore := len(loadAudit(t))
	crossTenantPairErr := f.database.WithTenantTx(ctxTenant, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			SELECT identity.record_company_registration_audit(
				$1,$2,'register_branch','created','api'::identity.company_registration_audit_origin,$3,$4)`,
			provisioned.TenantID, provisioned.OwnerUserID, result.CompanyID, otherEstablishment)
		return err
	})
	if crossTenantPairErr == nil {
		t.Fatal("par empresa/estabelecimento de empresas diferentes deveria falhar")
	}
	if got := len(loadAudit(t)); got != auditsBefore {
		t.Fatalf("par inválido gerou evento: %d", got)
	}

	// Operação incompatível: register_branch com a matriz (headquarters).
	mismatchedOperationErr := f.database.WithTenantTx(ctxTenant, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			SELECT identity.record_company_registration_audit(
				$1,$2,'register_branch','created','api'::identity.company_registration_audit_origin,$3,$4)`,
			provisioned.TenantID, provisioned.OwnerUserID, result.CompanyID, result.EstablishmentID)
		return err
	})
	if mismatchedOperationErr == nil {
		t.Fatal("register_branch com matriz deveria falhar")
	}

	// Revalidação transacional: revogação enquanto a escrita espera a trava.
	company286TransactionalRevocation(t, f)
}

func company286TransactionalRevocation(t *testing.T, f *loginFixture) {
	t.Helper()
	tenant, _ := provisionCompany02ATenant(t, f, "company286-race")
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
		_, err := f.repo.RegisterCompany(ctxTenant, "company286-race-"+uuid.NewString(), identity.RegisterCompanyInput{
			Document:     "11.222.333/0001-81",
			Name:         "Empresa Corrida",
			Kind:         "funeral",
			ActingUserID: tenant.OwnerUserID,
			Origin:       identity.AuditOriginAPI,
		})
		resultCh <- err
	}()

	// Espera a escrita ficar bloqueada na trava antes de revogar.
	deadline := time.Now().Add(5 * time.Second)
	for {
		var waiting int
		if err := f.adminPool.QueryRow(f.ctx, `
			SELECT count(*) FROM pg_locks
			 WHERE locktype = 'advisory' AND NOT granted`).Scan(&waiting); err != nil {
			_ = lockTx.Rollback(f.ctx)
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			_ = lockTx.Rollback(f.ctx)
			t.Fatal("escrita não ficou bloqueada na trava do tenant")
		}
		time.Sleep(10 * time.Millisecond)
	}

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
			t.Fatalf("escrita deveria falhar com ErrCompanyWriteDenied, obteve %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("escrita não terminou após a revogação")
	}

	var companies, audits int
	if err := f.adminPool.QueryRow(f.ctx, `
		SELECT (SELECT count(*) FROM identity.company WHERE tenant_id=$1),
		       (SELECT count(*) FROM identity.company_registration_audit WHERE tenant_id=$1)`,
		tenant.TenantID).Scan(&companies, &audits); err != nil {
		t.Fatal(err)
	}
	if companies != 0 || audits != 0 {
		t.Fatalf("revogação no meio da requisição não pode gravar: empresas=%d eventos=%d", companies, audits)
	}
}
