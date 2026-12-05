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

// TestRBAC01CCreateUserLinksCompany cobre a correção do achado CI/CD em hml
// (API 455811c, Goose 64): POST /v1/identity/users com groups[{groupId,
// companyId}] precisa deixar o usuário com identity.user_company preenchido
// (a), negar acesso a empresa fora do escopo (b) e não deixar status active
// nem vínculo parcial quando a empresa do grupo é inválida (c).
func TestRBAC01CCreateUserLinksCompany(t *testing.T) {
	h := newLifecycleHarness(t)

	// Grupo custom com finance:write, só na empresa autorizada — mesmo tipo
	// de vínculo do smoke de aprovação de pagamento do CI/CD. finance:
	// approve_payment (citado no achado original) ainda não existe nesta
	// branch (é da fatia FIN-03B/FIN-03F, não mesclada aqui); finance:write
	// já seedado no grupo owner exercita a mesma trilha de código.
	group := h.createCustomGroup(t, "aprovador_pagamento_"+uuid.NewString()[:8])
	groupID := group["id"].(string)
	version := int(group["version"].(float64))
	perm := h.do(http.MethodPut, "/v1/identity/groups/"+groupID+"/permissions", map[string]any{
		"version": version,
		"permissions": []map[string]any{
			{"moduleCode": "finance", "action": "write"},
		},
	}, "perm-"+groupID)
	if perm.Code != http.StatusOK {
		t.Fatalf("configurar permissão do grupo: %d %s", perm.Code, perm.Body.String())
	}

	t.Run("a) criar, ativar e logar com permissão na empresa autorizada", func(t *testing.T) {
		email := "aprovador-" + uuid.NewString() + "@rbac01c.invalid"
		rec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Aprovador FICTICIO",
			"groups": []map[string]any{{"groupId": groupID, "companyId": h.company.String()}},
		}, "create-aprovador-"+email)
		if rec.Code != http.StatusCreated {
			t.Fatalf("criar usuário: %d %s", rec.Code, rec.Body.String())
		}
		created := decodeLifecycleBody(t, rec)
		userID := uuid.MustParse(created["id"].(string))
		bootstrapToken, _ := created["bootstrapToken"].(string)
		if bootstrapToken == "" {
			t.Fatal("bootstrapToken ausente")
		}

		// identity.user_company precisa ter a linha já na criação, antes de
		// qualquer ativação — é o vínculo que faltava no achado do CI/CD.
		var companyLinked bool
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT EXISTS (
				SELECT 1 FROM identity.user_company
				 WHERE tenant_id = $1 AND user_id = $2 AND company_id = $3
			)`, h.tenant, userID, h.company).Scan(&companyLinked); err != nil {
			t.Fatal(err)
		}
		if !companyLinked {
			t.Fatal("identity.user_company não foi gravado na criação do usuário")
		}

		ctxTenant := db.WithTenant(context.Background(), h.tenant)
		session, err := h.fixture.service.CompleteBootstrap(ctxTenant, bootstrapToken, "Senha-Forte-RBAC01C!", h.company)
		if err != nil {
			t.Fatalf("ativar usuário: %v", err)
		}
		found := false
		for _, p := range session.Permissions {
			if p == "finance:write" {
				found = true
			}
		}
		if !found {
			t.Fatalf("sessão sem finance:write: %v", session.Permissions)
		}

		t.Run("b) acesso negado a empresa fora do escopo", func(t *testing.T) {
			otherCompany := h.fixture.addCompany(t, h.tenant, h.owner, "cnpj-rbac01c-fora-"+uuid.NewString())
			_, err := h.fixture.service.Login(ctxTenant, email, "Senha-Forte-RBAC01C!", otherCompany, "198.51.100.10")
			if err == nil {
				t.Fatal("login em empresa fora do escopo deveria falhar")
			}
			if !isCompanyNotAllowed(err) {
				t.Fatalf("erro = %v, esperava COMPANY_NOT_ALLOWED/ErrCompanyNotAllowed", err)
			}
		})
	})

	t.Run("c) falha por empresa inválida não deixa vínculo parcial", func(t *testing.T) {
		email := "falha-parcial-" + uuid.NewString() + "@rbac01c.invalid"
		bogusCompany := uuid.Must(uuid.NewV7())
		rec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Falha Parcial",
			"groups": []map[string]any{{"groupId": groupID, "companyId": bogusCompany.String()}},
		}, "create-falha-"+email)
		if rec.Code == http.StatusCreated {
			t.Fatalf("criação com empresa inexistente deveria falhar, veio 201: %s", rec.Body.String())
		}

		ctxTenant := db.WithTenant(context.Background(), h.tenant)
		var userCount int
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT count(*) FROM identity.app_user WHERE tenant_id = $1 AND email = $2`,
			h.tenant, email).Scan(&userCount); err != nil {
			t.Fatal(err)
		}
		if userCount != 0 {
			t.Fatalf("usuário foi criado (status possivelmente active) apesar da falha na empresa: %d linhas", userCount)
		}
		var idempotencyCount int
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT count(*) FROM identity.group_mutation_idempotency
			 WHERE tenant_id = $1 AND idempotency_key = $2`,
			h.tenant, "create-falha-"+email).Scan(&idempotencyCount); err != nil {
			t.Fatal(err)
		}
		if idempotencyCount != 0 {
			t.Fatalf("chave de idempotência persistida apesar do rollback: %d linhas", idempotencyCount)
		}
		_ = ctxTenant
	})
}

func isCompanyNotAllowed(err error) bool {
	return errors.Is(err, identity.ErrCompanyNotAllowed)
}
