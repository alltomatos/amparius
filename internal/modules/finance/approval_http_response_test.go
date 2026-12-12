package finance

import "testing"

// TestApprovalResponseActionabilityFields cobre a montagem do JSON da fila:
// actionable/blocked_reason só aparecem quando o repositório tem opinião sobre
// um pedido de caixa pendente; blocked_reason nunca aparece com actionable
// true; pedido já decidido não emite os campos.
func TestApprovalResponseActionabilityFields(t *testing.T) {
	actionableTrue := true
	actionableFalse := false
	reason := approvalBlockedAmountSnapshotChanged

	tests := []struct {
		name           string
		item           Approval
		decision       *ApprovalDecision
		wantActionable any
		wantReason     any
	}{
		{
			name:           "pendente aplicavel",
			item:           Approval{Actionable: &actionableTrue},
			wantActionable: true,
			wantReason:     nil,
		},
		{
			name:           "pendente bloqueado",
			item:           Approval{Actionable: &actionableFalse, BlockedReason: &reason},
			wantActionable: false,
			wantReason:     approvalBlockedAmountSnapshotChanged,
		},
		{
			name:           "aplicavel nao emite motivo mesmo se preenchido",
			item:           Approval{Actionable: &actionableTrue, BlockedReason: &reason},
			wantActionable: true,
			wantReason:     nil,
		},
		{
			name:           "sem opiniao",
			item:           Approval{},
			wantActionable: nil,
			wantReason:     nil,
		},
		{
			name:           "decidido nao emite campos",
			item:           Approval{Actionable: &actionableFalse, BlockedReason: &reason},
			decision:       &ApprovalDecision{Decision: "approved"},
			wantActionable: nil,
			wantReason:     nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			response := approvalResponse(tc.item, tc.decision)
			gotActionable, hasActionable := response["actionable"]
			if tc.wantActionable == nil {
				if hasActionable {
					t.Fatalf("actionable deveria estar ausente, veio %v", gotActionable)
				}
			} else if !hasActionable || gotActionable != tc.wantActionable {
				t.Fatalf("actionable = %v (presente=%v), quer %v", gotActionable, hasActionable, tc.wantActionable)
			}
			gotReason, hasReason := response["blocked_reason"]
			if tc.wantReason == nil {
				if hasReason {
					t.Fatalf("blocked_reason deveria estar ausente, veio %v", gotReason)
				}
				return
			}
			if !hasReason || gotReason != tc.wantReason {
				t.Fatalf("blocked_reason = %v (presente=%v), quer %v", gotReason, hasReason, tc.wantReason)
			}
		})
	}
}
