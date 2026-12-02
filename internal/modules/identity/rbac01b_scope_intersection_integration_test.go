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

// TestRBAC01BEffectiveScopeIntersection é o rework da #146: a permissão
// efetiva é a INTERSEÇÃO vínculo×permissão. Um access_manager vinculado
// somente à empresa A, num grupo cuja matriz é global, NÃO pode aparecer como
// concessão global — era assim que ele conseguia conceder companyId nulo e
// abrir a empresa B.
//
// Cobre: (1) PUT de permissão global e vínculo global recusados com 403
// PERMISSION_ESCALATION e sem alteração; (2) concessão/atribuição restrita à
// empresa A continua 200; (3) empresa B negada; (4) o próprio administrador
// não ganha grupo/permissão global.
//
// Comando reproduzível (Postgres descartável, amparius_app NOSUPERUSER/
// NOBYPASSRLS):
//
//	go test ./internal/modules/identity/... -run TestRBAC01BEffectiveScopeIntersection -v -count=1
func TestRBAC01BEffectiveScopeIntersection(t *testing.T) {
	f := newLoginFixture(t)
	assertNoBypassRLS(t, f.database)

	owner := f.onboard(t, "rbac01b-escopo-"+uuid.NewString())
	ctx := context.Background()
	admin := f.adminPool

	companyA := owner.CompanyID
	companyB := f.addCompany(t, owner.TenantID, owner.OwnerUserID,
		"cnpj-rbac01b-b-"+uuid.NewString())

	// access_manager vinculado SOMENTE à empresa A. A matriz semeada do
	// grupo concede as permissões de administração globalmente (company_id
	// nulo) — exatamente o cenário que a projeção antiga mostrava como global.
	managerID := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.app_user (id, tenant_id, email, name, status)
		VALUES ($1, $2, $3, 'Gestor de Acessos Escopo', 'active')`,
		managerID, owner.TenantID, "escopo-"+managerID.String()+"@rbac01b.invalid"); err != nil {
		t.Fatal(err)
	}
	var managerGroupID uuid.UUID
	if err := admin.QueryRow(ctx, `
		SELECT id FROM identity.access_group
		 WHERE tenant_id = $1 AND code = 'access_manager'`, owner.TenantID).
		Scan(&managerGroupID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id)
		VALUES ($1, $2, $3, $4)`,
		owner.TenantID, managerID, managerGroupID, companyA); err != nil {
		t.Fatal(err)
	}

	ctxA := db.WithCompany(db.WithTenant(ctx, owner.TenantID), companyA)

	// 1. A projeção não pode devolver concessão global: tudo vale em A.
	grants, err := f.repo.ListEffectivePermissions(ctxA, owner.TenantID, managerID, companyA)
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) == 0 {
		t.Fatal("access_manager deveria ter permissões efetivas")
	}
	for _, grant := range grants {
		if grant.CompanyID == nil {
			t.Fatalf("permissão %s:%s apareceu como global; o vínculo é só da empresa A",
				grant.ModuleCode, grant.Action)
		}
		if *grant.CompanyID != companyA {
			t.Fatalf("permissão %s:%s projetada na empresa %s; esperava A=%s",
				grant.ModuleCode, grant.Action, *grant.CompanyID, companyA)
		}
	}

	actor, err := f.repo.ActorGrantSet(ctxA, managerID)
	if err != nil {
		t.Fatal(err)
	}
	if !actor.Allows("identity.group_permission", "write", &companyA) {
		t.Fatal("administrador deveria poder conceder na empresa A")
	}
	if actor.Allows("identity.group_permission", "write", nil) {
		t.Fatal("administrador com vínculo só em A não pode cobrir concessão global")
	}
	if actor.Allows("identity.group_permission", "write", &companyB) {
		t.Fatal("administrador com vínculo só em A não pode cobrir a empresa B")
	}

	// Direção inversa da interseção: permissão restrita a A com vínculo global
	// também vale apenas em A (nunca vira global).
	globalLinkUserID := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.app_user (id, tenant_id, email, name, status)
		VALUES ($1, $2, $3, 'Usuário Vínculo Global', 'active')`,
		globalLinkUserID, owner.TenantID,
		"vinculo-global-"+globalLinkUserID.String()+"@rbac01b.invalid"); err != nil {
		t.Fatal(err)
	}
	companyOnlyGroupID := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.access_group (id, tenant_id, code, name)
		VALUES ($1, $2, 'escopo_empresa_a', 'Escopo empresa A')`,
		companyOnlyGroupID, owner.TenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.group_permission
			(tenant_id, group_id, module_code, action, company_id, record_scope)
		VALUES ($1, $2, 'finance', 'read', $3, 'all')`,
		owner.TenantID, companyOnlyGroupID, companyA); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.user_group (tenant_id, user_id, group_id)
		VALUES ($1, $2, $3)`,
		owner.TenantID, globalLinkUserID, companyOnlyGroupID); err != nil {
		t.Fatal(err)
	}
	globalLinkGrants, err := f.repo.ListEffectivePermissions(ctxA, owner.TenantID, globalLinkUserID, companyA)
	if err != nil {
		t.Fatal(err)
	}
	if len(globalLinkGrants) != 1 || globalLinkGrants[0].CompanyID == nil ||
		*globalLinkGrants[0].CompanyID != companyA {
		t.Fatalf("permissão da empresa A com vínculo global deveria valer só em A, veio %+v", globalLinkGrants)
	}
	globalLinkActor, err := f.repo.ActorGrantSet(ctxA, globalLinkUserID)
	if err != nil {
		t.Fatal(err)
	}
	if globalLinkActor.Allows("finance", "read", nil) {
		t.Fatal("vínculo global não pode transformar permissão da empresa A em concessão global")
	}

	mux := http.NewServeMux()
	for _, route := range identity.RBACAdminRoutes(f.repo) {
		mux.Handle(route.Pattern, route.Handler)
	}
	doAs := func(userID, companyID uuid.UUID, method, path string, body any, key string) *httptest.ResponseRecorder {
		t.Helper()
		var payload []byte
		if body != nil {
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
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
		reqCtx := db.WithCompany(db.WithTenant(req.Context(), owner.TenantID), companyID)
		reqCtx = platformauth.WithPrincipal(reqCtx, platformauth.Principal{
			Subject: userID.String(), UserID: userID, TenantID: owner.TenantID,
			CompanyID: companyID, MFAAuthenticated: true,
		})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req.WithContext(reqCtx))
		return rec
	}
	expectEscalation := func(rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, esperava 403: %s", rec.Code, rec.Body.String())
		}
		if code, _ := decodeAdminBody(t, rec)["code"].(string); code != "PERMISSION_ESCALATION" {
			t.Fatalf("code = %q, esperava PERMISSION_ESCALATION", code)
		}
	}

	// Grupo-alvo (não-sistema) com matriz global, pronta para ser substituída.
	target, err := f.repo.CreateAccessGroup(ctxA, "escopo_alvo", "Grupo Escopo Alvo")
	if err != nil {
		t.Fatal(err)
	}
	for _, permission := range [][2]string{{"identity.group", "read"}, {"finance", "read"}} {
		if _, err := admin.Exec(ctx, `
			INSERT INTO identity.group_permission
				(tenant_id, group_id, module_code, action, record_scope)
			VALUES ($1, $2, $3, $4, 'all')`,
			owner.TenantID, target.ID, permission[0], permission[1]); err != nil {
			t.Fatal(err)
		}
	}
	permissionsPath := "/v1/identity/groups/" + target.ID.String() + "/permissions"

	t.Run("1 permissão global é recusada e não altera a matriz", func(t *testing.T) {
		rec := doAs(managerID, companyA, http.MethodPut, permissionsPath, map[string]any{
			"version": 1,
			"permissions": []map[string]any{
				{"moduleCode": "identity.group", "action": "read", "recordScope": "all"},
			},
		}, "escopo-global")
		expectEscalation(rec)

		// finance nunca pertence ao access_manager: recusa em qualquer empresa.
		rec = doAs(managerID, companyA, http.MethodPut, permissionsPath, map[string]any{
			"version": 1,
			"permissions": []map[string]any{
				{"moduleCode": "finance", "action": "read", "companyId": companyA.String(), "recordScope": "all"},
			},
		}, "escopo-finance")
		expectEscalation(rec)

		after, err := f.repo.GetAccessGroup(ctxA, target.ID)
		if err != nil {
			t.Fatal(err)
		}
		if after.Version != 1 {
			t.Fatalf("versão do grupo mudou após recusa: %d", after.Version)
		}
		permissions, err := f.repo.ListGroupPermissions(ctxA, target.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(permissions) != 2 {
			t.Fatalf("matriz alterada após recusa: %d permissões", len(permissions))
		}
	})

	t.Run("2 concessão restrita à empresa A continua permitida", func(t *testing.T) {
		rec := doAs(managerID, companyA, http.MethodPut, permissionsPath, map[string]any{
			"version": 1,
			"permissions": []map[string]any{
				{"moduleCode": "identity.group", "action": "read", "companyId": companyA.String(), "recordScope": "all"},
			},
		}, "escopo-a")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, esperava 200: %s", rec.Code, rec.Body.String())
		}
		group := decodeAdminBody(t, rec)["group"].(map[string]any)
		if version := int(group["version"].(float64)); version != 2 {
			t.Fatalf("versão = %d, esperava 2", version)
		}
		permissions, err := f.repo.ListGroupPermissions(ctxA, target.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(permissions) != 1 || permissions[0].CompanyID == nil ||
			*permissions[0].CompanyID != companyA {
			t.Fatalf("concessão não ficou restrita à empresa A: %+v", permissions)
		}
	})

	t.Run("3 empresa B permanece negada e matriz não muda", func(t *testing.T) {
		rec := doAs(managerID, companyA, http.MethodPut, permissionsPath, map[string]any{
			"version": 2,
			"permissions": []map[string]any{
				{"moduleCode": "identity.group", "action": "read", "recordScope": "all"},
			},
		}, "escopo-global-2")
		expectEscalation(rec)

		rec = doAs(managerID, companyA, http.MethodPut, permissionsPath, map[string]any{
			"version": 2,
			"permissions": []map[string]any{
				{"moduleCode": "identity.group", "action": "read", "companyId": companyB.String(), "recordScope": "all"},
			},
		}, "escopo-b")
		expectEscalation(rec)

		permissions, err := f.repo.ListGroupPermissions(ctxA, target.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(permissions) != 1 || permissions[0].CompanyID == nil ||
			*permissions[0].CompanyID != companyA {
			t.Fatalf("recusa alterou a matriz: %+v", permissions)
		}
	})

	// Grupo com matriz global para o teste de vínculo: conceder globalmente
	// abriria todas as empresas, então só A pode ser aceita.
	assignGroup, err := f.repo.CreateAccessGroup(ctxA, "escopo_vinculo", "Grupo Escopo Vínculo")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.group_permission
			(tenant_id, group_id, module_code, action, record_scope)
		VALUES ($1, $2, 'identity.group', 'read', 'all')`,
		owner.TenantID, assignGroup.ID); err != nil {
		t.Fatal(err)
	}
	memberID := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.app_user (id, tenant_id, email, name, status)
		VALUES ($1, $2, $3, 'Membro Escopo', 'active')`,
		memberID, owner.TenantID, "membro-"+memberID.String()+"@rbac01b.invalid"); err != nil {
		t.Fatal(err)
	}
	memberLinkPath := "/v1/identity/users/" + memberID.String() + "/groups/" + assignGroup.ID.String()

	t.Run("4 vínculo global é recusado; vínculo em A é aceito; B negada", func(t *testing.T) {
		rec := doAs(managerID, companyA, http.MethodPut, memberLinkPath, nil, "vinculo-global")
		expectEscalation(rec)
		links, err := f.repo.ListUserGroups(ctxA, memberID)
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 0 {
			t.Fatalf("vínculo global recusado não pode criar vínculo: %+v", links)
		}

		rec = doAs(managerID, companyA, http.MethodPut, memberLinkPath,
			map[string]any{"companyId": companyA.String()}, "vinculo-a")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, esperava 200: %s", rec.Code, rec.Body.String())
		}
		links, err = f.repo.ListUserGroups(ctxA, memberID)
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 1 || links[0].CompanyID == nil || *links[0].CompanyID != companyA {
			t.Fatalf("vínculo em A não foi gravado: %+v", links)
		}

		rec = doAs(managerID, companyA, http.MethodPut, memberLinkPath,
			map[string]any{"companyId": companyB.String()}, "vinculo-b")
		expectEscalation(rec)
		links, err = f.repo.ListUserGroups(ctxA, memberID)
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 1 || links[0].CompanyID == nil || *links[0].CompanyID != companyA {
			t.Fatalf("recusa alterou o vínculo: %+v", links)
		}
	})

	t.Run("5 o próprio administrador não amplia seus vínculos", func(t *testing.T) {
		managerLinkPath := "/v1/identity/users/" + managerID.String() + "/groups/" + managerGroupID.String()
		rec := doAs(managerID, companyA, http.MethodPut, managerLinkPath, nil, "auto-global")
		expectEscalation(rec)
		rec = doAs(managerID, companyA, http.MethodPut, managerLinkPath,
			map[string]any{"companyId": companyB.String()}, "auto-b")
		expectEscalation(rec)

		links, err := f.repo.ListUserGroups(ctxA, managerID)
		if err != nil {
			t.Fatal(err)
		}
		if len(links) != 1 || links[0].GroupID != managerGroupID ||
			links[0].CompanyID == nil || *links[0].CompanyID != companyA {
			t.Fatalf("vínculo do administrador foi ampliado: %+v", links)
		}

		after, err := f.repo.ActorGrantSet(ctxA, managerID)
		if err != nil {
			t.Fatal(err)
		}
		if after.Allows("identity.group_permission", "write", nil) ||
			after.Allows("identity.group_permission", "write", &companyB) {
			t.Fatal("administrador passou a cobrir escopo global/empresa B após as tentativas")
		}
		if !after.Allows("identity.group_permission", "write", &companyA) {
			t.Fatal("administrador perdeu a cobertura legítima da empresa A")
		}
	})
}
