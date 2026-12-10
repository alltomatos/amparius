package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/config"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCompany286HTTPAuditAndAuthorization cobre a issue #286 no roteador do
// binário (buildHandler), com principal autenticado real e amparius_app:
// trilha sem PII, replay sem duplicar evento, negativa sem alterar dado,
// escopo por empresa-alvo e mensagem igual à permissão efetiva.
func TestCompany286HTTPAuditAndAuthorization(t *testing.T) {
	appDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if appDSN == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx := context.Background()
	cell, err := db.New(ctx, appDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cell.Close)
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	repo, err := identity.NewRepository(cell)
	if err != nil {
		t.Fatal(err)
	}

	provisioned, err := repo.OnboardWithoutCompany(ctx, identity.TenantProvisionRequest{
		OnboardingKey:  "company286-http-" + uuid.NewString(),
		TenantName:     "Tenant 286",
		TenantDocument: "PROV-286-" + uuid.NewString(),
		OwnerEmail:     "owner286-" + uuid.NewString() + "@company286.invalid",
		OwnerName:      "Gestor 286",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupAuth01D1Tenant(t, admin, provisioned.TenantID) })

	_, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Env:                 "production",
		PostgresDSN:         appDSN,
		RedisAddr:           "127.0.0.1:1",
		RabbitMQURL:         "amqp://amparius:amparius@127.0.0.1:1/",
		ReadinessTimeout:    500 * time.Millisecond,
		AuthSigningKeySeed:  base64.StdEncoding.EncodeToString(priv.Seed()),
		AuthSigningKeyID:    "kid-company286",
		EnableDevOnboarding: false,
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler, closeAll, err := buildHandler(ctx, cfg, logger, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeAll)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client := server.Client()

	password := "Company286-Owner-321!"
	ctxTenant := db.WithTenant(ctx, provisioned.TenantID)
	bootstrapToken, _, err := repo.IssueCredentialToken(ctxTenant, provisioned.OwnerUserID, "bootstrap", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	status, body, raw := doAuthRequest(t, client, http.MethodPost, server.URL+"/v1/auth/bootstrap/complete",
		map[string]any{"token": bootstrapToken, "password": password}, "", "")
	if status != http.StatusOK {
		t.Fatalf("ativação restrita: %d %s", status, raw)
	}
	if companyID := nestedCompanyID(t, body); companyID != nil {
		t.Fatalf("sessão restrita não pode ter empresa: %v", *companyID)
	}
	restrictedToken := asString(t, body, "accessToken")
	restrictedRefresh := asString(t, body, "refreshToken")

	// Matriz com trilha + replay idempotente.
	matrizKey := "company286-matriz-" + uuid.NewString()
	matrizPayload := map[string]any{
		"document": "11.222.333/0001-81",
		"name":     "Empresa Auditada Sigilosa",
		"kind":     "funeral",
		"street":   "Rua Sigilosa",
		"number":   "987",
		"city":     "Fortaleza",
		"state":    "CE",
		"zip":      "60000-000",
	}
	status, body, raw = company286PostJSON(t, client, server.URL+"/v1/identity/companies",
		restrictedToken, matrizKey, "11222333000181", matrizPayload)
	if status != http.StatusCreated {
		t.Fatalf("cadastro de matriz: %d %s", status, raw)
	}
	companyA := asString(t, body, "companyId")
	if got := company286AuditCount(t, admin, provisioned.TenantID, "register_company"); got != 1 {
		t.Fatalf("esperava 1 evento de matriz, veio %d", got)
	}
	var eventID, correlationID uuid.UUID
	var origin string
	if err := admin.QueryRow(ctx, `
		SELECT id, correlation_id, origin::text FROM identity.company_registration_audit
		 WHERE tenant_id=$1 AND operation='register_company'`, provisioned.TenantID).
		Scan(&eventID, &correlationID, &origin); err != nil {
		t.Fatal(err)
	}
	if correlationID == uuid.Nil || origin != "api" {
		t.Fatalf("correlação/origem inválidas: correlation=%s origin=%s", correlationID, origin)
	}
	status, replayBody, raw := company286PostJSON(t, client, server.URL+"/v1/identity/companies",
		restrictedToken, matrizKey, "", matrizPayload)
	if status != http.StatusCreated || asString(t, replayBody, "companyId") != companyA {
		t.Fatalf("replay da matriz: %d %s", status, raw)
	}
	if got := company286AuditCount(t, admin, provisioned.TenantID, "register_company"); got != 1 {
		t.Fatalf("replay duplicou evento de matriz: %d", got)
	}
	var replayedEventID, replayedCorrelationID uuid.UUID
	if err := admin.QueryRow(ctx, `
		SELECT id, correlation_id FROM identity.company_registration_audit
		 WHERE tenant_id=$1 AND operation='register_company'`, provisioned.TenantID).
		Scan(&replayedEventID, &replayedCorrelationID); err != nil {
		t.Fatal(err)
	}
	if replayedEventID != eventID || replayedCorrelationID != correlationID {
		t.Fatalf("replay alterou a identidade do evento original")
	}

	// Promoção sem novo login.
	status, body, raw = doAuthRequest(t, client, http.MethodPost, server.URL+"/v1/auth/refresh",
		map[string]any{"refreshToken": restrictedRefresh, "companyId": companyA}, "", "")
	if status != http.StatusOK {
		t.Fatalf("refresh de promoção: %d %s", status, raw)
	}
	ownerToken := asString(t, body, "accessToken")
	if companyID := nestedCompanyID(t, body); companyID == nil || *companyID != companyA {
		t.Fatalf("sessão promovida deveria ter empresa %s: %v", companyA, companyID)
	}

	// Empresa B no mesmo tenant (admin) e usuários com escopo.
	companyB := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx,
		`INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
		 VALUES ($1,$2,'11.444.777/0001-61','Empresa B','funeral','active')`,
		companyB, provisioned.TenantID); err != nil {
		t.Fatal(err)
	}
	managerEmail, managerPassword, managerID := company286CreateUser(t, admin, provisioned.TenantID, "manager", companyA)
	auditorEmail, auditorPassword, _ := company286CreateUser(t, admin, provisioned.TenantID, "auditor", companyA)
	groupID := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx,
		`INSERT INTO identity.access_group (id, tenant_id, code, name, system_group) VALUES ($1,$2,'branch_a','Filial A',false)`,
		groupID, provisioned.TenantID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx,
		`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
		 VALUES ($1,$2,'identity.company','write',$3,'all')`,
		provisioned.TenantID, groupID, companyA); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx,
		`INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id) VALUES ($1,$2,$3,NULL)`,
		provisioned.TenantID, managerID, groupID); err != nil {
		t.Fatal(err)
	}

	managerToken := company286Login(t, client, server.URL, managerEmail, managerPassword, companyA)
	auditorToken := company286Login(t, client, server.URL, auditorEmail, auditorPassword, companyA)

	branchPayload := map[string]any{"document": "11.222.333/0002-62", "name": "Filial Centro"}
	status, body, raw = company286PostJSON(t, client,
		server.URL+"/v1/identity/companies/"+companyA+"/establishments",
		managerToken, "company286-filial-a-"+uuid.NewString(),
		"11222333-0001-4000-8000-000000000081", branchPayload)
	if status != http.StatusCreated {
		t.Fatalf("filial em A: %d %s", status, raw)
	}
	if got := company286AuditCount(t, admin, provisioned.TenantID, "register_branch"); got != 1 {
		t.Fatalf("esperava 1 evento de filial, veio %d", got)
	}

	// Negado em B: 403 tipado, sem dado nem evento novo.
	status, _, raw = doAuthRequest(t, client, http.MethodPost,
		server.URL+"/v1/identity/companies/"+companyB.String()+"/establishments",
		map[string]any{"document": "11.222.333/0003-43", "name": "Filial Indevida"},
		managerToken, "company286-filial-b-"+uuid.NewString())
	if status != http.StatusForbidden || !strings.Contains(string(raw), "PERMISSION_DENIED") {
		t.Fatalf("filial em B deveria ser 403 PERMISSION_DENIED: %d %s", status, raw)
	}
	if got := company286AuditCount(t, admin, provisioned.TenantID, "register_branch"); got != 1 {
		t.Fatalf("negativa em B gerou evento: %d", got)
	}
	if got := company286EstablishmentCount(t, admin, provisioned.TenantID, companyB); got != 0 {
		t.Fatalf("negativa em B criou estabelecimento: %d", got)
	}

	// Papel sem identity.company:write.
	status, _, raw = doAuthRequest(t, client, http.MethodPost,
		server.URL+"/v1/identity/companies/"+companyA+"/establishments",
		map[string]any{"document": "11.222.333/0004-24", "name": "Filial Auditor"},
		auditorToken, "company286-filial-auditor-"+uuid.NewString())
	if status != http.StatusForbidden || !strings.Contains(string(raw), "PERMISSION_DENIED") {
		t.Fatalf("auditor deveria ser 403 PERMISSION_DENIED: %d %s", status, raw)
	}

	// Concessão apenas "own": o autorizador HTTP e a transação recusam.
	ownEmail, ownPassword, ownUserID := company286CreateUser(t, admin, provisioned.TenantID, "auditor", companyA)
	ownGroupID := uuid.Must(uuid.NewV7())
	if _, err := admin.Exec(ctx,
		`INSERT INTO identity.access_group (id, tenant_id, code, name, system_group)
		 VALUES ($1,$2,$3,'Grupo own',false)`, ownGroupID, provisioned.TenantID, "own_"+uuid.NewString()); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx,
		`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id, record_scope)
		 VALUES ($1,$2,'identity.company','write',$3,'own')`,
		provisioned.TenantID, ownGroupID, companyA); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx,
		`INSERT INTO identity.user_group (tenant_id, user_id, group_id, company_id) VALUES ($1,$2,$3,NULL)`,
		provisioned.TenantID, ownUserID, ownGroupID); err != nil {
		t.Fatal(err)
	}
	ownToken := company286Login(t, client, server.URL, ownEmail, ownPassword, companyA)
	status, _, raw = doAuthRequest(t, client, http.MethodPost,
		server.URL+"/v1/identity/companies/"+companyA+"/establishments",
		map[string]any{"document": "11.222.333/0006-96", "name": "Filial Own"},
		ownToken, "company286-filial-own-"+uuid.NewString())
	if status != http.StatusForbidden || !strings.Contains(string(raw), "RECORD_SCOPE_UNSUPPORTED") {
		t.Fatalf("concessão own deveria ser 403 RECORD_SCOPE_UNSUPPORTED: %d %s", status, raw)
	}
	if got := company286AuditCount(t, admin, provisioned.TenantID, "register_branch"); got != 1 {
		t.Fatalf("concessão own gerou evento: %d", got)
	}

	// Revogação respeitada com o mesmo token.
	if _, err := admin.Exec(ctx,
		`DELETE FROM identity.group_permission WHERE tenant_id=$1 AND group_id=$2 AND module_code='identity.company' AND action='write'`,
		provisioned.TenantID, groupID); err != nil {
		t.Fatal(err)
	}
	status, _, raw = doAuthRequest(t, client, http.MethodPost,
		server.URL+"/v1/identity/companies/"+companyA+"/establishments",
		map[string]any{"document": "11.222.333/0005-05", "name": "Filial Revogada"},
		managerToken, "company286-filial-revogada-"+uuid.NewString())
	if status != http.StatusForbidden {
		t.Fatalf("revogação deveria negar com o mesmo token: %d %s", status, raw)
	}
	if got := company286AuditCount(t, admin, provisioned.TenantID, "register_branch"); got != 1 {
		t.Fatalf("revogação gerou evento: %d", got)
	}

	// Sem PII nem valor de entrada do cliente na trilha.
	var rowJSON string
	if err := admin.QueryRow(ctx,
		`SELECT coalesce(string_agg(row_to_json(a)::text, ' '), '') FROM identity.company_registration_audit a WHERE tenant_id=$1`,
		provisioned.TenantID).Scan(&rowJSON); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{
		"11222333000181", "11222333-0001-4000-8000-000000000081",
		"11.222.333/0001-81", "Empresa Auditada Sigilosa", "Rua Sigilosa", "60000-000",
	} {
		if strings.Contains(rowJSON, forbidden) {
			t.Fatalf("trilha vazou PII/valor do cliente (%q): %s", forbidden, rowJSON)
		}
	}
	var requestIDColumn int
	if err := admin.QueryRow(ctx, `
		SELECT count(*) FROM information_schema.columns
		 WHERE table_schema='identity' AND table_name='company_registration_audit'
		   AND column_name='request_id'`).Scan(&requestIDColumn); err != nil {
		t.Fatal(err)
	}
	if requestIDColumn != 0 {
		t.Fatal("trilha não pode ter coluna request_id controlada pelo cliente")
	}

	// Mensagem do guard usa a permissão efetiva, não o papel estático.
	company286GuardMessages(t, ctx, admin, repo, client, server.URL)

	// Token do owner promovido continua autorizado na própria empresa.
	status, _, raw = doAuthRequest(t, client, http.MethodGet,
		server.URL+"/v1/identity/company", nil, ownerToken, "")
	if status != http.StatusOK || !strings.Contains(string(raw), `"hasCompany":true`) {
		t.Fatalf("GET empresa com token promovido: %d %s", status, raw)
	}
}

// company286GuardMessages prova que tenant sem matriz apta responde 409 com a
// mensagem de configurador para quem tem identity.company:write efetiva e com
// a de "peça a um administrador" para quem não tem.
func company286GuardMessages(t *testing.T, ctx context.Context, admin *pgxpool.Pool, repo *identity.Repository, client *http.Client, baseURL string) {
	t.Helper()
	tenant, err := repo.Onboard(ctx, identity.DevelopmentRequest("company286-guard-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cleanupAuth01D1Tenant(t, admin, tenant.TenantID) })
	if _, err := admin.Exec(ctx,
		`UPDATE identity.company SET document='00.000.000/0000-HML' WHERE tenant_id=$1 AND id=$2`,
		tenant.TenantID, tenant.CompanyID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx,
		`UPDATE identity.establishment SET document='00.000.000/0001-HML' WHERE tenant_id=$1 AND company_id=$2`,
		tenant.TenantID, tenant.CompanyID); err != nil {
		t.Fatal(err)
	}
	ownerPassword := "Company286-Guard-321!"
	ctxTenant := db.WithTenant(ctx, tenant.TenantID)
	bootstrap, _, err := repo.IssueCredentialToken(ctxTenant, tenant.OwnerUserID, "bootstrap", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	status, body, raw := doAuthRequest(t, client, http.MethodPost, baseURL+"/v1/auth/bootstrap/complete",
		map[string]any{"token": bootstrap, "password": ownerPassword, "companyId": tenant.CompanyID.String()}, "", "")
	if status != http.StatusOK {
		t.Fatalf("ativação do guard: %d %s", status, raw)
	}
	ownerToken := asString(t, body, "accessToken")

	status, _, raw = doAuthRequest(t, client, http.MethodGet, baseURL+"/v1/finance/titles", nil, ownerToken, "")
	if status != http.StatusConflict || !strings.Contains(string(raw), "cadastre em Configura") {
		t.Fatalf("owner deveria receber a mensagem de configurador: %d %s", status, raw)
	}

	auditorEmail, auditorPassword, _ := company286CreateUser(t, admin, tenant.TenantID, "auditor", tenant.CompanyID.String())
	auditorToken := company286Login(t, client, baseURL, auditorEmail, auditorPassword, tenant.CompanyID.String())
	status, _, raw = doAuthRequest(t, client, http.MethodGet, baseURL+"/v1/finance/titles", nil, auditorToken, "")
	if status != http.StatusConflict || !strings.Contains(string(raw), "Peça a um administrador") {
		t.Fatalf("auditor deveria receber a mensagem de administrador: %d %s", status, raw)
	}
}

func company286CreateUser(t *testing.T, admin *pgxpool.Pool, tenantID uuid.UUID, roleCode, companyID string) (email, password string, userID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	userID = uuid.Must(uuid.NewV7())
	email = roleCode + "-" + uuid.NewString() + "@company286.invalid"
	password = "Company286-User-321!"
	hash, algo, err := platformauth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	var roleID uuid.UUID
	if err := admin.QueryRow(ctx, `
		INSERT INTO identity.role (tenant_id, code, name) VALUES ($1,$2,$2)
		ON CONFLICT (tenant_id, code) DO UPDATE SET name = EXCLUDED.name
		RETURNING id`, tenantID, roleCode).Scan(&roleID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `
		INSERT INTO identity.app_user (id, tenant_id, email, name, status, password_hash, password_algo, auth_subject)
		VALUES ($1,$2,$3,$4,'active',$5,$6,$7)`,
		userID, tenantID, email, "Usuário "+roleCode, hash, algo, userID.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx,
		`INSERT INTO identity.user_role (tenant_id, user_id, role_id) VALUES ($1,$2,$3)`,
		tenantID, userID, roleID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `SELECT identity.seed_rbac_groups($1)`, tenantID); err != nil {
		t.Fatal(err)
	}
	if companyID != "" {
		if _, err := admin.Exec(ctx,
			`INSERT INTO identity.user_company (tenant_id, user_id, company_id) VALUES ($1,$2,$3)`,
			tenantID, userID, companyID); err != nil {
			t.Fatal(err)
		}
	}
	return email, password, userID
}

func company286PostJSON(t *testing.T, client *http.Client, url, token, idempotencyKey, requestID string, payload map[string]any) (int, map[string]any, []byte) {
	t.Helper()
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if idempotencyKey != "" {
		request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	if requestID != "" {
		request.Header.Set("X-Request-Id", requestID)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return response.StatusCode, parsed, raw
}

func company286Login(t *testing.T, client *http.Client, baseURL, email, password, companyID string) string {
	t.Helper()
	status, body, raw := doAuthRequest(t, client, http.MethodPost, baseURL+"/v1/auth/login",
		map[string]any{"email": email, "password": password, "companyId": companyID}, "", "")
	if status != http.StatusOK {
		t.Fatalf("login de %s: %d %s", email, status, raw)
	}
	return asString(t, body, "accessToken")
}

func company286AuditCount(t *testing.T, admin *pgxpool.Pool, tenantID uuid.UUID, operation string) int {
	t.Helper()
	var count int
	if err := admin.QueryRow(context.Background(),
		`SELECT count(*) FROM identity.company_registration_audit WHERE tenant_id=$1 AND operation=$2`,
		tenantID, operation).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func company286EstablishmentCount(t *testing.T, admin *pgxpool.Pool, tenantID, companyID uuid.UUID) int {
	t.Helper()
	var count int
	if err := admin.QueryRow(context.Background(),
		`SELECT count(*) FROM identity.establishment WHERE tenant_id=$1 AND company_id=$2`,
		tenantID, companyID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func nestedCompanyID(t *testing.T, body map[string]any) *string {
	t.Helper()
	user, ok := body["user"].(map[string]any)
	if !ok {
		return nil
	}
	value, ok := user["companyId"]
	if !ok || value == nil {
		return nil
	}
	companyID, ok := value.(string)
	if !ok || companyID == "" {
		return nil
	}
	return &companyID
}
