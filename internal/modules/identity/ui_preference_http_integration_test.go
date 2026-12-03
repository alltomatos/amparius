package identity_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// authenticatedGate devolve 401 quando o cabeçalho não é o esperado, como o
// emissor real faz com bearer inválido.
type authenticatedGate struct {
	principal platformauth.Principal
}

func (g authenticatedGate) Authenticate(_ context.Context, authorization string) (platformauth.Principal, error) {
	if authorization != "Bearer valid" {
		return platformauth.Principal{}, platformauth.ErrInvalidBearer
	}
	return g.principal, nil
}

func (g authenticatedGate) Allows(platformauth.Principal, platformauth.Permission) bool { return true }

func newUIPreferenceMux(repository *identity.Repository, gate platformauth.Gate) http.Handler {
	mux := http.NewServeMux()
	for _, route := range identity.SelfServiceUIPreferenceRoutes(repository) {
		mux.Handle(route.Pattern, platformauth.RequireAuthenticated(gate, nil)(route.Handler))
	}
	return mux
}

// TestUIPreferenceHTTPHandlers cobre o handler HTTP de AUTH-01D §10.1
// (N6): 401 sem token, 405 método inválido, 400 navMode inválido, falha
// fechada sem tenant, GET default e PUT persistindo — com PostgreSQL real
// (AMPA_TEST_POSTGRES_DSN) e RLS do papel de aplicação.
func TestUIPreferenceHTTPHandlers(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido; sem cleanup administrativo")
	}

	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	var role string
	var bypass bool
	if err := database.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT current_user, rolsuper OR rolbypassrls
			  FROM pg_roles WHERE rolname = current_user`).Scan(&role, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || bypass {
		t.Fatalf("integração exige papel sem SUPERUSER/BYPASSRLS; role=%s bypass=%v", role, bypass)
	}

	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	var tenantIDs []uuid.UUID
	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr != nil {
			t.Errorf("abrir cleanup: %v", cleanupErr)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		for _, statement := range []string{
			"DELETE FROM identity.ui_preference WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])",
			// user_group/group_permission/access_group referenciam app_user e passaram
		// a existir em todo onboarding (migration 0051, RBAC-01B): precisam sair antes.
		"DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.establishment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
		} {
			if _, cleanupErr = tx.Exec(cleanupCtx, statement, tenantIDs); cleanupErr != nil {
				break
			}
		}
		if cleanupErr == nil {
			cleanupErr = tx.Commit(cleanupCtx)
		}
		if cleanupErr != nil {
			t.Errorf("cleanup administrativo: %v", cleanupErr)
		}
	})

	repository, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	onboarded, err := repository.Onboard(ctx, identity.DevelopmentRequest("test-company-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	tenantIDs = append(tenantIDs, onboarded.TenantID)

	principal := platformauth.Principal{
		Subject: "subject", UserID: onboarded.OwnerUserID,
		TenantID: onboarded.TenantID, CompanyID: onboarded.CompanyID,
		Roles: []string{"owner"}, MFAAuthenticated: true,
	}
	mux := newUIPreferenceMux(repository, authenticatedGate{principal: principal})

	// Segundo usuário do MESMO tenant: o locale é autosserviço, então gravar
	// como A não pode refletir em B nem por acidente de escopo.
	secondUserID, err := repository.CreateInvite(
		db.WithTenant(ctx, onboarded.TenantID),
		"user-b-"+uuid.NewString()+"@amparius.invalid", "Usuário B",
		[]string{"owner"}, []uuid.UUID{onboarded.CompanyID})
	if err != nil {
		t.Fatal(err)
	}
	principalB := platformauth.Principal{
		Subject: "subject-b", UserID: secondUserID,
		TenantID: onboarded.TenantID, CompanyID: onboarded.CompanyID,
		Roles: []string{"owner"}, MFAAuthenticated: true,
	}
	muxB := newUIPreferenceMux(repository, authenticatedGate{principal: principalB})

	do := func(method, path, authorization string, body []byte) *httptest.ResponseRecorder {
		var reader *bytes.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	doB := func(method, path, authorization string, body []byte) *httptest.ResponseRecorder {
		var reader *bytes.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		muxB.ServeHTTP(rec, req)
		return rec
	}
	code := func(rec *httptest.ResponseRecorder) string {
		var payload struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &payload)
		return payload.Code
	}

	if rec := do(http.MethodGet, "/v1/users/me/ui-preference", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("sem token: status %d, esperado 401: %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPost, "/v1/users/me/ui-preference", "Bearer valid", []byte(`{}`)); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST: status %d, esperado 405: %s", rec.Code, rec.Body.String())
	}
	if rec := do(http.MethodPut, "/v1/users/me/ui-preference", "Bearer valid", []byte(`{"navMode":"lateral"}`)); rec.Code != http.StatusBadRequest || code(rec) != "VALIDATION_ERROR" {
		t.Fatalf("navMode inválido: status %d code %q, esperado 400 VALIDATION_ERROR: %s", rec.Code, code(rec), rec.Body.String())
	}

	// Fail-closed sem tenant: mesmo um principal forjado não lê nem grava; o
	// middleware barra escopo incompleto antes do handler.
	scopeless := principal
	scopeless.TenantID = uuid.Nil
	scopelessMux := newUIPreferenceMux(repository, authenticatedGate{principal: scopeless})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/v1/users/me/ui-preference", nil)
	req.Header.Set("Authorization", "Bearer valid")
	scopelessMux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || code(rec) != "SCOPE_FORBIDDEN" {
		t.Fatalf("sem tenant no principal: status %d code %q, esperado 403 SCOPE_FORBIDDEN: %s", rec.Code, code(rec), rec.Body.String())
	}

	// Fail-closed no repositório quando o contexto chega sem tenant (defesa em
	// profundidade), nunca devolvendo o padrão silenciosamente.
	directCtx := platformauth.WithPrincipal(context.Background(), principal)
	directReq := httptest.NewRequest(http.MethodGet, "/v1/users/me/ui-preference", nil).WithContext(directCtx)
	directRec := httptest.NewRecorder()
	var handler http.Handler
	for _, route := range identity.SelfServiceUIPreferenceRoutes(repository) {
		if route.Pattern == "GET /v1/users/me/ui-preference" {
			handler = route.Handler
		}
	}
	handler.ServeHTTP(directRec, directReq)
	if directRec.Code != http.StatusServiceUnavailable || code(directRec) != "IDENTITY_UNAVAILABLE" {
		t.Fatalf("contexto sem tenant: status %d code %q, esperado 503 IDENTITY_UNAVAILABLE: %s", directRec.Code, code(directRec), directRec.Body.String())
	}

	// GET default e PUT persistindo.
	rec = do(http.MethodGet, "/v1/users/me/ui-preference", "Bearer valid", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET default: status %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		NavMode   string  `json:"navMode"`
		Locale    string  `json:"locale"`
		UpdatedAt *string `json:"updatedAt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.NavMode != identity.NavModeTop || got.Locale != identity.LocalePtBR || got.UpdatedAt != nil {
		t.Fatalf("GET default: %+v, esperado navMode=top, locale=pt-BR e updatedAt=null", got)
	}

	rec = do(http.MethodPut, "/v1/users/me/ui-preference", "Bearer valid", []byte(`{"navMode":"sidebar"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT sidebar: status %d: %s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, "/v1/users/me/ui-preference", "Bearer valid", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET após PUT: status %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.NavMode != identity.NavModeSidebar || got.UpdatedAt == nil {
		t.Fatalf("GET após PUT: %+v, esperado navMode=sidebar com updatedAt", got)
	}

	// Locale do usuário autenticado (I18N-01B.1, ADR 0049 §2).
	if rec := do(http.MethodPut, "/v1/users/me/ui-preference", "Bearer valid", []byte(`{"locale":"es-419"}`)); rec.Code != http.StatusOK {
		t.Fatalf("PUT locale es-419: status %d: %s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, "/v1/users/me/ui-preference", "Bearer valid", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET após locale: status %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Locale != identity.LocaleEs419 || got.NavMode != identity.NavModeSidebar {
		t.Fatalf("GET após PUT locale: %+v, esperado locale=es-419 e navMode=sidebar preservado", got)
	}

	// Atualização parcial de navMode não pode resetar o locale.
	if rec := do(http.MethodPut, "/v1/users/me/ui-preference", "Bearer valid", []byte(`{"navMode":"top"}`)); rec.Code != http.StatusOK {
		t.Fatalf("PUT navMode top: status %d: %s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, "/v1/users/me/ui-preference", "Bearer valid", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Locale != identity.LocaleEs419 || got.NavMode != identity.NavModeTop {
		t.Fatalf("PUT só navMode mexeu no locale: %+v", got)
	}

	for _, body := range []string{`{"locale":"en-US"}`, `{}`} {
		rec := do(http.MethodPut, "/v1/users/me/ui-preference", "Bearer valid", []byte(body))
		if rec.Code != http.StatusBadRequest || code(rec) != "VALIDATION_ERROR" {
			t.Fatalf("PUT %s: status %d code %q, esperado 400 VALIDATION_ERROR: %s", body, rec.Code, code(rec), rec.Body.String())
		}
	}

	// Usuário A não altera o locale de B (mesmo tenant): B segue no padrão e,
	// depois de escolher outro locale, A permanece com o dele.
	rec = doB(http.MethodGet, "/v1/users/me/ui-preference", "Bearer valid", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusOK || got.Locale != identity.LocalePtBR {
		t.Fatalf("GET usuário B: status %d locale %q, esperado 200 pt-BR: %s", rec.Code, got.Locale, rec.Body.String())
	}
	if rec := doB(http.MethodPut, "/v1/users/me/ui-preference", "Bearer valid", []byte(`{"locale":"pt-PT"}`)); rec.Code != http.StatusOK {
		t.Fatalf("PUT usuário B: status %d: %s", rec.Code, rec.Body.String())
	}
	rec = do(http.MethodGet, "/v1/users/me/ui-preference", "Bearer valid", nil)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Locale != identity.LocaleEs419 {
		t.Fatalf("locale de A mudou ao gravar B: %+v", got)
	}
}
