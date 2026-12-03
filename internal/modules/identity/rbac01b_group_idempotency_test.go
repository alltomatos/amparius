package identity_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// TestRBAC01BCreateGroupIdempotencyConflict cobre o achado do smoke da #146
// contra a imagem staging-41f8301: POST /v1/identity/groups com a mesma
// Idempotency-Key e corpo DIFERENTE devolvia 201 (o código novo substituía
// silenciosamente o resultado em cache, via ON CONFLICT (tenant_id, code) do
// repositório antigo), em vez do 409 IDEMPOTENCY_CONFLICT exigido pelo
// contrato. Roda a rota real, com middleware de autenticação real
// (auth.RequireAuthenticated) e um token emitido pela própria aplicação via
// LoginService — não injeta o principal direto no contexto.
func TestRBAC01BCreateGroupIdempotencyConflict(t *testing.T) {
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

	owner := f.onboard(t, "rbac01b-idem-"+uuid.NewString())
	ctxTenant := db.WithTenant(f.ctx, owner.TenantID)
	bootstrapToken, _, err := f.repo.IssueCredentialToken(ctxTenant, owner.OwnerUserID, "bootstrap", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	session, err := loginService.CompleteBootstrap(ctxTenant, bootstrapToken, "Senha-Forte-RBAC-146-Idem-9!", owner.CompanyID)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if session.AccessToken == "" {
		t.Fatal("token de acesso vazio")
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
		mux.Handle(route.Pattern, platformauth.RequireAuthenticated(authenticator, slog.Default())(route.Handler))
	}

	post := func(key string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/v1/identity/groups", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("Authorization", "Bearer "+session.AccessToken)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	decode := func(rec *httptest.ResponseRecorder) map[string]any {
		t.Helper()
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("corpo não é JSON (%d): %v %s", rec.Code, err, rec.Body.String())
		}
		return body
	}

	const key = "idem-create-group-rbac146"

	t.Run("replay idêntico permanece idempotente", func(t *testing.T) {
		first := post(key, map[string]any{"code": "cobranca", "name": "Cobrança"})
		if first.Code != http.StatusCreated {
			t.Fatalf("status = %d, esperava 201: %s", first.Code, first.Body.String())
		}
		firstID, _ := decode(first)["id"].(string)
		if firstID == "" {
			t.Fatal("resposta sem id")
		}

		replay := post(key, map[string]any{"code": "cobranca", "name": "Cobrança"})
		if replay.Code != http.StatusCreated {
			t.Fatalf("replay status = %d, esperava 201: %s", replay.Code, replay.Body.String())
		}
		if replayID, _ := decode(replay)["id"].(string); replayID != firstID {
			t.Fatalf("replay idêntico criou outro grupo: %s != %s", replayID, firstID)
		}
	})

	t.Run("mesma chave com corpo diferente é 409 IDEMPOTENCY_CONFLICT", func(t *testing.T) {
		conflict := post(key, map[string]any{"code": "cobranca2", "name": "Outro nome"})
		if conflict.Code != http.StatusConflict {
			t.Fatalf("status = %d, esperava 409: %s", conflict.Code, conflict.Body.String())
		}
		body := decode(conflict)
		if body["code"] != "IDEMPOTENCY_CONFLICT" {
			t.Fatalf("esperava código IDEMPOTENCY_CONFLICT, veio: %s", conflict.Body.String())
		}

		// Não deve ter criado nem duplicado nenhum grupo com o código do corpo
		// conflitante.
		var total int
		if err := f.adminPool.QueryRow(f.ctx,
			`SELECT count(*) FROM identity.access_group WHERE tenant_id = $1 AND code = $2`,
			owner.TenantID, "cobranca2").Scan(&total); err != nil {
			t.Fatal(err)
		}
		if total != 0 {
			t.Fatalf("corpo conflitante não deveria ter criado grupo, encontrou %d", total)
		}
	})

	t.Run("mesmo code com outra chave é 409 GROUP_CODE_TAKEN", func(t *testing.T) {
		other := post("idem-create-group-rbac146-outra-chave", map[string]any{"code": "cobranca", "name": "Cobrança duplicada"})
		if other.Code != http.StatusConflict {
			t.Fatalf("status = %d, esperava 409: %s", other.Code, other.Body.String())
		}
		body := decode(other)
		if body["code"] != "GROUP_CODE_TAKEN" {
			t.Fatalf("esperava código GROUP_CODE_TAKEN, veio: %s", other.Body.String())
		}

		var total int
		if err := f.adminPool.QueryRow(f.ctx,
			`SELECT count(*) FROM identity.access_group WHERE tenant_id = $1 AND code = $2`,
			owner.TenantID, "cobranca").Scan(&total); err != nil {
			t.Fatal(err)
		}
		if total != 1 {
			t.Fatalf("code reutilizado sob outra chave não deveria duplicar o grupo, encontrou %d", total)
		}
	})
}
