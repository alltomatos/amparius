package identity

import (
	"testing"
	"time"
)

// TestRefreshRaceWindowBoundaries fixa a regra pura de isRefreshRace sem banco:
// dentro da janela e família sadia é corrida (não revoga); fora dela, revogado
// ou com família revogada é reuso (revoga). A regra é fail-closed por desenho —
// qualquer dúvida cai no caminho de reuso.
func TestRefreshRaceWindowBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 13, 15, 0, 0, 0, time.UTC)
	rotatedAgo := func(d time.Duration) *time.Time {
		at := now.Add(-d)
		return &at
	}
	cases := []struct {
		name          string
		record        RefreshRecord
		familyRevoked bool
		want          bool
	}{
		{name: "token ainda não rotacionado", record: RefreshRecord{}, want: false},
		{name: "rotação agora", record: RefreshRecord{RotatedAt: rotatedAgo(0)}, want: true},
		{name: "rotação há 14,9 s", record: RefreshRecord{RotatedAt: rotatedAgo(14900 * time.Millisecond)}, want: true},
		{name: "rotação exatamente na janela", record: RefreshRecord{RotatedAt: rotatedAgo(refreshRaceWindow)}, want: true},
		{name: "rotação há 15,1 s", record: RefreshRecord{RotatedAt: rotatedAgo(refreshRaceWindow + 100*time.Millisecond)}, want: false},
		{name: "rotação há 1 minuto", record: RefreshRecord{RotatedAt: rotatedAgo(time.Minute)}, want: false},
		{name: "rotação no futuro (relógio do banco à frente)", record: RefreshRecord{RotatedAt: rotatedAgo(-2 * time.Second)}, want: false},
		{name: "token revogado dentro da janela", record: RefreshRecord{RotatedAt: rotatedAgo(time.Second), RevokedAt: rotatedAgo(time.Second)}, want: false},
		{name: "família revogada dentro da janela", record: RefreshRecord{RotatedAt: rotatedAgo(time.Second)}, familyRevoked: true, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isRefreshRace(tc.record, tc.familyRevoked, now); got != tc.want {
				t.Fatalf("isRefreshRace() = %v, esperado %v (record=%+v familyRevoked=%v)", got, tc.want, tc.record, tc.familyRevoked)
			}
		})
	}
}
