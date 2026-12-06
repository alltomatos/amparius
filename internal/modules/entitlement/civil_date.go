package entitlement

import (
	"time"

	// O binário roda em alpine sem /usr/share/zoneinfo. Sem o banco de fusos
	// embutido, time.LoadLocation("America/Sao_Paulo") falharia no runtime e
	// a vigência cairia silenciosamente em UTC — o defeito que a régua de dia
	// civil corrige (ADR 0058 §2.2 / ADR 0007).
	_ "time/tzdata"
)

// saoPauloLocation é o fuso da régua de vigência de licença.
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

// civilDateSp devolve o dia civil de America/Sao_Paulo do instante at,
// representado como meia-noite UTC para comparar com colunas DATE. É a mesma
// régua do ADR 0058 §2.2: `valid_to` vale até 23:59:59 BRT do próprio dia e
// expira às 00:00 BRT do dia seguinte, não às 21:00 BRT (quando o dia UTC vira).
func civilDateSp(at time.Time) time.Time {
	local := at.In(saoPauloLocation)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

// isCivilDate reconhece a data já normalizada que os serviços do módulo
// trocam (meia-noite UTC): ModuleQuota e resolveDates recebem data, não
// instante.
func isCivilDate(at time.Time) bool {
	utc := at.UTC()
	return at.Location() == time.UTC &&
		utc.Hour() == 0 && utc.Minute() == 0 && utc.Second() == 0 && utc.Nanosecond() == 0
}

// licenseDay normaliza o argumento de vigência para uma data comparável com
// as colunas DATE. Aceita as duas formas usadas pelos chamadores: data civil
// (meia-noite UTC) é mantida como está; instante real (time.Now em
// Check/List) é convertido para o dia civil de America/Sao_Paulo.
func licenseDay(at time.Time) time.Time {
	if isCivilDate(at) {
		return at.UTC()
	}
	return civilDateSp(at)
}

// licenseDate formata o dia de vigência para o predicado SQL (`$n::date`).
func licenseDate(at time.Time) string {
	return licenseDay(at).Format("2006-01-02")
}
