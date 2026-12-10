package identity_test

import (
	"strings"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// TestCompany286AuditTrail cobre a issue #286 no repositório: toda escrita
// administrativa grava trilha sem PII, replay não duplica evento e falha não
// grava nada.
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
		Origin:       "api",
		RequestID:    "req-286-matriz",
	})
	if err != nil {
		t.Fatalf("cadastrar matriz: %v", err)
	}

	type auditRow struct {
		Actor         uuid.UUID
		Operation     string
		Origin        string
		RequestID     string
		Company       uuid.UUID
		Establishment *uuid.UUID
	}
	loadAudit := func(t *testing.T) []auditRow {
		t.Helper()
		rows, err := f.adminPool.Query(f.ctx, `
			SELECT actor_user_id, operation, origin, request_id, company_id, establishment_id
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
			var requestID *string
			if err := rows.Scan(&row.Actor, &row.Operation, &row.Origin, &requestID, &row.Company, &row.Establishment); err != nil {
				t.Fatal(err)
			}
			if requestID != nil {
				row.RequestID = *requestID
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
		event.Origin != "api" || event.RequestID != "req-286-matriz" ||
		event.Company != result.CompanyID || event.Establishment == nil || *event.Establishment != result.EstablishmentID {
		t.Fatalf("evento da matriz incompleto/incorreto: %+v", event)
	}

	// Sem PII: nem colunas dedicadas, nem valores no JSON da linha.
	var piiColumns int
	if err := f.adminPool.QueryRow(f.ctx, `
		SELECT count(*) FROM information_schema.columns
		 WHERE table_schema='identity' AND table_name='company_registration_audit'
		   AND column_name IN ('document','cnpj','name','street','number','city','state','zip','payload','body','request_body')`).
		Scan(&piiColumns); err != nil {
		t.Fatal(err)
	}
	if piiColumns != 0 {
		t.Fatalf("trilha não pode ter colunas de PII, encontrou %d", piiColumns)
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

	// Replay da mesma chave não duplica o evento: coberto no teste HTTP do
	// cmd/api, que reenvia a mesma Idempotency-Key pelo roteador do binário.

	// Cadastro de filial com trilha.
	branchID, err := f.repo.RegisterBranch(ctxTenant, "company286-filial-"+uuid.NewString(), identity.RegisterBranchInput{
		CompanyID:    result.CompanyID,
		Document:     "11.222.333/0002-62",
		Name:         "Filial Sigilosa",
		Street:       "Rua Filial Sigilosa",
		ActingUserID: provisioned.OwnerUserID,
		Origin:       "api",
		RequestID:    "req-286-filial",
	})
	if err != nil {
		t.Fatalf("cadastrar filial: %v", err)
	}
	audit = loadAudit(t)
	if len(audit) != 2 {
		t.Fatalf("esperava 2 eventos após a filial, veio %d", len(audit))
	}
	branchEvent := audit[1]
	if branchEvent.Operation != "register_branch" || branchEvent.RequestID != "req-286-filial" ||
		branchEvent.Company != result.CompanyID || branchEvent.Establishment == nil || *branchEvent.Establishment != branchID {
		t.Fatalf("evento da filial incorreto: %+v", branchEvent)
	}

	// Falha não grava trilha nem muda dado.
	var companiesBefore, auditsBefore int
	if err := f.adminPool.QueryRow(f.ctx, `
		SELECT (SELECT count(*) FROM identity.company WHERE tenant_id=$1),
		       (SELECT count(*) FROM identity.company_registration_audit WHERE tenant_id=$1)`,
		provisioned.TenantID).Scan(&companiesBefore, &auditsBefore); err != nil {
		t.Fatal(err)
	}
	if _, err := f.repo.RegisterCompany(ctxTenant, "company286-duplicada-"+uuid.NewString(), identity.RegisterCompanyInput{
		Document:     "11.222.333/0001-81",
		Name:         "Outra",
		Kind:         "funeral",
		ActingUserID: provisioned.OwnerUserID,
		Origin:       "api",
		RequestID:    "req-286-negado",
	}); err == nil {
		t.Fatal("segunda matriz deveria falhar")
	}
	var companiesAfter, auditsAfter int
	if err := f.adminPool.QueryRow(f.ctx, `
		SELECT (SELECT count(*) FROM identity.company WHERE tenant_id=$1),
		       (SELECT count(*) FROM identity.company_registration_audit WHERE tenant_id=$1)`,
		provisioned.TenantID).Scan(&companiesAfter, &auditsAfter); err != nil {
		t.Fatal(err)
	}
	if companiesAfter != companiesBefore || auditsAfter != auditsBefore {
		t.Fatalf("falha alterou dado/trilha: empresas %d->%d, eventos %d->%d",
			companiesBefore, companiesAfter, auditsBefore, auditsAfter)
	}
}
