package identity_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/google/uuid"
)

// TestRBAC01EFinanceScope cobre a #259 (FIN-UI-01, decisão 4 de
// docs/design/financeiro-decisoes-2026-12-10.md): escopo financeiro por
// usuário, independente do vínculo de login (identity.user_company) e do
// escopo de permissão RBAC (ADR 0056).
func TestRBAC01EFinanceScope(t *testing.T) {
	h := newLifecycleHarness(t)
	companyB := h.fixture.addCompany(t, h.tenant, h.owner, "cnpj-259-b-"+uuid.NewString())
	companyC := h.fixture.addCompany(t, h.tenant, h.owner, "cnpj-259-c-"+uuid.NewString())

	createUser := func(t *testing.T, email string) uuid.UUID {
		t.Helper()
		rec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Usuário 259",
		}, "create-259-"+email)
		if rec.Code != http.StatusCreated {
			t.Fatalf("criar usuário: %d %s", rec.Code, rec.Body.String())
		}
		created := decodeLifecycleBody(t, rec)
		return uuid.MustParse(created["id"].(string))
	}

	t.Run("criação sem grupos permanece válida e nasce com escopo global", func(t *testing.T) {
		target := createUser(t, "sem-grupo-"+uuid.NewString()+"@rbac01e.invalid")
		rec := h.do(http.MethodGet, "/v1/identity/users/"+target.String()+"/finance-scope", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET finance-scope: %d %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["scope"] != "global" {
			t.Fatalf("scope default = %v, esperado global", body["scope"])
		}
	})

	t.Run("restrict a B+C sem conceder A, persiste e recarrega", func(t *testing.T) {
		target := createUser(t, "bc-"+uuid.NewString()+"@rbac01e.invalid")
		put := h.do(http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String(), companyC.String()},
		}, "fin-bc-"+target.String())
		if put.Code != http.StatusOK {
			t.Fatalf("PUT finance-scope: %d %s", put.Code, put.Body.String())
		}

		rec := h.do(http.MethodGet, "/v1/identity/users/"+target.String()+"/finance-scope", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET finance-scope: %d %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["scope"] != "restricted" {
			t.Fatalf("scope = %v, esperado restricted", body["scope"])
		}
		ids, _ := body["companyIds"].([]any)
		seen := map[string]bool{}
		for _, id := range ids {
			seen[id.(string)] = true
		}
		if len(seen) != 2 || !seen[companyB.String()] || !seen[companyC.String()] {
			t.Fatalf("companyIds = %v, esperado exatamente B+C", ids)
		}
		if seen[h.company.String()] {
			t.Fatalf("empresa A (padrão do tenant) não deveria estar na lista: %v", ids)
		}

		var rows int
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT count(*) FROM identity.user_finance_company
			 WHERE tenant_id = $1 AND user_id = $2`, h.tenant, target).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		if rows != 2 {
			t.Fatalf("linhas em user_finance_company = %d, esperado 2", rows)
		}
	})

	t.Run("escopo global explícito", func(t *testing.T) {
		target := createUser(t, "global-"+uuid.NewString()+"@rbac01e.invalid")
		put := h.do(http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope": "global",
		}, "fin-global-"+target.String())
		if put.Code != http.StatusOK {
			t.Fatalf("PUT finance-scope: %d %s", put.Code, put.Body.String())
		}
		body := decodeLifecycleBody(t, put)
		if body["scope"] != "global" {
			t.Fatalf("scope = %v, esperado global", body["scope"])
		}
	})

	t.Run("rejeita CNPJ de outro tenant", func(t *testing.T) {
		otherFixture := newLoginFixture(t)
		otherResult := otherFixture.onboard(t, "rbac01e-other-"+uuid.NewString())
		target := createUser(t, "fora-tenant-"+uuid.NewString()+"@rbac01e.invalid")
		put := h.do(http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{otherResult.CompanyID.String()},
		}, "fin-fora-"+target.String())
		if put.Code == http.StatusOK {
			t.Fatalf("deveria rejeitar CNPJ de outro tenant, veio 200: %s", put.Body.String())
		}
		body := decodeLifecycleBody(t, put)
		if body["code"] != "COMPANY_NOT_ALLOWED" {
			t.Fatalf("code = %v, esperado COMPANY_NOT_ALLOWED", body["code"])
		}
	})

	t.Run("administrador restrito não concede CNPJ fora do próprio alcance", func(t *testing.T) {
		manager := createUser(t, "gestor-"+uuid.NewString()+"@rbac01e.invalid")
		restrict := h.do(http.MethodPut, "/v1/identity/users/"+manager.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, "fin-gestor-"+manager.String())
		if restrict.Code != http.StatusOK {
			t.Fatalf("restringir gestor: %d %s", restrict.Code, restrict.Body.String())
		}

		target := createUser(t, "subordinado-"+uuid.NewString()+"@rbac01e.invalid")

		put := h.doAs(manager, http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyC.String()},
		}, "fin-sub-"+target.String())
		if put.Code == http.StatusOK {
			t.Fatalf("gestor restrito a B não deveria conceder C, veio 200: %s", put.Body.String())
		}
		body := decodeLifecycleBody(t, put)
		if body["code"] != "FINANCE_SCOPE_ESCALATION" {
			t.Fatalf("code = %v, esperado FINANCE_SCOPE_ESCALATION", body["code"])
		}

		putGlobal := h.doAs(manager, http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope": "global",
		}, "fin-sub-global-"+target.String())
		if putGlobal.Code == http.StatusOK {
			t.Fatalf("gestor não-global não deveria conceder escopo global, veio 200: %s", putGlobal.Body.String())
		}
	})

	t.Run("grupo 'Todo o tenant' não eleva escopo financeiro", func(t *testing.T) {
		group := h.createCustomGroup(t, "todo_tenant_259_"+uuid.NewString()[:8])
		groupID := group["id"].(string)
		version := int(group["version"].(float64))
		perm := h.do(http.MethodPut, "/v1/identity/groups/"+groupID+"/permissions", map[string]any{
			"version": version,
			"permissions": []map[string]any{
				{"moduleCode": "finance", "action": "write", "recordScope": "all"},
			},
		}, "perm-todo-tenant-"+groupID)
		if perm.Code != http.StatusOK {
			t.Fatalf("configurar permissão 'todo tenant': %d %s", perm.Code, perm.Body.String())
		}

		email := "todo-tenant-" + uuid.NewString() + "@rbac01e.invalid"
		rec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Todo Tenant 259",
			"groups": []map[string]any{{"groupId": groupID}},
		}, "create-todo-tenant-"+email)
		if rec.Code != http.StatusCreated {
			t.Fatalf("criar usuário com grupo 'todo o tenant': %d %s", rec.Code, rec.Body.String())
		}
		created := decodeLifecycleBody(t, rec)
		target := uuid.MustParse(created["id"].(string))

		getRec := h.do(http.MethodGet, "/v1/identity/users/"+target.String()+"/finance-scope", nil, "")
		if getRec.Code != http.StatusOK {
			t.Fatalf("GET finance-scope: %d %s", getRec.Code, getRec.Body.String())
		}
		body := decodeLifecycleBody(t, getRec)
		if body["scope"] != "global" {
			t.Fatalf("escopo financeiro default alterado por grupo RBAC: %v (esperado global, o default de todo usuário novo — mas ainda assim não-derivado do grupo)", body["scope"])
		}

		put := h.do(http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, "fin-todo-tenant-"+target.String())
		if put.Code != http.StatusOK {
			t.Fatalf("restringir usuário com grupo 'todo o tenant': %d %s", put.Code, put.Body.String())
		}
		afterRec := h.do(http.MethodGet, "/v1/identity/users/"+target.String()+"/finance-scope", nil, "")
		after := decodeLifecycleBody(t, afterRec)
		if after["scope"] != "restricted" {
			t.Fatalf("grupo RBAC 'todo o tenant' bloqueou restrição de escopo financeiro: %v", after["scope"])
		}
	})

	t.Run("Idempotency-Key: replay com mesmo corpo não repete escrita, corpo diferente conflita", func(t *testing.T) {
		target := createUser(t, "idem-"+uuid.NewString()+"@rbac01e.invalid")
		key := "fin-idem-" + target.String()

		first := h.do(http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, key)
		if first.Code != http.StatusOK {
			t.Fatalf("primeira chamada: %d %s", first.Code, first.Body.String())
		}
		firstBody := decodeLifecycleBody(t, first)
		firstVersion := firstBody["permissionVersion"]

		replay := h.do(http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, key)
		if replay.Code != http.StatusOK {
			t.Fatalf("replay com mesmo corpo: %d %s", replay.Code, replay.Body.String())
		}
		replayBody := decodeLifecycleBody(t, replay)
		if replayBody["permissionVersion"] != firstVersion {
			t.Fatalf("replay repetiu a escrita: permissionVersion mudou de %v para %v", firstVersion, replayBody["permissionVersion"])
		}

		conflict := h.do(http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyC.String()},
		}, key)
		if conflict.Code != http.StatusConflict {
			t.Fatalf("mesma chave com corpo diferente deveria ser 409, veio %d %s", conflict.Code, conflict.Body.String())
		}
		conflictBody := decodeLifecycleBody(t, conflict)
		if conflictBody["code"] != "IDEMPOTENCY_CONFLICT" {
			t.Fatalf("code = %v, esperado IDEMPOTENCY_CONFLICT", conflictBody["code"])
		}

		var rows int
		if err := h.fixture.adminPool.QueryRow(context.Background(), `
			SELECT count(*) FROM identity.user_finance_company
			 WHERE tenant_id = $1 AND user_id = $2`, h.tenant, target).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		if rows != 1 {
			t.Fatalf("conflito de idempotência não deveria alterar o estado: linhas = %d, esperado 1 (só B)", rows)
		}
	})

	t.Run("administrador restrito não pode reduzir, remover nem substituir escopo de alvo mais amplo (P2, parecer fcb2a0b)", func(t *testing.T) {
		manager := createUser(t, "gestor-p2-"+uuid.NewString()+"@rbac01e.invalid")
		restrict := h.do(http.MethodPut, "/v1/identity/users/"+manager.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, "fin-gestor-p2-"+manager.String())
		if restrict.Code != http.StatusOK {
			t.Fatalf("restringir gestor: %d %s", restrict.Code, restrict.Body.String())
		}

		// Alvo nasce global (default da migration 0073) — mais amplo que o
		// gestor, que agora é restricted a B. Mesmo pedindo uma redução para
		// DENTRO do próprio alcance do gestor (só B), a mutação deve ser
		// negada: o alvo já era mais amplo antes do pedido.
		target := createUser(t, "alvo-p2-"+uuid.NewString()+"@rbac01e.invalid")

		reduce := h.doAs(manager, http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, "fin-p2-reduce-"+target.String())
		if reduce.Code != http.StatusForbidden {
			t.Fatalf("gestor restrito não deveria reduzir alvo global, veio %d %s", reduce.Code, reduce.Body.String())
		}
		reduceBody := decodeLifecycleBody(t, reduce)
		if reduceBody["code"] != "FINANCE_SCOPE_ESCALATION" {
			t.Fatalf("code = %v, esperado FINANCE_SCOPE_ESCALATION", reduceBody["code"])
		}

		remove := h.doAs(manager, http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{},
		}, "fin-p2-remove-"+target.String())
		if remove.Code != http.StatusForbidden {
			t.Fatalf("gestor restrito não deveria remover escopo do alvo global, veio %d %s", remove.Code, remove.Body.String())
		}

		rec := h.do(http.MethodGet, "/v1/identity/users/"+target.String()+"/finance-scope", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET finance-scope: %d %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["scope"] != "global" {
			t.Fatalf("escopo do alvo não deveria ter mudado: scope = %v, esperado global", body["scope"])
		}
	})

	t.Run("lista vazia de empresas é válida (fail-closed)", func(t *testing.T) {
		target := createUser(t, "vazio-"+uuid.NewString()+"@rbac01e.invalid")
		put := h.do(http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{},
		}, "fin-vazio-"+target.String())
		if put.Code != http.StatusOK {
			t.Fatalf("PUT com lista vazia deveria ser válido: %d %s", put.Code, put.Body.String())
		}
		body := decodeLifecycleBody(t, put)
		ids, _ := body["companyIds"].([]any)
		if len(ids) != 0 {
			t.Fatalf("companyIds deveria ser vazio, veio %v", ids)
		}
	})
}

var _ = identity.FinanceScopeGlobal
