package identity_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/google/uuid"
)

// contains é um auxiliar simples para checar presença em []string sem
// depender de slices.Contains (go.mod da fatia pode não exigir 1.21+ ainda).
func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

// TestLoginExposesEffectivePermissionsForActiveCompany cobre a extensão
// aprovada do RBAC: login, refresh e troca de empresa (refresh com
// companyId diferente) devolvem as permissões efetivas da empresa ativa, sem
// vazar a de outra empresa nem conceder o que o usuário não tem — o
// frontend decide a visibilidade de Configurações > Administração de acessos
// a partir desta lista, sem round-trip extra.
func TestLoginExposesEffectivePermissionsForActiveCompany(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "rbac-eff-perm-"+uuid.NewString())
	const password = "Senha-Forte-RbacPerm-001!"
	session := f.activate(t, owner, password)

	if len(session.Permissions) == 0 {
		t.Fatal("owner recém-ativado deveria ter ao menos uma permissão efetiva na sessão")
	}
	if !contains(session.Permissions, "identity.group:read") {
		t.Fatalf("owner tem identity.group:read no seed; permissões da sessão = %v", session.Permissions)
	}

	t.Run("refresh mantém a mesma lista enquanto a empresa não muda", func(t *testing.T) {
		refreshed, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if !contains(refreshed.Permissions, "identity.group:read") {
			t.Fatalf("refresh sem troca de empresa deveria preservar identity.group:read; obtido %v", refreshed.Permissions)
		}
		session = refreshed
	})

	t.Run("usuário sem identity.group:read não recebe essa permissão", func(t *testing.T) {
		// Troca o único vínculo do owner (grupo "owner", com identity.group:read)
		// por um grupo próprio só com party:read — sem a permissão administrativa.
		if _, err := f.adminPool.Exec(context.Background(),
			`DELETE FROM identity.user_group WHERE tenant_id = $1 AND user_id = $2`,
			owner.TenantID, owner.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		var limitedGroupID uuid.UUID
		if err := f.adminPool.QueryRow(context.Background(), `
			INSERT INTO identity.access_group (tenant_id, code, name)
			VALUES ($1, 'rbac_eff_perm_limited', 'Limitado RBAC-Ext')
			RETURNING id`, owner.TenantID).Scan(&limitedGroupID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.adminPool.Exec(context.Background(), `
			INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action)
			VALUES ($1, $2, 'party', 'read')`, owner.TenantID, limitedGroupID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.adminPool.Exec(context.Background(), `
			INSERT INTO identity.user_group (tenant_id, user_id, group_id)
			VALUES ($1, $2, $3)`, owner.TenantID, owner.OwnerUserID, limitedGroupID); err != nil {
			t.Fatal(err)
		}

		limited, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if contains(limited.Permissions, "identity.group:read") {
			t.Fatalf("usuário sem o grupo owner não deveria mais ter identity.group:read; obtido %v", limited.Permissions)
		}
		sort.Strings(limited.Permissions)
		if got := limited.Permissions; len(got) != 1 || got[0] != "party:read" {
			t.Fatalf("permissões esperadas = [party:read], obtido %v", got)
		}
		session = limited

		// Repõe o vínculo original (grupo owner) para os subtestes seguintes.
		if _, err := f.adminPool.Exec(context.Background(),
			`DELETE FROM identity.user_group WHERE tenant_id = $1 AND user_id = $2`,
			owner.TenantID, owner.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		// company_id fixado na empresa A: sem isso o vínculo "owner" original
		// é global (company_id NULL) e o subteste seguinte não provaria nada
		// — o owner sempre teria identity.group:read em qualquer empresa.
		if _, err := f.adminPool.Exec(context.Background(), `
			INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
			SELECT $1, $2, g.id, $3 FROM identity.access_group AS g
			 WHERE g.tenant_id = $1 AND g.code = 'owner'`,
			owner.TenantID, owner.OwnerUserID, owner.CompanyID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("troca de empresa não vaza grants da empresa anterior", func(t *testing.T) {
		// Sessão atual (pós-reposição do grupo owner) ainda aponta para a
		// empresa A. A empresa B só recebe um grupo próprio, sem
		// identity.group:read, para provar que o refresh recalcula contra a
		// empresa de destino e não reaproveita a lista da empresa A.
		restored, err := f.service.Refresh(f.ctx, session.RefreshToken, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if !contains(restored.Permissions, "identity.group:read") {
			t.Fatalf("grupo owner repost deveria restaurar identity.group:read; obtido %v", restored.Permissions)
		}

		companyB := f.addCompany(t, owner.TenantID, owner.OwnerUserID, "cnpj-rbac-eff-perm-b-"+uuid.NewString())
		var companyBGroupID uuid.UUID
		if err := f.adminPool.QueryRow(context.Background(), `
			INSERT INTO identity.access_group (tenant_id, code, name)
			VALUES ($1, 'rbac_eff_perm_company_b', 'Empresa B RBAC-Ext')
			RETURNING id`, owner.TenantID).Scan(&companyBGroupID); err != nil {
			t.Fatal(err)
		}
		if _, err := f.adminPool.Exec(context.Background(), `
			INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id)
			VALUES ($1, $2, 'funeral', 'read', $3)`, owner.TenantID, companyBGroupID, companyB); err != nil {
			t.Fatal(err)
		}
		if _, err := f.adminPool.Exec(context.Background(), `
			INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
			VALUES ($1, $2, $3, $4)`, owner.TenantID, owner.OwnerUserID, companyBGroupID, companyB); err != nil {
			t.Fatal(err)
		}

		switched, err := f.service.Refresh(f.ctx, restored.RefreshToken, &companyB, "")
		if err != nil {
			t.Fatal(err)
		}
		if switched.CompanyID != companyB {
			t.Fatalf("CompanyID da sessão trocada = %s, esperado %s", switched.CompanyID, companyB)
		}
		if contains(switched.Permissions, "identity.group:read") {
			t.Fatalf("troca para a empresa B vazou identity.group:read da empresa A: %v", switched.Permissions)
		}
		sort.Strings(switched.Permissions)
		if got := switched.Permissions; len(got) != 1 || got[0] != "funeral:read" {
			t.Fatalf("permissões da empresa B esperadas = [funeral:read], obtido %v", got)
		}
	})
}

// TestLoginHTTPEffectivePermissionsFieldContract prova o contrato HTTP real:
// POST /v1/auth/login e /v1/auth/refresh devolvem user.effectivePermissions
// (nunca omitido), e uma resposta de erro (senha errada) nunca inclui o
// campo nem qualquer token — 401/403 continuam sem vazar nada.
func TestLoginHTTPEffectivePermissionsFieldContract(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "rbac-eff-perm-http-"+uuid.NewString())
	const password = "Senha-Forte-RbacPermHttp-002!"
	f.activate(t, owner, password)

	mux := http.NewServeMux()
	for _, route := range identity.PublicLoginRoutes(f.service, nil) {
		mux.Handle(route.Pattern, route.Handler)
	}
	post := func(path string, payload map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.210:1234"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	decode := func(rec *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("resposta não é JSON: %v (%s)", err, rec.Body.String())
		}
		return body
	}

	var refreshToken string
	t.Run("login devolve effectivePermissions não vazio dentro de user", func(t *testing.T) {
		rec := post("/v1/auth/login", map[string]any{
			"email": "owner.dev@amparius.invalid", "password": password, "companyId": owner.CompanyID.String(),
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		body := decode(rec)
		user, _ := body["user"].(map[string]any)
		if user == nil {
			t.Fatal("resposta sem campo user")
		}
		perms, ok := user["effectivePermissions"].([]any)
		if !ok {
			t.Fatalf("user.effectivePermissions ausente ou com tipo errado: %#v", user["effectivePermissions"])
		}
		found := false
		for _, p := range perms {
			if p == "identity.group:read" {
				found = true
			}
		}
		if !found {
			t.Fatalf("esperava identity.group:read em user.effectivePermissions, obtido %v", perms)
		}
		refreshToken, _ = body["refreshToken"].(string)
		if refreshToken == "" {
			t.Fatal("login deveria emitir refreshToken")
		}
	})

	t.Run("refresh também devolve effectivePermissions", func(t *testing.T) {
		rec := post("/v1/auth/refresh", map[string]any{"refreshToken": refreshToken})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		user, _ := decode(rec)["user"].(map[string]any)
		if user == nil {
			t.Fatal("resposta de refresh sem campo user")
		}
		if _, ok := user["effectivePermissions"].([]any); !ok {
			t.Fatalf("user.effectivePermissions ausente no refresh: %#v", user["effectivePermissions"])
		}
	})

	t.Run("credenciais inválidas não trazem effectivePermissions nem token", func(t *testing.T) {
		rec := post("/v1/auth/login", map[string]any{
			"email": "owner.dev@amparius.invalid", "password": "senha-errada-rbac-ext", "companyId": owner.CompanyID.String(),
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, esperava 401: %s", rec.Code, rec.Body.String())
		}
		body := decode(rec)
		if _, hasUser := body["user"]; hasUser {
			t.Fatal("resposta de erro não pode trazer user/effectivePermissions")
		}
		if _, hasToken := body["accessToken"]; hasToken {
			t.Fatal("resposta de erro não pode trazer accessToken")
		}
	})
}
