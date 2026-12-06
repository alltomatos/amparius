// Package clientip resolve o IP do cliente para uso em limites de taxa e
// auditoria, sem confiar em X-Forwarded-For a menos que o peer TCP imediato
// esteja em uma allowlist de proxies reversos confiáveis.
//
// Extraído do rate-limit de login (ADR 0048 §6, correção #2 do parecer do
// Analista sobre AUTH-01B) para ser compartilhado com o rate-limit geral da
// API (ADR 0060): a mesma allowlist de proxy reverso vale para toda a API,
// não só para /v1/auth/*.
package clientip

import (
	"fmt"
	"net"
	"net/http"
	"strings"
)

// TrustedProxies restringe quais peers imediatos (RemoteAddr) têm permissão
// para que From confie no cabeçalho X-Forwarded-For. Sem CIDRs configurados
// (nil/vazio), o cabeçalho é sempre ignorado e o IP vem de RemoteAddr — esse
// é o padrão de produção até existir um proxy reverso confiável documentado.
type TrustedProxies struct {
	nets []*net.IPNet
}

// NewTrustedProxies analisa a lista de CIDRs confiáveis (ex.: o load balancer
// ou proxy reverso que termina TLS). Uma lista vazia devolve um valor que
// nunca confia em X-Forwarded-For.
func NewTrustedProxies(cidrs []string) (*TrustedProxies, error) {
	tp := &TrustedProxies{}
	for _, raw := range cidrs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		_, ipnet, err := net.ParseCIDR(raw)
		if err != nil {
			return nil, fmt.Errorf("CIDR de proxy confiável inválido %q: %w", raw, err)
		}
		tp.nets = append(tp.nets, ipnet)
	}
	return tp, nil
}

// Trusts informa se o IP do peer imediato está na allowlist. Um
// *TrustedProxies nil (zero value não construído) nunca confia em nada.
func (tp *TrustedProxies) Trusts(ip net.IP) bool {
	if tp == nil || ip == nil {
		return false
	}
	for _, n := range tp.nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// From devolve o IP a usar para rate-limit/auditoria: RemoteAddr, ou — quando
// RemoteAddr (o peer TCP imediato) está na allowlist de proxies confiáveis —
// o IP do cliente derivado de X-Forwarded-For.
//
// Um proxy reverso *acrescenta* seu próprio IP observado ao final do
// cabeçalho em vez de substituí-lo (comportamento padrão de nginx/Caddy com
// X-Forwarded-For); o início do cabeçalho é o que o cliente mandou e é
// livremente forjável por ele. Por isso o IP do cliente é o **último
// elemento não confiável**, lendo da direita para a esquerda e pulando
// qualquer elemento que já seja, ele próprio, um proxy confiável (cadeia com
// mais de um salto confiável) — nunca o primeiro elemento. Ver docs/adr/0060
// (adendo) para a prova por teste desta escolha e o que precisa ser
// confirmado na configuração do Caddy de hml/produção.
func From(r *http.Request, trusted *TrustedProxies) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if !trusted.Trusts(net.ParseIP(host)) {
		return host
	}
	forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
	if forwarded == "" {
		return host
	}
	hops := strings.Split(forwarded, ",")
	for i := len(hops) - 1; i >= 0; i-- {
		candidate := strings.TrimSpace(hops[i])
		if candidate == "" {
			continue
		}
		if ip := net.ParseIP(candidate); ip != nil && trusted.Trusts(ip) {
			// Salto acrescentado por outro proxy confiável na cadeia
			// (ex.: dois proxies confiáveis em sequência); continua
			// procurando o primeiro salto, a partir da direita, que não é
			// um proxy confiável conhecido.
			continue
		}
		return candidate
	}
	return host
}
