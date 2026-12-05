// Package help carrega o catálogo de ajuda contextual (ADR 0057) e expõe as
// rotas HTTP de leitura. O conteúdo é global do produto: sem tenant_id, sem
// tabela nova e sem migration — o catálogo vem de um diretório de artefato
// gerado por scripts/help/build.mjs (dist/help por padrão).
package help

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Locais suportados pelo catálogo (ADR 0057 §6.2).
const (
	LocaleDefault = "pt-BR"
	LocalePTBR    = "pt-BR"
	LocalePTPT    = "pt-PT"
	LocaleES419   = "es-419"
)

// SupportedLocales são os únicos valores aceitos no parâmetro `locale`.
var SupportedLocales = map[string]bool{
	LocalePTBR:  true,
	LocalePTPT:  true,
	LocaleES419: true,
}

// Erros de carregamento/consulta do catálogo.
var (
	// ErrCatalogMissing indica que o diretório/artefato não existe ou está
	// incompleto (HELP_UNAVAILABLE, details.reason=catalog_missing).
	ErrCatalogMissing = errors.New("catálogo de ajuda ausente")
	// ErrCatalogInvalid indica que o artefato existe mas falhou na
	// verificação de integridade (HELP_UNAVAILABLE, details.reason=catalog_invalid).
	ErrCatalogInvalid = errors.New("catálogo de ajuda inválido")
	// ErrPageNotFound indica help_id válido sintaticamente, sem página.
	ErrPageNotFound = errors.New("página de ajuda não encontrada")
	// ErrScreenNotFound indica screen_id sem página mapeada.
	ErrScreenNotFound = errors.New("screen_id sem página de ajuda")
)

// IndexPage é a entrada de metadados de uma página publicada em index.json.
type IndexPage struct {
	HelpID    string   `json:"helpId"`
	Locale    string   `json:"locale"`
	Title     string   `json:"title"`
	Version   int      `json:"version"`
	App       string   `json:"app"`
	Module    string   `json:"module"`
	ScreenID  string   `json:"screenId"`
	Kind      string   `json:"kind"`
	Keywords  []string `json:"keywords"`
	UpdatedAt string   `json:"updatedAt"`
	SHA256    string   `json:"sha256"`
	Related   []string `json:"related"`
}

// Index é o shape de dist/help/index.json (ADR 0057 §3).
type Index struct {
	SchemaVersion int                 `json:"schemaVersion"`
	IndexVersion  int                 `json:"indexVersion"`
	DefaultLocale string              `json:"defaultLocale"`
	Locales       []string            `json:"locales"`
	Screens       map[string][]string `json:"screens"`
	Pages         []IndexPage         `json:"pages"`
}

// Catalog é o catálogo de ajuda carregado e verificado na inicialização do
// processo. É imutável após o carregamento: uma nova versão do artefato só
// entra com um novo boot do processo (sem hot-reload nesta fatia).
type Catalog struct {
	index      Index
	rawIndex   []byte
	pagesByKey map[string][]byte               // "helpId|locale" -> bytes crus da página
	screenToID map[string]string               // screenId -> helpId (1:1, ADR 0057 §4)
	pagesByID  map[string]map[string]IndexPage // helpId -> locale -> metadados
	indexETag  string
}

// IndexVersion devolve a versão corrente do corpus.
func (c *Catalog) IndexVersion() int { return c.index.IndexVersion }

// RawIndex devolve o JSON crú de index.json, pronto para resposta HTTP.
func (c *Catalog) RawIndex() []byte { return c.rawIndex }

// IndexETag devolve o ETag de GET /v1/help/index.
func (c *Catalog) IndexETag() string { return c.indexETag }

// PageETag devolve o ETag de uma página específica (ADR 0057 §6.5).
func (c *Catalog) PageETag(meta IndexPage) string {
	return fmt.Sprintf(`"help-v%d-%s-%s"`, c.index.IndexVersion, meta.HelpID, meta.Locale)
}

// ResolvePage resolve help_id + locale solicitado, aplicando o fallback para
// pt-BR quando o locale pedido não tem aquela página publicada (ADR 0057
// §6.2). locale vazio usa LocaleDefault.
func (c *Catalog) ResolvePage(helpID, requestedLocale string) (meta IndexPage, raw []byte, localeFallback bool, err error) {
	locales, ok := c.pagesByID[helpID]
	if !ok {
		return IndexPage{}, nil, false, ErrPageNotFound
	}
	locale := requestedLocale
	if locale == "" {
		locale = LocaleDefault
	}
	if m, ok := locales[locale]; ok {
		raw := c.pagesByKey[pageKey(helpID, locale)]
		return m, raw, false, nil
	}
	// Defensivo: corpus incompleto para o locale pedido. Cai para pt-BR.
	if m, ok := locales[LocaleDefault]; ok {
		raw := c.pagesByKey[pageKey(helpID, LocaleDefault)]
		return m, raw, locale != LocaleDefault, nil
	}
	return IndexPage{}, nil, false, ErrPageNotFound
}

// ResolveScreen resolve screen_id -> help_id usando o mapa agregado dos três
// apps (ADR 0057 §4, screenId globalmente único).
func (c *Catalog) ResolveScreen(screenID string) (string, error) {
	helpID, ok := c.screenToID[screenID]
	if !ok {
		return "", ErrScreenNotFound
	}
	return helpID, nil
}

func pageKey(helpID, locale string) string { return helpID + "|" + locale }

// Load lê e verifica o catálogo em dir (index.json, pages/*.json e
// manifest.sha256). Falha quando o artefato está ausente ou com hash
// divergente, nunca com panic — o backend trata isso como HELP_UNAVAILABLE
// sem derrubar o processo (ADR 0057 §10).
func Load(dir string) (*Catalog, error) {
	if dir == "" {
		return nil, fmt.Errorf("help: diretório do catálogo vazio: %w", ErrCatalogMissing)
	}
	manifestPath := filepath.Join(dir, "manifest.sha256")
	manifestRaw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("help: manifest.sha256 ausente em %s: %w", dir, ErrCatalogMissing)
	}
	digests, err := parseManifest(manifestRaw)
	if err != nil {
		return nil, fmt.Errorf("help: manifest.sha256 malformado: %w", ErrCatalogInvalid)
	}

	indexRaw, err := readAndVerify(dir, "index.json", digests)
	if err != nil {
		return nil, err
	}

	var index Index
	if err := json.Unmarshal(indexRaw, &index); err != nil {
		return nil, fmt.Errorf("help: index.json inválido: %w", ErrCatalogInvalid)
	}
	if index.IndexVersion <= 0 {
		return nil, fmt.Errorf("help: indexVersion inválido: %w", ErrCatalogInvalid)
	}

	pagesByKey := make(map[string][]byte, len(index.Pages))
	pagesByID := make(map[string]map[string]IndexPage, len(index.Pages))
	for _, page := range index.Pages {
		if page.HelpID == "" || page.Locale == "" {
			return nil, fmt.Errorf("help: página sem helpId/locale no índice: %w", ErrCatalogInvalid)
		}
		rel := filepath.Join("pages", page.HelpID+"."+page.Locale+".json")
		raw, err := readAndVerify(dir, rel, digests)
		if err != nil {
			return nil, err
		}
		if page.SHA256 != "" {
			sum := sha256.Sum256(raw)
			if hex.EncodeToString(sum[:]) != page.SHA256 {
				return nil, fmt.Errorf("help: sha256 da página %s/%s divergente do índice: %w", page.HelpID, page.Locale, ErrCatalogInvalid)
			}
		}
		pagesByKey[pageKey(page.HelpID, page.Locale)] = raw
		if pagesByID[page.HelpID] == nil {
			pagesByID[page.HelpID] = make(map[string]IndexPage)
		}
		pagesByID[page.HelpID][page.Locale] = page
	}

	screenToID := make(map[string]string, len(index.Screens))
	for screenID, helpIDs := range index.Screens {
		if len(helpIDs) != 1 {
			return nil, fmt.Errorf("help: screenId %q sem mapeamento 1:1: %w", screenID, ErrCatalogInvalid)
		}
		screenToID[screenID] = helpIDs[0]
	}

	return &Catalog{
		index:      index,
		rawIndex:   indexRaw,
		pagesByKey: pagesByKey,
		screenToID: screenToID,
		pagesByID:  pagesByID,
		indexETag:  fmt.Sprintf(`"help-index-v%d"`, index.IndexVersion),
	}, nil
}

// parseManifest lê linhas no formato sha256sum ("<hex>  <path>") e devolve um
// mapa path(relativo, barras normalizadas) -> hash hexadecimal.
func parseManifest(raw []byte) (map[string]string, error) {
	digests := make(map[string]string)
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return nil, fmt.Errorf("linha malformada: %q", line)
		}
		hash := fields[0]
		path := strings.Join(fields[1:], " ")
		path = strings.TrimPrefix(path, "*")
		digests[filepath.ToSlash(path)] = strings.ToLower(hash)
	}
	return digests, nil
}

// readAndVerify lê dir/rel e confirma o sha256 contra o manifesto.
func readAndVerify(dir, rel string, digests map[string]string) ([]byte, error) {
	want, ok := digests[filepath.ToSlash(rel)]
	if !ok {
		return nil, fmt.Errorf("help: %s ausente do manifest.sha256: %w", rel, ErrCatalogInvalid)
	}
	raw, err := os.ReadFile(filepath.Join(dir, rel))
	if err != nil {
		return nil, fmt.Errorf("help: %s ausente em disco: %w", rel, ErrCatalogMissing)
	}
	sum := sha256.Sum256(raw)
	got := hex.EncodeToString(sum[:])
	if got != want {
		return nil, fmt.Errorf("help: sha256 de %s divergente do manifesto (got=%s want=%s): %w", rel, got, want, ErrCatalogInvalid)
	}
	return raw, nil
}
