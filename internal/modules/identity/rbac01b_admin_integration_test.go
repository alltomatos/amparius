package identity_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// adminHarness monta as rotas reais de administração de acesso sobre o
// repositório de produção e injeta o principal já autenticado (o gate de
// permissão é coberto em TestRBAC01BPermissaoEfetivaDoAccessManager e nos
// testes de middleware).
type adminHarness struct {
	t       *testing.T
	fixture *loginFixture
	mux     *http.ServeMux
	tenant  uuid.UUID
	company uuid.UUID
	user    uuid.UUID
}

func newAdminHarness(t *testing.T) *adminHarness {
	t.Helper()
	f := newLoginFixture(t)
	owner := f.onboard(t, "rbac01b-admin-"+uuid.NewString())
	h := &adminHarness{t: t, fixture: f, tenant: owner.TenantID, company: owner.CompanyID, user: owner.OwnerUserID}
	mux := http.NewServeMux()
	for _, route := range identity.RBACAdminRoutes(f.repo) {
		mux.Handle(route.Pattern, route.Handler)
	}
	h.mux = mux
	return h
}

func (h *adminHarness) do(method, path string, body any, idempotencyKey string) *httptest.ResponseRecorder {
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
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	ctx := db.WithTenant(req.Context(), h.tenant)
	ctx = db.WithCompany(ctx, h.company)
	ctx = platformauth.WithPrincipal(ctx, platformauth.Principal{
		Subject: h.user.String(), UserID: h.user, TenantID: h.tenant, CompanyID: h.company,
		MFAAuthenticated: true,
	})
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req.WithContext(ctx))
	return rec
}

func decodeAdminBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("corpo não é JSON (%d): %v %s", rec.Code, err, rec.Body.String())
	}
	return body
}

// TestRBAC01BAdminHTTP cobre a fatia de administração (#146): contrato HTTP,
// Idempotency-Key obrigatória, conflito de versão e isolamento entre tenants.
func TestRBAC01BAdminHTTP(t *testing.T) {
	h := newAdminHarness(t)

	t.Run("POST sem Idempotency-Key é recusado", func(t *testing.T) {
		rec := h.do(http.MethodPost, "/v1/identity/groups",
			map[string]any{"code": "recepcao", "name": "Recepção"}, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, esperava 400", rec.Code)
		}
	})

	t.Run("campo desconhecido é recusado", func(t *testing.T) {
		rec := h.do(http.MethodPost, "/v1/identity/groups",
			map[string]any{"code": "recepcao", "name": "Recepção", "tenantId": uuid.NewString()}, "k-1")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, esperava 400 (tenant nunca vem do corpo)", rec.Code)
		}
	})

	var groupID string
	t.Run("cria grupo e é idempotente por code", func(t *testing.T) {
		rec := h.do(http.MethodPost, "/v1/identity/groups",
			map[string]any{"code": "recepcao", "name": "Recepção"}, "k-2")
		if rec.Code != http.StatusCreated {
			t.Fatalf("status = %d, esperava 201: %s", rec.Code, rec.Body.String())
		}
		groupID, _ = decodeAdminBody(t, rec)["id"].(string)
		if groupID == "" {
			t.Fatal("resposta sem id")
		}
		replay := h.do(http.MethodPost, "/v1/identity/groups",
			map[string]any{"code": "recepcao", "name": "Recepção"}, "k-2")
		if replay.Code != http.StatusCreated {
			t.Fatalf("replay status = %d, esperava 201", replay.Code)
		}
		if id, _ := decodeAdminBody(t, replay)["id"].(string); id != groupID {
			t.Fatalf("replay criou outro grupo: %s != %s", id, groupID)
		}
	})

	t.Run("define matriz de permissões e detecta versão vencida", func(t *testing.T) {
		rec := h.do(http.MethodGet, "/v1/identity/groups/"+groupID, nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		version := int(decodeAdminBody(t, rec)["version"].(float64))

		body := map[string]any{
			"version": version,
			"permissions": []map[string]any{
				{"moduleCode": "party", "action": "read", "recordScope": "all"},
				{"moduleCode": "funeral", "action": "write", "companyId": h.company.String()},
			},
		}
		rec = h.do(http.MethodPut, "/v1/identity/groups/"+groupID+"/permissions", body, "k-3")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, esperava 200: %s", rec.Code, rec.Body.String())
		}
		items, _ := decodeAdminBody(t, rec)["items"].([]any)
		if len(items) != 2 {
			t.Fatalf("esperava 2 permissões, veio %d", len(items))
		}

		// Mesma versão de novo: conflito, nada é sobrescrito em silêncio.
		stale := h.do(http.MethodPut, "/v1/identity/groups/"+groupID+"/permissions", body, "k-4")
		if stale.Code != http.StatusConflict {
			t.Fatalf("status = %d, esperava 409: %s", stale.Code, stale.Body.String())
		}
	})

	t.Run("vínculo usuário-grupo e versão de permissão", func(t *testing.T) {
		before := h.permissionVersion(t)
		rec := h.do(http.MethodPut, "/v1/identity/users/"+h.user.String()+"/groups/"+groupID,
			map[string]any{}, "k-5")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, esperava 200: %s", rec.Code, rec.Body.String())
		}
		items, _ := decodeAdminBody(t, rec)["items"].([]any)
		// O owner já tem o grupo owner semeado no onboarding; o novo vínculo
		// soma (grupos só acrescentam acesso).
		if len(items) != 2 {
			t.Fatalf("esperava 2 vínculos (owner + recepcao), veio %d", len(items))
		}
		if after := h.permissionVersion(t); after <= before {
			t.Fatalf("permission_version não incrementou: antes=%d depois=%d", before, after)
		}
		// Idempotente: repetir o vínculo não duplica nem falha.
		replay := h.do(http.MethodPut, "/v1/identity/users/"+h.user.String()+"/groups/"+groupID,
			map[string]any{}, "k-5")
		if replay.Code != http.StatusOK {
			t.Fatalf("replay status = %d: %s", replay.Code, replay.Body.String())
		}
		remove := h.do(http.MethodDelete, "/v1/identity/users/"+h.user.String()+"/groups/"+groupID, nil, "k-6")
		if remove.Code != http.StatusOK {
			t.Fatalf("status = %d, esperava 200: %s", remove.Code, remove.Body.String())
		}
		if items, _ := decodeAdminBody(t, remove)["items"].([]any); len(items) != 1 {
			t.Fatalf("vínculo deveria ter sido removido, restaram %d", len(items))
		}
	})

	t.Run("grupo de outro tenant não é visível", func(t *testing.T) {
		// Cria outro tenant no mesmo banco e tenta ler o grupo do primeiro com
		// o contexto do segundo: RLS não pode devolver a linha.
		other := h.fixture.onboard(t, "rbac01b-admin-outro-"+uuid.NewString())
		req := httptest.NewRequest(http.MethodGet, "/v1/identity/groups/"+groupID, nil)
		ctx := db.WithTenant(req.Context(), other.TenantID)
		ctx = db.WithCompany(ctx, other.CompanyID)
		ctx = platformauth.WithPrincipal(ctx, platformauth.Principal{
			Subject: other.OwnerUserID.String(), UserID: other.OwnerUserID,
			TenantID: other.TenantID, CompanyID: other.CompanyID, MFAAuthenticated: true,
		})
		rec := httptest.NewRecorder()
		h.mux.ServeHTTP(rec, req.WithContext(ctx))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, esperava 404 (isolamento por tenant)", rec.Code)
		}
	})

	t.Run("usuário de outro tenant não é visível", func(t *testing.T) {
		other := h.fixture.onboard(t, "rbac01b-admin-usuario-"+uuid.NewString())
		req := httptest.NewRequest(http.MethodGet, "/v1/identity/users/"+other.OwnerUserID.String()+"/groups", nil)
		ctx := db.WithTenant(req.Context(), h.tenant)
		ctx = db.WithCompany(ctx, h.company)
		ctx = platformauth.WithPrincipal(ctx, platformauth.Principal{
			Subject: h.user.String(), UserID: h.user, TenantID: h.tenant, CompanyID: h.company,
			MFAAuthenticated: true,
		})
		rec := httptest.NewRecorder()
		h.mux.ServeHTTP(rec, req.WithContext(ctx))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, esperava 404", rec.Code)
		}
	})
}

func (h *adminHarness) permissionVersion(t *testing.T) int {
	t.Helper()
	var version int
	if err := h.fixture.adminPool.QueryRow(context.Background(),
		`SELECT permission_version FROM identity.app_user WHERE tenant_id = $1 AND id = $2`,
		h.tenant, h.user).Scan(&version); err != nil {
		t.Fatal(err)
	}
	return version
}

// TestRBAC01BPermissaoEfetivaDoAccessManager cobre o critério (6) da ADR 0056:
// o gestor de acessos administra grupos/usuários e NÃO lê financeiro.
func TestRBAC01BPermissaoEfetivaDoAccessManager(t *testing.T) {
	f := newLoginFixture(t)
	owner := f.onboard(t, "rbac01b-access-manager-"+uuid.NewString())

	ctx := context.Background()
	accessManagerID := uuid.Must(uuid.NewV7())
	if _, err := f.adminPool.Exec(ctx,
		`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
		 VALUES ($1, $2, $3, 'Gestor de Acessos RBAC-01B', 'active')`,
		accessManagerID, owner.TenantID,
		"access-manager-"+accessManagerID.String()+"@rbac01b.invalid"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.adminPool.Exec(ctx, `
		INSERT INTO identity.user_group (tenant_id, user_id, group_id)
		SELECT $1, $2, g.id FROM identity.access_group AS g
		 WHERE g.tenant_id = $1 AND g.code = 'access_manager'`,
		owner.TenantID, accessManagerID); err != nil {
		t.Fatal(err)
	}

	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)
	allowed := func(module, action string) bool {
		t.Helper()
		eff, err := f.repo.ResolveEffectivePermission(ctxTenant, owner.TenantID, accessManagerID, owner.CompanyID, module, action)
		if err != nil {
			t.Fatalf("resolver %s:%s: %v", module, action, err)
		}
		return eff.Allowed
	}

	for _, permission := range [][2]string{
		{"identity.group", "write"},
		{"identity.user", "write"},
		{"identity.user_group", "write"},
		{"identity.group_permission", "write"},
	} {
		if !allowed(permission[0], permission[1]) {
			t.Fatalf("access_manager deveria ter %s:%s", permission[0], permission[1])
		}
	}
	for _, permission := range [][2]string{
		{"finance", "read"},
		{"finance", "write"},
		{"finance", "post"},
		{"funeral", "write"},
		{"catalog", "write"},
	} {
		if allowed(permission[0], permission[1]) {
			t.Fatalf("access_manager NÃO pode ter %s:%s (backdoor financeiro)", permission[0], permission[1])
		}
	}

	// Owner continua com o financeiro e ganhou a administração de acesso
	// (migration 0050), sem depender do grupo novo.
	for _, permission := range [][2]string{
		{"finance", "read"}, {"finance", "write"}, {"identity.group_permission", "write"},
	} {
		eff, err := f.repo.ResolveEffectivePermission(ctxTenant, owner.TenantID, owner.OwnerUserID, owner.CompanyID, permission[0], permission[1])
		if err != nil || !eff.Allowed {
			t.Fatalf("owner deveria ter %s:%s, err=%v", permission[0], permission[1], err)
		}
	}
}
