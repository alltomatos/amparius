package identity_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// escalateHarness = adminHarness + um usuário real no grupo access_manager,
// para provar a regra de subconjunto do rework da #146 (ADR 0056 §2).
type escalateHarness struct {
	*adminHarness
	manager     uuid.UUID
	managerMail string
}

func newEscalateHarness(t *testing.T) *escalateHarness {
	t.Helper()
	base := newAdminHarness(t)
	managerID := uuid.Must(uuid.NewV7())
	email := "manager-" + managerID.String() + "@rbac01b.invalid"
	ctx := context.Background()
	if _, err := base.fixture.adminPool.Exec(ctx,
		`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
		 VALUES ($1, $2, $3, 'Gestor de Acessos Rework', 'active')`,
		managerID, base.tenant, email); err != nil {
		t.Fatal(err)
	}
	if _, err := base.fixture.adminPool.Exec(ctx, `
		INSERT INTO identity.user_group (tenant_id, user_id, group_id)
		SELECT $1, $2, g.id FROM identity.access_group AS g
		 WHERE g.tenant_id = $1 AND g.code = 'access_manager'`,
		base.tenant, managerID); err != nil {
		t.Fatal(err)
	}
	return &escalateHarness{adminHarness: base, manager: managerID, managerMail: email}
}

// doAs executa a rota com o principal indicado (o middleware já autenticou;
// aqui injetamos o principal direto, como nos testes de contrato HTTP).
func (h *escalateHarness) doAs(userID uuid.UUID, method, path string, body any, key string) *httptest.ResponseRecorder {
	h.t.Helper()
	var payload []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			h.t.Fatal(err)
		}
		payload = encoded
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	ctx := db.WithTenant(req.Context(), h.tenant)
	ctx = db.WithCompany(ctx, h.company)
	ctx = platformauth.WithPrincipal(ctx, platformauth.Principal{
		Subject: userID.String(), UserID: userID, TenantID: h.tenant, CompanyID: h.company,
		MFAAuthenticated: true,
	})
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req.WithContext(ctx))
	return rec
}

func (h *escalateHarness) groupIDByCode(code string) string {
	h.t.Helper()
	rec := h.doAs(h.user, http.MethodGet, "/v1/identity/groups", nil, "")
	if rec.Code != http.StatusOK {
		h.t.Fatalf("listar grupos: %d %s", rec.Code, rec.Body.String())
	}
	body := decodeAdminBody(h.t, rec)
	items, _ := body["items"].([]any)
	for _, raw := range items {
		group, _ := raw.(map[string]any)
		if group["code"] == code {
			id, _ := group["id"].(string)
			return id
		}
	}
	h.t.Fatalf("grupo %q não encontrado", code)
	return ""
}

func (h *escalateHarness) groupVersion(groupID string) int {
	h.t.Helper()
	rec := h.doAs(h.user, http.MethodGet, "/v1/identity/groups/"+groupID, nil, "")
	if rec.Code != http.StatusOK {
		h.t.Fatalf("ler grupo: %d %s", rec.Code, rec.Body.String())
	}
	return int(decodeAdminBody(h.t, rec)["version"].(float64))
}

func expectCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, esperava %d: %s", rec.Code, status, rec.Body.String())
	}
	if code == "" {
		return
	}
	body := decodeAdminBody(t, rec)
	if body["code"] != code {
		t.Fatalf("código = %v, esperava %s (%s)", body["code"], code, rec.Body.String())
	}
}

// TestRBAC01BAdminImpedeEscalada cobre o bloqueador 1 do rework: o gestor de
// acessos administra, mas não concede o que não tem, não mexe em grupo-semente
// e não vincula ninguém a um grupo acima do próprio acesso.
func TestRBAC01BAdminImpedeEscalada(t *testing.T) {
	h := newEscalateHarness(t)

	// Grupo próprio criado e configurado pelo owner (acesso total).
	created := h.doAs(h.user, http.MethodPost, "/v1/identity/groups",
		map[string]any{"code": "recepcao_rework", "name": "Recepção Rework"}, "k-10")
	expectCode(t, created, http.StatusCreated, "")
	recepcaoID, _ := decodeAdminBody(t, created)["id"].(string)
	if recepcaoID == "" {
		t.Fatal("grupo sem id")
	}
	version := int(decodeAdminBody(t, created)["version"].(float64))
	seeded := h.doAs(h.user, http.MethodPut, "/v1/identity/groups/"+recepcaoID+"/permissions", map[string]any{
		"version": version,
		"permissions": []map[string]any{
			{"moduleCode": "party", "action": "read"},
		},
	}, "k-11")
	expectCode(t, seeded, http.StatusOK, "")

	t.Run("1 gestor não concede finance:write", func(t *testing.T) {
		version := h.groupVersion(recepcaoID)
		rec := h.doAs(h.manager, http.MethodPut, "/v1/identity/groups/"+recepcaoID+"/permissions", map[string]any{
			"version": version,
			"permissions": []map[string]any{
				{"moduleCode": "party", "action": "read"},
				{"moduleCode": "finance", "action": "write"},
			},
		}, "k-12")
		expectCode(t, rec, http.StatusForbidden, "PERMISSION_ESCALATION")

		// A matriz não pode ter sido alterada pela tentativa.
		list := h.doAs(h.user, http.MethodGet, "/v1/identity/groups/"+recepcaoID+"/permissions", nil, "")
		expectCode(t, list, http.StatusOK, "")
		items, _ := decodeAdminBody(t, list)["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("matriz foi alterada pela tentativa de escalada: %d permissões", len(items))
		}
	})

	t.Run("2 gestor concede o que possui", func(t *testing.T) {
		version := h.groupVersion(recepcaoID)
		rec := h.doAs(h.manager, http.MethodPut, "/v1/identity/groups/"+recepcaoID+"/permissions", map[string]any{
			"version": version,
			"permissions": []map[string]any{
				{"moduleCode": "identity.user", "action": "read"},
				{"moduleCode": "identity.group", "action": "write"},
			},
		}, "k-13")
		expectCode(t, rec, http.StatusOK, "")
	})

	t.Run("3 grupo de sistema não é editável nem renomeável", func(t *testing.T) {
		ownerGroupID := h.groupIDByCode("owner")
		version := h.groupVersion(ownerGroupID)
		put := h.doAs(h.manager, http.MethodPut, "/v1/identity/groups/"+ownerGroupID+"/permissions", map[string]any{
			"version": version, "permissions": []map[string]any{{"moduleCode": "party", "action": "read"}},
		}, "k-14")
		expectCode(t, put, http.StatusForbidden, "GROUP_PROTECTED")

		patch := h.doAs(h.manager, http.MethodPatch, "/v1/identity/groups/"+ownerGroupID, map[string]any{
			"name": "Owner", "version": version,
		}, "k-15")
		expectCode(t, patch, http.StatusForbidden, "GROUP_PROTECTED")

		// Nem o owner edita o próprio grupo-semente pela API.
		ownerPut := h.doAs(h.user, http.MethodPut, "/v1/identity/groups/"+ownerGroupID+"/permissions", map[string]any{
			"version": version, "permissions": []map[string]any{{"moduleCode": "party", "action": "read"}},
		}, "k-16")
		expectCode(t, ownerPut, http.StatusForbidden, "GROUP_PROTECTED")
	})

	t.Run("4 código de grupo-semente é reservado", func(t *testing.T) {
		for _, code := range []string{"owner", "admin", "access_manager", "auditor"} {
			rec := h.doAs(h.manager, http.MethodPost, "/v1/identity/groups",
				map[string]any{"code": code, "name": "Tentativa " + code}, "k-res-"+code)
			expectCode(t, rec, http.StatusForbidden, "RESERVED_GROUP")
		}
	})

	t.Run("5 vínculo acima do próprio acesso é recusado", func(t *testing.T) {
		ownerGroupID := h.groupIDByCode("owner")
		rec := h.doAs(h.manager, http.MethodPut,
			"/v1/identity/users/"+h.manager.String()+"/groups/"+ownerGroupID,
			map[string]any{}, "k-17")
		expectCode(t, rec, http.StatusForbidden, "PERMISSION_ESCALATION")

		// Vínculo no mesmo nível (access_manager) é permitido.
		managerGroupID := h.groupIDByCode("access_manager")
		ok := h.doAs(h.manager, http.MethodPut,
			"/v1/identity/users/"+h.manager.String()+"/groups/"+managerGroupID,
			map[string]any{}, "k-18")
		expectCode(t, ok, http.StatusOK, "")
	})

	t.Run("6 record_scope own é recusado (fail-closed)", func(t *testing.T) {		version := h.groupVersion(recepcaoID)
		rec := h.doAs(h.user, http.MethodPut, "/v1/identity/groups/"+recepcaoID+"/permissions", map[string]any{
			"version": version,
			"permissions": []map[string]any{
				{"moduleCode": "party", "action": "read", "recordScope": "own"},
			},
		}, "k-19")
		expectCode(t, rec, http.StatusBadRequest, "VALIDATION_ERROR")
	})

	t.Run("7 repositório também protege grupo-semente", func(t *testing.T) {
		ownerGroupID := h.groupIDByCode("owner")
		parsed := uuid.MustParse(ownerGroupID)
		ctx := db.WithTenant(context.Background(), h.tenant)
		if _, err := h.fixture.repo.RenameAccessGroup(ctx, parsed, "Owner Renomeado", 1); !errors.Is(err, identity.ErrGroupProtected) {
			t.Fatalf("repositório deveria recusar renomear grupo-semente, veio %v", err)
		}
		if _, err := h.fixture.repo.ReplaceGroupPermissions(ctx, parsed, nil, 1); !errors.Is(err, identity.ErrGroupProtected) {
			t.Fatalf("repositório deveria recusar alterar matriz de grupo-semente, veio %v", err)
		}
		if _, err := h.fixture.repo.CreateAccessGroup(ctx, "admin", "Admin Pirata"); !errors.Is(err, identity.ErrReservedGroupCode) {
			t.Fatalf("repositório deveria recusar código reservado, veio %v", err)
		}
	})
}

// TestRBAC01BLoginHTTPNoPermissionELoginPorEmpresa cobre os bloqueadores 2 e 4
// no nível HTTP real: mensagem exata, 403 sem token e permissão avaliada na
// empresa selecionada (não apenas no tenant).
func TestRBAC01BLoginHTTPNoPermissionELoginPorEmpresa(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "rbac01b-login-http-"+uuid.NewString())
	const password = "Senha-Forte-Rework-146!"
	f.activate(t, owner, password)

	mux := http.NewServeMux()
	for _, route := range identity.PublicLoginRoutes(f.service, nil) {
		mux.Handle(route.Pattern, route.Handler)
	}
	post := func(path string, payload map[string]any, idempotencyKey string) *httptest.ResponseRecorder {
		t.Helper()
		encoded, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(encoded))
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.200:1234"
		if idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	t.Run("login sem permissão devolve 403 e a mensagem exata", func(t *testing.T) {
		if _, err := f.adminPool.Exec(context.Background(),
			`DELETE FROM identity.user_group WHERE tenant_id = $1 AND user_id = $2`,
			owner.TenantID, owner.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		rec := post("/v1/auth/login", map[string]any{
			"email": "owner.dev@amparius.invalid", "password": password, "companyId": owner.CompanyID.String(),
		}, "")
		expectCode(t, rec, http.StatusForbidden, "NO_PERMISSION")
		body := decodeAdminBody(t, rec)
		if body["message"] != "Usuário sem permissão de acesso." {
			t.Fatalf("mensagem = %q", body["message"])
		}
		if _, hasToken := body["accessToken"]; hasToken {
			t.Fatal("resposta de erro não pode trazer accessToken")
		}
		if _, hasRefresh := body["refreshToken"]; hasRefresh {
			t.Fatal("resposta de erro não pode trazer refreshToken")
		}
	})

	var companyB uuid.UUID
	t.Run("permissão só na empresa B não entra na empresa A", func(t *testing.T) {
		// Repõe o grupo owner e cria a segunda empresa; o vínculo passa a valer
		// somente na empresa B.
		if _, err := f.adminPool.Exec(context.Background(),`
			INSERT INTO identity.user_group (tenant_id, user_id, group_id)
			SELECT $1, $2, g.id FROM identity.access_group AS g
			 WHERE g.tenant_id = $1 AND g.code = 'owner'`,
			owner.TenantID, owner.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		companyB = f.addCompany(t, owner.TenantID, owner.OwnerUserID, "cnpj-rework-b-"+uuid.NewString())
		if _, err := f.adminPool.Exec(context.Background(),`
			UPDATE identity.user_group SET company_id = $3
			 WHERE tenant_id = $1 AND user_id = $2`,
			owner.TenantID, owner.OwnerUserID, companyB); err != nil {
			t.Fatal(err)
		}

		denied := post("/v1/auth/login", map[string]any{
			"email": "owner.dev@amparius.invalid", "password": password, "companyId": owner.CompanyID.String(),
		}, "")
		expectCode(t, denied, http.StatusForbidden, "NO_PERMISSION")

		allowed := post("/v1/auth/login", map[string]any{
			"email": "owner.dev@amparius.invalid", "password": password, "companyId": companyB.String(),
		}, "")
		expectCode(t, allowed, http.StatusOK, "")
		if token, _ := decodeAdminBody(t, allowed)["accessToken"].(string); token == "" {
			t.Fatal("login na empresa B deveria emitir accessToken")
		}
	})

	t.Run("refresh sem permissão devolve 403 e não rotaciona", func(t *testing.T) {
		// Sessão válida na empresa B, depois a permissão é removida.
		session := post("/v1/auth/login", map[string]any{
			"email": "owner.dev@amparius.invalid", "password": password,
			"companyId": companyB.String(),
		}, "")
		expectCode(t, session, http.StatusOK, "")
		refreshToken, _ := decodeAdminBody(t, session)["refreshToken"].(string)
		if refreshToken == "" {
			t.Fatal("login deveria emitir refreshToken")
		}

		if _, err := f.adminPool.Exec(context.Background(),
			`DELETE FROM identity.user_group WHERE tenant_id = $1 AND user_id = $2`,
			owner.TenantID, owner.OwnerUserID); err != nil {
			t.Fatal(err)
		}

		rec := post("/v1/auth/refresh", map[string]any{"refreshToken": refreshToken}, "k-refresh-1")
		expectCode(t, rec, http.StatusForbidden, "NO_PERMISSION")
		if message, _ := decodeAdminBody(t, rec)["message"].(string); message != "Usuário sem permissão de acesso." {
			t.Fatalf("mensagem do refresh = %q", message)
		}

		var revokedReason *string
		if err := f.adminPool.QueryRow(context.Background(), `
			SELECT revoked_reason FROM identity.refresh_token
			 WHERE tenant_id = $1 AND user_id = $2 AND revoked_at IS NOT NULL
			 ORDER BY revoked_at DESC LIMIT 1`,
			owner.TenantID, owner.OwnerUserID).Scan(&revokedReason); err != nil {
			t.Fatalf("família não foi revogada: %v", err)
		}
		if revokedReason == nil || *revokedReason != "no_permission" {
			t.Fatalf("motivo da revogação = %v, esperava no_permission", revokedReason)
		}
	})

}
