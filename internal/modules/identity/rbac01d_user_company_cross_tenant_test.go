package identity_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// TestRBAC01DAssignUserGroupCompanyCrossTenant cobre a fatia 1 da fila
// RBAC/Financeiro (decisão do Ronaldo, 07/12/2026): o vínculo
// usuário↔grupo/empresa passa a aceitar qualquer companyId do MESMO tenant
// (não só a empresa ativa do contexto), mas companyId de OUTRO tenant precisa
// falhar com 403 COMPANY_NOT_ALLOWED — não o 400 genérico da FK — mesmo
// quando o userId e o groupId do pedido pertencem ao tenant correto (ou
// seja, o ataque está só no companyId do corpo, diferente do teste (c) de
// rbac01c_assign_user_group_company_link_test.go, que usa userId de outro
// tenant).
func TestRBAC01DAssignUserGroupCompanyCrossTenant(t *testing.T) {
	h := newLifecycleHarness(t)
	other := newLifecycleHarness(t)

	group := h.createCustomGroup(t, "aprovador_xtenant_"+uuid.NewString()[:8])
	groupID := group["id"].(string)

	memberRec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
		"email": "membro-xtenant-" + uuid.NewString() + "@rbac01d.invalid", "name": "Membro Cross Tenant",
	}, "create-membro-xtenant-"+uuid.NewString())
	if memberRec.Code != http.StatusCreated {
		t.Fatalf("criar usuário: %d %s", memberRec.Code, memberRec.Body.String())
	}
	member := decodeLifecycleBody(t, memberRec)
	userID := member["id"].(string)

	t.Run("a) companyId de outro tenant falha com 403 COMPANY_NOT_ALLOWED", func(t *testing.T) {
		rec := h.do(http.MethodPut, "/v1/identity/users/"+userID+"/groups/"+groupID,
			map[string]any{"companyId": other.company.String()}, "assign-xtenant-"+uuid.NewString())
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, esperava 403: %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["code"] != "COMPANY_NOT_ALLOWED" {
			t.Fatalf("code = %v, esperava COMPANY_NOT_ALLOWED: %s", body["code"], rec.Body.String())
		}

		var linked bool
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT EXISTS (
				SELECT 1 FROM identity.user_company
				 WHERE tenant_id = $1 AND user_id = $2 AND company_id = $3
			)`, h.tenant, uuid.MustParse(userID), other.company).Scan(&linked); err != nil {
			t.Fatal(err)
		}
		if linked {
			t.Fatal("companyId de outro tenant foi gravado em identity.user_company")
		}
		var groupLinked bool
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT EXISTS (
				SELECT 1 FROM identity.user_group
				 WHERE tenant_id = $1 AND user_id = $2 AND group_id = $3
			)`, h.tenant, uuid.MustParse(userID), uuid.MustParse(groupID)).Scan(&groupLinked); err != nil {
			t.Fatal(err)
		}
		if groupLinked {
			t.Fatal("vínculo parcial: identity.user_group foi gravado apesar da empresa inválida")
		}
	})

	t.Run("b) companyId de outra empresa do MESMO tenant é aceito", func(t *testing.T) {
		secondCompany := h.fixture.addCompany(t, h.tenant, h.owner, "cnpj-rbac01d-"+uuid.NewString())
		rec := h.do(http.MethodPut, "/v1/identity/users/"+userID+"/groups/"+groupID,
			map[string]any{"companyId": secondCompany.String()}, "assign-second-company-"+uuid.NewString())
		if rec.Code != http.StatusOK {
			t.Fatalf("PUT com segunda empresa do tenant: %d %s", rec.Code, rec.Body.String())
		}
		var linked bool
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT EXISTS (
				SELECT 1 FROM identity.user_company
				 WHERE tenant_id = $1 AND user_id = $2 AND company_id = $3
			)`, h.tenant, uuid.MustParse(userID), secondCompany).Scan(&linked); err != nil {
			t.Fatal(err)
		}
		if !linked {
			t.Fatal("identity.user_company não foi gravado para a segunda empresa do tenant")
		}
	})

	t.Run("c) criação de usuário com companyId de outro tenant falha com 403 COMPANY_NOT_ALLOWED", func(t *testing.T) {
		email := "criar-xtenant-" + uuid.NewString() + "@rbac01d.invalid"
		rec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Criar Cross Tenant",
			"groups": []map[string]any{{"groupId": groupID, "companyId": other.company.String()}},
		}, "create-xtenant-"+uuid.NewString())
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, esperava 403: %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["code"] != "COMPANY_NOT_ALLOWED" {
			t.Fatalf("code = %v, esperava COMPANY_NOT_ALLOWED: %s", body["code"], rec.Body.String())
		}
		var userCount int
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT count(*) FROM identity.app_user WHERE tenant_id = $1 AND email = $2`,
			h.tenant, email).Scan(&userCount); err != nil {
			t.Fatal(err)
		}
		if userCount != 0 {
			t.Fatalf("usuário foi criado apesar da empresa de outro tenant: %d linhas", userCount)
		}
	})
}
