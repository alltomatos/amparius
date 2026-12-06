package ratelimit

import (
	"context"
	"testing"
	"time"
)

func TestAllowWithinLimit(t *testing.T) {
	l := NewLimiter(time.Minute, 3)
	for i := 0; i < 3; i++ {
		if res := l.Allow("tenant-a"); !res.Allowed {
			t.Fatalf("tentativa %d deveria ser permitida, resultado=%+v", i, res)
		}
	}
}

func TestAllowBlocksAboveLimitAndReportsRetryAfter(t *testing.T) {
	l := NewLimiter(time.Minute, 2)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	if res := l.allowAt("tenant-a", now); !res.Allowed {
		t.Fatalf("1ª tentativa deveria ser permitida, resultado=%+v", res)
	}
	if res := l.allowAt("tenant-a", now.Add(time.Second)); !res.Allowed {
		t.Fatalf("2ª tentativa deveria ser permitida, resultado=%+v", res)
	}
	res := l.allowAt("tenant-a", now.Add(2*time.Second))
	if res.Allowed {
		t.Fatalf("3ª tentativa deveria ser bloqueada, resultado=%+v", res)
	}
	if res.RetryAfter <= 0 || res.RetryAfter > time.Minute {
		t.Fatalf("RetryAfter fora do esperado: %v", res.RetryAfter)
	}
}

func TestAllowSlidingWindowReleasesAfterExpiry(t *testing.T) {
	l := NewLimiter(time.Minute, 1)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	if res := l.allowAt("tenant-a", now); !res.Allowed {
		t.Fatalf("1ª tentativa deveria ser permitida, resultado=%+v", res)
	}
	if res := l.allowAt("tenant-a", now.Add(30*time.Second)); res.Allowed {
		t.Fatalf("2ª tentativa dentro da janela deveria ser bloqueada, resultado=%+v", res)
	}
	if res := l.allowAt("tenant-a", now.Add(61*time.Second)); !res.Allowed {
		t.Fatalf("tentativa após a janela expirar deveria ser permitida, resultado=%+v", res)
	}
}

func TestAllowKeysAreIndependent(t *testing.T) {
	l := NewLimiter(time.Minute, 1)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	if res := l.allowAt("tenant-a:user-1", now); !res.Allowed {
		t.Fatalf("tenant-a:user-1 deveria ser permitido, resultado=%+v", res)
	}
	if res := l.allowAt("tenant-a:user-1", now.Add(time.Second)); res.Allowed {
		t.Fatalf("segunda tentativa de tenant-a:user-1 deveria ser bloqueada, resultado=%+v", res)
	}
	// Outro usuário do mesmo tenant não é afetado pelo estouro acima.
	if res := l.allowAt("tenant-a:user-2", now.Add(time.Second)); !res.Allowed {
		t.Fatalf("tenant-a:user-2 não deveria ser afetado por tenant-a:user-1, resultado=%+v", res)
	}
	// Outro tenant também não é afetado.
	if res := l.allowAt("tenant-b:user-1", now.Add(time.Second)); !res.Allowed {
		t.Fatalf("tenant-b:user-1 não deveria ser afetado por tenant-a, resultado=%+v", res)
	}
}

func TestNewLimiterWithMaxZeroNeverBlocks(t *testing.T) {
	l := NewLimiter(time.Minute, 0)
	for i := 0; i < 1000; i++ {
		if res := l.Allow("qualquer"); !res.Allowed {
			t.Fatalf("limite desativado (max<=0) nunca deveria bloquear, resultado=%+v", res)
		}
	}
}

func TestNilLimiterNeverBlocks(t *testing.T) {
	var l *Limiter
	if res := l.Allow("qualquer"); !res.Allowed {
		t.Fatalf("limitador nil deveria sempre permitir, resultado=%+v", res)
	}
}

func TestSweepRemovesIdleKeysWithoutRealSleep(t *testing.T) {
	l := NewLimiter(time.Minute, 5)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// Chave visitada uma vez e nunca mais revisitada (ex.: IP que não volta
	// depois de rotacionar) — a poda de Allow só acontece quando a própria
	// chave é revisitada, então sem Sweep ela ficaria presa no mapa para
	// sempre.
	if res := l.allowAt("ip-efemero", now); !res.Allowed {
		t.Fatalf("1ª tentativa deveria ser permitida, resultado=%+v", res)
	}
	if got := len(l.attempts); got != 1 {
		t.Fatalf("mapa deveria ter 1 chave antes do Sweep, tem %d", got)
	}

	// Ainda dentro da janela: Sweep não remove nada.
	if removed := l.Sweep(now.Add(30 * time.Second)); removed != 0 {
		t.Fatalf("Sweep dentro da janela não deveria remover nada, removeu %d", removed)
	}

	// Passada a janela, sem nenhuma revisita: Sweep remove a chave ociosa.
	if removed := l.Sweep(now.Add(61 * time.Second)); removed != 1 {
		t.Fatalf("Sweep após expirar a janela deveria remover 1 chave, removeu %d", removed)
	}
	if got := len(l.attempts); got != 0 {
		t.Fatalf("mapa deveria estar vazio após o Sweep, tem %d chaves", got)
	}
}

func TestSweepKeepsKeysStillWithinWindow(t *testing.T) {
	l := NewLimiter(time.Minute, 5)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	l.allowAt("tenant-ativo", now)
	if removed := l.Sweep(now.Add(time.Second)); removed != 0 {
		t.Fatalf("Sweep não deveria remover chave ainda dentro da janela, removeu %d", removed)
	}
	if res := l.allowAt("tenant-ativo", now.Add(time.Second)); !res.Allowed {
		t.Fatalf("chave preservada pelo Sweep deveria continuar contando normalmente, resultado=%+v", res)
	}
}

func TestMaxKeysCapEvictsOldestUnblockedKeyUnderBurstOfDistinctIPs(t *testing.T) {
	l := NewLimiterWithCap(time.Minute, 2, 3)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	for i, ip := range []string{"ip-1", "ip-2", "ip-3"} {
		if res := l.allowAt(ip, now.Add(time.Duration(i)*time.Millisecond)); !res.Allowed {
			t.Fatalf("%s deveria ser permitido dentro do teto, resultado=%+v", ip, res)
		}
	}
	if got := len(l.attempts); got != 3 {
		t.Fatalf("mapa deveria ter 3 chaves (no teto), tem %d", got)
	}

	// ip-4 estoura o teto de 3 chaves: ip-1 (mais antiga, não bloqueada) é
	// despejada para abrir espaço, sem exceder o teto.
	if res := l.allowAt("ip-4", now.Add(10*time.Millisecond)); !res.Allowed {
		t.Fatalf("ip-4 deveria ser permitido após despejar a chave mais antiga, resultado=%+v", res)
	}
	if got := len(l.attempts); got != 3 {
		t.Fatalf("mapa não deveria crescer além do teto, tem %d chaves", got)
	}
	if _, ok := l.attempts["ip-1"]; ok {
		t.Fatalf("ip-1 deveria ter sido despejada por ser a mais antiga e não bloqueada")
	}

	// Uma nova tentativa de ip-1 é tratada como chave nova (estado perdido),
	// nunca como se ainda estivesse bloqueada — ela não estava bloqueada
	// quando foi despejada.
	if res := l.allowAt("ip-1", now.Add(20*time.Millisecond)); !res.Allowed {
		t.Fatalf("ip-1 após despejo deveria voltar a ser permitida, resultado=%+v", res)
	}
}

func TestMaxKeysCapNeverEvictsAnAlreadyBlockedKey(t *testing.T) {
	l := NewLimiterWithCap(time.Minute, 1, 2)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

	// ip-bloqueado consome sua única cota e passa a estar bloqueada.
	if res := l.allowAt("ip-bloqueado", now); !res.Allowed {
		t.Fatalf("1ª tentativa de ip-bloqueado deveria ser permitida, resultado=%+v", res)
	}
	if res := l.allowAt("ip-bloqueado", now.Add(time.Millisecond)); res.Allowed {
		t.Fatalf("2ª tentativa de ip-bloqueado deveria ser bloqueada, resultado=%+v", res)
	}

	// ip-novo preenche o teto de 2 chaves junto com ip-bloqueado.
	if res := l.allowAt("ip-novo", now.Add(2*time.Millisecond)); !res.Allowed {
		t.Fatalf("ip-novo deveria ser permitido, resultado=%+v", res)
	}

	// ip-mais-novo estoura o teto: a única chave elegível para despejo seria
	// ip-bloqueado (a mais antiga), mas ela está bloqueada e nunca pode ser
	// despejada — a política é fail-closed (nega a nova chave) em vez de
	// desbloquear a chave que já estava estourada.
	res := l.allowAt("ip-mais-novo", now.Add(3*time.Millisecond))
	if res.Allowed {
		t.Fatalf("ip-mais-novo deveria ser negada (fail-closed) quando só há chave bloqueada para despejar, resultado=%+v", res)
	}

	// ip-bloqueado continua bloqueada: nunca passou sem limite por conta do
	// estouro do teto.
	if res := l.allowAt("ip-bloqueado", now.Add(4*time.Millisecond)); res.Allowed {
		t.Fatalf("ip-bloqueado deveria continuar bloqueada após o estouro do teto, resultado=%+v", res)
	}
}

func TestStartSweepStopsCleanlyOnContextCancel(t *testing.T) {
	l := NewLimiter(time.Minute, 5)

	ctx, cancel := context.WithCancel(context.Background())
	l.StartSweep(ctx, time.Millisecond)

	// Deixa pelo menos um tick acontecer para provar que a goroutine roda.
	time.Sleep(20 * time.Millisecond)
	cancel()

	// Nenhuma asserção direta de "a goroutine morreu" é possível sem
	// instrumentação adicional; o teste existe para rodar sob -race e
	// detectar vazamento de goroutine/corrida caso StartSweep continue
	// escrevendo no mapa após o cancelamento. O uso concorrente abaixo, já
	// com o contexto cancelado, não deve mais colidir com o Sweep de fundo.
	for i := 0; i < 5; i++ {
		l.Allow("chave-pos-cancelamento")
	}
}
