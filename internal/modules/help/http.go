package help

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"

	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/alltomatos/amparius/internal/platform/observability"
)

// helpIDPattern é o formato do help_id (ADR 0057 §1): minúsculas,
// [a-z0-9-], 3-80 caracteres.
var helpIDPattern = regexp.MustCompile(`^[a-z0-9-]{3,80}$`)

// screenIDPattern é permissivo (os screenId reais variam entre
// "erp.finance.cash.open", "CL-05.review" e "cp.companies"); a validação
// real de existência é a resolução no catálogo (404), não a sintaxe.
var screenIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,120}$`)

// Loader devolve o catálogo carregado no boot ou o erro de carregamento
// (ErrCatalogMissing/ErrCatalogInvalid), sem recarregar em runtime.
type Loader interface {
	Catalog() (*Catalog, error)
}

// StaticLoader é o Loader mais simples: catálogo fixo ou erro fixo,
// decidido uma única vez no boot do processo (cmd/api).
type StaticLoader struct {
	catalog *Catalog
	err     error
}

// NewStaticLoader carrega o catálogo de dir imediatamente. O erro (se
// houver) é retido e devolvido em toda chamada futura: ajuda indisponível
// nunca derruba o processo (ADR 0057 §10).
func NewStaticLoader(dir string) *StaticLoader {
	catalog, err := Load(dir)
	return &StaticLoader{catalog: catalog, err: err}
}

// Catalog implementa Loader.
func (l *StaticLoader) Catalog() (*Catalog, error) { return l.catalog, l.err }

type handler struct{ loader Loader }

// SelfServiceRoutes monta as três rotas de leitura de ajuda (ADR 0057 §6).
// São autenticadas (bearer do /v1), sem Permission de negócio: conteúdo é
// global do produto, igual para todo tenant, e autenticação aqui é
// uniformidade de contrato/auditoria, não confidencialidade (§6.5).
func SelfServiceRoutes(loader Loader) []httpserver.AuthenticatedRoute {
	h := handler{loader: loader}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "GET /v1/help/index", Handler: http.HandlerFunc(h.getIndex), AllowWithoutCompany: true},
		{Pattern: "GET /v1/help/{help_id}", Handler: http.HandlerFunc(h.getByID), AllowWithoutCompany: true},
		{Pattern: "GET /v1/help", Handler: http.HandlerFunc(h.getByScreen), AllowWithoutCompany: true},
	}
}

func (h handler) catalog(w http.ResponseWriter, r *http.Request) (*Catalog, bool) {
	catalog, err := h.loader.Catalog()
	if err != nil || catalog == nil {
		reason := "catalog_missing"
		if errors.Is(err, ErrCatalogInvalid) {
			reason = "catalog_invalid"
		}
		writeHelpError(w, r, http.StatusServiceUnavailable, "HELP_UNAVAILABLE", "ajuda indisponível", reason)
		return nil, false
	}
	return catalog, true
}

func (h handler) getIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeHelpError(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "método não permitido", "")
		return
	}
	catalog, ok := h.catalog(w, r)
	if !ok {
		return
	}
	etag := catalog.IndexETag()
	setHelpHeaders(w, etag, catalog.IndexVersion())
	if ifNoneMatchHits(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(catalog.RawIndex())
}

func (h handler) getByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeHelpError(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "método não permitido", "")
		return
	}
	helpID := r.PathValue("help_id")
	if helpID == "" || !helpIDPattern.MatchString(helpID) {
		writeHelpError(w, r, http.StatusBadRequest, "HELP_INVALID_ID", "help_id inválido", "malformed_help_id")
		return
	}
	locale, localeErr := resolveLocaleParam(r)
	if localeErr != "" {
		writeHelpError(w, r, http.StatusBadRequest, "HELP_INVALID_LOCALE", "locale não suportado", localeErr)
		return
	}
	catalog, ok := h.catalog(w, r)
	if !ok {
		return
	}
	meta, raw, fallback, err := catalog.ResolvePage(helpID, locale)
	if err != nil {
		writeHelpError(w, r, http.StatusNotFound, "HELP_NOT_FOUND", "página de ajuda não encontrada", "unknown_help_id")
		return
	}
	respondPage(w, r, catalog, meta, raw, locale, fallback)
}

func (h handler) getByScreen(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeHelpError(w, r, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "método não permitido", "")
		return
	}
	screenID := r.URL.Query().Get("screen_id")
	if screenID == "" || !screenIDPattern.MatchString(screenID) {
		writeHelpError(w, r, http.StatusBadRequest, "HELP_INVALID_ID", "screen_id ausente ou inválido", "malformed_screen_id")
		return
	}
	locale, localeErr := resolveLocaleParam(r)
	if localeErr != "" {
		writeHelpError(w, r, http.StatusBadRequest, "HELP_INVALID_LOCALE", "locale não suportado", localeErr)
		return
	}
	catalog, ok := h.catalog(w, r)
	if !ok {
		return
	}
	helpID, err := catalog.ResolveScreen(screenID)
	if err != nil {
		writeHelpError(w, r, http.StatusNotFound, "HELP_NOT_FOUND", "screen_id sem página de ajuda", "unknown_screen_id")
		return
	}
	meta, raw, fallback, err := catalog.ResolvePage(helpID, locale)
	if err != nil {
		writeHelpError(w, r, http.StatusNotFound, "HELP_NOT_FOUND", "página de ajuda não encontrada", "unknown_help_id")
		return
	}
	respondPage(w, r, catalog, meta, raw, locale, fallback)
}

// resolveLocaleParam valida o parâmetro `locale`, quando presente. Devolve
// o locale solicitado (vazio = usar o default do catálogo) e o reason de
// erro ("" = válido).
func resolveLocaleParam(r *http.Request) (locale string, errReason string) {
	locale = r.URL.Query().Get("locale")
	if locale == "" {
		return "", ""
	}
	if !SupportedLocales[locale] {
		return "", "unsupported_locale"
	}
	return locale, ""
}

// respondPage escreve o corpo de página (§6.2/§6.3), com ETag, cabeçalhos e
// 304 quando If-None-Match bate com o ETag do estado corrente.
func respondPage(w http.ResponseWriter, r *http.Request, catalog *Catalog, meta IndexPage, raw []byte, requestedLocale string, localeFallback bool) {
	etag := catalog.PageETag(meta)
	setHelpHeaders(w, etag, catalog.IndexVersion())
	if ifNoneMatchHits(r, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if !localeFallback {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
		return
	}
	// Corpus incompleto para o locale pedido (defensivo): decora o JSON do
	// corpo (que já está em pt-BR) com localeRequested/localeFallback.
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		writeHelpError(w, r, http.StatusServiceUnavailable, "HELP_UNAVAILABLE", "ajuda indisponível", "catalog_invalid")
		return
	}
	body["localeRequested"] = requestedLocale
	body["localeFallback"] = true
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(body)
}

func ifNoneMatchHits(r *http.Request, etag string) bool {
	inm := r.Header.Get("If-None-Match")
	return inm != "" && inm == etag
}

func setHelpHeaders(w http.ResponseWriter, etag string, indexVersion int) {
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.Header().Set("X-Help-Index-Version", itoa(indexVersion))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func writeHelpError(w http.ResponseWriter, r *http.Request, status int, code, message, reason string) {
	details := map[string]any{}
	if reason != "" {
		details["reason"] = reason
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"code":    code,
		"message": message,
		"details": details,
		"traceId": observability.TraceIDFromContext(r.Context()),
	})
}
