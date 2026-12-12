package finance_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestApprovalNamesHTTP prova pelo roteador real que a resposta HTTP carrega os
// campos de nome (presença e valor) na lista, na criação, no replay por
// Idempotency-Key e na decisão — nas duas rotas de criação (installment_id e
// cash_session_id). Sem essas asserções, remover a emissão de
// requested_by_name/decided_by_name ou o enriquecimento das criações deixa a
// suíte verde (P2 do parecer bKUJbhvh).
func TestApprovalNamesHTTP(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := admin.Ping(ctx); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	outboxRepository, err := outbox.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := finance.NewRepository(database,
		finance.WithAppUserNameResolver(identities), finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}

	onboarded, err := identities.Onboard(ctx, identity.DevelopmentRequest("approval-names-http-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	tenantID, companyID, ownerID := onboarded.TenantID, onboarded.CompanyID, onboarded.OwnerUserID
	cleanupApprovalNamesHTTP(t, admin, tenantID)

	createUser := func(name string) uuid.UUID {
		t.Helper()
		var id uuid.UUID
		if err := admin.QueryRow(ctx, `
			INSERT INTO identity.app_user (tenant_id, email, name, status)
			VALUES ($1,$2,$3,'active') RETURNING id`,
			tenantID, "user-"+uuid.NewString()+"@example.test", name).Scan(&id); err != nil {
			t.Fatalf("criar usuário %q: %v", name, err)
		}
		return id
	}
	requesterID := createUser("Solicitante HTTP")
	deciderID := createUser("Decisor HTTP")

	ctxTenant := testFinanceScope(db.WithTenant(ctx, tenantID))
	ctxA := testFinanceScope(db.WithCompany(ctxTenant, companyID))

	// Título/parcela a pagar para a rota de criação por installment_id.
	title, err := repository.CreateTitle(ctxA, finance.Title{Direction: "payable", AmountCents: 10000,
		DueDate: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC), Status: "open", Origin: "manual"})
	if err != nil {
		t.Fatalf("criar título: %v", err)
	}
	installment, err := repository.CreateInstallment(ctxA, finance.Installment{TitleID: title.ID, Number: 1,
		AmountCents: 10000, DueDate: title.DueDate, Status: "open"})
	if err != nil {
		t.Fatalf("criar parcela: %v", err)
	}

	// Ponto e sessão de caixa no estado que o relay sincroniza: closed +
	// requires_approval, sem approval_id (ADR 0058 §6.1).
	point, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
		CompanyID: companyID, Code: "caixa-nomes", Name: "Caixa nomes", Status: "active"})
	if err != nil {
		t.Fatalf("criar ponto: %v", err)
	}
	session, err := repository.OpenCashSession(ctxA, "open-"+uuid.NewString(), finance.CashSession{
		UserID: requesterID, OpeningAmountCents: 2000, PointID: point.ID})
	if err != nil {
		t.Fatalf("abrir sessão: %v", err)
	}
	if err := database.WithTenantTx(ctxTenant, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE finance.cash_session SET
			status='closed', closed_at=statement_timestamp(), closed_by=$3,
			expected_amount=20.00, counted_amount=18.00, difference_amount=-2.00,
			requires_approval=true, approval_id=NULL, close_note='estado do relay', version=version+1
			WHERE tenant_id=$1 AND id=$2`, tenantID, session.ID, ownerID)
		return err
	}); err != nil {
		t.Fatalf("semear sessão sincronizada: %v", err)
	}

	gate := permissionGate{
		principals: map[string]auth.Principal{
			"Bearer requester": {Subject: "requester", TenantID: tenantID, UserID: requesterID, CompanyID: companyID, MFAAuthenticated: true},
			"Bearer decider":   {Subject: "decider", TenantID: tenantID, UserID: deciderID, CompanyID: companyID, MFAAuthenticated: true},
		},
		allowed: map[string]map[auth.Permission]bool{
			"requester": {auth.PermissionFinanceRead: true, auth.PermissionFinanceWrite: true},
			"decider": {
				auth.PermissionFinanceRead: true, auth.PermissionFinanceApprovePayment: true,
				auth.PermissionFinanceApproveCash: true,
			},
		},
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator: gate,
		AuthenticatedRoutes: append(
			scopedAuthenticatedRoutes(repository),
			scopedApprovalRoutes(repository)...,
		),
	}).Handler()

	do := func(method, path, token, key, body string, status int) map[string]any {
		t.Helper()
		res := cashHTTPRequest(ctx, handler, method, path, token, key, body)
		if res.Code != status {
			t.Fatalf("%s %s: status=%d, esperado=%d, corpo=%s", method, path, res.Code, status, res.Body)
		}
		var decoded map[string]any
		if err := json.Unmarshal(res.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("%s %s: resposta inválida: %s", method, path, res.Body)
		}
		return decoded
	}
	assertNames := func(label string, body map[string]any, requesterName, deciderName string) {
		t.Helper()
		if got, _ := body["requested_by"].(string); got != requesterID.String() {
			t.Fatalf("%s: requested_by=%v, esperado %s", label, body["requested_by"], requesterID)
		}
		if got, _ := body["requested_by_name"].(string); got != requesterName {
			t.Fatalf("%s: requested_by_name=%v, esperado %q (corpo: %v)", label, body["requested_by_name"], requesterName, body)
		}
		if deciderName == "" {
			if _, present := body["decided_by_name"]; present {
				t.Fatalf("%s: decided_by_name não deveria aparecer sem decisão: %v", label, body)
			}
			return
		}
		if got, _ := body["decided_by"].(string); got != deciderID.String() {
			t.Fatalf("%s: decided_by=%v, esperado %s", label, body["decided_by"], deciderID)
		}
		if got, _ := body["decided_by_name"].(string); got != deciderName {
			t.Fatalf("%s: decided_by_name=%v, esperado %q (corpo: %v)", label, body["decided_by_name"], deciderName, body)
		}
	}

	// Rota de criação por parcelar: 201 com nome do solicitante.
	paymentKey := "names-http-payment-" + uuid.NewString()
	createdPayment := do(http.MethodPost, "/v1/finance/approvals", "requester", paymentKey,
		`{"installment_id":"`+installment.ID.String()+`","amount_cents":10000}`, http.StatusCreated)
	assertNames("criação por parcela", createdPayment, "Solicitante HTTP", "")
	paymentApprovalID, _ := createdPayment["approval_id"].(string)
	if paymentApprovalID == "" {
		t.Fatalf("criação por parcela sem approval_id: %v", createdPayment)
	}
	// Replay da mesma Idempotency-Key: mesmo pedido e mesmo nome.
	replayedPayment := do(http.MethodPost, "/v1/finance/approvals", "requester", paymentKey,
		`{"installment_id":"`+installment.ID.String()+`","amount_cents":10000}`, http.StatusCreated)
	if got, _ := replayedPayment["approval_id"].(string); got != paymentApprovalID {
		t.Fatalf("replay por parcela devolveu outro pedido: %v x %s", replayedPayment, paymentApprovalID)
	}
	assertNames("replay por parcela", replayedPayment, "Solicitante HTTP", "")

	// Rota de criação por sessão de caixa sincronizada: 201 com nome e replay.
	cashKey := "names-http-cash-" + uuid.NewString()
	createdCash := do(http.MethodPost, "/v1/finance/approvals", "requester", cashKey,
		`{"cash_session_id":"`+session.ID.String()+`"}`, http.StatusCreated)
	assertNames("criação por sessão", createdCash, "Solicitante HTTP", "")
	cashApprovalID, _ := createdCash["approval_id"].(string)
	if cashApprovalID == "" {
		t.Fatalf("criação por sessão sem approval_id: %v", createdCash)
	}
	replayedCash := do(http.MethodPost, "/v1/finance/approvals", "requester", cashKey,
		`{"cash_session_id":"`+session.ID.String()+`"}`, http.StatusCreated)
	if got, _ := replayedCash["approval_id"].(string); got != cashApprovalID {
		t.Fatalf("replay por sessão devolveu outro pedido: %v x %s", replayedCash, cashApprovalID)
	}
	assertNames("replay por sessão", replayedCash, "Solicitante HTTP", "")

	// Lista com resolvedor presente: presença e valor exatos por pedido.
	list := do(http.MethodGet, "/v1/finance/approvals", "requester", "", "", http.StatusOK)
	rawItems, _ := list["items"].([]any)
	if len(rawItems) != 2 {
		t.Fatalf("lista deveria ter 2 pedidos: %v", list)
	}
	for _, raw := range rawItems {
		item, _ := raw.(map[string]any)
		if got, _ := item["requested_by_name"].(string); got != "Solicitante HTTP" {
			t.Fatalf("lista sem requested_by_name: %v", item)
		}
	}

	// Decisão: os dois nomes no corpo.
	decided := do(http.MethodPost, "/v1/finance/approvals/"+paymentApprovalID+"/decision", "decider", "",
		`{"decision":"approved"}`, http.StatusOK)
	assertNames("decisão", decided, "Solicitante HTTP", "Decisor HTTP")
	if got, _ := decided["status"].(string); got != "approved" {
		t.Fatalf("decisão deveria refletir approved: %v", decided)
	}
}

// cleanupApprovalNamesHTTP remove o tenant do teste e os recursos de Caixa que
// o cleanup comum do financeiro não apaga. Os gatilhos append-only/histórico
// são desligados só dentro do banco descartável.
func cleanupApprovalNamesHTTP(t *testing.T, admin *pgxpool.Pool, tenantID uuid.UUID) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		defer admin.Close()
		tables := []string{
			"finance.cash_batch_item", "finance.cash_batch_method", "finance.cash_batch",
			"finance.cash_session_count", "finance.cash_point", "finance.cash_movement", "finance.payment",
			"finance.cash_session", "finance.cash_tolerance", "finance.approval_decision", "finance.approval",
			"finance.settlement", "finance.installment", "finance.title",
			"outbox.event_attempt", "outbox.event", "audit.log",
		}
		for _, table := range tables {
			if _, err := admin.Exec(ctx, "ALTER TABLE "+table+" DISABLE TRIGGER USER"); err != nil {
				t.Logf("disable trigger %s: %v", table, err)
			}
		}
		for _, statement := range []string{
			"DELETE FROM finance.cash_batch_item WHERE tenant_id=$1",
			"DELETE FROM finance.cash_batch_method WHERE tenant_id=$1",
			"DELETE FROM finance.cash_batch WHERE tenant_id=$1",
			"DELETE FROM finance.cash_session_count WHERE tenant_id=$1",
			"DELETE FROM finance.cash_movement WHERE tenant_id=$1",
			"DELETE FROM finance.payment WHERE tenant_id=$1",
			"DELETE FROM finance.cash_session WHERE tenant_id=$1",
			"DELETE FROM finance.cash_point WHERE tenant_id=$1",
			"DELETE FROM finance.cash_tolerance WHERE tenant_id=$1",
			"DELETE FROM finance.approval_decision WHERE tenant_id=$1",
			"DELETE FROM finance.approval WHERE tenant_id=$1",
			"DELETE FROM finance.settlement WHERE tenant_id=$1",
			"DELETE FROM finance.installment WHERE tenant_id=$1",
			"DELETE FROM finance.title WHERE tenant_id=$1",
			"DELETE FROM outbox.event_attempt WHERE tenant_id=$1",
			"DELETE FROM outbox.event WHERE tenant_id=$1",
			"DELETE FROM audit.log WHERE tenant_id=$1",
			"DELETE FROM identity.credential_token WHERE tenant_id=$1",
			"DELETE FROM identity.group_mutation_idempotency WHERE tenant_id=$1",
			"DELETE FROM identity.user_group WHERE tenant_id=$1",
			"DELETE FROM identity.group_permission WHERE tenant_id=$1",
			"DELETE FROM identity.user_role WHERE tenant_id=$1",
			"DELETE FROM identity.role WHERE tenant_id=$1",
			"DELETE FROM identity.access_group WHERE tenant_id=$1",
			"DELETE FROM identity.login_audit WHERE tenant_id=$1",
			"DELETE FROM identity.refresh_token WHERE tenant_id=$1",
			"DELETE FROM identity.ui_preference WHERE tenant_id=$1",
			"DELETE FROM identity.user_company WHERE tenant_id=$1",
			"DELETE FROM identity.onboarding_request WHERE tenant_id=$1",
			"DELETE FROM identity.app_user WHERE tenant_id=$1",
			"DELETE FROM identity.establishment WHERE tenant_id=$1",
			"DELETE FROM identity.company WHERE tenant_id=$1",
			"DELETE FROM identity.tenant WHERE id=$1",
		} {
			if _, err := admin.Exec(ctx, statement, tenantID); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
				return
			}
		}
		for _, table := range tables {
			if _, err := admin.Exec(ctx, "ALTER TABLE "+table+" ENABLE TRIGGER USER"); err != nil {
				t.Logf("enable trigger %s: %v", table, err)
			}
		}
	})
}
