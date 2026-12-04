package help

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLoad_DiretorioAusente(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "nao-existe"))
	if !errors.Is(err, ErrCatalogMissing) {
		t.Fatalf("erro = %v, esperado ErrCatalogMissing", err)
	}
}

func TestLoad_ManifestAusente(t *testing.T) {
	dir := t.TempDir()
	_, err := Load(dir)
	if !errors.Is(err, ErrCatalogMissing) {
		t.Fatalf("erro = %v, esperado ErrCatalogMissing", err)
	}
}

func TestLoad_IndexComHashDivergente(t *testing.T) {
	dir := t.TempDir()
	indexContent := []byte(`{"schemaVersion":1,"indexVersion":1,"defaultLocale":"pt-BR","locales":["pt-BR"],"screens":{},"pages":[]}`)
	writeFile(t, dir, "index.json", indexContent)
	// manifesto aponta hash errado de propósito.
	writeFile(t, dir, "manifest.sha256", []byte("0000000000000000000000000000000000000000000000000000000000000000  index.json\n"))

	_, err := Load(dir)
	if !errors.Is(err, ErrCatalogInvalid) {
		t.Fatalf("erro = %v, esperado ErrCatalogInvalid", err)
	}
}

func TestLoad_CatalogoMinimoValido(t *testing.T) {
	dir := t.TempDir()
	pageContent := []byte(`{"helpId":"teste-pagina-minima","locale":"pt-BR","sections":[]}`)
	pageSum := sha256.Sum256(pageContent)
	pageHash := hex.EncodeToString(pageSum[:])

	indexContent := []byte(`{"schemaVersion":1,"indexVersion":3,"defaultLocale":"pt-BR","locales":["pt-BR"],` +
		`"screens":{"erp.teste":["teste-pagina-minima"]},` +
		`"pages":[{"helpId":"teste-pagina-minima","locale":"pt-BR","title":"Teste","version":1,"app":"erp-web",` +
		`"module":"platform","screenId":"erp.teste","kind":"screen","keywords":[],"updatedAt":"2026-12-04",` +
		`"sha256":"` + pageHash + `","related":[]}]}`)
	indexSum := sha256.Sum256(indexContent)
	indexHash := hex.EncodeToString(indexSum[:])

	writeFile(t, dir, "index.json", indexContent)
	if err := os.MkdirAll(filepath.Join(dir, "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, filepath.Join("pages", "teste-pagina-minima.pt-BR.json"), pageContent)
	manifest := indexHash + "  index.json\n" + pageHash + "  pages/teste-pagina-minima.pt-BR.json\n"
	writeFile(t, dir, "manifest.sha256", []byte(manifest))

	catalog, err := Load(dir)
	if err != nil {
		t.Fatalf("Load falhou com catálogo válido: %v", err)
	}
	if catalog.IndexVersion() != 3 {
		t.Fatalf("IndexVersion = %d", catalog.IndexVersion())
	}
	meta, raw, fallback, err := catalog.ResolvePage("teste-pagina-minima", "")
	if err != nil {
		t.Fatalf("ResolvePage: %v", err)
	}
	if fallback {
		t.Fatal("não deveria haver fallback de locale")
	}
	if meta.Title != "Teste" || len(raw) == 0 {
		t.Fatalf("meta/raw inesperados: %+v", meta)
	}
	helpID, err := catalog.ResolveScreen("erp.teste")
	if err != nil || helpID != "teste-pagina-minima" {
		t.Fatalf("ResolveScreen: helpID=%q err=%v", helpID, err)
	}
	if _, err := catalog.ResolveScreen("erp.inexistente"); !errors.Is(err, ErrScreenNotFound) {
		t.Fatalf("erro = %v, esperado ErrScreenNotFound", err)
	}
	if _, _, _, err := catalog.ResolvePage("inexistente", ""); !errors.Is(err, ErrPageNotFound) {
		t.Fatalf("erro = %v, esperado ErrPageNotFound", err)
	}
}

func TestLoad_PaginaAusenteNoManifesto(t *testing.T) {
	dir := t.TempDir()
	indexContent := []byte(`{"schemaVersion":1,"indexVersion":1,"defaultLocale":"pt-BR","locales":["pt-BR"],` +
		`"screens":{},"pages":[{"helpId":"orfa","locale":"pt-BR","title":"Orfa","version":1,"app":"erp-web",` +
		`"module":"platform","screenId":null,"kind":"screen","keywords":[],"updatedAt":"2026-12-04","sha256":"","related":[]}]}`)
	indexSum := sha256.Sum256(indexContent)
	indexHash := hex.EncodeToString(indexSum[:])
	writeFile(t, dir, "index.json", indexContent)
	writeFile(t, dir, "manifest.sha256", []byte(indexHash+"  index.json\n"))

	_, err := Load(dir)
	if !errors.Is(err, ErrCatalogInvalid) {
		t.Fatalf("erro = %v, esperado ErrCatalogInvalid (página sem entrada no manifesto)", err)
	}
}

func writeFile(t *testing.T, dir, rel string, content []byte) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
}
