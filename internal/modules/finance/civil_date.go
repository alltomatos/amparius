package finance

import (
	"time"

	// O binário roda em alpine sem /usr/share/zoneinfo. Sem o banco de fusos
	// embutido, time.LoadLocation("America/Sao_Paulo") falharia no runtime e
	// civilDate cairia silenciosamente em UTC — exatamente o defeito que a
	// régua de dia civil corrige (ADR 0058 §2.2).
	_ "time/tzdata"
)

// saoPauloLocation é o fuso da régua de vigência do módulo (ADR 0058 §2.2).
var saoPauloLocation = loadSaoPauloLocation()

func loadSaoPauloLocation() *time.Location {
	location, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		// Inalcançável com time/tzdata embutido; o fallback existe só para
		// não derrubar o processo em bootstrap.
		return time.UTC
	}
	return location
}

// civilDate devolve o dia civil de America/Sao_Paulo do instante t,
// representado como meia-noite UTC para comparar com colunas DATE. É a régua
// de vigência do módulo (ADR 0058 §2.2): o dia UTC não vale, porque às 21:00
// BRT ele já virou.
func civilDate(t time.Time) time.Time {
	local := t.In(saoPauloLocation)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}
