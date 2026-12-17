package finance

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/google/uuid"
)

func bankAccountTestPayload() bankAccountPayload {
	bank := " 001 "
	branch := " 0123 "
	account := " 00099-0 "
	at := "2090-01-02"
	return bankAccountPayload{
		CompanyID:           uuid.MustParse("01900000-0000-7000-8000-000000000001"),
		Name:                "  Conta corrente matriz  ",
		Kind:                "checking",
		BankCode:            &bank,
		Branch:              &branch,
		AccountNumber:       &account,
		OpeningBalanceCents: json.RawMessage("250000"),
		OpeningBalanceAt:    &at,
	}
}

func TestBankAccountPayloadValidation(t *testing.T) {
	if MaxFinanceAmountCents != 999999999999999 {
		t.Fatalf("MAX_FINANCE_AMOUNT_CENTS = %d", MaxFinanceAmountCents)
	}
	account, err := bankAccountTestPayload().account()
	if err != nil {
		t.Fatalf("payload válido rejeitado: %v", err)
	}
	if account.Name != "Conta corrente matriz" || account.Kind != "checking" ||
		account.BankCode == nil || *account.BankCode != "001" ||
		account.Branch == nil || *account.Branch != "0123" ||
		account.AccountNumber == nil || *account.AccountNumber != "00099-0" ||
		account.OpeningBalanceCents != 250000 || account.OpeningBalanceAt == nil || *account.OpeningBalanceAt != "2090-01-02" {
		t.Fatalf("conta normalizada inesperada: %+v", account)
	}

	// Limites monetários e datas: 0, 1 e MAX aceitos; MAX+1, negativos,
	// fracionários e texto recusados.
	for _, raw := range []string{"0", "1", "999999999999999"} {
		payload := bankAccountTestPayload()
		payload.OpeningBalanceCents = json.RawMessage(raw)
		if _, err := payload.account(); err != nil {
			t.Fatalf("saldo %s deveria ser aceito: %v", raw, err)
		}
	}
	for _, raw := range []string{"", "null", "-1", "1.5", "1e3", `"100"`, "true", "1000000000000000", "999999999999999999999"} {
		payload := bankAccountTestPayload()
		payload.OpeningBalanceCents = json.RawMessage(raw)
		if _, err := payload.account(); err == nil {
			t.Fatalf("saldo %q deveria ser recusado", raw)
		}
	}
	for _, kind := range []string{"checking", "savings"} {
		payload := bankAccountTestPayload()
		payload.Kind = kind
		if _, err := payload.account(); err != nil {
			t.Fatalf("kind %s deveria ser aceito: %v", kind, err)
		}
	}
	for _, kind := range []string{"cash", "", "other"} {
		payload := bankAccountTestPayload()
		payload.Kind = kind
		if _, err := payload.account(); err == nil {
			t.Fatalf("kind %q deveria ser recusado", kind)
		}
	}
	// Campos bancários opcionais: vazio após trim vira nil; zeros à esquerda
	// preservados; limites em runas e NUL.
	empty := bankAccountTestPayload()
	spaces := "   "
	empty.BankCode, empty.Branch, empty.AccountNumber = &spaces, &spaces, &spaces
	normalized, err := empty.account()
	if err != nil || normalized.BankCode != nil || normalized.Branch != nil || normalized.AccountNumber != nil {
		t.Fatalf("campos vazios deveriam virar nil: %+v (%v)", normalized, err)
	}
	nilValue := bankAccountTestPayload()
	nilValue.BankCode, nilValue.Branch, nilValue.AccountNumber = nil, nil, nil
	if _, err := nilValue.account(); err != nil {
		t.Fatalf("campos omitidos deveriam ser aceitos: %v", err)
	}
	long := func(n int) string { return strings.Repeat("1", n) }
	for name, mutate := range map[string]func(*bankAccountPayload){
		"company nil":       func(p *bankAccountPayload) { p.CompanyID = uuid.Nil },
		"name empty":        func(p *bankAccountPayload) { p.Name = "" },
		"name spaces":       func(p *bankAccountPayload) { p.Name = "   " },
		"name long":         func(p *bankAccountPayload) { p.Name = strings.Repeat("á", 121) },
		"name nul":          func(p *bankAccountPayload) { p.Name = "a\x00b" },
		"bank long":         func(p *bankAccountPayload) { v := long(11); p.BankCode = &v },
		"bank nul":          func(p *bankAccountPayload) { v := "1\x002"; p.BankCode = &v },
		"branch long":       func(p *bankAccountPayload) { v := long(21); p.Branch = &v },
		"branch nul":        func(p *bankAccountPayload) { v := "1\x002"; p.Branch = &v },
		"account long":      func(p *bankAccountPayload) { v := long(31); p.AccountNumber = &v },
		"account nul":       func(p *bankAccountPayload) { v := "1\x002"; p.AccountNumber = &v },
		"date missing":      func(p *bankAccountPayload) { p.OpeningBalanceAt = nil },
		"date invalid":      func(p *bankAccountPayload) { v := "2026-02-30"; p.OpeningBalanceAt = &v },
		"date format":       func(p *bankAccountPayload) { v := "16/12/2026"; p.OpeningBalanceAt = &v },
		"date year zero":    func(p *bankAccountPayload) { v := "0000-01-01"; p.OpeningBalanceAt = &v },
		"date blank spaces": func(p *bankAccountPayload) { v := "   "; p.OpeningBalanceAt = &v },
	} {
		payload := bankAccountTestPayload()
		mutate(&payload)
		if _, err := payload.account(); err == nil {
			t.Fatalf("caso %q deveria ser recusado", name)
		}
	}
	// 120 runas e nome com acentos são aceitos; data passada, hoje e futura
	// também.
	boundary := bankAccountTestPayload()
	boundary.Name = strings.Repeat("á", 120)
	if _, err := boundary.account(); err != nil {
		t.Fatalf("nome de 120 runas deveria ser aceito: %v", err)
	}
	for _, date := range []string{"2020-01-01", time.Now().Format(time.DateOnly), "2090-01-02"} {
		payload := bankAccountTestPayload()
		payload.OpeningBalanceAt = &date
		if _, err := payload.account(); err != nil {
			t.Fatalf("data %s deveria ser aceita: %v", date, err)
		}
	}
}

func TestBankAccountAuditDetailHasNoPIIAndPassesValidator(t *testing.T) {
	tenant := uuid.MustParse("01900000-0000-7000-8000-000000000010")
	accountID := uuid.MustParse("01900000-0000-7000-8000-000000000011")
	company := uuid.MustParse("01900000-0000-7000-8000-000000000012")
	bank, branch, number, at := "001", "1234", "56789-0", "2026-12-16"
	item := BankAccount{
		ID: accountID, CompanyID: company, Name: "Conta com nome sensível", Kind: "checking",
		BankCode: &bank, Branch: &branch, AccountNumber: &number, Status: "active",
		OpeningBalanceCents: 250000, OpeningBalanceAt: &at,
	}
	detail, err := bankAccountAuditDetail(tenant, item, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := audit.ValidateDetail(detail); err != nil {
		t.Fatalf("detalhe canônico rejeitado por ValidateDetail: %v (%s)", err, detail)
	}
	var payload map[string]any
	if err := json.Unmarshal(detail, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload) != 8 {
		t.Fatalf("detalhe deve ter exatamente 8 chaves: %s", detail)
	}
	for _, forbidden := range []string{"name", "bank_code", "branch", "account_number", "before", "after"} {
		if _, exists := payload[forbidden]; exists {
			t.Fatalf("detalhe expõe %q: %s", forbidden, detail)
		}
	}
	for key, value := range payload {
		if text, ok := value.(string); ok {
			switch key {
			case "tenant_id", "bank_account_id", "company_id", "kind", "status", "opening_balance_at":
			default:
				t.Fatalf("detalhe tem string inesperada em %q: %s", key, detail)
			}
			if text == item.Name || text == bank || text == branch || text == number {
				t.Fatalf("detalhe contém nome ou dados bancários em %q: %s", key, detail)
			}
		}
	}
	if payload["tenant_id"] != tenant.String() || payload["bank_account_id"] != accountID.String() ||
		payload["company_id"] != company.String() || payload["kind"] != "checking" || payload["status"] != "active" ||
		payload["opening_balance_cents"] != float64(250000) || payload["opening_balance_at"] != at ||
		payload["bank_identifier_complete"] != true {
		t.Fatalf("detalhe canônico divergente: %s", detail)
	}
	for _, variant := range []string{
		`{"tenant_id":"` + tenant.String() + `","name":"Conta X"}`,
		`{"tenant_id":"` + tenant.String() + `","account_number":"1234567890"}`,
	} {
		if err := audit.ValidateDetail(json.RawMessage(variant)); err == nil {
			t.Fatalf("variante proibida deveria ser rejeitada: %s", variant)
		}
	}
}
