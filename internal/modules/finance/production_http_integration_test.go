package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFinanceProductionHTTPPostgres(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)

	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)

	var tenants []uuid.UUID
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		disable := []string{
			"ALTER TABLE finance.settlement DISABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment DISABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment DISABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title DISABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
		}
		enable := []string{
			"ALTER TABLE finance.settlement ENABLE TRIGGER settlement_append_only",
			"ALTER TABLE finance.payment ENABLE TRIGGER payment_append_only",
			"ALTER TABLE finance.installment ENABLE TRIGGER installment_history_preserve",
			"ALTER TABLE finance.title ENABLE TRIGGER title_history_preserve",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
		}
		for _, statement := range disable {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Logf("desabilitar trigger: %v", err)
			}
		}
		tx, err := admin.Begin(cleanupCtx)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		for _, statement := range []string{
			"DELETE FROM finance.settlement WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.payment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.installment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.title WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])",
			// user_group/group_permission/access_group referenciam app_user e passaram
			// a existir em todo onboarding (migration 0051, RBAC-01B): saem antes.
			"DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.establishment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
		} {
			if _, err := tx.Exec(cleanupCtx, statement, tenants); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
				return
			}
		}
		if err := tx.Commit(cleanupCtx); err != nil {
			t.Error(err)
		}
		for _, statement := range enable {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Logf("reabilitar trigger: %v", err)
			}
		}
	})

	repo, err := finance.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	onboard := func(role string) auth.OIDCIdentity {
		t.Helper()
		result, err := identities.Onboard(ctx, identity.DevelopmentRequest("fin76-"+uuid.NewString()))
		if err != nil {
			t.Fatal(err)
		}
		tenants = append(tenants, result.TenantID)
		subject := "finance-" + uuid.NewString()
		if _, err := admin.Exec(ctx, `UPDATE identity.app_user SET auth_subject=$1, status='active', mfa_enabled=true WHERE id=$2`, subject, result.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		// identity.create_onboarding (migration 0042) já vincula o owner à
		// empresa sede em identity.user_company; nenhum INSERT manual é necessário.
		if role == "auditor" {
			if _, err := admin.Exec(ctx, `UPDATE identity.role SET code='auditor' WHERE tenant_id=$1 AND code='owner'`, result.TenantID); err != nil {
				t.Fatal(err)
			}
		}
		return auth.OIDCIdentity{Issuer: "finance-test-issuer", Subject: subject, TenantID: result.TenantID, CompanyID: result.CompanyID}
	}

	ownerA := onboard("owner")
	ownerB := onboard("owner")
	auditor := onboard("auditor")
	tokens := map[string]auth.OIDCIdentity{"owner-a": ownerA, "owner-b": ownerB, "auditor": auditor}
	invalidScope := ownerA
	invalidScope.CompanyID = ownerB.CompanyID
	tokens["invalid-scope"] = invalidScope

	oidc := auth.OIDCVerifierFunc(func(_ context.Context, token string) (auth.OIDCIdentity, error) {
		if claims, found := tokens[token]; found {
			return claims, nil
		}
		return auth.OIDCIdentity{}, auth.ErrInvalidOIDCToken
	})
	mfa := auth.MFAVerifierFunc(func(context.Context, auth.OIDCIdentity) (bool, error) { return true, nil })
	policy, err := auth.DefaultRolePolicy()
	if err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	gate, err := auth.NewService(oidc, mfa, identities, identities, policy, logger)
	if err != nil {
		t.Fatal(err)
	}
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator:       gate,
		AuthenticatedRoutes: scopedAuthenticatedRoutes(repo),
	}).Handler()

	const titles, payments = "/v1/finance/titles", "/v1/finance/payments"
	request := func(t *testing.T, h http.Handler, method, path, token, body string, status int, code string) []byte {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		// Criação de título exige Idempotency-Key (contrato v1, #263); cada
		// chamada comum usa uma chave nova. Replay/conflito têm teste próprio.
		if method == http.MethodPost && path == titles {
			req.Header.Set("Idempotency-Key", "title-"+uuid.NewString())
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status || (code != "" && !strings.Contains(rec.Body.String(), `"code":"`+code+`"`)) {
			t.Fatalf("%s %s: status=%d body=%s, esperado %d %s", method, path, rec.Code, rec.Body, status, code)
		}
		return rec.Body.Bytes()
	}

	t.Run("rotas exigem autenticação, escopo e finance:read/write", func(t *testing.T) {
		restricted, err := auth.NewRolePolicy(map[string][]auth.Permission{"owner": {auth.PermissionPartyWrite}})
		if err != nil {
			t.Fatal(err)
		}
		withoutFinance, err := auth.NewService(oidc, mfa, identities, identities, restricted, logger)
		if err != nil {
			t.Fatal(err)
		}
		denied := httpserver.New(logger, httpserver.Options{
			Authenticator: withoutFinance, AuthenticatedRoutes: scopedAuthenticatedRoutes(repo),
		}).Handler()
		request(t, handler, http.MethodGet, titles, "", "", 401, "AUTHENTICATION_REQUIRED")
		request(t, handler, http.MethodGet, titles, "invalid-scope", "", 403, "SCOPE_FORBIDDEN")
		request(t, denied, http.MethodGet, titles, "owner-a", "", 403, "PERMISSION_DENIED")
		request(t, denied, http.MethodPost, payments, "owner-a", `{}`, 403, "PERMISSION_DENIED")
		request(t, denied, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale"}`, 403, "PERMISSION_DENIED")
	})

	t.Run("cria título, lista e consulta persistido", func(t *testing.T) {
		body := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale"}`, 201, "")
		var created struct{ ID string }
		if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
			t.Fatalf("título criado inválido: %s", body)
		}
		got := request(t, handler, http.MethodGet, titles+"/"+created.ID, "owner-a", "", 200, "")
		if !strings.Contains(string(got), created.ID) || !strings.Contains(string(got), "10000") {
			t.Fatalf("consulta não retornou o título persistido: %s", got)
		}
		list := request(t, handler, http.MethodGet, titles, "owner-a", "", 200, "")
		if !strings.Contains(string(list), created.ID) {
			t.Fatalf("listagem não contém o título: %s", list)
		}
	})

	t.Run("pagamento é idempotente e isola por tenant", func(t *testing.T) {
		titleBody := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale"}`, 201, "")
		var title struct{ ID string }
		_ = json.Unmarshal(titleBody, &title)

		// A criação manual já gera a parcela à vista (ADR 0058): a parcela
		// não é mais criada aqui, só resolvida.
		balances, err := repo.ListInstallmentBalances(testFinanceScope(db.WithTenant(ctx, ownerA.TenantID)), uuid.MustParse(title.ID), 10)
		if err != nil || len(balances) != 1 {
			t.Fatalf("parcela à vista do título: balances=%+v err=%v", balances, err)
		}
		installment := balances[0].Installment

		pay := func(h http.Handler, token, key, body string) []byte {
			req := httptest.NewRequest(http.MethodPost, payments, strings.NewReader(body)).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer "+token)
			req.Header.Set("Idempotency-Key", key)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusCreated {
				t.Fatalf("pagamento: status=%d body=%s", rec.Code, rec.Body)
			}
			return rec.Body.Bytes()
		}
		body := `{"installment_id":"` + installment.ID.String() + `","amount_cents":10000,"method":"pix","reference":"replay"}`
		first := pay(handler, "owner-a", "k1", body)
		var p1 struct{ ID string }
		_ = json.Unmarshal(first, &p1)
		second := pay(handler, "owner-a", "k1", body)
		var p2 struct{ ID string }
		_ = json.Unmarshal(second, &p2)
		if p1.ID == "" || p1.ID != p2.ID {
			t.Fatalf("replay devolveu IDs diferentes: %s vs %s", p1.ID, p2.ID)
		}
		var count int
		if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.payment WHERE tenant_id=$1 AND idempotency_key='k1'`, ownerA.TenantID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("esperado exatamente um lançamento, obtido %d", count)
		}

		// Sobrepagamento com chave diferente continua rejeitado: a parcela de
		// 100,00 já foi quitada, então um segundo pagamento de 50,00 excede.
		overpay := httptest.NewRequest(http.MethodPost, payments, strings.NewReader(`{"installment_id":"`+installment.ID.String()+`","amount_cents":5000,"method":"pix"}`)).WithContext(ctx)
		overpay.Header.Set("Authorization", "Bearer owner-a")
		overpay.Header.Set("Idempotency-Key", "k-over")
		recOver := httptest.NewRecorder()
		handler.ServeHTTP(recOver, overpay)
		if recOver.Code != http.StatusConflict || !strings.Contains(recOver.Body.String(), "FINANCE_CONFLICT") {
			t.Fatalf("sobrepagamento deveria ser 409, status=%d body=%s", recOver.Code, recOver.Body)
		}

		request(t, handler, http.MethodGet, titles+"/"+title.ID, "owner-b", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		request(t, handler, http.MethodGet, titles, "auditor", "", 200, "")
	})

	t.Run("parcelas expõem pago e saldo do título", func(t *testing.T) {
		titleBody := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale","installments":[`+
			`{"number":1,"amount_cents":6000,"due_date":"2026-12-01"},`+
			`{"number":2,"amount_cents":4000,"due_date":"2027-01-01"}]}`, 201, "")
		var title struct{ ID string }
		_ = json.Unmarshal(titleBody, &title)
		titleID := uuid.MustParse(title.ID)
		tenantCtx := testFinanceScope(db.WithTenant(ctx, ownerA.TenantID))
		balances, err := repo.ListInstallmentBalances(tenantCtx, titleID, 10)
		if err != nil || len(balances) != 2 {
			t.Fatalf("parcelas do título: balances=%+v err=%v", balances, err)
		}
		first := balances[0].Installment

		pay := func(key string, amount int64) {
			body := `{"installment_id":"` + first.ID.String() + `","amount_cents":` + strconv.FormatInt(amount, 10) + `,"method":"pix"}`
			req := httptest.NewRequest(http.MethodPost, payments, strings.NewReader(body)).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer owner-a")
			req.Header.Set("Idempotency-Key", key)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusCreated {
				t.Fatalf("pagamento parcial: status=%d body=%s", rec.Code, rec.Body)
			}
		}
		pay("bal-1", 2500)

		detail := request(t, handler, http.MethodGet, titles+"/"+title.ID, "owner-a", "", 200, "")
		var titleDetail struct {
			PaidCents    int64 `json:"paid_cents"`
			BalanceCents int64 `json:"balance_cents"`
		}
		if err := json.Unmarshal(detail, &titleDetail); err != nil {
			t.Fatal(err)
		}
		if titleDetail.PaidCents != 2500 || titleDetail.BalanceCents != 7500 {
			t.Fatalf("saldo do título: %+v", titleDetail)
		}

		list := request(t, handler, http.MethodGet, titles+"/"+title.ID+"/installments", "owner-a", "", 200, "")
		var installments struct {
			Items []struct {
				Number       int   `json:"number"`
				PaidCents    int64 `json:"paid_cents"`
				BalanceCents int64 `json:"balance_cents"`
			} `json:"items"`
		}
		if err := json.Unmarshal(list, &installments); err != nil {
			t.Fatal(err)
		}
		if len(installments.Items) != 2 {
			t.Fatalf("parcelas: %s", list)
		}
		if got := installments.Items[0]; got.Number != 1 || got.PaidCents != 2500 || got.BalanceCents != 3500 {
			t.Fatalf("primeira parcela: %+v", got)
		}
		if got := installments.Items[1]; got.Number != 2 || got.PaidCents != 0 || got.BalanceCents != 4000 {
			t.Fatalf("segunda parcela: %+v", got)
		}

		request(t, handler, http.MethodGet, titles+"/"+title.ID+"/installments", "owner-b", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		request(t, handler, http.MethodGet, titles+"/"+uuid.NewString()+"/installments", "owner-a", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
	})

	t.Run("criação manual de título gera parcela (ADR 0058)", func(t *testing.T) {
		installmentsOf := func(t *testing.T, titleID string) []struct {
			Number      int    `json:"number"`
			AmountCents int64  `json:"amount_cents"`
			DueDate     string `json:"due_date"`
		} {
			t.Helper()
			body := request(t, handler, http.MethodGet, titles+"/"+titleID+"/installments", "owner-a", "", 200, "")
			var result struct {
				Items []struct {
					Number      int    `json:"number"`
					AmountCents int64  `json:"amount_cents"`
					DueDate     string `json:"due_date"`
				} `json:"items"`
			}
			if err := json.Unmarshal(body, &result); err != nil {
				t.Fatal(err)
			}
			return result.Items
		}

		t.Run("sem installments cria uma parcela à vista com valor e vencimento do título", func(t *testing.T) {
			body := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":12345,"due_date":"2026-12-10","status":"open","origin":"sale"}`, 201, "")
			var created struct{ ID string }
			if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
				t.Fatalf("título criado inválido: %s", body)
			}
			items := installmentsOf(t, created.ID)
			if len(items) != 1 {
				t.Fatalf("esperada 1 parcela à vista, obtidas %d: %+v", len(items), items)
			}
			if items[0].Number != 1 || items[0].AmountCents != 12345 || items[0].DueDate != "2026-12-10" {
				t.Fatalf("parcela à vista não replica o título: %+v", items[0])
			}
		})

		t.Run("com installments cria as parcelas informadas na mesma transação", func(t *testing.T) {
			payload := `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale","installments":[` +
				`{"number":1,"amount_cents":4000,"due_date":"2026-12-01"},` +
				`{"number":2,"amount_cents":6000,"due_date":"2027-01-01"}]}`
			body := request(t, handler, http.MethodPost, titles, "owner-a", payload, 201, "")
			var created struct{ ID string }
			if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
				t.Fatalf("título criado inválido: %s", body)
			}
			items := installmentsOf(t, created.ID)
			if len(items) != 2 {
				t.Fatalf("esperadas 2 parcelas, obtidas %d: %+v", len(items), items)
			}
			if items[0].Number != 1 || items[0].AmountCents != 4000 || items[0].DueDate != "2026-12-01" {
				t.Fatalf("primeira parcela: %+v", items[0])
			}
			if items[1].Number != 2 || items[1].AmountCents != 6000 || items[1].DueDate != "2027-01-01" {
				t.Fatalf("segunda parcela: %+v", items[1])
			}
		})

		t.Run("soma divergente das installments é rejeitada sem criar título nem parcela", func(t *testing.T) {
			var titlesBefore int
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.title WHERE tenant_id=$1`, ownerA.TenantID).Scan(&titlesBefore); err != nil {
				t.Fatal(err)
			}
			var installmentsBefore int
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.installment WHERE tenant_id=$1`, ownerA.TenantID).Scan(&installmentsBefore); err != nil {
				t.Fatal(err)
			}

			payload := `{"direction":"receivable","amount_cents":10000,"due_date":"2026-12-01","status":"open","origin":"sale","installments":[` +
				`{"number":1,"amount_cents":4000,"due_date":"2026-12-01"},` +
				`{"number":2,"amount_cents":5999,"due_date":"2027-01-01"}]}`
			request(t, handler, http.MethodPost, titles, "owner-a", payload, 400, "VALIDATION_ERROR")

			var titlesAfter, installmentsAfter int
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.title WHERE tenant_id=$1`, ownerA.TenantID).Scan(&titlesAfter); err != nil {
				t.Fatal(err)
			}
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.installment WHERE tenant_id=$1`, ownerA.TenantID).Scan(&installmentsAfter); err != nil {
				t.Fatal(err)
			}
			if titlesAfter != titlesBefore || installmentsAfter != installmentsBefore {
				t.Fatalf("soma divergente não deveria criar nada: títulos %d->%d, parcelas %d->%d", titlesBefore, titlesAfter, installmentsBefore, installmentsAfter)
			}
		})

		t.Run("isolamento por tenant: parcela de owner-a não aparece para owner-b", func(t *testing.T) {
			body := request(t, handler, http.MethodPost, titles, "owner-a", `{"direction":"receivable","amount_cents":500,"due_date":"2026-12-05","status":"open","origin":"sale"}`, 201, "")
			var created struct{ ID string }
			_ = json.Unmarshal(body, &created)
			request(t, handler, http.MethodGet, titles+"/"+created.ID+"/installments", "owner-b", "", 404, "FINANCE_REFERENCE_NOT_FOUND")
		})
	})

	t.Run("criação de título idempotente por Idempotency-Key (#263)", func(t *testing.T) {
		type installmentView struct {
			ID          string `json:"id"`
			Number      int    `json:"number"`
			AmountCents int64  `json:"amount_cents"`
			DueDate     string `json:"due_date"`
		}
		installmentsOf := func(t *testing.T, titleID string) []installmentView {
			t.Helper()
			body := request(t, handler, http.MethodGet, titles+"/"+titleID+"/installments", "owner-a", "", 200, "")
			var result struct {
				Items []installmentView `json:"items"`
			}
			if err := json.Unmarshal(body, &result); err != nil {
				t.Fatal(err)
			}
			return result.Items
		}
		postTitle := func(h http.Handler, token, key, body string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(http.MethodPost, titles, strings.NewReader(body)).WithContext(ctx)
			req.Header.Set("Authorization", "Bearer "+token)
			if key != "" {
				req.Header.Set("Idempotency-Key", key)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			return rec
		}
		countTitles := func(t *testing.T, key string) int {
			t.Helper()
			var count int
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.title WHERE tenant_id=$1 AND idempotency_key=$2`, ownerA.TenantID, key).Scan(&count); err != nil {
				t.Fatal(err)
			}
			return count
		}
		countInstallments := func(t *testing.T, titleID string) int {
			t.Helper()
			var count int
			if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.installment WHERE tenant_id=$1 AND title_id=$2`, ownerA.TenantID, titleID).Scan(&count); err != nil {
				t.Fatal(err)
			}
			return count
		}
		decodeTitle := func(t *testing.T, rec *httptest.ResponseRecorder) struct {
			ID             string `json:"id"`
			IdempotencyKey string `json:"idempotency_key"`
		} {
			t.Helper()
			if rec.Code != http.StatusCreated {
				t.Fatalf("criação: status=%d body=%s", rec.Code, rec.Body)
			}
			var created struct {
				ID             string `json:"id"`
				IdempotencyKey string `json:"idempotency_key"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
				t.Fatalf("título criado inválido: %s", rec.Body)
			}
			return created
		}

		payload := `{"direction":"payable","amount_cents":10000,"due_date":"2026-12-20","status":"open","origin":"purchase","description":"energia","installments":[` +
			`{"number":1,"amount_cents":7000,"due_date":"2026-12-20"},` +
			`{"number":2,"amount_cents":3000,"due_date":"2027-01-20"}]}`

		t.Run("rota publicada com finance:write", func(t *testing.T) {
			found := false
			for _, route := range finance.AuthenticatedRoutes(repo) {
				if route.Pattern == "POST /v1/finance/titles" {
					found = true
					if route.Permission != auth.PermissionFinanceWrite {
						t.Fatalf("POST /v1/finance/titles exige %q, veio %q", auth.PermissionFinanceWrite, route.Permission)
					}
				}
			}
			if !found {
				t.Fatal("POST /v1/finance/titles não está registrada nas rotas autenticadas")
			}
		})

		t.Run("perda simulada da resposta e reenvio devolvem o mesmo título e as mesmas parcelas", func(t *testing.T) {
			key := "title-idem-" + uuid.NewString()
			first := decodeTitle(t, postTitle(handler, "owner-a", key, payload))
			if first.IdempotencyKey != key {
				t.Fatalf("resposta deveria ecoar a chave %q, veio %q", key, first.IdempotencyKey)
			}
			firstInstallments := installmentsOf(t, first.ID)
			if len(firstInstallments) != 2 {
				t.Fatalf("esperadas 2 parcelas na primeira criação, vieram %+v", firstInstallments)
			}

			// Simula a resposta perdida: o cliente reenvia o mesmo corpo com a
			// mesma chave. Nada é regravado e o estado persistido é devolvido.
			second := decodeTitle(t, postTitle(handler, "owner-a", key, payload))
			if second.ID != first.ID || second.IdempotencyKey != key {
				t.Fatalf("replay devolveu título diferente: %+v vs %+v", first, second)
			}
			secondInstallments := installmentsOf(t, second.ID)
			if len(secondInstallments) != len(firstInstallments) {
				t.Fatalf("replay mudou o conjunto de parcelas: %+v vs %+v", firstInstallments, secondInstallments)
			}
			for i := range firstInstallments {
				if firstInstallments[i] != secondInstallments[i] {
					t.Fatalf("parcela %d mudou no replay: %+v vs %+v", i, firstInstallments[i], secondInstallments[i])
				}
			}
			if got := countTitles(t, key); got != 1 {
				t.Fatalf("esperado um único título para a chave, obtidos %d", got)
			}
			if got := countInstallments(t, first.ID); got != 2 {
				t.Fatalf("esperadas 2 parcelas persistidas, obtidas %d", got)
			}

			var storedCompany string
			if err := admin.QueryRow(ctx, `SELECT company_id::text FROM finance.title WHERE tenant_id=$1 AND idempotency_key=$2`, ownerA.TenantID, key).Scan(&storedCompany); err != nil {
				t.Fatal(err)
			}
			if storedCompany != ownerA.CompanyID.String() {
				t.Fatalf("company_id gravado = %s, esperado %s", storedCompany, ownerA.CompanyID)
			}
		})

		t.Run("mesma chave com conteúdo divergente é 409 sem nova escrita", func(t *testing.T) {
			key := "title-conflict-" + uuid.NewString()
			created := decodeTitle(t, postTitle(handler, "owner-a", key, payload))

			otherBody := strings.Replace(payload, `"description":"energia"`, `"description":"agua"`, 1)
			rec := postTitle(handler, "owner-a", key, otherBody)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "IDEMPOTENCY_CONFLICT") {
				t.Fatalf("conteúdo divergente deveria ser 409 IDEMPOTENCY_CONFLICT: %d %s", rec.Code, rec.Body)
			}

			otherSplit := strings.Replace(payload, `"amount_cents":7000`, `"amount_cents":6000`, 1)
			otherSplit = strings.Replace(otherSplit, `"amount_cents":3000`, `"amount_cents":4000`, 1)
			rec = postTitle(handler, "owner-a", key, otherSplit)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "IDEMPOTENCY_CONFLICT") {
				t.Fatalf("parcelas divergentes deveriam ser 409 IDEMPOTENCY_CONFLICT: %d %s", rec.Code, rec.Body)
			}

			if got := countTitles(t, key); got != 1 {
				t.Fatalf("conflito não pode criar outro título, total %d", got)
			}
			if got := countInstallments(t, created.ID); got != 2 {
				t.Fatalf("conflito não pode criar outra parcela, total %d", got)
			}
			// A chave segue com o conteúdo original.
			replay := decodeTitle(t, postTitle(handler, "owner-a", key, payload))
			if replay.ID != created.ID {
				t.Fatalf("replay após conflito devolveu outro título: %s vs %s", replay.ID, created.ID)
			}
		})

		t.Run("Idempotency-Key ausente ou acima de 200 caracteres é 400", func(t *testing.T) {
			if rec := postTitle(handler, "owner-a", "", payload); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "VALIDATION_ERROR") {
				t.Fatalf("sem chave: %d %s", rec.Code, rec.Body)
			}
			if rec := postTitle(handler, "owner-a", strings.Repeat("k", 201), payload); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "VALIDATION_ERROR") {
				t.Fatalf("chave acima de 200: %d %s", rec.Code, rec.Body)
			}
			// 200 caracteres é o limite aceito pelo contrato.
			key := strings.Repeat("k", 200)
			decodeTitle(t, postTitle(handler, "owner-a", key, payload))
		})

		t.Run("escopo por CNPJ: empresa fora do escopo não cria e empresa permitida cria", func(t *testing.T) {
			handlerWithScope := func(scope auth.FinanceCompanyScope) http.Handler {
				routes := finance.AuthenticatedRoutes(repo)
				for i := range routes {
					next := routes[i].Handler
					routes[i].Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						next.ServeHTTP(w, r.WithContext(auth.WithFinanceScope(r.Context(), scope)))
					})
				}
				return httpserver.New(logger, httpserver.Options{
					Authenticator:       gate,
					AuthenticatedRoutes: routes,
				}).Handler()
			}

			deniedKey := "title-scope-denied-" + uuid.NewString()
			denied := handlerWithScope(auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{}})
			rec := postTitle(denied, "owner-a", deniedKey, payload)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "FINANCE_SCOPE_DENIED") {
				t.Fatalf("empresa fora do escopo deveria ser 403 FINANCE_SCOPE_DENIED: %d %s", rec.Code, rec.Body)
			}
			if got := countTitles(t, deniedKey); got != 0 {
				t.Fatalf("escopo negado não pode gravar título, total %d", got)
			}

			allowedKey := "title-scope-allowed-" + uuid.NewString()
			allowed := handlerWithScope(auth.FinanceCompanyScope{CompanyIDs: []uuid.UUID{ownerA.CompanyID}})
			created := decodeTitle(t, postTitle(allowed, "owner-a", allowedKey, payload))
			if got := countTitles(t, allowedKey); got != 1 {
				t.Fatalf("escopo permitido deveria gravar um título, total %d", got)
			}
			var storedCompany string
			if err := admin.QueryRow(ctx, `SELECT company_id::text FROM finance.title WHERE tenant_id=$1 AND idempotency_key=$2`, ownerA.TenantID, allowedKey).Scan(&storedCompany); err != nil {
				t.Fatal(err)
			}
			if storedCompany != ownerA.CompanyID.String() {
				t.Fatalf("company_id gravado = %s, esperado %s", storedCompany, ownerA.CompanyID)
			}
			if created.ID == "" {
				t.Fatal("título criado no escopo permitido sem id")
			}
		})

		t.Run("repetições concorrentes persistem um único título e um conjunto de parcelas", func(t *testing.T) {
			key := "title-race-" + uuid.NewString()
			const workers = 8
			var wg sync.WaitGroup
			results := make([]*httptest.ResponseRecorder, workers)
			for i := 0; i < workers; i++ {
				wg.Add(1)
				go func(index int) {
					defer wg.Done()
					results[index] = postTitle(handler, "owner-a", key, payload)
				}(i)
			}
			wg.Wait()

			ids := map[string]struct{}{}
			for i, rec := range results {
				if rec.Code != http.StatusCreated {
					t.Fatalf("requisição concorrente %d: status=%d body=%s", i, rec.Code, rec.Body)
				}
				var created struct{ ID string }
				if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
					t.Fatalf("requisição concorrente %d devolveu título inválido: %s", i, rec.Body)
				}
				ids[created.ID] = struct{}{}
			}
			if len(ids) != 1 {
				t.Fatalf("concorrência devolveu %d títulos distintos: %v", len(ids), ids)
			}
			if got := countTitles(t, key); got != 1 {
				t.Fatalf("concorrência deveria persistir um título, total %d", got)
			}
			for id := range ids {
				if got := countInstallments(t, id); got != 2 {
					t.Fatalf("concorrência deveria persistir 2 parcelas, total %d", got)
				}
			}
		})
	})

	t.Run("referência ausente e entrada inválida têm resultado explícito", func(t *testing.T) {
		missing := httptest.NewRequest(http.MethodPost, payments, strings.NewReader(`{"installment_id":"`+uuid.NewString()+`","amount_cents":10000,"method":"pix"}`)).WithContext(ctx)
		missing.Header.Set("Authorization", "Bearer owner-a")
		missing.Header.Set("Idempotency-Key", "k-missing")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, missing)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "FINANCE_REFERENCE_NOT_FOUND") {
			t.Fatalf("referência ausente: status=%d body=%s", rec.Code, rec.Body)
		}
		request(t, handler, http.MethodPost, titles, "owner-a", `{"amount_cents":10000}`, 400, "VALIDATION_ERROR")
	})
}
