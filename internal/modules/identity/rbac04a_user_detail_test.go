package identity_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// TestRBAC04AGetUserDetail cobre a rota nova GET /v1/identity/users/{id}
// (cartões Trello H9LmIIHA e KicFpqpU, hoje 404 sempre): sucesso devolvendo
// o mesmo formato da listagem (incluindo a version real), id inexistente e
// id de outro tenant — os dois últimos indistinguíveis em 404 USER_NOT_FOUND,
// porque a consulta já filtra por tenant_id da sessão (RLS) e não deve
// vazar existência de usuário de outro tenant.
func TestRBAC04AGetUserDetail(t *testing.T) {
	h := newLifecycleHarness(t)
	other := newLifecycleHarness(t)

	t.Run("sucesso", func(t *testing.T) {
		rec := h.do(http.MethodGet, "/v1/identity/users/"+h.owner.String(), nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, esperava 200: %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["id"] != h.owner.String() {
			t.Fatalf("id = %v, esperava %s", body["id"], h.owner)
		}
		version, ok := body["version"].(float64)
		if !ok || version < 1 {
			t.Fatalf("version deveria ser >= 1, obtido %v", body["version"])
		}
		if _, ok := body["groups"].([]any); !ok {
			t.Fatalf("groups ausente ou não é lista: %v", body["groups"])
		}
	})

	t.Run("id inexistente é 404 USER_NOT_FOUND", func(t *testing.T) {
		rec := h.do(http.MethodGet, "/v1/identity/users/"+uuid.NewString(), nil, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, esperava 404: %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["code"] != "USER_NOT_FOUND" {
			t.Fatalf("code = %v, esperava USER_NOT_FOUND", body["code"])
		}
	})

	t.Run("id de outro tenant é 404 USER_NOT_FOUND (sem vazar existência)", func(t *testing.T) {
		rec := h.do(http.MethodGet, "/v1/identity/users/"+other.owner.String(), nil, "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, esperava 404: %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["code"] != "USER_NOT_FOUND" {
			t.Fatalf("code = %v, esperava USER_NOT_FOUND", body["code"])
		}
	})

	// Parecer do Analista (docs/qa/identity-user-detail-1598634-parecer.md):
	// usuário sem nenhum vínculo de grupo/empresa precisa devolver
	// groups: [] (array vazio), nunca null — um cliente que faz
	// JSON.parse e itera direto quebraria com null.
	t.Run("usuário sem vínculo de grupo devolve groups: [] (não null)", func(t *testing.T) {
		email := "sem-grupo-" + uuid.NewString() + "@rbac04a.invalid"
		createRec := h.do(http.MethodPost, "/v1/identity/users",
			map[string]any{"email": email, "name": "Sem Grupo"}, "create-sem-grupo-"+uuid.NewString())
		if createRec.Code != http.StatusCreated {
			t.Fatalf("criar usuário sem grupo: status = %d body=%s", createRec.Code, createRec.Body.String())
		}
		created := decodeLifecycleBody(t, createRec)
		userID := created["id"].(string)

		rec := h.do(http.MethodGet, "/v1/identity/users/"+userID, nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, esperava 200: %s", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"groups":[]`) {
			t.Fatalf("corpo deveria conter groups:[] literal (array vazio, não null): %s", rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		groups, ok := body["groups"].([]any)
		if !ok {
			t.Fatalf("groups ausente ou não é lista: %v", body["groups"])
		}
		if len(groups) != 0 {
			t.Fatalf("groups deveria ser vazio, obtido %v", groups)
		}
	})
}

// TestRBAC04AGetUserDetailAuthorization roda a rota sob o middleware real de
// autenticação/autorização (auth.Require, igual à produção em server.go) para
// provar 401 sem sessão e 403 sem a permissão identity.user:read — a
// lifecycleHarness não aplica esse middleware, só a lógica de domínio.
func TestRBAC04AGetUserDetailAuthorization(t *testing.T) {
	f := newLoginFixture(t)

	keys, err := platformauth.NewEnvKeyProvider(testSigningSeed(t), "kid-test", "", "")
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := platformauth.NewTenantIssuer(keys, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	loginService := identity.NewLoginService(f.repo, issuer)

	owner := f.onboard(t, "rbac04a-"+uuid.NewString())
	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)
	ownerBootstrap, _, err := f.repo.IssueCredentialToken(ctxTenant, owner.OwnerUserID, "bootstrap", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loginService.CompleteBootstrap(ctxTenant, ownerBootstrap, "Senha-Forte-RBAC-04A-Owner-9!", owner.CompanyID); err != nil {
		t.Fatalf("bootstrap do owner: %v", err)
	}

	policy, err := platformauth.DefaultRolePolicy()
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := platformauth.NewService(issuer, nil, f.repo, f.repo, policy, slog.Default(), platformauth.MFAPolicyDisabled)
	if err != nil {
		t.Fatal(err)
	}
	authenticator.SetPermissionVersionChecker(f.repo)

	mux := http.NewServeMux()
	for _, route := range identity.RBACAdminRoutes(f.repo) {
		mux.Handle(route.Pattern, platformauth.Require(authenticator, route.Permission, slog.Default())(route.Handler))
	}

	get := func(bearer string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/v1/identity/users/"+owner.OwnerUserID.String(), nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	t.Run("sem sessão é 401", func(t *testing.T) {
		rec := get("")
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, esperava 401: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("sem permissão identity.user:read é 403 PERMISSION_DENIED", func(t *testing.T) {
		limitedGroup, err := f.repo.CreateAccessGroupIdempotent(ctxTenant, "create-grupo-limitado-"+uuid.NewString(),
			"limitado_rbac04a_"+uuid.NewString()[:8], "Limitado RBAC04A")
		if err != nil {
			t.Fatalf("criar grupo limitado: %v", err)
		}
		if _, err := f.repo.ReplaceGroupPermissions(ctxTenant, limitedGroup.ID, []identity.GroupPermissionInput{
			{ModuleCode: "party", Action: "read", RecordScope: "all"},
		}, limitedGroup.Version); err != nil {
			t.Fatalf("conceder party:read ao grupo limitado: %v", err)
		}

		ctxTenantCompany := db.WithCompany(ctxTenant, owner.CompanyID)
		ownerGrants, err := f.repo.ActorGrantSet(ctxTenantCompany, owner.OwnerUserID)
		if err != nil {
			t.Fatalf("grants do owner: %v", err)
		}
		limitedGroupEmail := "limitado-" + uuid.NewString() + "@rbac04a.invalid"
		createResult, err := f.repo.CreateAccessUserIdempotent(ctxTenantCompany, "create-limitado-"+uuid.NewString(),
			limitedGroupEmail, "Usuário Limitado",
			[]identity.AccessUserGroupInput{{GroupID: limitedGroup.ID, CompanyID: &owner.CompanyID}},
			ownerGrants, owner.OwnerUserID, "", nil)
		if err != nil {
			t.Fatalf("criar usuário limitado: %v", err)
		}
		if _, err := loginService.CompleteBootstrap(ctxTenant, createResult.BootstrapToken,
			"Senha-Forte-RBAC-04A-Limitado-9!", owner.CompanyID); err != nil {
			t.Fatalf("bootstrap do usuário limitado: %v", err)
		}
		session, err := loginService.Login(ctxTenant, limitedGroupEmail, "Senha-Forte-RBAC-04A-Limitado-9!", owner.CompanyID, "127.0.0.1")
		if err != nil {
			t.Fatalf("login do usuário limitado (só com party:read): %v", err)
		}

		rec := get(session.AccessToken)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, esperava 403: %s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["code"] != "PERMISSION_DENIED" {
			t.Fatalf("code = %v, esperava PERMISSION_DENIED", body["code"])
		}
	})
}
