package inventory

import (
	"testing"
)

func TestWeightedAverageCents(t *testing.T) {
	cases := []struct {
		name                                                                 string
		previousAverage, previousBalance, incomingQuantity, incomingUnitCost int64
		wantCents                                                            int64
		wantErr                                                              bool
	}{
		{name: "primeira entrada sem saldo anterior", previousAverage: 0, previousBalance: 0, incomingQuantity: 10, incomingUnitCost: 1000, wantCents: 1000},
		{name: "média entre dois lotes de preços diferentes", previousAverage: 1000, previousBalance: 10, incomingQuantity: 10, incomingUnitCost: 1001, wantCents: 1001},
		{name: "arredondamento comercial half up", previousAverage: 1000, previousBalance: 1, incomingQuantity: 1, incomingUnitCost: 1001, wantCents: 1001},
		{name: "base zero é erro explícito", previousAverage: 500, previousBalance: 5, incomingQuantity: -5, incomingUnitCost: 0, wantErr: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := weightedAverageCents(testCase.previousAverage, testCase.previousBalance, testCase.incomingQuantity, testCase.incomingUnitCost)
			if testCase.wantErr {
				if err == nil {
					t.Fatalf("esperava erro, obteve média %d", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("erro inesperado: %v", err)
			}
			if got != testCase.wantCents {
				t.Fatalf("média = %d, esperado %d", got, testCase.wantCents)
			}
		})
	}
}

func TestWeightedAverageCentsRoundingFromADR(t *testing.T) {
	// 10 unidades a R$10,00 + 10 unidades a R$10,01 -> média arredonda para R$10,01
	// (conforme o teste de contrato do schema em integration_test.go).
	got, err := weightedAverageCents(1000, 10, 10, 1001)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if got != 1001 {
		t.Fatalf("média = %d, esperado 1001", got)
	}
}

func TestIdempotencyKeyValidation(t *testing.T) {
	if _, err := idempotencyKey(""); err == nil {
		t.Fatal("esperava erro para chave vazia")
	}
	if _, err := idempotencyKey("   "); err == nil {
		t.Fatal("esperava erro para chave só com espaços")
	}
	long := make([]byte, 201)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := idempotencyKey(string(long)); err == nil {
		t.Fatal("esperava erro para chave acima de 200 runes")
	}
	key, err := idempotencyKey("  minha-chave  ")
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if key != "minha-chave" {
		t.Fatalf("chave = %q, esperado %q", key, "minha-chave")
	}
}

func TestCentsToNumericRoundTrip(t *testing.T) {
	cases := []int64{0, 1, -1, 100, -100, 1001, -1001, 999999}
	for _, cents := range cases {
		text, err := centsToNumeric(cents)
		if err != nil {
			t.Fatalf("centsToNumeric(%d): %v", cents, err)
		}
		back, err := numericToCents(text)
		if err != nil {
			t.Fatalf("numericToCents(%q): %v", text, err)
		}
		if back != cents {
			t.Fatalf("round-trip %d -> %q -> %d", cents, text, back)
		}
	}
}

func TestNumericToCentsRejectsGarbage(t *testing.T) {
	for _, value := range []string{"", "abc", "1.2.3", "+1", "1.234"} {
		if _, err := numericToCents(value); err == nil {
			t.Fatalf("numericToCents(%q) deveria falhar", value)
		}
	}
}
