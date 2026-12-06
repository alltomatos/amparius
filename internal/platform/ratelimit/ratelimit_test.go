package ratelimit

import (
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
