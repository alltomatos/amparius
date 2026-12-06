// Package ratelimit implementa um limitador de taxa em memória, por janela
// deslizante, usado pelo middleware HTTP geral da API (ADR 0060). O mesmo
// desvio documentado no rate-limit de login (ADR 0048 §6) se aplica aqui:
// não persiste entre reinícios e não é compartilhado entre réplicas do
// processo — ver o ADR para a análise de por que isso é aceitável nesta
// fase (uma instância por célula) e o que precisa mudar quando deixar de
// ser.
package ratelimit

import (
	"context"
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
	maxKeys  int
	attempts map[string][]time.Time
	lastSeen map[string]time.Time
}

// NewLimiter cria um limitador sem teto de chaves (uso em pacotes que não
// ficam expostos a varredura de IP, ex.: testes). max <= 0 nunca bloqueia
// (limite desativado para essa classe); window <= 0 é tratado como 1 segundo
// para evitar divisão por zero / janela nula.
func NewLimiter(window time.Duration, max int) *Limiter {
	return NewLimiterWithCap(window, max, 0)
}

// NewLimiterWithCap cria um limitador com teto de chaves distintas mantidas
// em memória simultaneamente. maxKeys <= 0 desativa o teto (comportamento de
// NewLimiter). O teto existe para que uma chave que nunca mais volta (ex.:
// rotação de IPs em um ataque distribuído) não cresça o mapa sem limite —
// ver evictOldestUnblocked para a política de estouro.
func NewLimiterWithCap(window time.Duration, max int, maxKeys int) *Limiter {
	if window <= 0 {
		window = time.Second
	}
	return &Limiter{
		window:   window,
		max:      max,
		maxKeys:  maxKeys,
		attempts: make(map[string][]time.Time),
		lastSeen: make(map[string]time.Time),
	}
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

	existing, existed := l.attempts[key]
	kept := existing[:0]
	for _, at := range existing {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	if len(kept) == 0 {
		// Nenhuma tentativa recente: libera a memória da chave em vez de
		// manter um slice vazio para sempre (IPs/tenants efêmeros não devem
		// crescer o mapa indefinidamente).
		delete(l.attempts, key)
		delete(l.lastSeen, key)
		existed = false
	}
	if len(kept) >= l.max {
		l.attempts[key] = kept
		l.lastSeen[key] = now
		retryAfter := l.window
		if oldest := kept[0]; !oldest.IsZero() {
			if wait := oldest.Add(l.window).Sub(now); wait > 0 {
				retryAfter = wait
			}
		}
		return Result{Allowed: false, Limit: l.max, Remaining: 0, RetryAfter: retryAfter}
	}
	if !existed && l.maxKeys > 0 && len(l.attempts) >= l.maxKeys {
		if !l.evictOldestUnblockedLocked() {
			// Teto de chaves esgotado e todas as chaves rastreadas estão
			// bloqueadas: nega fail-closed em vez de crescer o mapa sem
			// limite ou de despejar (e assim desbloquear) uma chave que já
			// estava estourada — nunca passa uma requisição sem contá-la em
			// algum teto.
			return Result{Allowed: false, Limit: l.max, Remaining: 0, RetryAfter: l.window}
		}
	}
	kept = append(kept, now)
	l.attempts[key] = kept
	l.lastSeen[key] = now
	return Result{Allowed: true, Limit: l.max, Remaining: l.max - len(kept)}
}

// evictOldestUnblockedLocked remove a chave rastreada há mais tempo (menor
// lastSeen) entre as que não estão correntemente estouradas, para abrir
// espaço para uma chave nova sob o teto maxKeys. Devolve false se toda chave
// rastreada estiver estourada (nada elegível para despejo). Chamado com l.mu
// já travado.
func (l *Limiter) evictOldestUnblockedLocked() bool {
	var oldestKey string
	var oldestAt time.Time
	found := false
	for key, at := range l.attempts {
		if len(at) >= l.max {
			continue // nunca despeja uma chave já bloqueada
		}
		seen := l.lastSeen[key]
		if !found || seen.Before(oldestAt) {
			oldestKey, oldestAt, found = key, seen, true
		}
	}
	if !found {
		return false
	}
	delete(l.attempts, oldestKey)
	delete(l.lastSeen, oldestKey)
	return true
}

// Sweep remove, de uma só vez, toda chave cujas tentativas estão todas fora
// da janela em relação a now (chaves ociosas que nunca mais foram
// revisitadas por Allow, ex.: um IP que não volta depois de um pico). Não lê
// o relógio do sistema: quem chama decide o instante, o que permite testar
// sem sleep real. Devolve quantas chaves foram removidas.
func (l *Limiter) Sweep(now time.Time) int {
	if l == nil {
		return 0
	}
	cutoff := now.Add(-l.window)

	l.mu.Lock()
	defer l.mu.Unlock()

	removed := 0
	for key, at := range l.attempts {
		kept := at[:0]
		for _, t := range at {
			if t.After(cutoff) {
				kept = append(kept, t)
			}
		}
		if len(kept) == 0 {
			delete(l.attempts, key)
			delete(l.lastSeen, key)
			removed++
			continue
		}
		l.attempts[key] = kept
	}
	return removed
}

// StartSweep inicia uma varredura periódica de fundo (Sweep com o relógio
// real) até que ctx seja cancelado; a goroutine termina de forma limpa (sem
// vazar) ao primeiro ctx.Done(). interval <= 0 não inicia nada (equivalente a
// nunca varrer; a poda por revisita em Allow continua valendo). Nil-safe.
func (l *Limiter) StartSweep(ctx context.Context, interval time.Duration) {
	if l == nil || interval <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				l.Sweep(now)
			}
		}
	}()
}
