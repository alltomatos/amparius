package identity_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// TestRBAC01CBackfillUserCompany cobre a lacuna 1 do parecer
// docs/qa/rbac01c-user-company-link-parecer.md: a migration 0058 faz backfill
// de identity.user_company para usuários que ficaram com identity.user_group
// preenchido (company_id) mas sem o vínculo correspondente — exatamente o
// estado deixado pelo achado CI/CD em hml (API 455811c, Goose 64) antes da
// correção da migration 0057. Simula esse estado legado apagando
// diretamente a linha de user_company de um usuário já vinculado, roda o
// mesmo INSERT ... SELECT ... ON CONFLICT DO NOTHING da migration 0058 e
// confirma: (1) usuário "legado quebrado" passa a logar depois do backfill;
// (2) reexecutar o backfill não altera nada (idempotente).
func TestRBAC01CBackfillUserCompany(t *testing.T) {
	h := newLifecycleHarness(t)
	group := h.createCustomGroup(t, "backfill_"+uuid.NewString()[:8])
	groupID := group["id"].(string)
	version := int(group["version"].(float64))
	permRec := h.do(http.MethodPut, "/v1/identity/groups/"+groupID+"/permissions", map[string]any{
		"version": version,
		"permissions": []map[string]any{
			{"moduleCode": "finance", "action": "write"},
		},
	}, "perm-"+groupID)
	if permRec.Code != http.StatusOK {
		t.Fatalf("configurar permissão do grupo: %d %s", permRec.Code, permRec.Body.String())
	}

	email := "legado-quebrado-" + uuid.NewString() + "@rbac01c.invalid"
	rec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
		"email": email, "name": "Legado Quebrado",
		"groups": []map[string]any{{"groupId": groupID, "companyId": h.company.String()}},
	}, "create-legado-"+email)
	if rec.Code != http.StatusCreated {
		t.Fatalf("criar usuário: %d %s", rec.Code, rec.Body.String())
	}
	created := decodeLifecycleBody(t, rec)
	userID := uuid.MustParse(created["id"].(string))
	bootstrapToken, _ := created["bootstrapToken"].(string)
	if bootstrapToken == "" {
		t.Fatal("bootstrapToken ausente")
	}

	ctx := context.Background()
	ctxTenant := db.WithTenant(ctx, h.tenant)
	if _, err := h.fixture.service.CompleteBootstrap(ctxTenant, bootstrapToken, "Senha-Forte-Backfill1!", h.company); err != nil {
		t.Fatalf("ativar usuário: %v", err)
	}

	// Simula o estado legado (pré-0057): identity.user_group preenchido com
	// company_id, mas identity.user_company ausente.
	if _, err := h.fixture.adminPool.Exec(ctx, `
		DELETE FROM identity.user_company WHERE tenant_id = $1 AND user_id = $2 AND company_id = $3`,
		h.tenant, userID, h.company); err != nil {
		t.Fatal(err)
	}

	if _, err := h.fixture.service.Login(ctxTenant, email, "Senha-Forte-Backfill1!", h.company, "198.51.100.11"); err == nil {
		t.Fatal("login deveria falhar com o vínculo apagado (estado legado simulado)")
	} else if !isCompanyNotAllowed(err) {
		t.Fatalf("erro = %v, esperava ErrCompanyNotAllowed", err)
	}

	runBackfill := func() {
		if _, err := h.fixture.adminPool.Exec(ctx, `
			INSERT INTO identity.user_company (tenant_id, user_id, company_id)
			SELECT DISTINCT ug.tenant_id, ug.user_id, ug.company_id
			FROM identity.user_group ug
			WHERE ug.company_id IS NOT NULL
			ON CONFLICT (tenant_id, user_id, company_id) DO NOTHING`); err != nil {
			t.Fatal(err)
		}
	}

	runBackfill()

	if _, err := h.fixture.service.Login(ctxTenant, email, "Senha-Forte-Backfill1!", h.company, "198.51.100.11"); err != nil {
		t.Fatalf("login deveria funcionar após o backfill: %v", err)
	}

	var countAfterFirst int
	if err := h.fixture.adminPool.QueryRow(ctx, `
		SELECT count(*) FROM identity.user_company WHERE tenant_id = $1 AND user_id = $2`,
		h.tenant, userID).Scan(&countAfterFirst); err != nil {
		t.Fatal(err)
	}
	if countAfterFirst != 1 {
		t.Fatalf("esperava 1 vínculo após o backfill, achei %d", countAfterFirst)
	}

	// Reexecutar o backfill não deve alterar nada (idempotente).
	runBackfill()

	var countAfterSecond int
	if err := h.fixture.adminPool.QueryRow(ctx, `
		SELECT count(*) FROM identity.user_company WHERE tenant_id = $1 AND user_id = $2`,
		h.tenant, userID).Scan(&countAfterSecond); err != nil {
		t.Fatal(err)
	}
	if countAfterSecond != countAfterFirst {
		t.Fatalf("reexecutar o backfill alterou o número de vínculos: antes=%d depois=%d", countAfterFirst, countAfterSecond)
	}
}
