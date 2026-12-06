package clientip

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFromIgnoresForwardedHeaderWithoutTrustedProxy(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/v1/auth/login", nil)
	r.RemoteAddr = "203.0.113.9:54321"
	r.Header.Set("X-Forwarded-For", "198.51.100.1, 10.0.0.1")

	// Sem TrustedProxies configurado (padrão de produção), o cabeçalho é
	// ignorado mesmo vindo de um peer arbitrário: um cliente malicioso não
	// pode forjar o IP usado no rate-limit só enviando o cabeçalho.
	if got := From(r, nil); got != "203.0.113.9" {
		t.Fatalf("From sem proxy confiável = %q, esperado RemoteAddr 203.0.113.9", got)
	}
}

func TestFromIgnoresForwardedHeaderFromUntrustedPeer(t *testing.T) {
	trusted, err := NewTrustedProxies([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/auth/login", nil)
	r.RemoteAddr = "203.0.113.9:54321"
	r.Header.Set("X-Forwarded-For", "198.51.100.1")

	if got := From(r, trusted); got != "203.0.113.9" {
		t.Fatalf("From com peer fora da allowlist = %q, esperado RemoteAddr 203.0.113.9", got)
	}
}

func TestFromTrustsForwardedHeaderFromAllowlistedProxy(t *testing.T) {
	trusted, err := NewTrustedProxies([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/auth/login", nil)
	r.RemoteAddr = "10.0.0.5:54321"
	// "198.51.100.1" é o que o cliente mandou (livremente forjável); o
	// proxy confiável em 10.0.0.5 *acrescenta* o IP que ele observou
	// (203.0.113.9) ao final — esse último elemento não confiável é o IP
	// real do cliente, nunca o primeiro.
	r.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.9")

	if got := From(r, trusted); got != "203.0.113.9" {
		t.Fatalf("From com peer na allowlist = %q, esperado o último salto não confiável 203.0.113.9", got)
	}
}

func TestFromIgnoresClientForgedPrefixAndUsesLastUntrustedHop(t *testing.T) {
	// Prova direta do item 3 do parecer: um cliente que injeta um XFF
	// forjado antes de chegar ao proxy confiável (ex.: "evil-ip, meu-ip")
	// não consegue escapar do seu próprio limite — o proxy confiável
	// acrescenta o IP real observado ao final, e From usa esse último
	// elemento não confiável, ignorando o prefixo forjado pelo cliente.
	trusted, err := NewTrustedProxies([]string{"172.20.0.1/32"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/finance/titles", nil)
	r.RemoteAddr = "172.20.0.1:443"
	r.Header.Set("X-Forwarded-For", "9.9.9.9, 198.51.100.42")

	if got := From(r, trusted); got != "198.51.100.42" {
		t.Fatalf("From deveria ignorar o prefixo forjado pelo cliente e usar 198.51.100.42, obteve %q", got)
	}
}

func TestFromSkipsTrustedHopsInMultiProxyChain(t *testing.T) {
	// Cadeia com dois proxies confiáveis em sequência: cada um acrescenta o
	// IP que observou. From deve pular, da direita para a esquerda, todo
	// salto que já é, ele próprio, um proxy confiável conhecido, e devolver
	// o primeiro que não é.
	trusted, err := NewTrustedProxies([]string{"172.20.0.1/32", "172.20.0.2/32"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/finance/titles", nil)
	r.RemoteAddr = "172.20.0.2:443"
	r.Header.Set("X-Forwarded-For", "198.51.100.42, 172.20.0.1")

	if got := From(r, trusted); got != "198.51.100.42" {
		t.Fatalf("From deveria pular o salto do proxy confiável intermediário e devolver 198.51.100.42, obteve %q", got)
	}
}

func TestFromFallsBackToRemoteAddrWithoutHeader(t *testing.T) {
	trusted, err := NewTrustedProxies([]string{"10.0.0.0/8"})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/auth/login", nil)
	r.RemoteAddr = "10.0.0.5:54321"

	if got := From(r, trusted); got != "10.0.0.5" {
		t.Fatalf("From sem cabeçalho = %q, esperado RemoteAddr 10.0.0.5", got)
	}
}

func TestNewTrustedProxiesRejectsInvalidCIDR(t *testing.T) {
	if _, err := NewTrustedProxies([]string{"nao-e-um-cidr"}); err == nil {
		t.Fatal("CIDR inválido deveria devolver erro")
	}
}
