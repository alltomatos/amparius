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

	t.Run("administrador restrito a B rejeita alvo restricted A+B (mutação parcial, parecer d9e2d9f M3)", func(t *testing.T) {
		manager := createUser(t, "gestor-m3-"+uuid.NewString()+"@rbac01e.invalid")
		restrict := h.do(http.MethodPut, "/v1/identity/users/"+manager.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, "fin-gestor-m3-"+manager.String())
		if restrict.Code != http.StatusOK {
			t.Fatalf("restringir gestor: %d %s", restrict.Code, restrict.Body.String())
		}

		// Alvo restricted com A (empresa padrão do tenant, fora do alcance do
		// gestor) + B (dentro do alcance): o gestor não pode nem substituir por
		// B isolado nem por qualquer outro conjunto, porque o estado ATUAL do
		// alvo já excede o alcance do gestor (reteste d9e2d9f, M3: remover só
		// a checagem de target.CompanyIDs sobrevivia aos 9/9 subtestes
		// anteriores, que só cobriam alvo global).
		target := createUser(t, "alvo-m3-"+uuid.NewString()+"@rbac01e.invalid")
		seedTarget := h.do(http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{h.company.String(), companyB.String()},
		}, "fin-m3-seed-"+target.String())
		if seedTarget.Code != http.StatusOK {
			t.Fatalf("preparar alvo restricted A+B: %d %s", seedTarget.Code, seedTarget.Body.String())
		}

		reduce := h.doAs(manager, http.MethodPut, "/v1/identity/users/"+target.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, "fin-m3-reduce-"+target.String())
		if reduce.Code != http.StatusForbidden {
			t.Fatalf("gestor restrito a B não deveria alterar alvo restricted A+B, veio %d %s", reduce.Code, reduce.Body.String())
		}
		reduceBody := decodeLifecycleBody(t, reduce)
		if reduceBody["code"] != "FINANCE_SCOPE_ESCALATION" {
			t.Fatalf("code = %v, esperado FINANCE_SCOPE_ESCALATION", reduceBody["code"])
		}

		rec := h.do(http.MethodGet, "/v1/identity/users/"+target.String()+"/finance-scope", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET finance-scope: %d %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["scope"] != "restricted" {
			t.Fatalf("scope do alvo não deveria ter mudado: %v", body["scope"])
		}
		ids, _ := body["companyIds"].([]any)
		seen := map[string]bool{}
		for _, id := range ids {
			seen[id.(string)] = true
		}
		if len(seen) != 2 || !seen[h.company.String()] || !seen[companyB.String()] {
			t.Fatalf("companyIds do alvo não deveria ter mudado: %v, esperado A+B", ids)
		}
	})

	t.Run("POST de criação atômico aceita financeScope restricted (item 4, reteste d9e2d9f)", func(t *testing.T) {
		email := "atomico-restricted-" + uuid.NewString() + "@rbac01e.invalid"
		rec := h.do(http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Usuário Atômico Restricted",
			"financeScope":      "restricted",
			"financeCompanyIds": []string{companyB.String()},
		}, "create-atomic-restricted-"+email)
		if rec.Code != http.StatusCreated {
			t.Fatalf("criar usuário com financeScope: %d %s", rec.Code, rec.Body.String())
		}
		created := decodeLifecycleBody(t, rec)
		target := uuid.MustParse(created["id"].(string))

		// Sem janela global intermediária: o GET imediatamente após a criação
		// (mesma leitura que um ativador correndo entre o POST e um PUT
		// separado veria) já mostra restricted, nunca global.
		getRec := h.do(http.MethodGet, "/v1/identity/users/"+target.String()+"/finance-scope", nil, "")
		if getRec.Code != http.StatusOK {
			t.Fatalf("GET finance-scope: %d %s", getRec.Code, getRec.Body.String())
		}
		body := decodeLifecycleBody(t, getRec)
		if body["scope"] != "restricted" {
			t.Fatalf("scope = %v, esperado restricted (sem janela global intermediária)", body["scope"])
		}
		ids, _ := body["companyIds"].([]any)
		if len(ids) != 1 || ids[0].(string) != companyB.String() {
			t.Fatalf("companyIds = %v, esperado só [%s]", ids, companyB)
		}
	})

	t.Run("POST de criação sem financeScope preserva compatibilidade (nasce global)", func(t *testing.T) {
		target := createUser(t, "atomico-default-"+uuid.NewString()+"@rbac01e.invalid")
		rec := h.do(http.MethodGet, "/v1/identity/users/"+target.String()+"/finance-scope", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET finance-scope: %d %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["scope"] != "global" {
			t.Fatalf("scope = %v, esperado global (compatibilidade com chamador sem financeScope)", body["scope"])
		}
	})

	t.Run("POST de criação atômico aplica a regra de subconjunto (gestor restrito não cria global)", func(t *testing.T) {
		manager := createUser(t, "gestor-create-"+uuid.NewString()+"@rbac01e.invalid")
		restrict := h.do(http.MethodPut, "/v1/identity/users/"+manager.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, "fin-gestor-create-"+manager.String())
		if restrict.Code != http.StatusOK {
			t.Fatalf("restringir gestor: %d %s", restrict.Code, restrict.Body.String())
		}

		email := "atomico-escalation-" + uuid.NewString() + "@rbac01e.invalid"
		rec := h.doAs(manager, http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Usuário Escalation",
			"financeScope": "global",
		}, "create-atomic-escalation-"+email)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("gestor restrito não deveria criar usuário global, veio %d %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["code"] != "FINANCE_SCOPE_ESCALATION" {
			t.Fatalf("code = %v, esperado FINANCE_SCOPE_ESCALATION", body["code"])
		}

		email2 := "atomico-fora-" + uuid.NewString() + "@rbac01e.invalid"
		rec2 := h.doAs(manager, http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email2, "name": "Usuário Fora do Alcance",
			"financeScope":      "restricted",
			"financeCompanyIds": []string{companyC.String()},
		}, "create-atomic-fora-"+email2)
		if rec2.Code != http.StatusForbidden {
			t.Fatalf("gestor restrito a B não deveria criar usuário com C, veio %d %s", rec2.Code, rec2.Body.String())
		}
	})

	t.Run("POST de criação sem financeScope por gestor restrito nasce restricted vazio (fail-closed, #259 P1)", func(t *testing.T) {
		manager := createUser(t, "gestor-create-omisso-"+uuid.NewString()+"@rbac01e.invalid")
		restrict := h.do(http.MethodPut, "/v1/identity/users/"+manager.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, "fin-gestor-create-omisso-"+manager.String())
		if restrict.Code != http.StatusOK {
			t.Fatalf("restringir gestor: %d %s", restrict.Code, restrict.Body.String())
		}

		email := "atomico-omisso-" + uuid.NewString() + "@rbac01e.invalid"
		rec := h.doAs(manager, http.MethodPost, "/v1/identity/users", map[string]any{
			"email": email, "name": "Usuário Sem Campo",
		}, "create-atomic-omisso-"+email)
		if rec.Code != http.StatusCreated {
			t.Fatalf("gestor restrito criando sem financeScope: %d %s", rec.Code, rec.Body.String())
		}
		created := decodeLifecycleBody(t, rec)
		target := uuid.MustParse(created["id"].(string))

		getRec := h.do(http.MethodGet, "/v1/identity/users/"+target.String()+"/finance-scope", nil, "")
		if getRec.Code != http.StatusOK {
			t.Fatalf("GET finance-scope: %d %s", getRec.Code, getRec.Body.String())
		}
		body := decodeLifecycleBody(t, getRec)
		if body["scope"] != "restricted" {
			t.Fatalf("scope = %v, esperado restricted (gestor restrito não produz usuário global por omissão)", body["scope"])
		}
		ids, _ := body["companyIds"].([]any)
		if len(ids) != 0 {
			t.Fatalf("companyIds = %v, esperado lista vazia (fail-closed)", ids)
		}
	})

	t.Run("POST de criação sem financeScope por gestor global continua global (compatibilidade)", func(t *testing.T) {
		target := createUser(t, "gestor-global-omisso-"+uuid.NewString()+"@rbac01e.invalid")
		getRec := h.do(http.MethodGet, "/v1/identity/users/"+target.String()+"/finance-scope", nil, "")
		if getRec.Code != http.StatusOK {
			t.Fatalf("GET finance-scope: %d %s", getRec.Code, getRec.Body.String())
		}
		body := decodeLifecycleBody(t, getRec)
		if body["scope"] != "global" {
			t.Fatalf("scope = %v, esperado global (gestor global omitindo financeScope)", body["scope"])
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

	t.Run("GET selectable-companies devolve todo o tenant para gestor global (item 5)", func(t *testing.T) {
		rec := h.do(http.MethodGet, "/v1/identity/finance-scope/selectable-companies", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET selectable-companies: %d %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		items, ok := body["items"].([]any)
		if !ok {
			t.Fatalf("items ausente ou não é lista: %#v", body["items"])
		}
		seen := map[string]bool{}
		for _, raw := range items {
			item := raw.(map[string]any)
			seen[item["id"].(string)] = true
		}
		if !seen[h.company.String()] || !seen[companyB.String()] || !seen[companyC.String()] {
			t.Fatalf("selectable-companies global = %v, esperado as 3 empresas do tenant", items)
		}
	})

	t.Run("GET selectable-companies devolve só a lista do gestor restrito (item 5)", func(t *testing.T) {
		manager := createUser(t, "gestor-selectable-"+uuid.NewString()+"@rbac01e.invalid")
		restrict := h.do(http.MethodPut, "/v1/identity/users/"+manager.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String()},
		}, "fin-gestor-selectable-"+manager.String())
		if restrict.Code != http.StatusOK {
			t.Fatalf("restringir gestor: %d %s", restrict.Code, restrict.Body.String())
		}

		rec := h.doAs(manager, http.MethodGet, "/v1/identity/finance-scope/selectable-companies", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET selectable-companies (gestor restrito): %d %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		items, ok := body["items"].([]any)
		if !ok {
			t.Fatalf("items ausente ou não é lista: %#v", body["items"])
		}
		if len(items) != 1 {
			t.Fatalf("selectable-companies do gestor restrito deveria ter 1 item, veio %v", items)
		}
		item := items[0].(map[string]any)
		if item["id"] != companyB.String() {
			t.Fatalf("selectable-companies = %v, esperado só companyB", items)
		}
	})

	t.Run("GET selectable-companies vazio para gestor restrito sem empresas (fail-closed)", func(t *testing.T) {
		manager := createUser(t, "gestor-selectable-vazio-"+uuid.NewString()+"@rbac01e.invalid")
		restrict := h.do(http.MethodPut, "/v1/identity/users/"+manager.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{},
		}, "fin-gestor-selectable-vazio-"+manager.String())
		if restrict.Code != http.StatusOK {
			t.Fatalf("restringir gestor a vazio: %d %s", restrict.Code, restrict.Body.String())
		}

		rec := h.doAs(manager, http.MethodGet, "/v1/identity/finance-scope/selectable-companies", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET selectable-companies (gestor sem empresas): %d %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		items, ok := body["items"].([]any)
		if !ok {
			t.Fatalf("items ausente ou não é lista: %#v", body["items"])
		}
		if len(items) != 0 {
			t.Fatalf("selectable-companies deveria ser vazio (fail-closed), veio %v", items)
		}
	})

	t.Run("GET selectable-companies do gestor restrito não lista empresa excluída (reteste r3, M5)", func(t *testing.T) {
		manager := createUser(t, "gestor-selectable-excluida-"+uuid.NewString()+"@rbac01e.invalid")
		restrict := h.do(http.MethodPut, "/v1/identity/users/"+manager.String()+"/finance-scope", map[string]any{
			"scope":      "restricted",
			"companyIds": []string{companyB.String(), companyC.String()},
		}, "fin-gestor-selectable-excluida-"+manager.String())
		if restrict.Code != http.StatusOK {
			t.Fatalf("restringir gestor: %d %s", restrict.Code, restrict.Body.String())
		}

		if _, err := h.fixture.adminPool.Exec(context.Background(), `
			UPDATE identity.company SET deleted_at = now()
			 WHERE tenant_id = $1 AND id = $2`, h.tenant, companyC); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = h.fixture.adminPool.Exec(context.Background(), `
				UPDATE identity.company SET deleted_at = NULL
				 WHERE tenant_id = $1 AND id = $2`, h.tenant, companyC)
		})

		rec := h.doAs(manager, http.MethodGet, "/v1/identity/finance-scope/selectable-companies", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET selectable-companies (gestor restrito, empresa excluída): %d %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		items, ok := body["items"].([]any)
		if !ok {
			t.Fatalf("items ausente ou não é lista: %#v", body["items"])
		}
		for _, raw := range items {
			item := raw.(map[string]any)
			if item["id"] == companyC.String() {
				t.Fatalf("selectable-companies = %v, empresa excluída %s não deveria aparecer", items, companyC)
			}
		}
		if len(items) != 1 || items[0].(map[string]any)["id"] != companyB.String() {
			t.Fatalf("selectable-companies = %v, esperado só companyB (companyC excluída)", items)
		}
	})
}

var _ = identity.FinanceScopeGlobal
