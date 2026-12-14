package finance

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPaymentListCursorRoundTrip(t *testing.T) {
	paidAt := time.Date(2026, 12, 5, 3, 0, 0, 123456000, time.UTC)
	id := uuid.MustParse("018f0000-0000-7000-8000-000000000001")
	cursor := PaymentListPosition{PaidAt: paidAt, ID: id}.encode()
	decoded, err := decodePaymentListPosition(cursor)
	if err != nil {
		t.Fatalf("decode cursor: %v", err)
	}
	if !decoded.PaidAt.Equal(paidAt) || decoded.ID != id {
		t.Fatalf("cursor decodificado = %+v, esperado paid_at=%s id=%s", decoded, paidAt, id)
	}
}

func TestPaymentListCursorInvalid(t *testing.T) {
	validID := "018f0000-0000-7000-8000-000000000001"
	for name, raw := range map[string]string{
		"vazio":                "",
		"base64 inválido":      "!!!",
		"sem separador":        base64.RawURLEncoding.EncodeToString([]byte("2026-12-05T03:00:00Z")),
		"timestamp inválido":   base64.RawURLEncoding.EncodeToString([]byte("nao-e-data/" + validID)),
		"uuid nil":             base64.RawURLEncoding.EncodeToString([]byte("2026-12-05T03:00:00Z/00000000-0000-0000-0000-000000000000")),
		"uuid inválido":        base64.RawURLEncoding.EncodeToString([]byte("2026-12-05T03:00:00Z/x")),
		"excessivamente longo": string(make([]byte, 201)),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := decodePaymentListPosition(raw); err == nil {
				t.Fatalf("cursor %q deveria ser inválido", raw)
			}
		})
	}
}

func TestParsePaymentListFilter(t *testing.T) {
	companyID := uuid.MustParse("018f0000-0000-7000-8000-000000000010")
	cursor := PaymentListPosition{
		PaidAt: time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC),
		ID:     uuid.MustParse("018f0000-0000-7000-8000-000000000001"),
	}.encode()
	filter, err := parsePaymentListFilter("limit=25&paid_from=2026-12-05&paid_to=2026-12-06&method=pix&direction=payable&company_id=" + companyID.String() + "&cursor=" + cursor)
	if err != nil {
		t.Fatalf("parse filtro válido: %v", err)
	}
	if filter.Limit != 25 || filter.Method != "pix" || filter.Direction != "payable" || filter.CompanyID != companyID {
		t.Fatalf("filtro inesperado: %+v", filter)
	}
	if filter.PaidFrom == nil || filter.PaidFrom.Format(paymentDateLayout) != "2026-12-05" ||
		filter.PaidTo == nil || filter.PaidTo.Format(paymentDateLayout) != "2026-12-06" {
		t.Fatalf("período inesperado: from=%v to=%v", filter.PaidFrom, filter.PaidTo)
	}
	if filter.After == nil || filter.After.ID.String() != "018f0000-0000-7000-8000-000000000001" {
		t.Fatalf("cursor inesperado: %+v", filter.After)
	}

	empty, err := parsePaymentListFilter("")
	if err != nil {
		t.Fatalf("filtro vazio: %v", err)
	}
	if empty.Limit != 0 || empty.Method != "" || empty.Direction != "" || empty.CompanyID != uuid.Nil || empty.After != nil {
		t.Fatalf("filtro vazio inesperado: %+v", empty)
	}

	for name, query := range map[string]string{
		"limit zero":             "limit=0",
		"limit negativo":         "limit=-1",
		"limit não inteiro":      "limit=abc",
		"paid_from inválido":     "paid_from=05/12/2026",
		"paid_to inválido":       "paid_to=2026-13-01",
		"período invertido":      "paid_from=2026-12-06&paid_to=2026-12-05",
		"method inválido":        "method=cheque",
		"direction inválida":     "direction=sale",
		"company_id inválido":    "company_id=nao-uuid",
		"company_id nil":         "company_id=00000000-0000-0000-0000-000000000000",
		"cursor inválido":        "cursor=!!!",
		"parâmetro desconhecido": "status=open",
		"parâmetro repetido":     "limit=1&limit=2",
		"método repetido":        "method=pix&method=cash",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parsePaymentListFilter(query); err == nil {
				t.Fatalf("query %q deveria ser inválida", query)
			}
		})
	}
}

func TestPaymentCivilDayBounds(t *testing.T) {
	date := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	start := paymentCivilDayStart(date)
	end := paymentCivilDayEndExclusive(date)
	if want := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC); !start.Equal(want) {
		t.Fatalf("início do dia civil = %s, esperado %s", start, want)
	}
	if want := time.Date(2026, 12, 6, 3, 0, 0, 0, time.UTC); !end.Equal(want) {
		t.Fatalf("fim exclusivo do dia civil = %s, esperado %s", end, want)
	}
}

func TestPaymentListItemResponse(t *testing.T) {
	paymentID := uuid.MustParse("018f0000-0000-7000-8000-000000000001")
	installmentID := uuid.MustParse("018f0000-0000-7000-8000-000000000002")
	titleID := uuid.MustParse("018f0000-0000-7000-8000-000000000003")
	companyID := uuid.MustParse("018f0000-0000-7000-8000-000000000004")
	partyID := uuid.MustParse("018f0000-0000-7000-8000-000000000005")
	settlementID := uuid.MustParse("018f0000-0000-7000-8000-000000000006")
	ruleID := uuid.MustParse("018f0000-0000-7000-8000-000000000007")
	paidAt := time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)
	computedAt := paidAt.Add(2 * time.Second)
	interestFrom := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	legacy := PaymentListItem{
		Payment: Payment{ID: paymentID, InstallmentID: installmentID,
			AmountCents: 7000, PrincipalAmountCents: 7000, PaidAt: paidAt, Method: "boleto", Reference: "REF"},
		TitleID: titleID, CompanyID: uuid.Nil, Direction: "payable", PartyID: uuid.Nil, PartyName: "",
	}
	response := paymentListItemResponse(legacy)
	if response["id"] != paymentID.String() || response["installment_id"] != installmentID.String() ||
		response["title_id"] != titleID.String() || response["company_id"] != nil ||
		response["party_id"] != nil || response["party_name"] != nil ||
		response["direction"] != "payable" || response["paid_at"] != "2026-12-05T03:00:00Z" ||
		response["method"] != "boleto" || response["reference"] != "REF" {
		t.Fatalf("campos do pagamento legado inesperados: %+v", response)
	}
	if response["settlement_id"] != nil || response["rule_id"] != nil || response["rule_version"] != nil ||
		response["interest_from"] != nil || response["computed_at"] != nil {
		t.Fatalf("legado sem settlement deveria ter metadados de settlement nulos: %+v", response)
	}
	if response["amount_cents"] != int64(7000) || response["principal_amount_cents"] != int64(7000) ||
		response["payment_amount_cents"] != int64(7000) || response["principal_paid_cents"] != int64(7000) ||
		response["total_due_cents"] != int64(7000) || response["principal_before_cents"] != int64(0) ||
		response["principal_after_cents"] != int64(0) || response["penalty_total_cents"] != int64(0) ||
		response["interest_total_cents"] != int64(0) || response["discount_total_cents"] != int64(0) ||
		response["penalty_paid_cents"] != int64(0) || response["interest_paid_cents"] != int64(0) ||
		response["principal_written_off_cents"] != int64(0) || response["charges_paid_cents"] != int64(0) {
		t.Fatalf("composição legada inesperada (zeros/principal legado): %+v", response)
	}
	if response["reversed"] != false || response["reversal"] != nil {
		t.Fatalf("campos aditivos de estorno inesperados: %+v", response)
	}

	settled := legacy
	settled.CompanyID = companyID
	settled.PartyID = partyID
	settled.PartyName = "Fornecedor Fictício"
	settled.AmountCents = 25600
	settled.PrincipalAmountCents = 25000
	settled.Settlement = &Settlement{
		ID: settlementID, PaymentID: paymentID, InstallmentID: installmentID,
		RuleID: ruleID, RuleVersion: 1,
		PaymentAmountCents: 25600, PrincipalBeforeCents: 25000, PrincipalAfterCents: 0,
		PenaltyTotalCents: 500, InterestTotalCents: 100, DiscountTotalCents: 0,
		PenaltyPaidCents: 500, InterestPaidCents: 100, PrincipalPaidCents: 25000,
		PrincipalWrittenOffCents: 0, ChargesPaidCents: 600, TotalDueCents: 25600,
		DaysLate: 4, GraceDays: 0, InterestFrom: &interestFrom, PaidAt: paidAt, ComputedAt: computedAt,
	}
	response = paymentListItemResponse(settled)
	if response["settlement_id"] != settlementID.String() || response["rule_id"] != ruleID.String() ||
		response["rule_version"] != 1 || response["interest_from"] != "2026-12-01" ||
		response["computed_at"] != computedAt.Format(time.RFC3339Nano) ||
		response["party_name"] != "Fornecedor Fictício" || response["company_id"] != companyID.String() ||
		response["party_id"] != partyID.String() {
		t.Fatalf("campos do settlement inesperados: %+v", response)
	}
	if response["payment_amount_cents"] != int64(25600) || response["principal_paid_cents"] != int64(25000) ||
		response["principal_written_off_cents"] != int64(0) || response["penalty_paid_cents"] != int64(500) ||
		response["interest_paid_cents"] != int64(100) || response["charges_paid_cents"] != int64(600) ||
		response["total_due_cents"] != int64(25600) || response["days_late"] != 4 ||
		response["reversed"] != false || response["reversal"] != nil {
		t.Fatalf("composição do settlement inesperada: %+v", response)
	}
}
