package help

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/alltomatos/amparius/internal/platform/readiness"
	"github.com/google/uuid"
)

// repoDistHelp aponta para dist/help gerado por `node scripts/help/build.mjs`
// na raiz do repositório. O CI do job Go roda esse comando antes de `go test`
// (ver .github/workflows/ci.yml); localmente é preciso gerar o artefato uma
// vez antes de rodar estes testes.
func repoDistHelp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "dist", "help"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "index.json")); err != nil {
		t.Skipf("dist/help não gerado (rode node scripts/help/build.mjs): %v", err)
	}
	return dir
}

// fixedGate é um auth.Gate mínimo para os testes HTTP: qualquer bearer não
// vazio autentica como o principal fixo; ajuda não exige Permission de
// negócio, então Allows nunca é exercitado pelas rotas deste pacote.
type fixedGate struct{ principal platformauth.Principal }

func (g fixedGate) Authenticate(_ context.Context, authorization string) (platformauth.Principal, error) {
	if authorization == "" {
		return platformauth.Principal{}, platformauth.ErrInvalidBearer
	}
	return g.principal, nil
}

func (fixedGate) Allows(platformauth.Principal, platformauth.Permission) bool { return true }

func testPrincipal() platformauth.Principal {
	return platformauth.Principal{
		Subject:          "user@example.com",
		UserID:           uuid.Must(uuid.NewRandom()),
		TenantID:         uuid.Must(uuid.NewRandom()),
		CompanyID:        uuid.Must(uuid.NewRandom()),
		Roles:            []string{"manager"},
		MFAAuthenticated: true,
	}
}

func helpMux(t *testing.T, loader Loader) http.Handler {
	t.Helper()
	gate := fixedGate{principal: testPrincipal()}
	mux := http.NewServeMux()
	for _, route := range SelfServiceRoutes(loader) {
		mux.Handle(route.Pattern, platformauth.RequireAuthenticated(gate, nil)(route.Handler))
	}
	return mux
}

func authedRequest(method, target string) *http.Request {
	r := httptest.NewRequest(method, target, nil)
	r.Header.Set("Authorization", "Bearer token")
	return r
}

func TestHelpHTTP_GetByID(t *testing.T) {
	loader := NewStaticLoader(repoDistHelp(t))
	if _, err := loader.Catalog(); err != nil {
		t.Fatalf("catálogo não carregou: %v", err)
	}
	mux := helpMux(t, loader)

	t.Run("401 sem token", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/help/administracao-acessos-rbac", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status %d, esperado 401: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("200 contrato da página (AC-10)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(http.MethodGet, "/v1/help/administracao-acessos-rbac"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("ETag") == "" {
			t.Fatal("ETag ausente")
		}
		if rec.Header().Get("X-Help-Index-Version") == "" {
			t.Fatal("X-Help-Index-Version ausente")
		}
		var page struct {
			HelpID   string `json:"helpId"`
			Title    string `json:"title"`
			Version  int    `json:"version"`
			App      string `json:"app"`
			ScreenID string `json:"screenId"`
			Related  []any  `json:"related"`
			Sections []struct {
				Heading string `json:"heading"`
			} `json:"sections"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatalf("corpo não é JSON do contrato: %v: %s", err, rec.Body.String())
		}
		if page.HelpID != "administracao-acessos-rbac" {
			t.Fatalf("helpId = %q", page.HelpID)
		}
		if page.App != "erp-web" {
			t.Fatalf("app = %q", page.App)
		}
		if page.ScreenID != "erp.access.groups" {
			t.Fatalf("screenId = %q", page.ScreenID)
		}
		if page.Version < 1 {
			t.Fatalf("version = %d", page.Version)
		}
		if len(page.Sections) != 8 {
			t.Fatalf("esperado 8 seções fixas, veio %d", len(page.Sections))
		}
		wantHeadings := []string{"Propósito", "Quando usar", "Campos", "Ações", "Estados", "Erros", "Permissões", "Telas relacionadas"}
		for i, want := range wantHeadings {
			if page.Sections[i].Heading != want {
				t.Fatalf("seção %d = %q, esperado %q", i, page.Sections[i].Heading, want)
			}
		}
	})

	t.Run("304 com If-None-Match (AC-11)", func(t *testing.T) {
		rec1 := httptest.NewRecorder()
		mux.ServeHTTP(rec1, authedRequest(http.MethodGet, "/v1/help/administracao-acessos-rbac"))
		etag := rec1.Header().Get("ETag")
		if etag == "" {
			t.Fatal("ETag ausente na primeira resposta")
		}
		rec2 := httptest.NewRecorder()
		req := authedRequest(http.MethodGet, "/v1/help/administracao-acessos-rbac")
		req.Header.Set("If-None-Match", etag)
		mux.ServeHTTP(rec2, req)
		if rec2.Code != http.StatusNotModified {
			t.Fatalf("status %d, esperado 304: %s", rec2.Code, rec2.Body.String())
		}
		if rec2.Body.Len() != 0 {
			t.Fatalf("304 com corpo: %q", rec2.Body.String())
		}
	})

	t.Run("400 HELP_INVALID_ID (AC-13)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(http.MethodGet, "/v1/help/AB"))
		assertErrorBody(t, rec, http.StatusBadRequest, "HELP_INVALID_ID")
	})

	t.Run("400 HELP_INVALID_LOCALE (AC-13)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(http.MethodGet, "/v1/help/administracao-acessos-rbac?locale=fr-FR"))
		assertErrorBody(t, rec, http.StatusBadRequest, "HELP_INVALID_LOCALE")
	})

	t.Run("404 HELP_NOT_FOUND para help_id inexistente", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(http.MethodGet, "/v1/help/nao-existe-esta-pagina"))
		assertErrorBody(t, rec, http.StatusNotFound, "HELP_NOT_FOUND")
	})
}

func TestHelpHTTP_GetByScreen(t *testing.T) {
	loader := NewStaticLoader(repoDistHelp(t))
	mux := helpMux(t, loader)

	t.Run("200 resolve o modal, não a tela de fundo (AC-07/AC-12)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(http.MethodGet, "/v1/help?screen_id=erp.access.user.links"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		var page struct {
			HelpID   string `json:"helpId"`
			ScreenID string `json:"screenId"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		if page.HelpID != "erp-acessos-usuario-vinculos" {
			t.Fatalf("helpId = %q, esperado erp-acessos-usuario-vinculos (não erp-acessos-usuarios)", page.HelpID)
		}
	})

	t.Run("200 outro app (CL-02) resolve a página certa (AC-12)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(http.MethodGet, "/v1/help?screen_id=CL-02"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		var page struct {
			HelpID string `json:"helpId"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &page)
		if page.HelpID != "cliente-atendimento-funeral" {
			t.Fatalf("helpId = %q", page.HelpID)
		}
	})

	t.Run("404 screen_id inexistente (AC-12)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(http.MethodGet, "/v1/help?screen_id=ficticio.tela.inexistente"))
		assertErrorBody(t, rec, http.StatusNotFound, "HELP_NOT_FOUND")
	})

	t.Run("400 screen_id ausente", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(http.MethodGet, "/v1/help"))
		assertErrorBody(t, rec, http.StatusBadRequest, "HELP_INVALID_ID")
	})
}

func TestHelpHTTP_Index(t *testing.T) {
	loader := NewStaticLoader(repoDistHelp(t))
	mux := helpMux(t, loader)

	t.Run("200 com ETag e versão (AC-04)", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, authedRequest(http.MethodGet, "/v1/help/index"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		if rec.Header().Get("ETag") == "" || rec.Header().Get("X-Help-Index-Version") == "" {
			t.Fatal("ETag/X-Help-Index-Version ausentes")
		}
		var idx struct {
			SchemaVersion int                 `json:"schemaVersion"`
			IndexVersion  int                 `json:"indexVersion"`
			Screens       map[string][]string `json:"screens"`
			Pages         []map[string]any    `json:"pages"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &idx); err != nil {
			t.Fatal(err)
		}
		if idx.SchemaVersion != 1 || idx.IndexVersion < 1 {
			t.Fatalf("schemaVersion/indexVersion inválidos: %+v", idx)
		}
		for _, page := range idx.Pages {
			if _, ok := page["sections"]; ok {
				t.Fatal("index.json não deve conter corpo de página")
			}
		}
	})

	t.Run("304 com If-None-Match (AC-11)", func(t *testing.T) {
		rec1 := httptest.NewRecorder()
		mux.ServeHTTP(rec1, authedRequest(http.MethodGet, "/v1/help/index"))
		etag := rec1.Header().Get("ETag")
		rec2 := httptest.NewRecorder()
		req := authedRequest(http.MethodGet, "/v1/help/index")
		req.Header.Set("If-None-Match", etag)
		mux.ServeHTTP(rec2, req)
		if rec2.Code != http.StatusNotModified {
			t.Fatalf("status %d, esperado 304", rec2.Code)
		}
	})

	t.Run("401 sem token", func(t *testing.T) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/help/index", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status %d, esperado 401", rec.Code)
		}
	})
}

// TestHelpHTTP_Unavailable prova AC-14: com o artefato removido/ausente do
// diretório de deploy, o processo sobe e GET /v1/help/* responde 503
// HELP_UNAVAILABLE, enquanto /healthz e /readyz continuam 200.
func TestHelpHTTP_Unavailable(t *testing.T) {
	emptyDir := t.TempDir()
	loader := NewStaticLoader(emptyDir)
	if _, err := loader.Catalog(); err == nil {
		t.Fatal("esperava erro de carregamento para diretório vazio")
	}

	gate := fixedGate{principal: testPrincipal()}
	server := httpserver.New(nil, httpserver.Options{
		Authenticator:     gate,
		SelfServiceRoutes: SelfServiceRoutes(loader),
		Readiness:         readiness.New([]readiness.Dependency{alwaysReadyDependency{}}, time.Second),
	})
	handler := server.Handler()

	t.Run("503 HELP_UNAVAILABLE na rota de ajuda", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, authedRequest(http.MethodGet, "/v1/help/administracao-acessos-rbac"))
		assertErrorBody(t, rec, http.StatusServiceUnavailable, "HELP_UNAVAILABLE")
	})

	t.Run("healthz continua 200", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("healthz status %d", rec.Code)
		}
	})

	t.Run("readyz continua 200", func(t *testing.T) {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("readyz status %d: %s", rec.Code, rec.Body.String())
		}
	})
}

// alwaysReadyDependency simula uma dependência de infraestrutura saudável
// para que /readyz reflita só a disponibilidade de ajuda, não a ausência de
// dependências configuradas (que é "not_ready" por padrão neste pacote).
type alwaysReadyDependency struct{}

func (alwaysReadyDependency) Name() string                { return "fake" }
func (alwaysReadyDependency) Check(context.Context) error { return nil }

func assertErrorBody(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, esperado %d: %s", rec.Code, status, rec.Body.String())
	}
	var body struct {
		Code    string         `json:"code"`
		Message string         `json:"message"`
		Details map[string]any `json:"details"`
		TraceID string         `json:"traceId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("corpo de erro não é JSON do contrato: %v: %s", err, rec.Body.String())
	}
	if body.Code != code {
		t.Fatalf("code = %q, esperado %q", body.Code, code)
	}
	for _, forbidden := range []string{"goroutine", ".go:", "\\", "/dist/help", "panic"} {
		if containsFold(rec.Body.String(), forbidden) {
			t.Fatalf("corpo de erro parece conter stack/caminho de arquivo: %q", rec.Body.String())
		}
	}
}

func containsFold(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}
