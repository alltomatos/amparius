package identity_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/catalog"
	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/funeral"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/modules/inventory"
	"github.com/alltomatos/amparius/internal/modules/party"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
)

// TestCompany02ABootstrapWithoutCompany cobre a sub-fatia #260-A2 (parecer de
// 5810527, itens 1-6) em PostgreSQL real com o papel amparius_app:
// provisionamento sem empresa, sessão restrita, bloqueio central dos módulos,
// vínculo do gestor, refresh sem novo login e usuário sem vínculo.
func TestCompany02ABootstrapWithoutCompany(t *testing.T) {
	f := newLoginFixture(t)
	password := "Company02A-Owner-321!"
	email := "owner-" + uuid.NewString() + "@company02a.invalid"

	// Emissor e Gate reais compartilhados por login e roteador (o fixture não
	// expõe o issuer que usa em f.service).
	keys, err := platformauth.NewEnvKeyProvider(testSigningSeed(t), "kid-test", "", "")
	if err != nil {
		t.Fatalf("chaves: %v", err)
	}
	issuer, err := platformauth.NewTenantIssuer(keys, time.Minute)
	if err != nil {
		t.Fatalf("issuer: %v", err)
	}
	policy, err := platformauth.DefaultRolePolicy()
	if err != nil {
		t.Fatalf("policy: %v", err)
	}
	loginService := identity.NewLoginService(f.repo, issuer)
	authenticator, err := platformauth.NewService(issuer, nil, f.repo, f.repo, policy, slog.Default(), platformauth.MFAPolicyDisabled)
	if err != nil {
		t.Fatalf("platformauth.Service: %v", err)
	}
	authenticator.SetEffectivePermissions(f.repo)

	// 1) Provisionamento de tenant e gestor SEM empresa.
	request := identity.TenantProvisionRequest{
		OnboardingKey:  "company02a-" + uuid.NewString(),
		TenantName:     "Tenant Sem Empresa",
		TenantDocument: "PROV-" + uuid.NewString(),
		OwnerEmail:     email,
		OwnerName:      "Gestor Sem Empresa",
	}
	provisioned, err := f.repo.OnboardWithoutCompany(f.ctx, request)
	if err != nil {
		t.Fatalf("provisionar tenant sem empresa: %v", err)
	}
	if provisioned.TenantID == uuid.Nil || provisioned.OwnerUserID == uuid.Nil {
		t.Fatalf("provisionamento incompleto: %+v", provisioned)
	}
	f.tenantIDs = append(f.tenantIDs, provisioned.TenantID)

	t.Run("replay da mesma chave devolve o mesmo tenant", func(t *testing.T) {
		again, err := f.repo.OnboardWithoutCompany(f.ctx, request)
		if err != nil {
			t.Fatalf("replay: %v", err)
		}
		if again.TenantID != provisioned.TenantID || again.OwnerUserID != provisioned.OwnerUserID {
			t.Fatalf("replay criou outro tenant/owner: %+v", again)
		}
	})
	t.Run("mesma chave com payload diferente conflita", func(t *testing.T) {
		changed := request
		changed.TenantName = "Outro Tenant"
		if _, err := f.repo.OnboardWithoutCompany(f.ctx, changed); !errors.Is(err, identity.ErrIdempotencyConflict) {
			t.Fatalf("esperava ErrIdempotencyConflict, obteve %v", err)
		}
	})
	t.Run("estado inicial sem empresa, estabelecimento nem vínculo", func(t *testing.T) {
		var companies, establishments, links int
		if err := f.adminPool.QueryRow(f.ctx,
			`SELECT (SELECT count(*) FROM identity.company WHERE tenant_id=$1),
			        (SELECT count(*) FROM identity.establishment WHERE tenant_id=$1),
			        (SELECT count(*) FROM identity.user_company WHERE tenant_id=$1)`,
			provisioned.TenantID).Scan(&companies, &establishments, &links); err != nil {
			t.Fatal(err)
		}
		if companies != 0 || establishments != 0 || links != 0 {
			t.Fatalf("tenant deveria nascer sem empresa/estabelecimento/vínculo, veio %d/%d/%d", companies, establishments, links)
		}
		var groupLinks int
		if err := f.adminPool.QueryRow(f.ctx,
			`SELECT count(*) FROM identity.user_group WHERE tenant_id=$1 AND user_id=$2`,
			provisioned.TenantID, provisioned.OwnerUserID).Scan(&groupLinks); err != nil {
			t.Fatal(err)
		}
		if groupLinks != 1 {
			t.Fatalf("owner deveria estar no grupo owner, encontrou %d vínculos", groupLinks)
		}
	})

	// Replay não roda a semente: revoga o vínculo do gestor de B, repete a
	// mesma chave e prova que o vínculo revogado continua revogado.
	tenantB, requestB := provisionCompany02ATenant(t, f, "company02a-b")
	if _, err := f.adminPool.Exec(f.ctx,
		`DELETE FROM identity.user_group WHERE tenant_id=$1 AND user_id=$2`,
		tenantB.TenantID, tenantB.OwnerUserID); err != nil {
		t.Fatalf("revogar vínculo de B: %v", err)
	}
	var linksBefore int
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT count(*) FROM identity.user_group WHERE tenant_id=$1`, tenantB.TenantID).Scan(&linksBefore); err != nil {
		t.Fatal(err)
	}
	replayB, err := f.repo.OnboardWithoutCompany(f.ctx, requestB)
	if err != nil {
		t.Fatalf("replay de B: %v", err)
	}
	if replayB.TenantID != tenantB.TenantID || replayB.OwnerUserID != tenantB.OwnerUserID {
		t.Fatalf("replay de B devolveu outro registro: %+v", replayB)
	}
	var linksAfter int
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT count(*) FROM identity.user_group WHERE tenant_id=$1`, tenantB.TenantID).Scan(&linksAfter); err != nil {
		t.Fatal(err)
	}
	if linksBefore != 0 || linksAfter != 0 {
		t.Fatalf("replay ressuscitou vínculo revogado: antes=%d depois=%d", linksBefore, linksAfter)
	}

	// Cria um auditor (identity.company:read, sem write) antes do cadastro,
	// para provar a mensagem própria de quem não pode configurar.
	auditorEmail := "auditor-" + uuid.NewString() + "@company02a.invalid"
	auditorID := createCompany02AUser(t, f, provisioned.TenantID, auditorEmail, "auditor")
	auditorPassword := company02AUserPassword

	// 2) Ativação do owner em sessão restrita.
	ctxTenant := db.WithTenant(f.ctx, provisioned.TenantID)
	token, _, err := f.repo.IssueCredentialToken(ctxTenant, provisioned.OwnerUserID, "bootstrap", time.Hour)
	if err != nil {
		t.Fatalf("emitir token de bootstrap: %v", err)
	}
	restricted, err := loginService.CompleteBootstrap(ctxTenant, token, password, uuid.Nil)
	if err != nil {
		t.Fatalf("ativar em sessão restrita: %v", err)
	}
	if restricted.CompanyID != uuid.Nil {
		t.Fatalf("sessão restrita deveria vir sem empresa, veio %s", restricted.CompanyID)
	}
	assertCompany02ARestrictedPermissions(t, restricted.Permissions)

	// 3) Login de tenant sem empresa também emite sessão restrita.
	loginRestricted, err := loginService.Login(f.ctx, email, password, uuid.Nil, "10.20.30.40")
	if err != nil {
		t.Fatalf("login restrito: %v", err)
	}
	if loginRestricted.CompanyID != uuid.Nil {
		t.Fatalf("login deveria ser restrito, veio empresa %s", loginRestricted.CompanyID)
	}
	ownerPrincipal, err := authenticator.Authenticate(f.ctx, "Bearer "+loginRestricted.AccessToken)
	if err != nil {
		t.Fatalf("autenticar token restrito: %v", err)
	}
	if ownerPrincipal.CompanyID != uuid.Nil || ownerPrincipal.TenantID != provisioned.TenantID {
		t.Fatalf("principal restrito inesperado: %+v", ownerPrincipal)
	}

	// Refresh restrito: três rodadas, sempre sem empresa e somente com as duas
	// permissões de Empresa (o refresh aplica o mesmo filtro do login).
	refreshToken := loginRestricted.RefreshToken
	for round := 0; round < 3; round++ {
		rotated, err := loginService.Refresh(f.ctx, refreshToken, nil, fmt.Sprintf("company02a-restricted-%d-%s", round, uuid.NewString()))
		if err != nil {
			t.Fatalf("refresh restrito rodada %d: %v", round+1, err)
		}
		if rotated.CompanyID != uuid.Nil {
			t.Fatalf("refresh restrito rodada %d promoveu sem empresa: %s", round+1, rotated.CompanyID)
		}
		assertCompany02ARestrictedPermissions(t, rotated.Permissions)
		refreshToken = rotated.RefreshToken
	}

	// Login do auditor (tem read global, não write) — mesma sessão restrita.
	auditorSession, err := loginService.Login(f.ctx, auditorEmail, auditorPassword, uuid.Nil, "10.20.30.41")
	if err != nil {
		t.Fatalf("login do auditor restrito: %v", err)
	}
	if auditorSession.CompanyID != uuid.Nil {
		t.Fatalf("auditor deveria estar restrito, veio empresa %s", auditorSession.CompanyID)
	}

	// 4) Bloqueio central no roteador real: toda rota operacional publicada
	// (finance, funeral, inventory, party, catalog; cemetery/cremation não
	// existem no roteador atual) responde 409 com sessão restrita.
	router := buildCompany02ARouter(t, f, authenticator, loginService)
	restrictedLoginRec := company02ARequest(router, http.MethodPost, "/v1/auth/login", "",
		`{"email":"`+email+`","password":"`+password+`"}`, "")
	if restrictedLoginRec.Code != http.StatusOK {
		t.Fatalf("login HTTP restrito: %d %s", restrictedLoginRec.Code, restrictedLoginRec.Body.String())
	}
	assertCompany02ALoginShape(t, restrictedLoginRec, true)

	operational := []struct{ method, path, body string }{
		{http.MethodGet, "/v1/finance/titles", ""},
		{http.MethodPost, "/v1/finance/titles", `{}`},
		{http.MethodGet, "/v1/funeral/agenda", ""},
		{http.MethodPost, "/v1/funeral/contracts/" + uuid.NewString() + "/journey", `{}`},
		{http.MethodGet, "/v1/inventory/balance", ""},
		{http.MethodPost, "/v1/inventory/entries", `{}`},
		{http.MethodGet, "/v1/legal-entities", ""},
		{http.MethodPost, "/v1/legal-entities", `{}`},
		{http.MethodGet, "/v1/catalog/items", ""},
		{http.MethodPost, "/v1/catalog/items", `{}`},
	}
	for _, route := range operational {
		rec := company02ARequest(router, route.method, route.path, loginRestricted.AccessToken, route.body, "")
		if rec.Code != http.StatusConflict {
			t.Fatalf("%s %s: status %d, esperava 409 (corpo %s)", route.method, route.path, rec.Code, rec.Body.String())
		}
		if code := company02AErrorCode(t, rec); code != "TENANT_COMPANY_NOT_REGISTERED" {
			t.Fatalf("%s %s: code %q, esperava TENANT_COMPANY_NOT_REGISTERED", route.method, route.path, code)
		}
		if !strings.Contains(rec.Body.String(), "cadastre em Configura") {
			t.Fatalf("%s %s: mensagem do gestor ausente: %s", route.method, route.path, rec.Body.String())
		}
	}

	rec := company02ARequest(router, http.MethodGet, "/v1/identity/company", loginRestricted.AccessToken, "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hasCompany":false`) {
		t.Fatalf("GET /v1/identity/company restrito: %d %s", rec.Code, rec.Body.String())
	}
	rec = company02ARequest(router, http.MethodGet, "/v1/users/me/ui-preference", loginRestricted.AccessToken, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("preferência de UI restrita: %d %s", rec.Code, rec.Body.String())
	}

	// Auditor: não configura a empresa (403 tipado) e recebe a mensagem de
	// quem precisa pedir a um administrador nas rotas operacionais.
	rec = company02ARequest(router, http.MethodPost, "/v1/identity/companies", auditorSession.AccessToken,
		`{"document":"11.222.333/0001-81","name":"X","kind":"funeral"}`, "auditor-sem-write")
	if rec.Code != http.StatusForbidden || company02AErrorCode(t, rec) != "PERMISSION_DENIED" {
		t.Fatalf("auditor cadastrando empresa: %d %s", rec.Code, rec.Body.String())
	}
	rec = company02ARequest(router, http.MethodGet, "/v1/finance/titles", auditorSession.AccessToken, "", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "Peça a um administrador") {
		t.Fatalf("auditor em rota operacional: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), email) {
		t.Fatalf("mensagem não pode vazar dado de usuário: %s", rec.Body.String())
	}

	// 5) Cadastro da primeira matriz vincula o gestor na mesma transação.
	companyResult, err := f.repo.RegisterCompany(ctxTenant, "company02a-empresa-"+uuid.NewString(), identity.RegisterCompanyInput{
		Document:     "11.222.333/0001-81",
		Name:         "Empresa Sem Empresa",
		Kind:         "funeral",
		ActingUserID: provisioned.OwnerUserID,
		Origin:       identity.AuditOriginAPI,
	})
	if err != nil {
		t.Fatalf("cadastrar matriz: %v", err)
	}
	var ownerLinks int
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT count(*) FROM identity.user_company WHERE tenant_id=$1 AND user_id=$2 AND company_id=$3`,
		provisioned.TenantID, provisioned.OwnerUserID, companyResult.CompanyID).Scan(&ownerLinks); err != nil {
		t.Fatal(err)
	}
	if ownerLinks != 1 {
		t.Fatalf("gestor deveria estar vinculado à matriz, encontrou %d", ownerLinks)
	}
	var auditorCompanyLinks int
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT count(*) FROM identity.user_company WHERE tenant_id=$1 AND user_id=$2`,
		provisioned.TenantID, auditorID).Scan(&auditorCompanyLinks); err != nil {
		t.Fatal(err)
	}
	if auditorCompanyLinks != 0 {
		t.Fatalf("auditor não pode ganhar vínculo de empresa pelo cadastro de outro usuário")
	}

	// 6) Refresh sem novo login promove a sessão para escopo de empresa.
	promoted, err := loginService.Refresh(f.ctx, refreshToken, nil, "company02a-refresh-"+uuid.NewString())
	if err != nil {
		t.Fatalf("refresh de promoção: %v", err)
	}
	if promoted.CompanyID != companyResult.CompanyID {
		t.Fatalf("refresh deveria promover para %s, veio %s", companyResult.CompanyID, promoted.CompanyID)
	}
	if !company02AContains(promoted.Permissions, "finance:read") {
		t.Fatalf("sessão promovida deveria trazer permissions da empresa, veio %v", promoted.Permissions)
	}
	promotedLoginRec := company02ARequest(router, http.MethodPost, "/v1/auth/login", "",
		`{"email":"`+email+`","password":"`+password+`"}`, "")
	if promotedLoginRec.Code != http.StatusOK {
		t.Fatalf("login HTTP após cadastro: %d %s", promotedLoginRec.Code, promotedLoginRec.Body.String())
	}
	assertCompany02ALoginShape(t, promotedLoginRec, false)

	// Outro usuário do mesmo tenant, sem vínculo de empresa, continua restrito
	// depois da matriz (não herda a empresa do gestor que cadastrou).
	auditorRestricted, err := loginService.Refresh(f.ctx, auditorSession.RefreshToken, nil, "company02a-auditor-"+uuid.NewString())
	if err != nil {
		t.Fatalf("refresh do auditor após a matriz: %v", err)
	}
	if auditorRestricted.CompanyID != uuid.Nil {
		t.Fatalf("auditor sem vínculo não pode ser promovido, veio %s", auditorRestricted.CompanyID)
	}
	if len(auditorRestricted.Permissions) != 1 || !company02AContains(auditorRestricted.Permissions, "identity.company:read") {
		t.Fatalf("refresh do auditor deveria declarar só identity.company:read, veio %v", auditorRestricted.Permissions)
	}

	// Replay com a mesma chave, promoção concorrente e revogação.
	tenantC, _ := provisionCompany02ATenant(t, f, "company02a-c")
	ctxC := db.WithTenant(f.ctx, tenantC.TenantID)
	tokenC, _, err := f.repo.IssueCredentialToken(ctxC, tenantC.OwnerUserID, "bootstrap", time.Hour)
	if err != nil {
		t.Fatalf("token de bootstrap de C: %v", err)
	}
	restrictedC, err := loginService.CompleteBootstrap(ctxC, tokenC, password, uuid.Nil)
	if err != nil {
		t.Fatalf("ativação de C: %v", err)
	}
	replayKey := "company02a-replay-" + uuid.NewString()
	first, err := loginService.Refresh(f.ctx, restrictedC.RefreshToken, nil, replayKey)
	if err != nil {
		t.Fatalf("refresh de replay de C: %v", err)
	}
	second, err := loginService.Refresh(f.ctx, restrictedC.RefreshToken, nil, replayKey)
	if err != nil {
		t.Fatalf("replay do refresh de C: %v", err)
	}
	if first.AccessToken != second.AccessToken || first.RefreshToken != second.RefreshToken {
		t.Fatalf("replay com a mesma chave deveria devolver o mesmo par")
	}
	assertCompany02ARestrictedPermissions(t, first.Permissions)

	companyC, err := f.repo.RegisterCompany(ctxC, "company02a-c-empresa-"+uuid.NewString(), identity.RegisterCompanyInput{
		Document:     "11.222.333/0001-81",
		Name:         "Empresa C",
		Kind:         "funeral",
		ActingUserID: tenantC.OwnerUserID,
		Origin:       identity.AuditOriginAPI,
	})
	if err != nil {
		t.Fatalf("cadastrar empresa de C: %v", err)
	}

	type refreshRaceResult struct {
		session identity.SessionResult
		err     error
	}
	results := make(chan refreshRaceResult, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			session, err := loginService.Refresh(f.ctx, first.RefreshToken, nil, fmt.Sprintf("company02a-race-%d-%s", i, uuid.NewString()))
			results <- refreshRaceResult{session: session, err: err}
		}(i)
	}
	wg.Wait()
	close(results)
	var winners, races int
	var winner identity.SessionResult
	for result := range results {
		switch {
		case result.err == nil:
			winners++
			winner = result.session
		case errors.Is(result.err, identity.ErrRefreshRace):
			races++
		default:
			t.Fatalf("erro inesperado na promoção concorrente: %v", result.err)
		}
	}
	if winners != 1 || races != 1 {
		t.Fatalf("promoção concorrente: winners=%d races=%d", winners, races)
	}
	if winner.CompanyID != companyC.CompanyID {
		t.Fatalf("vencedor deveria promover para %s, veio %s", companyC.CompanyID, winner.CompanyID)
	}
	// A perdedora da corrida não revoga a família (ADR 0048, emenda de
	// 13/12/2026): o token do vencedor continua utilizável.
	if _, err := loginService.Refresh(f.ctx, winner.RefreshToken, nil, "company02a-race-post-"+uuid.NewString()); err != nil {
		t.Fatalf("token da vencedora deveria continuar utilizável após a corrida: %v", err)
	}
	rec = company02ARequest(router, http.MethodGet, "/v1/identity/company", promoted.AccessToken, "", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hasCompany":true`) {
		t.Fatalf("GET empresa após cadastro: %d %s", rec.Code, rec.Body.String())
	}
	rec = company02ARequest(router, http.MethodGet, "/v1/finance/titles", promoted.AccessToken, "", "")
	if rec.Code == http.StatusConflict {
		t.Fatalf("sessão promovida não pode continuar bloqueada: %d %s", rec.Code, rec.Body.String())
	}

	// 7) Usuário sem vínculo em tenant que JÁ tem empresa continua sem acesso.
	semVinculoEmail := "semvinculo-" + uuid.NewString() + "@company02a.invalid"
	createCompany02AUser(t, f, provisioned.TenantID, semVinculoEmail, "auditor")
	if _, err := loginService.Login(f.ctx, semVinculoEmail, company02AUserPassword, uuid.Nil, "10.20.30.42"); !errors.Is(err, identity.ErrCompanyNotAllowed) {
		t.Fatalf("usuário sem vínculo em tenant com empresa deveria ser negado, obteve %v", err)
	}

	// 8) Tenant preexistente sem empresa (fora do provisionamento novo) também
	// entra em sessão restrita — o predicado é TenantHasCompany.
	preexistingTenant, preexistingEmail := createCompany02APreexistingTenant(t, f)
	f.tenantIDs = append(f.tenantIDs, preexistingTenant)
	preexistingSession, err := loginService.Login(f.ctx, preexistingEmail, company02AUserPassword, uuid.Nil, "10.20.30.43")
	if err != nil {
		t.Fatalf("login de tenant preexistente sem empresa: %v", err)
	}
	if preexistingSession.CompanyID != uuid.Nil {
		t.Fatalf("tenant preexistente sem empresa deveria ser restrito, veio %s", preexistingSession.CompanyID)
	}

	// 9) "Sair" funciona na sessão restrita (rota de autosserviço permitida).
	rec = company02ARequest(router, http.MethodPost, "/v1/auth/logout", auditorSession.AccessToken,
		`{"refreshToken":"`+auditorSession.RefreshToken+`"}`, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("logout restrito: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := loginService.Refresh(f.ctx, auditorSession.RefreshToken, nil, "company02a-pos-logout-"+uuid.NewString()); !errors.Is(err, identity.ErrRefreshInvalid) {
		t.Fatalf("refresh após logout deveria falhar com ErrRefreshInvalid, obteve %v", err)
	}
}

const company02AUserPassword = "Company02A-User-321!"

func buildCompany02ARouter(t *testing.T, f *loginFixture, authenticator *platformauth.Service, loginService *identity.LoginService) http.Handler {
	t.Helper()
	routes := make([]httpserver.AuthenticatedRoute, 0, 32)
	routes = append(routes, finance.AuthenticatedRoutes(nil, nil)...)
	routes = append(routes, funeral.AuthenticatedRoutes(nil)...)
	routes = append(routes, funeral.AgendaAuthenticatedRoute(nil, nil))
	routes = append(routes, inventory.AuthenticatedRoutes(nil)...)
	routes = append(routes, party.LegalEntityAuthenticatedRoutes(nil, nil)...)
	routes = append(routes, catalog.AuthenticatedRoutes(nil)...)
	for i := range routes {
		if routes[i].AllowWithoutCompany {
			continue
		}
		routes[i].Handler = identity.RequireTenantCompany(f.repo, authenticator, routes[i].Handler)
	}
	routes = append(routes, identity.CompanyRoutes(f.repo, authenticator)...)
	selfService := identity.SelfServiceLoginRoutes(loginService)
	selfService = append(selfService, identity.SelfServiceUIPreferenceRoutes(f.repo)...)

	server := httpserver.New(slog.Default(), httpserver.Options{
		Authenticator:       authenticator,
		AuthenticatedRoutes: routes,
		SelfServiceRoutes:   selfService,
		PublicRoutes:        identity.PublicLoginRoutes(loginService, nil),
	})
	t.Cleanup(server.Close)
	return server.Handler()
}

func company02ARequest(handler http.Handler, method, path, token, body, idempotencyKey string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if idempotencyKey != "" {
		request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	return rec
}

func company02AErrorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var payload struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("resposta não é JSON: %v (%s)", err, rec.Body.String())
	}
	return payload.Code
}

func assertCompany02ARestrictedPermissions(t *testing.T, permissions []string) {
	t.Helper()
	if len(permissions) != 2 ||
		!company02AContains(permissions, "identity.company:read") ||
		!company02AContains(permissions, "identity.company:write") {
		t.Fatalf("sessão restrita deveria declarar só identity.company:read/write, veio %v", permissions)
	}
}

func company02AContains(list []string, item string) bool {
	for _, value := range list {
		if value == item {
			return true
		}
	}
	return false
}

// assertCompany02ALoginShape confere o envelope HTTP de login para a sessão
// restrita (companyId null, restricted true, só as duas permissões de Empresa)
// e para a sessão já promovida (companyId preenchido, restricted false).
func assertCompany02ALoginShape(t *testing.T, rec *httptest.ResponseRecorder, wantRestricted bool) {
	t.Helper()
	var payload struct {
		User struct {
			CompanyID   *string  `json:"companyId"`
			Restricted  bool     `json:"restricted"`
			Permissions []string `json:"effectivePermissions"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("login não é JSON: %v (%s)", err, rec.Body.String())
	}
	if payload.User.Restricted != wantRestricted {
		t.Fatalf("restricted=%v, esperava %v (%s)", payload.User.Restricted, wantRestricted, rec.Body.String())
	}
	if wantRestricted {
		if payload.User.CompanyID != nil {
			t.Fatalf("companyId deveria ser null na sessão restrita, veio %q", *payload.User.CompanyID)
		}
		if len(payload.User.Permissions) != 2 {
			t.Fatalf("sessão restrita deveria declarar só 2 permissões, veio %v", payload.User.Permissions)
		}
		return
	}
	if payload.User.CompanyID == nil || *payload.User.CompanyID == "" {
		t.Fatalf("sessão promovida deveria trazer companyId (%s)", rec.Body.String())
	}
	if len(payload.User.Permissions) <= 2 {
		t.Fatalf("sessão promovida deveria trazer permissões da empresa, veio %v", payload.User.Permissions)
	}
}

// provisionCompany02ATenant provisiona tenant+gestor sem empresa para os
// cenários auxiliares (replay/revogação, promoção concorrente).
func provisionCompany02ATenant(t *testing.T, f *loginFixture, label string) (identity.TenantProvisionResult, identity.TenantProvisionRequest) {
	t.Helper()
	request := identity.TenantProvisionRequest{
		OnboardingKey:  label + "-" + uuid.NewString(),
		TenantName:     "Tenant " + label,
		TenantDocument: "PROV-" + uuid.NewString(),
		OwnerEmail:     label + "-" + uuid.NewString() + "@company02a.invalid",
		OwnerName:      "Gestor " + label,
	}
	result, err := f.repo.OnboardWithoutCompany(f.ctx, request)
	if err != nil {
		t.Fatalf("provisionar %s: %v", label, err)
	}
	if result.TenantID == uuid.Nil {
		t.Fatalf("provisionamento %s incompleto", label)
	}
	f.tenantIDs = append(f.tenantIDs, result.TenantID)
	return result, request
}

// createCompany02AUser cria usuário ativo com senha, papel informado e vínculo
// de grupo (sem vínculo de empresa). Usa o pool administrativo apenas para
// fixture; o código sob teste continua em amparius_app.
func createCompany02AUser(t *testing.T, f *loginFixture, tenantID uuid.UUID, email, roleCode string) uuid.UUID {
	t.Helper()
	userID := uuid.Must(uuid.NewV7())
	hash, algo, err := platformauth.HashPassword(company02AUserPassword)
	if err != nil {
		t.Fatalf("hash de senha: %v", err)
	}
	var roleID uuid.UUID
	err = f.adminPool.QueryRow(f.ctx, `
		INSERT INTO identity.role (tenant_id, code, name)
		VALUES ($1, $2, $2)
		ON CONFLICT (tenant_id, code) DO UPDATE SET name = EXCLUDED.name
		RETURNING id`, tenantID, roleCode).Scan(&roleID)
	if err != nil {
		t.Fatalf("criar papel %s: %v", roleCode, err)
	}
	if _, err := f.adminPool.Exec(f.ctx, `
		INSERT INTO identity.app_user (id, tenant_id, email, name, status, password_hash, password_algo, auth_subject)
		VALUES ($1, $2, $3, $4, 'active', $5, $6, $7)`,
		userID, tenantID, email, "Usuário "+roleCode, hash, algo, userID.String()); err != nil {
		t.Fatalf("criar usuário: %v", err)
	}
	if _, err := f.adminPool.Exec(f.ctx,
		`INSERT INTO identity.user_role (tenant_id, user_id, role_id) VALUES ($1, $2, $3)`,
		tenantID, userID, roleID); err != nil {
		t.Fatalf("vincular papel: %v", err)
	}
	if _, err := f.adminPool.Exec(f.ctx,
		`SELECT identity.seed_rbac_groups($1)`, tenantID); err != nil {
		t.Fatalf("aplicar semente: %v", err)
	}
	return userID
}

// createCompany02APreexistingTenant simula um tenant antigo, criado fora do
// provisionamento novo, com gestor ativo e semente, mas sem empresa.
func createCompany02APreexistingTenant(t *testing.T, f *loginFixture) (uuid.UUID, string) {
	t.Helper()
	tenantID := uuid.Must(uuid.NewV7())
	userID := uuid.Must(uuid.NewV7())
	email := "legado-" + uuid.NewString() + "@company02a.invalid"
	hash, algo, err := platformauth.HashPassword(company02AUserPassword)
	if err != nil {
		t.Fatalf("hash de senha: %v", err)
	}
	if _, err := f.adminPool.Exec(f.ctx, `
		INSERT INTO identity.tenant (id, name, document, regime, status)
		VALUES ($1, 'Tenant Legado Sem Empresa', $2, 'simples_nacional', 'active')`,
		tenantID, "LEGADO-"+uuid.NewString()); err != nil {
		t.Fatalf("criar tenant legado: %v", err)
	}
	if _, err := f.adminPool.Exec(f.ctx, `
		INSERT INTO identity.app_user (id, tenant_id, email, name, status, password_hash, password_algo, auth_subject)
		VALUES ($1, $2, $3, 'Gestor Legado', 'active', $4, $5, $6)`,
		userID, tenantID, email, hash, algo, userID.String()); err != nil {
		t.Fatalf("criar gestor legado: %v", err)
	}
	if _, err := f.adminPool.Exec(f.ctx, `
		INSERT INTO identity.role (tenant_id, code, name) VALUES ($1, 'owner', 'Proprietario')`, tenantID); err != nil {
		t.Fatalf("criar papel owner: %v", err)
	}
	if _, err := f.adminPool.Exec(f.ctx, `
		INSERT INTO identity.user_role (tenant_id, user_id, role_id)
		SELECT $1, $2, id FROM identity.role WHERE tenant_id=$1 AND code='owner'`, tenantID, userID); err != nil {
		t.Fatalf("vincular papel legado: %v", err)
	}
	if _, err := f.adminPool.Exec(f.ctx, `SELECT identity.seed_rbac_groups($1)`, tenantID); err != nil {
		t.Fatalf("aplicar semente legada: %v", err)
	}
	return tenantID, email
}
