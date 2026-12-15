package finance

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestInstallmentListCursorRoundTrip(t *testing.T) {
	dueDate := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	id := uuid.MustParse("018f0000-0000-7000-8000-000000000001")
	cursor := InstallmentListPosition{DueDate: dueDate, ID: id}.encode()
	decoded, err := decodeInstallmentListPosition(cursor)
	if err != nil {
		t.Fatalf("decode cursor: %v", err)
	}
	if !decoded.DueDate.Equal(dueDate) || decoded.ID != id {
		t.Fatalf("cursor decodificado = %+v, esperado due_date=%s id=%s", decoded, dueDate, id)
	}
}

func TestInstallmentListCursorInvalid(t *testing.T) {
	validID := "018f0000-0000-7000-8000-000000000001"
	for name, raw := range map[string]string{
		"vazio":                "",
		"base64 inválido":      "!!!",
		"sem separador":        base64.RawURLEncoding.EncodeToString([]byte("2026-12-01")),
		"data inválida":        base64.RawURLEncoding.EncodeToString([]byte("nao-e-data/" + validID)),
		"uuid nil":             base64.RawURLEncoding.EncodeToString([]byte("2026-12-01/00000000-0000-0000-0000-000000000000")),
		"uuid inválido":        base64.RawURLEncoding.EncodeToString([]byte("2026-12-01/x")),
		"excessivamente longo": string(make([]byte, 201)),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodeInstallmentListPosition(raw); err == nil {
				t.Fatalf("cursor %q deveria ser inválido", raw)
			}
		})
	}
}

func TestParseInstallmentListFilter(t *testing.T) {
	companyID := uuid.MustParse("018f0000-0000-7000-8000-000000000010")
	cursor := InstallmentListPosition{
		DueDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		ID:      uuid.MustParse("018f0000-0000-7000-8000-000000000001"),
	}.encode()
	filter, err := parseInstallmentListFilter("limit=25&status=partially_paid&direction=payable&due_from=2026-12-01&due_to=2026-12-31&company_id=" + companyID.String() + "&cursor=" + cursor)
	if err != nil {
		t.Fatalf("parse filtro válido: %v", err)
	}
	if filter.Limit != 25 || filter.Status != "partially_paid" || filter.Direction != "payable" || filter.CompanyID != companyID {
		t.Fatalf("filtro inesperado: %+v", filter)
	}
	if filter.DueFrom == nil || filter.DueFrom.Format(installmentDateLayout) != "2026-12-01" ||
		filter.DueTo == nil || filter.DueTo.Format(installmentDateLayout) != "2026-12-31" {
		t.Fatalf("período inesperado: from=%v to=%v", filter.DueFrom, filter.DueTo)
	}
	if filter.After == nil || filter.After.ID.String() != "018f0000-0000-7000-8000-000000000001" {
		t.Fatalf("cursor inesperado: %+v", filter.After)
	}

	empty, err := parseInstallmentListFilter("")
	if err != nil {
		t.Fatalf("filtro vazio: %v", err)
	}
	if empty.Limit != 0 || empty.Status != "" || empty.Direction != "" || empty.CompanyID != uuid.Nil || empty.After != nil {
		t.Fatalf("filtro vazio inesperado: %+v", empty)
	}

	for name, query := range map[string]string{
		"limit zero":             "limit=0",
		"limit negativo":         "limit=-1",
		"limit não inteiro":      "limit=abc",
		"status inválido":        "status=archived",
		"direction inválida":     "direction=sale",
		"due_from inválido":      "due_from=01/12/2026",
		"due_to inválido":        "due_to=2026-02-30",
		"período invertido":      "due_from=2026-12-06&due_to=2026-12-05",
		"company_id inválido":    "company_id=nao-uuid",
		"company_id nil":         "company_id=00000000-0000-0000-0000-000000000000",
		"cursor inválido":        "cursor=!!!",
		"parâmetro desconhecido": "method=pix",
		"parâmetro repetido":     "limit=1&limit=2",
		"status repetido":        "status=open&status=paid",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseInstallmentListFilter(query); err == nil {
				t.Fatalf("query %q deveria ser inválida", query)
			}
		})
	}
}
