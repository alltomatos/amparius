// Package ratelimit implementa um limitador de taxa em memória, por janela
// deslizante, usado pelo middleware HTTP geral da API (ADR 0060). O mesmo
// desvio documentado no rate-limit de login (ADR 0048 §6) se aplica aqui:
// não persiste entre reinícios e não é compartilhado entre réplicas do
// processo — ver o ADR para a análise de por que isso é aceitável nesta
// fase (uma instância por célula) e o que precisa mudar quando deixar de
// ser.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter aplica um limite de N eventos por janela deslizante, por chave
// (ex.: "tenant:usuário" ou um IP). Uma instância cobre uma única classe de
// limite (leitura ou escrita); o chamador mantém uma instância por classe.
type Limiter struct {
	mu       sync.Mutex
	window   time.Duration
	max      int
	attempts map[string][]time.Time
}

// NewLimiter cria um limitador. max <= 0 nunca bloqueia (limite desativado
// para essa classe); window <= 0 é tratado como 1 segundo para evitar
// divisão por zero / janela nula.
func NewLimiter(window time.Duration, max int) *Limiter {
	if window <= 0 {
		window = time.Second
	}
	return &Limiter{window: window, max: max, attempts: make(map[string][]time.Time)}
}

// Result descreve a decisão para uma chave em um instante.
type Result struct {
	Allowed    bool
	Limit      int
	Remaining  int
	RetryAfter time.Duration
}

// Allow registra uma tentativa para key no instante now e devolve se ela
// está dentro do limite. Chaves são independentes entre si: o estouro de uma
// chave nunca consome a cota de outra (um tenant não afeta outro; um
// usuário não afeta outro).
func (l *Limiter) Allow(key string) Result {
	return l.allowAt(key, time.Now())
}

func (l *Limiter) allowAt(key string, now time.Time) Result {
	if l == nil || l.max <= 0 {
		return Result{Allowed: true, Limit: 0, Remaining: -1}
	}
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	kept := l.attempts[key][:0]
	for _, at := range l.attempts[key] {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	if len(kept) == 0 {
		// Nenhuma tentativa recente: libera a memória da chave em vez de
		// manter um slice vazio para sempre (IPs/tenants efêmeros não devem
		// crescer o mapa indefinidamente).
		delete(l.attempts, key)
	}
	if len(kept) >= l.max {
		l.attempts[key] = kept
		retryAfter := l.window
		if oldest := kept[0]; !oldest.IsZero() {
			if wait := oldest.Add(l.window).Sub(now); wait > 0 {
				retryAfter = wait
			}
		}
		return Result{Allowed: false, Limit: l.max, Remaining: 0, RetryAfter: retryAfter}
	}
	kept = append(kept, now)
	l.attempts[key] = kept
	return Result{Allowed: true, Limit: l.max, Remaining: l.max - len(kept)}
}
