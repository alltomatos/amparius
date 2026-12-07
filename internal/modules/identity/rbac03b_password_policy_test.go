package identity_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// TestFatia3PasswordPolicyMatrix cobre D-PWD1 (decisão do Ronaldo,
// 07/12/2026: mínimo 6 caracteres, com pelo menos uma letra e um número;
// vazia também recusa) nos três pontos de entrada da fatia 3 da fila
// RBAC/Acessos: bootstrap/complete, recovery/complete e a redefinição de
// senha por administrador.
func TestFatia3PasswordPolicyMatrix(t *testing.T) {
	cases := []struct {
		name     string
		password string
		accepts  bool
	}{
		{"5 caracteres", "abc12", false},
		{"6 caracteres só letras", "abcdef", false},
		{"6 caracteres só números", "123456", false},
		{"6 caracteres com letra e número", "abc123", true},
		{"vazia", "", false},
	}

	t.Run("bootstrap/complete", func(t *testing.T) {
		f := newLoginFixture(t)
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				result := f.onboard(t, "fatia3-pwd-boot-"+uuid.NewString())
				ctxTenant := db.WithTenant(f.ctx, result.TenantID)
				token, _, err := f.repo.IssueCredentialToken(ctxTenant, result.OwnerUserID, "bootstrap", time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.service.CompleteBootstrap(ctxTenant, token, tc.password, result.CompanyID)
				if tc.accepts {
					if err != nil {
						t.Fatalf("senha %q deveria ser aceita, obtido %v", tc.password, err)
					}
					return
				}
				if !errors.Is(err, identity.ErrPasswordPolicy) {
					t.Fatalf("senha %q deveria falhar com ErrPasswordPolicy, obtido %v", tc.password, err)
				}
			})
		}
	})

	t.Run("recovery/complete", func(t *testing.T) {
		f := newLoginFixture(t)
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				result := f.onboard(t, "fatia3-pwd-rec-"+uuid.NewString())
				f.activate(t, result, "Senha-Inicial-Rec-1!")
				ctxTenant := db.WithTenant(f.ctx, result.TenantID)
				token, _, err := f.repo.IssueCredentialToken(ctxTenant, result.OwnerUserID, "recovery", time.Hour)
				if err != nil {
					t.Fatal(err)
				}
				_, err = f.service.CompleteRecovery(ctxTenant, token, tc.password, result.CompanyID)
				if tc.accepts {
					if err != nil {
						t.Fatalf("senha %q deveria ser aceita, obtido %v", tc.password, err)
					}
					return
				}
				if !errors.Is(err, identity.ErrPasswordPolicy) {
					t.Fatalf("senha %q deveria falhar com ErrPasswordPolicy, obtido %v", tc.password, err)
				}
			})
		}
	})

	t.Run("redefinição de senha por administrador", func(t *testing.T) {
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				h := newLifecycleHarness(t)
				email := "reset-pwd-" + uuid.NewString() + "@rbac03b.invalid"
				createRec := h.do(http.MethodPost, "/v1/identity/users",
					map[string]any{"email": email, "name": "Reset Senha",
						"groups": []map[string]any{{"groupId": h.ownerGroupID(t), "companyId": h.company.String()}}}, "create-"+email)
				if createRec.Code != http.StatusCreated {
					t.Fatalf("criar usuário: status = %d body=%s", createRec.Code, createRec.Body.String())
				}
				created := decodeLifecycleBody(t, createRec)
				userID := created["id"].(string)
				bootstrapToken := created["bootstrapToken"].(string)

				ctxTenant := db.WithTenant(context.Background(), h.tenant)
				if _, err := h.fixture.service.CompleteBootstrap(ctxTenant, bootstrapToken, "Senha-Inicial-Admin-1!", h.company); err != nil {
					t.Fatalf("ativar usuário antes do reset: %v", err)
				}

				rec := h.do(http.MethodPost, "/v1/identity/users/"+userID+"/reset-password",
					map[string]any{"password": tc.password, "version": 1}, "reset-"+tc.name+"-"+userID)
				if tc.accepts {
					if rec.Code != http.StatusOK {
						t.Fatalf("senha %q deveria ser aceita: status = %d body=%s", tc.password, rec.Code, rec.Body.String())
					}
					return
				}
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("senha %q deveria falhar com 400 PASSWORD_POLICY: status = %d body=%s", tc.password, rec.Code, rec.Body.String())
				}
				body := decodeLifecycleBody(t, rec)
				if body["code"] != "PASSWORD_POLICY" {
					t.Fatalf("código = %v, esperava PASSWORD_POLICY", body["code"])
				}
			})
		}
	})
}

// TestFatia3AdminResetPasswordPendingActivation cobre a recusa de redefinir
// senha de usuário ainda pending_auth (sem bootstrap concluído): o caminho
// correto continua sendo reenviar o convite, não redefinir senha.
func TestFatia3AdminResetPasswordPendingActivation(t *testing.T) {
	h := newLifecycleHarness(t)
	email := "pendente-" + uuid.NewString() + "@rbac03b.invalid"
	createRec := h.do(http.MethodPost, "/v1/identity/users",
		map[string]any{"email": email, "name": "Pendente"}, "create-pendente-"+email)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("criar usuário: status = %d body=%s", createRec.Code, createRec.Body.String())
	}
	created := decodeLifecycleBody(t, createRec)
	userID := created["id"].(string)

	rec := h.do(http.MethodPost, "/v1/identity/users/"+userID+"/reset-password",
		map[string]any{"password": "Senha-Valida-1!", "version": 1}, "reset-pendente-"+userID)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, esperava 409 USER_PENDING_ACTIVATION body=%s", rec.Code, rec.Body.String())
	}
	body := decodeLifecycleBody(t, rec)
	if body["code"] != "USER_PENDING_ACTIVATION" {
		t.Fatalf("código = %v, esperava USER_PENDING_ACTIVATION", body["code"])
	}
}

// TestFatia3AdminResetPasswordCrossTenant é a prova D-RLS1 exigida pela
// fatia 3: um administrador do tenant A não redefine (nem vê, via 404) a
// senha de um usuário do tenant B — RLS nunca deixa a função SECURITY
// DEFINER (migration 0067) alcançar linha de outro tenant mesmo com o
// userId correto adivinhado.
func TestFatia3AdminResetPasswordCrossTenant(t *testing.T) {
	hA := newLifecycleHarness(t)
	hB := newLifecycleHarness(t)

	emailB := "cross-tenant-" + uuid.NewString() + "@rbac03b.invalid"
	createRec := hB.do(http.MethodPost, "/v1/identity/users",
		map[string]any{"email": emailB, "name": "Usuário Tenant B",
			"groups": []map[string]any{{"groupId": hB.ownerGroupID(t), "companyId": hB.company.String()}}}, "create-crosstenant-"+emailB)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("criar usuário no tenant B: status = %d body=%s", createRec.Code, createRec.Body.String())
	}
	createdB := decodeLifecycleBody(t, createRec)
	userIDB := createdB["id"].(string)
	bootstrapTokenB := createdB["bootstrapToken"].(string)

	ctxTenantB := db.WithTenant(context.Background(), hB.tenant)
	if _, err := hB.fixture.service.CompleteBootstrap(ctxTenantB, bootstrapTokenB, "Senha-Inicial-CrossT-1!", hB.company); err != nil {
		t.Fatalf("ativar usuário do tenant B: %v", err)
	}

	// Administrador do tenant A tenta redefinir a senha do usuário do tenant
	// B pelo mesmo userId: RLS não devolve linha, a função SECURITY DEFINER
	// não encontra o usuário no tenant A, e a rota responde 404, não 200/409.
	rec := hA.do(http.MethodPost, "/v1/identity/users/"+userIDB+"/reset-password",
		map[string]any{"password": "Senha-Invasora-1!", "version": 1}, "reset-crosstenant-"+userIDB)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, esperava 404 USER_NOT_FOUND (isolamento por tenant) body=%s", rec.Code, rec.Body.String())
	}
	body := decodeLifecycleBody(t, rec)
	if body["code"] != "USER_NOT_FOUND" {
		t.Fatalf("código = %v, esperava USER_NOT_FOUND", body["code"])
	}

	// A senha original do usuário do tenant B continua válida — a tentativa
	// cross-tenant não teve qualquer efeito.
	if _, err := hB.fixture.service.Login(ctxTenantB, emailB, "Senha-Inicial-CrossT-1!", hB.company, "198.51.100.20"); err != nil {
		t.Fatalf("login com a senha original do tenant B deveria continuar válido: %v", err)
	}
}
