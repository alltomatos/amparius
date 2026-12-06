package entitlement

import (
	"testing"
	"time"
)

// TestLicenseDateUsesSaoPauloCivilDay prova a régua de vigência da licença:
// valid_to vale até 23:59:59 BRT do próprio dia e expira às 00:00 BRT do dia
// seguinte. Com at.UTC().Format("2006-01-02") os dois instantes abaixo caíam
// em 11/03 e a licença expirava às 21:00 BRT (issue #182).
func TestLicenseDateUsesSaoPauloCivilDay(t *testing.T) {
	brt := time.FixedZone("BRT", -3*60*60)
	cases := []struct {
		name    string
		at      time.Time
		want    string
		utcDiff string
	}{
		{"23:59:59 BRT do valid_to", time.Date(2026, 3, 10, 23, 59, 59, 0, brt), "2026-03-10", "2026-03-11"},
		{"21:00:00 BRT do valid_to", time.Date(2026, 3, 10, 21, 0, 0, 0, brt), "2026-03-10", "2026-03-11"},
		{"00:00:00 BRT do dia seguinte", time.Date(2026, 3, 11, 0, 0, 0, 0, brt), "2026-03-11", "2026-03-11"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := licenseDate(tc.at); got != tc.want {
				t.Fatalf("licenseDate(%s) = %s, esperado %s (dia civil America/Sao_Paulo)",
					tc.at.Format(time.RFC3339), got, tc.want)
			}
			// Documenta o valor que a régua UTC devolveria: nos dois primeiros
			// casos ele é 11/03 e a licença expiraria 3 horas antes do fim do
			// dia local.
			if got := tc.at.UTC().Format("2006-01-02"); got != tc.utcDiff {
				t.Fatalf("instante de teste não discrimina: UTC=%s, esperado %s", got, tc.utcDiff)
			}
		})
	}
}

// TestLicenseDayKeepsCivilDateInput prova que a data já normalizada trocada
// entre serviços (meia-noite UTC, como ModuleQuota e resolveDates recebem)
// não é deslocada para o dia anterior pela conversão de fuso.
func TestLicenseDayKeepsCivilDateInput(t *testing.T) {
	civil := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if got := licenseDate(civil); got != "2026-11-01" {
		t.Fatalf("licenseDate(data civil 2026-11-01) = %s, esperado 2026-11-01", got)
	}
}
