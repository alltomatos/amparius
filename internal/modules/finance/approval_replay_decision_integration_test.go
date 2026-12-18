package finance_test

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/google/uuid"
)

// TestApprovalReplayCarriesDecisionPostgres prova o P2 do parecer
// ddjdzpdo-a646d3b: repetir POST /v1/finance/approvals com a mesma
// Idempotency-Key devolve o pedido existente com o status/decision reais, e
// pedido já decidido não emite actionable/blocked_reason. Vale para
// cash_close (aprovado e rejeitado) e payment_release.
func TestApprovalReplayCarriesDecisionPostgres(t *testing.T) {
	f := setupCashA2(t)
	tenantID, activeCompany, owner := f.tenant.TenantID, f.tenant.CompanyID, f.tenant.OwnerUserID
	ctxA := cashCtx(tenantID, activeCompany, platformauth.FinanceCompanyScope{Global: true})

	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := f.pool.Exec(f.ctx, query, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, query)
		}
	}

	// Solicitante é um app_user real (auditoria da criação) e quem decide é o
	// owner; assim a segregação de funções não bloqueia as decisões do teste.
	var requesterID uuid.UUID
	if err := f.pool.QueryRow(f.ctx, `INSERT INTO identity.app_user (tenant_id,email,name,status)
		VALUES ($1,$2,'Solicitante replay','active') RETURNING id`,
		tenantID, "replay-"+uuid.NewString()+"@a11y.teste").Scan(&requesterID); err != nil {
		t.Fatalf("criar solicitante: %v", err)
	}

	resolver := scopeHTTPResolver{scope: platformauth.FinanceCompanyScope{Global: true}}
	principal := scopeHTTPPrincipal(tenantID, activeCompany)
	principal.UserID = requesterID
	gate := scopeHTTPGate{principal: principal, token: "token"}
	mux := http.NewServeMux()
	for _, route := range finance.ApprovalAuthenticatedRoutes(f.repo, resolver) {
		handler := platformauth.RequireFinanceScope(resolver)(route.Handler)
		if route.PermissionFunc != nil {
			handler = platformauth.RequireResolved(gate, route.PermissionFunc, slog.Default())(handler)
		} else {
			handler = platformauth.Require(gate, route.Permission, nil)(handler)
		}
		mux.Handle(route.Pattern, handler)
	}

	post := func(idempotencyKey, body string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/finance/approvals", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer token")
		req.Header.Set("Idempotency-Key", idempotencyKey)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		want := http.StatusCreated
		if strings.Contains(body, "cash_session_id") {
			want = http.StatusOK
		}
		if rec.Code != want {
			t.Fatalf("POST approvals (%s): %d %s", idempotencyKey, rec.Code, rec.Body.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatalf("resposta não JSON: %v", err)
		}
		return payload
	}

	// pendingCashClose confere o replay de pedido ainda não decidido: mesmo id,
	// status pending e actionable presente (kind de caixa).
	pendingCashClose := func(payload map[string]any, wantID string) {
		t.Helper()
		if payload["approval_id"] != wantID {
			t.Fatalf("replay mudou o approval_id: %v, quer %s", payload["approval_id"], wantID)
		}
		if payload["status"] != "pending" {
			t.Fatalf("replay pendente status=%v, quer pending", payload["status"])
		}
		actionable, ok := payload["actionable"]
		if !ok || actionable != false {
			t.Fatalf("replay pendente deveria trazer actionable=false: %v", payload)
		}
		if payload["blocked_reason"] != "CASH_CLOSE_AUTHOR_INDETERMINATE" {
			t.Fatalf("replay pendente não deveria trazer blocked_reason: %v", payload)
		}
	}

	// decided confere o replay de pedido já decidido: mesmo id, status real,
	// sem actionable/blocked_reason e com decided_by/decided_at.
	decided := func(payload map[string]any, wantID, wantStatus string, wantDecider uuid.UUID) {
		t.Helper()
		if payload["approval_id"] != wantID {
			t.Fatalf("replay mudou o approval_id: %v, quer %s", payload["approval_id"], wantID)
		}
		if payload["status"] != wantStatus {
			t.Fatalf("replay decidido status=%v, quer %s", payload["status"], wantStatus)
		}
		if _, ok := payload["actionable"]; ok {
			t.Fatalf("replay decidido não deveria trazer actionable: %v", payload)
		}
		if _, ok := payload["blocked_reason"]; ok {
			t.Fatalf("replay decidido não deveria trazer blocked_reason: %v", payload)
		}
		if payload["decided_by"] != wantDecider.String() {
			t.Fatalf("replay decidido decided_by=%v, quer %s", payload["decided_by"], wantDecider)
		}
		if at, ok := payload["decided_at"].(string); !ok || at == "" {
			t.Fatalf("replay decidido sem decided_at: %v", payload)
		}
	}

	// 1) cash_close offline/relay: ADR 0068 D5.1 bloqueia sempre a decisão
	// (autoria indeterminada nesta fatia), aprovar ou rejeitar, antes do
	// INSERT; o pedido continua pendente e o replay por chave segue trazendo
	// o mesmo id sem decisão.
	cashKey := "replay-close-approved-" + uuid.NewString()
	cashBody := `{"cash_session_id":"` + f.sessionAApproval.String() + `"}`
	seedLegacyCashCloseApproval(t, f.pool, tenantID, activeCompany, f.sessionAApproval, requesterID, cashKey)
	first := post(cashKey, cashBody)
	cashID := first["approval_id"].(string)
	pendingCashClose(first, cashID)
	pendingCashClose(post(cashKey, cashBody), cashID)

	get := func(path string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer token")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); rec.Code != http.StatusOK || err != nil {
			t.Fatalf("GET %s: %d %s (%v)", path, rec.Code, rec.Body, err)
		}
		return payload
	}
	const approvalsPath = "/v1/finance/approvals"
	for _, tc := range []struct {
		name         string
		cents, level any
	}{
		{"legacy", nil, nil},
		{"zero", float64(0), "none"},
		{"tenant", float64(125), "tenant"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, key := cashID, cashKey
			if tc.level != nil {
				key = "snapshot-" + uuid.NewString()
				mustExec(`
					INSERT INTO finance.approval (tenant_id,company_id,kind,subject_type,subject_id,amount,
						expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key,
						tolerance_applied_cents,tolerance_applied_level)
					SELECT tenant_id,company_id,kind,subject_type,subject_id,amount,
						expected_amount,counted_amount,difference_amount,reason_code,requested_by,$3,$4,$5
					FROM finance.approval WHERE tenant_id=$1 AND id=$2`,
					tenantID, cashID, key, int64(tc.cents.(float64)), tc.level)
			}
			replay := post(key, cashBody)
			id = replay["approval_id"].(string)
			assertSnapshot := func(surface string, payload map[string]any) {
				t.Helper()
				cents, hasCents := payload["tolerance_applied_cents"]
				level, hasLevel := payload["tolerance_applied_level"]
				if !hasCents || !hasLevel || cents != tc.cents || level != tc.level {
					t.Fatalf("%s snapshot: %v, want %v/%v", surface, payload, tc.cents, tc.level)
				}
			}
			assertSnapshot("replay", replay)
			assertSnapshot("detail", get(approvalsPath+"/"+id))
			for _, raw := range get(approvalsPath)["items"].([]any) {
				item := raw.(map[string]any)
				if item["approval_id"] == id {
					assertSnapshot("list", item)
					return
				}
			}
			t.Fatalf("approval %s missing from list", id)
		})
	}

	if _, _, err := f.repo.DecideApproval(ctxA, uuid.MustParse(cashID), owner, activeCompany, "approved", ""); !errors.Is(err, finance.ErrCashCloseAuthorIndeterminate) {
		t.Fatalf("aprovar pedido offline deveria ser ErrCashCloseAuthorIndeterminate, veio %v", err)
	}
	replayed, err := f.repo.RequestCashCloseApproval(ctxA, cashKey, f.sessionAApproval, requesterID)
	if err != nil {
		t.Fatalf("replay no repositório: %v", err)
	}
	if replayed.Decision != nil {
		t.Fatalf("replay no repositório não deveria trazer decisão (bloqueada): %+v", replayed.Decision)
	}
	pendingCashClose(post(cashKey, cashBody), cashID)

	// 2) cash_close offline/relay rejeitado: mesmo bloqueio, para rejeição.
	rejectSession := uuid.New()
	mustExec(`INSERT INTO finance.cash_session
		(id,tenant_id,user_id,opening_amount,status,point_id,opened_at,closed_at,
		 expected_amount,counted_amount,difference_amount,requires_approval)
		VALUES ($1,$2,$3,100.00,'closed',$4,now(),now(),100.00,90.00,-10.00,true)`,
		rejectSession, tenantID, owner, f.pointA)
	rejectKey := "replay-close-rejected-" + uuid.NewString()
	rejectBody := `{"cash_session_id":"` + rejectSession.String() + `"}`
	seedLegacyCashCloseApproval(t, f.pool, tenantID, activeCompany, rejectSession, requesterID, rejectKey)
	rejectFirst := post(rejectKey, rejectBody)
	rejectID := rejectFirst["approval_id"].(string)
	pendingCashClose(rejectFirst, rejectID)
	if _, _, err := f.repo.DecideApproval(ctxA, uuid.MustParse(rejectID), owner, activeCompany, "rejected", "sem comprovante"); !errors.Is(err, finance.ErrCashCloseAuthorIndeterminate) {
		t.Fatalf("rejeitar pedido offline deveria ser ErrCashCloseAuthorIndeterminate, veio %v", err)
	}
	pendingCashClose(post(rejectKey, rejectBody), rejectID)

	// 3) payment_release: replay preserva id e, antes da decisão, é pendente
	// sem os campos (kind fora de caixa); depois de aprovado, traz a decisão.
	titleID, installmentID := uuid.New(), uuid.New()
	mustExec(`INSERT INTO finance.title (id,tenant_id,direction,amount,due_date,status,origin,company_id)
		VALUES ($1,$2,'payable',100.00,current_date,'open','manual',$3)`, titleID, tenantID, activeCompany)
	mustExec(`INSERT INTO finance.installment (id,tenant_id,title_id,number,amount,due_date,status)
		VALUES ($1,$2,$3,1,100.00,current_date,'open')`, installmentID, tenantID, titleID)
	payKey := "replay-payment-approved-" + uuid.NewString()
	payBody := `{"installment_id":"` + installmentID.String() + `","company_id":"` + activeCompany.String() + `","amount_cents":10000}`
	payFirst := post(payKey, payBody)
	payID := payFirst["approval_id"].(string)
	if payFirst["status"] != "pending" {
		t.Fatalf("criação payment_release status=%v, quer pending", payFirst["status"])
	}
	if _, ok := payFirst["actionable"]; ok {
		t.Fatalf("payment_release não deveria trazer actionable: %v", payFirst)
	}
	if replay := post(payKey, payBody); replay["approval_id"] != payID || replay["status"] != "pending" {
		t.Fatalf("replay payment_release pendente divergiu: %v", replay)
	}
	if _, _, err := f.repo.DecideApproval(ctxA, uuid.MustParse(payID), owner, activeCompany, "approved", ""); err != nil {
		t.Fatalf("aprovar payment_release: %v", err)
	}
	decided(post(payKey, payBody), payID, "approved", owner)
}
