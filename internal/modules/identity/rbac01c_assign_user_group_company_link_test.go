package identity_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// TestRBAC01CAssignUserGroupLinksCompany cobre a lacuna 2 do parecer
// docs/qa/rbac01c-user-company-link-parecer.md: o caminho PUT
// /v1/identity/users/{userId}/groups/{groupId} (identity.assign_user_group,
// migration 0057) não tinha teste próprio. Cobre: (a) PUT cria
// identity.user_company quando ainda não existe vínculo, (b) PUT reassocia o
// grupo a outra companyId de forma idempotente (atualiza user_group e
// user_company sem duplicar), (c) PUT entre tenants diferentes falha
// (usuário de outro tenant não é encontrado no tenant do contexto).
func TestRBAC01CAssignUserGroupLinksCompany(t *testing.T) {
	h := newLifecycleHarness(t)
	group := h.createCustomGroup(t, "aprovador_put_"+uuid.NewString()[:8])
	groupID := group["id"].(string)

	memberRec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
		"email": "membro-put-" + uuid.NewString() + "@rbac01c.invalid", "name": "Membro PUT",
	}, "create-membro-put-"+uuid.NewString())
	if memberRec.Code != http.StatusCreated {
		t.Fatalf("criar usuário: %d %s", memberRec.Code, memberRec.Body.String())
	}
	member := decodeLifecycleBody(t, memberRec)
	userID := member["id"].(string)

	companyLinked := func(companyID uuid.UUID) bool {
		var exists bool
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT EXISTS (
				SELECT 1 FROM identity.user_company
				 WHERE tenant_id = $1 AND user_id = $2 AND company_id = $3
			)`, h.tenant, uuid.MustParse(userID), companyID).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		return exists
	}

	t.Run("a) PUT cria user_company quando ainda não existe vínculo", func(t *testing.T) {
		if companyLinked(h.company) {
			t.Fatal("vínculo já existia antes do PUT")
		}
		rec := h.do(http.MethodPut, "/v1/identity/users/"+userID+"/groups/"+groupID,
			map[string]any{"companyId": h.company.String()}, "assign-"+userID+"-"+groupID)
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT groups: %d %s", rec.Code, rec.Body.String())
		}
		if !companyLinked(h.company) {
			t.Fatal("identity.user_company não foi gravado pelo PUT")
		}
	})

	t.Run("b) PUT reassocia a outra companyId de forma idempotente", func(t *testing.T) {
		otherCompany := h.fixture.addCompany(t, h.tenant, h.owner, "cnpj-rbac01c-put-"+uuid.NewString())

		rec := h.do(http.MethodPut, "/v1/identity/users/"+userID+"/groups/"+groupID,
			map[string]any{"companyId": otherCompany.String()}, "assign-"+userID+"-"+groupID+"-b1")
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT reassociar: %d %s", rec.Code, rec.Body.String())
		}
		if !companyLinked(otherCompany) {
			t.Fatal("identity.user_company não foi gravado para a nova empresa")
		}
		// O vínculo com a empresa anterior não é removido (PK de user_company
		// é tenant+user+company; só user_group muda de companyId) — só
		// confirma que a reassociação não corrompeu o estado anterior.
		if !companyLinked(h.company) {
			t.Fatal("vínculo anterior de user_company foi perdido na reassociação")
		}

		// Repetir a mesma chamada é idempotente: não duplica linha, não falha.
		rec = h.do(http.MethodPut, "/v1/identity/users/"+userID+"/groups/"+groupID,
			map[string]any{"companyId": otherCompany.String()}, "assign-"+userID+"-"+groupID+"-b2")
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT repetido (idempotente): %d %s", rec.Code, rec.Body.String())
		}
		var linkCount int
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT count(*) FROM identity.user_company
			 WHERE tenant_id = $1 AND user_id = $2 AND company_id = $3`,
			h.tenant, uuid.MustParse(userID), otherCompany).Scan(&linkCount); err != nil {
			t.Fatal(err)
		}
		if linkCount != 1 {
			t.Fatalf("user_company duplicado na repetição idempotente: %d linhas", linkCount)
		}
	})

	t.Run("c) PUT entre tenants diferentes falha", func(t *testing.T) {
		otherTenant := newLifecycleHarness(t)
		rec := h.do(http.MethodPut, "/v1/identity/users/"+otherTenant.owner.String()+"/groups/"+groupID,
			map[string]any{"companyId": h.company.String()}, "assign-cross-tenant-"+uuid.NewString())
		if rec.Code == http.StatusOK {
			t.Fatalf("PUT entre tenants deveria falhar, veio 200: %s", rec.Body.String())
		}
		var crossLinked bool
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT EXISTS (
				SELECT 1 FROM identity.user_company
				 WHERE tenant_id = $1 AND user_id = $2
			)`, h.tenant, otherTenant.owner).Scan(&crossLinked); err != nil {
			t.Fatal(err)
		}
		if crossLinked {
			t.Fatal("PUT cross-tenant vinculou usuário de outro tenant no tenant do contexto")
		}
	})
}
