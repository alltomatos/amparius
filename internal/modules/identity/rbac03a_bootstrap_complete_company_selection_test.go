package identity_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// TestRBAC03ABootstrapCompleteCompanyOptional cobre a fatia 2 da fila
// RBAC/Acessos (decisão do Ronaldo, 07/12/2026,
// docs/design/rbac-03-ativacao-usuario-tela.md §1.1): companyId em
// POST /v1/auth/bootstrap/complete passa a ser opcional, espelhando
// /v1/auth/login (AUTH-01D.0) — convite com uma única empresa resolve
// sozinho, convite com mais de uma devolve company_selection_required sem
// consumir o token, e companyId inválido falha com COMPANY_NOT_ALLOWED sem
// consumir o token nem gravar a senha.
func TestRBAC03ABootstrapCompleteCompanyOptional(t *testing.T) {
	h := newLifecycleHarness(t)

	t.Run("a) convite com uma única empresa, companyId omitido resolve sozinho", func(t *testing.T) {
		email := "unica-" + uuid.NewString() + "@rbac03a.invalid"
		rec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Unica Empresa",
			"groups": []map[string]any{{"groupId": h.ownerGroupID(t), "companyId": h.company.String()}},
		}, "create-unica-"+email)
		if rec.Code != http.StatusCreated {
			t.Fatalf("criar usuário: %d %s", rec.Code, rec.Body.String())
		}
		created := decodeLifecycleBody(t, rec)
		bootstrapToken, _ := created["bootstrapToken"].(string)
		if bootstrapToken == "" {
			t.Fatal("bootstrapToken ausente")
		}

		ctxTenant := db.WithTenant(context.Background(), h.tenant)
		session, err := h.fixture.service.CompleteBootstrap(ctxTenant, bootstrapToken, "Senha-RBAC03A!", uuid.Nil)
		if err != nil {
			t.Fatalf("ativar sem companyId: %v", err)
		}
		if session.CompanyID != h.company {
			t.Fatalf("companyId resolvido = %s, esperava %s", session.CompanyID, h.company)
		}
	})

	t.Run("b) convite multi-empresa: seleção sem consumir token, depois escolha ativa", func(t *testing.T) {
		secondCompany := h.fixture.addCompany(t, h.tenant, h.owner, "cnpj-rbac03a-"+uuid.NewString())
		email := "multi-" + uuid.NewString() + "@rbac03a.invalid"
		rec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Multi Empresa",
			"groups": []map[string]any{{"groupId": h.ownerGroupID(t), "companyId": h.company.String()}},
		}, "create-multi-"+email)
		if rec.Code != http.StatusCreated {
			t.Fatalf("criar usuário: %d %s", rec.Code, rec.Body.String())
		}
		created := decodeLifecycleBody(t, rec)
		userID := created["id"].(string)
		bootstrapToken, _ := created["bootstrapToken"].(string)

		assignRec := h.do(http.MethodPut, "/v1/identity/users/"+userID+"/groups/"+h.ownerGroupID(t),
			map[string]any{"companyId": secondCompany.String()}, "assign-second-"+userID)
		if assignRec.Code != http.StatusOK {
			t.Fatalf("vincular segunda empresa: %d %s", assignRec.Code, assignRec.Body.String())
		}

		ctxTenant := db.WithTenant(context.Background(), h.tenant)
		_, err := h.fixture.service.CompleteBootstrap(ctxTenant, bootstrapToken, "Senha-RBAC03A!", uuid.Nil)
		var selection *identity.CompanySelectionRequiredError
		if !errors.As(err, &selection) {
			t.Fatalf("erro = %v, esperava CompanySelectionRequiredError", err)
		}
		if len(selection.Companies) != 2 {
			t.Fatalf("empresas da seleção = %d, esperava 2", len(selection.Companies))
		}

		// token não consumido, senha não gravada.
		var consumed bool
		var hasPassword bool
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT (consumed_at IS NOT NULL) FROM identity.credential_token
			 WHERE tenant_id = $1 AND user_id = $2 AND purpose = 'bootstrap'`,
			h.tenant, uuid.MustParse(userID)).Scan(&consumed); err != nil {
			t.Fatal(err)
		}
		if consumed {
			t.Fatal("token foi consumido antes da escolha de empresa")
		}
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT (password_hash IS NOT NULL) FROM identity.app_user WHERE tenant_id = $1 AND id = $2`,
			h.tenant, uuid.MustParse(userID)).Scan(&hasPassword); err != nil {
			t.Fatal(err)
		}
		if hasPassword {
			t.Fatal("password_hash foi gravado antes da escolha de empresa")
		}

		session, err := h.fixture.service.CompleteBootstrap(ctxTenant, bootstrapToken, "Senha-RBAC03A!", secondCompany)
		if err != nil {
			t.Fatalf("ativar com companyId escolhido: %v", err)
		}
		if session.CompanyID != secondCompany {
			t.Fatalf("companyId da sessão = %s, esperava %s", session.CompanyID, secondCompany)
		}
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT (consumed_at IS NOT NULL) FROM identity.credential_token
			 WHERE tenant_id = $1 AND user_id = $2 AND purpose = 'bootstrap'`,
			h.tenant, uuid.MustParse(userID)).Scan(&consumed); err != nil {
			t.Fatal(err)
		}
		if !consumed {
			t.Fatal("token deveria estar consumido após ativação com companyId válido")
		}
	})

	t.Run("c) companyId inválido falha com COMPANY_NOT_ALLOWED sem consumir o token", func(t *testing.T) {
		email := "invalida-" + uuid.NewString() + "@rbac03a.invalid"
		rec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Empresa Invalida",
			"groups": []map[string]any{{"groupId": h.ownerGroupID(t), "companyId": h.company.String()}},
		}, "create-invalida-"+email)
		if rec.Code != http.StatusCreated {
			t.Fatalf("criar usuário: %d %s", rec.Code, rec.Body.String())
		}
		created := decodeLifecycleBody(t, rec)
		userID := created["id"].(string)
		bootstrapToken, _ := created["bootstrapToken"].(string)

		other := newLifecycleHarness(t)
		ctxTenant := db.WithTenant(context.Background(), h.tenant)
		_, err := h.fixture.service.CompleteBootstrap(ctxTenant, bootstrapToken, "Senha-RBAC03A!", other.company)
		if !errors.Is(err, identity.ErrCompanyNotAllowed) {
			t.Fatalf("erro = %v, esperava ErrCompanyNotAllowed", err)
		}

		var consumed bool
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT (consumed_at IS NOT NULL) FROM identity.credential_token
			 WHERE tenant_id = $1 AND user_id = $2 AND purpose = 'bootstrap'`,
			h.tenant, uuid.MustParse(userID)).Scan(&consumed); err != nil {
			t.Fatal(err)
		}
		if consumed {
			t.Fatal("token foi consumido apesar da empresa inválida")
		}
	})
}

// ownerGroupID resolve o id do grupo-semente "owner" do tenant do harness,
// para vincular usuários de teste a um grupo já com permissão ampla (evita
// montar um grupo customizado só para estes testes de bootstrap).
func (h *lifecycleHarness) ownerGroupID(t *testing.T) string {
	t.Helper()
	rec := h.do(http.MethodGet, "/v1/identity/groups", nil, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("listar grupos: status = %d", rec.Code)
	}
	body := decodeLifecycleBody(t, rec)
	items, _ := body["items"].([]any)
	for _, raw := range items {
		item := raw.(map[string]any)
		if item["code"] == "owner" {
			return item["id"].(string)
		}
	}
	t.Fatal("grupo-semente owner não encontrado")
	return ""
}
