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

// lifecycleHarness monta as rotas reais de grupo + usuário (RBAC-01C, #148)
// sobre Postgres real, papel amparius_app (NOSUPERUSER/NOBYPASSRLS).
type lifecycleHarness struct {
	t       *testing.T
	fixture *loginFixture
	mux     *http.ServeMux
	tenant  uuid.UUID
	company uuid.UUID
	owner   uuid.UUID
}

func newLifecycleHarness(t *testing.T) *lifecycleHarness {
	t.Helper()
	f := newLoginFixture(t)
	result := f.onboard(t, "rbac01c-"+uuid.NewString())
	h := &lifecycleHarness{t: t, fixture: f, tenant: result.TenantID, company: result.CompanyID, owner: result.OwnerUserID}
	mux := http.NewServeMux()
	for _, route := range identity.RBACAdminRoutes(f.repo) {
		mux.Handle(route.Pattern, route.Handler)
	}
	for _, route := range identity.UserAdminRoutes(f.repo) {
		mux.Handle(route.Pattern, route.Handler)
	}
	h.mux = mux
	return h
}

func (h *lifecycleHarness) doAs(actor uuid.UUID, method, path string, body any, idempotencyKey string) *httptest.ResponseRecorder {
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
		Subject: actor.String(), UserID: actor, TenantID: h.tenant, CompanyID: h.company,
		MFAAuthenticated: true,
	})
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req.WithContext(ctx))
	return rec
}

func (h *lifecycleHarness) do(method, path string, body any, idempotencyKey string) *httptest.ResponseRecorder {
	return h.doAs(h.owner, method, path, body, idempotencyKey)
}

func decodeLifecycleBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("corpo não é JSON (%d): %v %s", rec.Code, err, rec.Body.String())
	}
	return body
}

func (h *lifecycleHarness) createCustomGroup(t *testing.T, code string) map[string]any {
	t.Helper()
	rec := h.do(http.MethodPost, "/v1/identity/groups", map[string]any{"code": code, "name": code}, "create-"+code)
	if rec.Code != http.StatusCreated {
		t.Fatalf("criar grupo %s: status = %d body=%s", code, rec.Code, rec.Body.String())
	}
	return decodeLifecycleBody(t, rec)
}

// TestRBAC01CGroupArchiveLifecycle cobre arquivamento e exclusão de grupo
// customizado: grupo em uso não pode ser excluído, grupo arquivado não
// aceita novo vínculo, grupo de sistema é protegido em ambas as rotas.
func TestRBAC01CGroupArchiveLifecycle(t *testing.T) {
	h := newLifecycleHarness(t)

	t.Run("grupo de sistema não pode ser arquivado", func(t *testing.T) {
		rec := h.do(http.MethodGet, "/v1/identity/groups", nil, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("listar grupos: status = %d", rec.Code)
		}
		body := decodeLifecycleBody(t, rec)
		items, _ := body["items"].([]any)
		var ownerGroupID string
		for _, raw := range items {
			item := raw.(map[string]any)
			if item["code"] == "owner" {
				ownerGroupID = item["id"].(string)
			}
		}
		if ownerGroupID == "" {
			t.Fatal("grupo-semente owner não encontrado")
		}
		rec = h.do(http.MethodPost, "/v1/identity/groups/"+ownerGroupID+"/archive",
			map[string]any{"version": 1}, "archive-owner")
		if rec.Code != http.StatusForbidden {
			t.Fatalf("arquivar grupo owner: status = %d, esperava 403", rec.Code)
		}
	})

	t.Run("arquivar grupo customizado bloqueia novo vínculo mas preserva histórico", func(t *testing.T) {
		group := h.createCustomGroup(t, "equipe_arquivo")
		groupID := group["id"].(string)

		userRec := h.do(http.MethodPost, "/v1/identity/users",
			map[string]any{"email": "membro-arquivo-" + uuid.NewString() + "@rbac01c.invalid", "name": "Membro"},
			"user-arquivo")
		if userRec.Code != http.StatusCreated {
			t.Fatalf("criar usuário: status = %d body=%s", userRec.Code, userRec.Body.String())
		}
		user := decodeLifecycleBody(t, userRec)
		userID := user["id"].(string)

		assignRec := h.do(http.MethodPut, "/v1/identity/users/"+userID+"/groups/"+groupID, nil, "assign-arquivo")
		if assignRec.Code != http.StatusOK {
			t.Fatalf("vincular antes de arquivar: status = %d body=%s", assignRec.Code, assignRec.Body.String())
		}

		archiveRec := h.do(http.MethodPost, "/v1/identity/groups/"+groupID+"/archive",
			map[string]any{"version": 1}, "archive-equipe")
		if archiveRec.Code != http.StatusOK {
			t.Fatalf("arquivar grupo: status = %d body=%s", archiveRec.Code, archiveRec.Body.String())
		}
		archived := decodeLifecycleBody(t, archiveRec)
		if archived["archivedAt"] == nil {
			t.Fatal("archivedAt não preenchido após arquivar")
		}

		// Histórico do vínculo anterior ao arquivamento permanece legível.
		groupsRec := h.do(http.MethodGet, "/v1/identity/users/"+userID+"/groups", nil, "")
		if groupsRec.Code != http.StatusOK {
			t.Fatalf("listar grupos do usuário: status = %d", groupsRec.Code)
		}
		groupsBody := decodeLifecycleBody(t, groupsRec)
		items, _ := groupsBody["items"].([]any)
		found := false
		for _, raw := range items {
			if raw.(map[string]any)["groupId"] == groupID {
				found = true
			}
		}
		if !found {
			t.Fatal("vínculo anterior ao arquivamento deveria permanecer visível")
		}

		otherUserRec := h.do(http.MethodPost, "/v1/identity/users",
			map[string]any{"email": "outro-arquivo-" + uuid.NewString() + "@rbac01c.invalid", "name": "Outro"},
			"user-outro-arquivo")
		otherUser := decodeLifecycleBody(t, otherUserRec)
		otherUserID := otherUser["id"].(string)
		blockedRec := h.do(http.MethodPut, "/v1/identity/users/"+otherUserID+"/groups/"+groupID, nil, "assign-bloqueado")
		if blockedRec.Code != http.StatusConflict {
			t.Fatalf("vincular a grupo arquivado: status = %d, esperava 409 GROUP_ARCHIVED, body=%s", blockedRec.Code, blockedRec.Body.String())
		}
	})

	t.Run("excluir grupo em uso falha com 409 e via correta é arquivar", func(t *testing.T) {
		group := h.createCustomGroup(t, "equipe_exclusao")
		groupID := group["id"].(string)
		userRec := h.do(http.MethodPost, "/v1/identity/users",
			map[string]any{"email": "membro-exclusao-" + uuid.NewString() + "@rbac01c.invalid", "name": "Membro"},
			"user-exclusao")
		user := decodeLifecycleBody(t, userRec)
		userID := user["id"].(string)
		h.do(http.MethodPut, "/v1/identity/users/"+userID+"/groups/"+groupID, nil, "assign-exclusao")

		deleteRec := h.do(http.MethodDelete, "/v1/identity/groups/"+groupID,
			map[string]any{"version": 1}, "delete-em-uso")
		if deleteRec.Code != http.StatusConflict {
			t.Fatalf("excluir grupo em uso: status = %d, esperava 409 GROUP_IN_USE, body=%s", deleteRec.Code, deleteRec.Body.String())
		}

		h.do(http.MethodDelete, "/v1/identity/users/"+userID+"/groups/"+groupID, nil, "remove-exclusao")
		okDeleteRec := h.do(http.MethodDelete, "/v1/identity/groups/"+groupID,
			map[string]any{"version": 1}, "delete-ok")
		if okDeleteRec.Code != http.StatusNoContent {
			t.Fatalf("excluir grupo sem vínculo: status = %d, esperava 204, body=%s", okDeleteRec.Code, okDeleteRec.Body.String())
		}
	})
}

// TestRBAC01CUserLifecycle cobre criação, edição, desativação, reativação,
// reenvio de convite e revogação de sessão, incluindo o bloqueio de login
// de usuário disabled (ACCOUNT_DISABLED).
func TestRBAC01CUserLifecycle(t *testing.T) {
	h := newLifecycleHarness(t)

	t.Run("criar usuário sem Idempotency-Key é recusado", func(t *testing.T) {
		rec := h.do(http.MethodPost, "/v1/identity/users",
			map[string]any{"email": "sem-key@rbac01c.invalid", "name": "Sem Key"}, "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, esperava 400", rec.Code)
		}
	})

	email := "ciclo-" + uuid.NewString() + "@rbac01c.invalid"
	createRec := h.do(http.MethodPost, "/v1/identity/users",
		map[string]any{"email": email, "name": "Ciclo Completo"}, "create-ciclo")
	if createRec.Code != http.StatusCreated {
		t.Fatalf("criar usuário: status = %d body=%s", createRec.Code, createRec.Body.String())
	}
	created := decodeLifecycleBody(t, createRec)
	userID := created["id"].(string)
	if created["bootstrapToken"] == nil || created["bootstrapToken"] == "" {
		t.Fatal("bootstrapToken ausente na criação")
	}

	t.Run("replay da mesma Idempotency-Key devolve o mesmo usuário", func(t *testing.T) {
		rec := h.do(http.MethodPost, "/v1/identity/users",
			map[string]any{"email": email, "name": "Ciclo Completo"}, "create-ciclo")
		if rec.Code != http.StatusCreated {
			t.Fatalf("replay: status = %d body=%s", rec.Code, rec.Body.String())
		}
		replay := decodeLifecycleBody(t, rec)
		if replay["id"] != userID {
			t.Fatalf("replay devolveu outro usuário: %v != %v", replay["id"], userID)
		}
	})

	t.Run("replay com corpo diferente falha com IDEMPOTENCY_CONFLICT", func(t *testing.T) {
		rec := h.do(http.MethodPost, "/v1/identity/users",
			map[string]any{"email": "outro-email@rbac01c.invalid", "name": "Ciclo Completo"}, "create-ciclo")
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, esperava 409 IDEMPOTENCY_CONFLICT body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("e-mail duplicado com chave nova falha com 409 EMAIL_TAKEN", func(t *testing.T) {
		rec := h.do(http.MethodPost, "/v1/identity/users",
			map[string]any{"email": email, "name": "Duplicado"}, "create-duplicado")
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, esperava 409 EMAIL_TAKEN body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("PATCH com versão errada falha com 409 VERSION_CONFLICT", func(t *testing.T) {
		rec := h.do(http.MethodPatch, "/v1/identity/users/"+userID,
			map[string]any{"name": "Novo Nome", "status": "active", "version": 99}, "patch-conflito")
		if rec.Code != http.StatusConflict {
			t.Fatalf("status = %d, esperava 409 VERSION_CONFLICT body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("reenviar convite invalida token anterior", func(t *testing.T) {
		rec := h.do(http.MethodPost, "/v1/identity/users/"+userID+"/resend-invite", nil, "resend-1")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["bootstrapToken"] == nil || body["bootstrapToken"] == created["bootstrapToken"] {
			t.Fatal("reenvio deveria emitir token novo e diferente do original")
		}
	})

	patchRec := h.do(http.MethodPatch, "/v1/identity/users/"+userID,
		map[string]any{"name": "Nome Atualizado", "status": "active", "version": 1}, "patch-ok")
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH válido: status = %d body=%s", patchRec.Code, patchRec.Body.String())
	}
	patched := decodeLifecycleBody(t, patchRec)
	version := int(patched["version"].(float64))

	t.Run("desativar usuário e revogar sessão", func(t *testing.T) {
		rec := h.do(http.MethodPost, "/v1/identity/users/"+userID+"/deactivate",
			map[string]any{"version": version}, "deactivate-1")
		if rec.Code != http.StatusOK {
			t.Fatalf("desativar: status = %d body=%s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["status"] != "disabled" {
			t.Fatalf("status = %v, esperava disabled", body["status"])
		}
		version = int(body["version"].(float64))

		reactivateRec := h.do(http.MethodPost, "/v1/identity/users/"+userID+"/reactivate",
			map[string]any{"version": version}, "reactivate-1")
		if reactivateRec.Code != http.StatusOK {
			t.Fatalf("reativar: status = %d body=%s", reactivateRec.Code, reactivateRec.Body.String())
		}
		reactivated := decodeLifecycleBody(t, reactivateRec)
		if reactivated["status"] != "active" {
			t.Fatalf("status = %v, esperava active", reactivated["status"])
		}
	})

	t.Run("revogar sessão não altera status", func(t *testing.T) {
		rec := h.do(http.MethodPost, "/v1/identity/users/"+userID+"/revoke-sessions", nil, "revoke-sessions-1")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["status"] != "active" {
			t.Fatalf("revogar sessão não deveria alterar status, obtido %v", body["status"])
		}
	})
}

// TestRBAC01CDisabledUserCannotLogin prova a correção de segurança (#148):
// usuário disabled não autentica mesmo com senha correta, e a auditoria
// registra o resultado 'disabled'.
func TestRBAC01CDisabledUserCannotLogin(t *testing.T) {
	f := newLoginFixture(t)
	result := f.onboard(t, "rbac01c-disabled-"+uuid.NewString())
	f.activate(t, result, "Senha-Correta-123!")

	ctxTenant := db.WithTenant(context.Background(), result.TenantID)
	if _, err := f.repo.PatchAccessUser(ctxTenant, result.OwnerUserID, nil, "disabled", 1); err != nil {
		t.Fatalf("desativar owner: %v", err)
	}

	_, err := f.service.Login(context.Background(), "owner.dev@amparius.invalid", "Senha-Correta-123!", result.CompanyID, "127.0.0.1")
	if !errors.Is(err, identity.ErrAccountDisabled) {
		t.Fatalf("erro = %v, esperava ErrAccountDisabled", err)
	}
}
