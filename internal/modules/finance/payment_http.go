package finance

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// listPayments atende GET /v1/finance/payments (#269, F2-2): lista read-only
// paginada por cursor (paid_at, id) com filtros combináveis e escopo por CNPJ.
func (h productionHandler) listPayments(w http.ResponseWriter, r *http.Request) {
	filter, err := parsePaymentListFilter(r.URL.RawQuery)
	if err != nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	items, next, err := h.service.ListPaymentPage(r.Context(), filter)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		response = append(response, paymentListItemResponse(item))
	}
	payload := map[string]any{"items": response}
	if next != nil {
		payload["next_cursor"] = next.encode()
	}
	writeFinanceProductionJSON(w, http.StatusOK, payload)
}

// getPayment atende GET /v1/finance/payments/{id}. Pagamento de outro tenant ou
// fora do escopo restrito responde 404 FINANCE_REFERENCE_NOT_FOUND.
func (h productionHandler) getPayment(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeFinanceProductionError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de pagamento inválido")
		return
	}
	item, err := h.service.GetPaymentByID(r.Context(), id)
	if err != nil {
		writeFinanceProductionServiceError(w, r, err)
		return
	}
	writeFinanceProductionJSON(w, http.StatusOK, paymentListItemResponse(item))
}

// paymentListItemResponse expõe o pagamento e a composição do settlement em
// centavos inteiros e UTC. Baixa legada sem settlement aparece com a composição
// zerada e o principal legado (payment.principal_amount); reversed/reversal são
// campos aditivos da F2-3 (aqui sempre false/null). party_name é nullable.
func paymentListItemResponse(item PaymentListItem) map[string]any {
	var settlementID any
	var ruleID any
	var ruleVersion any
	var interestFrom any
	var computedAt any
	var paymentAmount, principalBefore, principalAfter int64
	var penaltyTotal, interestTotal, discountTotal int64
	var penaltyPaid, interestPaid, principalPaid, principalWrittenOff int64
	var chargesPaid, totalDue int64
	var daysLate, graceDays int
	if item.Settlement != nil {
		s := item.Settlement
		settlementID = s.ID.String()
		ruleID = optionalID(s.RuleID)
		if s.RuleVersion > 0 {
			ruleVersion = s.RuleVersion
		}
		paymentAmount = s.PaymentAmountCents
		principalBefore = s.PrincipalBeforeCents
		principalAfter = s.PrincipalAfterCents
		penaltyTotal = s.PenaltyTotalCents
		interestTotal = s.InterestTotalCents
		discountTotal = s.DiscountTotalCents
		penaltyPaid = s.PenaltyPaidCents
		interestPaid = s.InterestPaidCents
		principalPaid = s.PrincipalPaidCents
		principalWrittenOff = s.PrincipalWrittenOffCents
		chargesPaid = s.ChargesPaidCents
		totalDue = s.TotalDueCents
		daysLate = s.DaysLate
		graceDays = s.GraceDays
		if s.InterestFrom != nil {
			interestFrom = s.InterestFrom.UTC().Format("2006-01-02")
		}
		if !s.ComputedAt.IsZero() {
			computedAt = s.ComputedAt.UTC().Format(time.RFC3339Nano)
		}
	} else {
		// Legado sem settlement (anterior à 0059): composição zerada, principal
		// vindo do pagamento legado e sem regra de encargo.
		paymentAmount = item.AmountCents
		principalPaid = item.PrincipalAmountCents
		totalDue = item.AmountCents
	}
	var reversal any
	if item.Reversal != nil {
		rev := item.Reversal
		reversal = map[string]any{
			"reversal_id":              rev.ID.String(),
			"reason_code":              rev.ReasonCode,
			"reversed_cents":           rev.PaymentAmountReversedCents,
			"principal_restored_cents": rev.PrincipalRestoredCents,
			"reversed_at":              rev.ReversedAt.UTC().Format(time.RFC3339Nano),
		}
	}
	return map[string]any{
		"id":                          item.ID.String(),
		"installment_id":              item.InstallmentID.String(),
		"title_id":                    item.TitleID.String(),
		"company_id":                  optionalID(item.CompanyID),
		"direction":                   item.Direction,
		"party_id":                    optionalID(item.PartyID),
		"party_name":                  optionalFinanceStringValue(item.PartyName),
		"amount_cents":                item.AmountCents,
		"principal_amount_cents":      item.PrincipalAmountCents,
		"paid_at":                     item.PaidAt.UTC().Format(time.RFC3339Nano),
		"method":                      item.Method,
		"reference":                   optionalFinanceStringValue(item.Reference),
		"bank_account_id":             optionalID(item.BankAccountID),
		"cash_session_id":             optionalID(item.CashSessionID),
		"settlement_id":               settlementID,
		"payment_amount_cents":        paymentAmount,
		"principal_before_cents":      principalBefore,
		"principal_after_cents":       principalAfter,
		"penalty_total_cents":         penaltyTotal,
		"interest_total_cents":        interestTotal,
		"discount_total_cents":        discountTotal,
		"penalty_paid_cents":          penaltyPaid,
		"interest_paid_cents":         interestPaid,
		"principal_paid_cents":        principalPaid,
		"principal_written_off_cents": principalWrittenOff,
		"charges_paid_cents":          chargesPaid,
		"total_due_cents":             totalDue,
		"days_late":                   daysLate,
		"grace_days":                  graceDays,
		"rule_id":                     ruleID,
		"rule_version":                ruleVersion,
		"interest_from":               interestFrom,
		"computed_at":                 computedAt,
		"reversed":                    item.Reversal != nil,
		"reversal":                    reversal,
	}
}
