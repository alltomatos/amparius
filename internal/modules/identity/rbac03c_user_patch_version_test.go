package identity_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// TestRBAC03CListUsersReturnsRealVersion cobre o defeito crítico do reteste
// de 07/12/2026 (docs/qa/hml-reteste-fatia3-2026-12-07.md, achado 1):
// GET /v1/identity/users devolvia version: 0 para todo usuário porque a
// consulta de listagem não selecionava a coluna version — a UI reenviava
// esse 0 e PATCH/reset-password recusavam com "version obrigatória".
func TestRBAC03CListUsersReturnsRealVersion(t *testing.T) {
	h := newLifecycleHarness(t)
	email := "list-version-" + uuid.NewString() + "@rbac03c.invalid"
	createRec := h.do(http.MethodPost, "/v1/identity/users",
		map[string]any{"email": email, "name": "Lista Versão",
			"groups": []map[string]any{{"groupId": h.ownerGroupID(t), "companyId": h.company.String()}}}, "create-"+email)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("criar usuário: status = %d body=%s", createRec.Code, createRec.Body.String())
	}
	created := decodeLifecycleBody(t, createRec)
	userID := created["id"].(string)
	if v, ok := created["version"].(float64); !ok || v < 1 {
		t.Fatalf("resposta de criação deveria ter version >= 1, obtido %v", created["version"])
	}

	listRec := h.do(http.MethodGet, "/v1/identity/users", nil, "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("listar usuários: status = %d body=%s", listRec.Code, listRec.Body.String())
	}
	listBody := decodeLifecycleBody(t, listRec)
	items, _ := listBody["items"].([]any)
	var found map[string]any
	for _, raw := range items {
		item := raw.(map[string]any)
		if item["id"] == userID {
			found = item
			break
		}
	}
	if found == nil {
		t.Fatalf("usuário criado não aparece na listagem: %s", listRec.Body.String())
	}
	version, ok := found["version"].(float64)
	if !ok || version < 1 {
		t.Fatalf("listagem deveria devolver version >= 1 (não 0), obtido %v", found["version"])
	}

	// A versão vinda da lista precisa funcionar de fato no reset de senha —
	// não só estar presente no JSON.
	bootstrapToken := created["bootstrapToken"].(string)
	ctxTenant := db.WithTenant(context.Background(), h.tenant)
	if _, err := h.fixture.service.CompleteBootstrap(ctxTenant, bootstrapToken, "Senha-Inicial-List-1!", h.company); err != nil {
		t.Fatalf("ativar usuário: %v", err)
	}
	resetRec := h.do(http.MethodPost, "/v1/identity/users/"+userID+"/reset-password",
		map[string]any{"password": "Senha-Nova-List-1!", "version": version}, "reset-"+userID)
	if resetRec.Code != http.StatusOK {
		t.Fatalf("reset com a version da lista deveria ser 200: status = %d body=%s", resetRec.Code, resetRec.Body.String())
	}
}

// TestRBAC03CPatchAcceptsNameOrStatusIndependently cobre o achado 2 do
// reteste: PATCH exigia status mesmo para só renomear, contra o contrato
// identity-rbac-admin-v1 ("name e/ou status").
func TestRBAC03CPatchAcceptsNameOrStatusIndependently(t *testing.T) {
	h := newLifecycleHarness(t)

	t.Run("só name", func(t *testing.T) {
		email := "patch-name-" + uuid.NewString() + "@rbac03c.invalid"
		created := createRBAC03CUser(t, h, email)
		userID := created["id"].(string)
		version := created["version"].(float64)

		rec := h.do(http.MethodPatch, "/v1/identity/users/"+userID,
			map[string]any{"name": "Nome Renovado", "version": version}, "patch-name-"+userID)
		if rec.Code != http.StatusOK {
			t.Fatalf("PATCH só com name deveria ser 200: status = %d body=%s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["name"] != "Nome Renovado" {
			t.Fatalf("name = %v, esperava 'Nome Renovado'", body["name"])
		}
		// status não foi enviado no PATCH: tem que permanecer como estava
		// (pending_auth, recém-criado), nunca ser resetado pelo servidor.
		if body["status"] != created["status"] {
			t.Fatalf("status não deveria mudar: %v != %v", body["status"], created["status"])
		}
	})

	t.Run("só status", func(t *testing.T) {
		email := "patch-status-" + uuid.NewString() + "@rbac03c.invalid"
		created := createRBAC03CUser(t, h, email)
		userID := created["id"].(string)
		version := created["version"].(float64)
		originalName := created["name"].(string)

		rec := h.do(http.MethodPatch, "/v1/identity/users/"+userID,
			map[string]any{"status": "disabled", "version": version}, "patch-status-"+userID)
		if rec.Code != http.StatusOK {
			t.Fatalf("PATCH só com status deveria ser 200: status = %d body=%s", rec.Code, rec.Body.String())
		}
		body := decodeLifecycleBody(t, rec)
		if body["status"] != "disabled" {
			t.Fatalf("status = %v, esperava disabled", body["status"])
		}
		if body["name"] != originalName {
			t.Fatalf("name não deveria mudar: %v != %v", body["name"], originalName)
		}
	})

	t.Run("sem campos é 400", func(t *testing.T) {
		email := "patch-empty-" + uuid.NewString() + "@rbac03c.invalid"
		created := createRBAC03CUser(t, h, email)
		userID := created["id"].(string)
		version := created["version"].(float64)

		rec := h.do(http.MethodPatch, "/v1/identity/users/"+userID,
			map[string]any{"version": version}, "patch-empty-"+userID)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("PATCH sem name/status deveria ser 400: status = %d body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("versão desatualizada é 409 VERSION_CONFLICT", func(t *testing.T) {
		email := "patch-conflict-" + uuid.NewString() + "@rbac03c.invalid"
		created := createRBAC03CUser(t, h, email)
		userID := created["id"].(string)
		version := created["version"].(float64)

		firstRec := h.do(http.MethodPatch, "/v1/identity/users/"+userID,
			map[string]any{"name": "Primeira Troca", "version": version}, "patch-conflict-1-"+userID)
		if firstRec.Code != http.StatusOK {
			t.Fatalf("primeiro PATCH deveria ser 200: status = %d body=%s", firstRec.Code, firstRec.Body.String())
		}

		staleRec := h.do(http.MethodPatch, "/v1/identity/users/"+userID,
			map[string]any{"name": "Segunda Troca", "version": version}, "patch-conflict-2-"+userID)
		if staleRec.Code != http.StatusConflict {
			t.Fatalf("PATCH com versão desatualizada deveria ser 409: status = %d body=%s", staleRec.Code, staleRec.Body.String())
		}
		body := decodeLifecycleBody(t, staleRec)
		if body["code"] != "VERSION_CONFLICT" {
			t.Fatalf("código = %v, esperava VERSION_CONFLICT", body["code"])
		}
	})
}

func createRBAC03CUser(t *testing.T, h *lifecycleHarness, email string) map[string]any {
	t.Helper()
	rec := h.do(http.MethodPost, "/v1/identity/users",
		map[string]any{"email": email, "name": "Usuário RBAC03C"}, "create-"+email)
	if rec.Code != http.StatusCreated {
		t.Fatalf("criar usuário: status = %d body=%s", rec.Code, rec.Body.String())
	}
	return decodeLifecycleBody(t, rec)
}
