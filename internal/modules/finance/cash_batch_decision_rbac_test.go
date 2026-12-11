package finance_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCashBatchDecisionRBACPostgres cobre o P3 do reteste da A2
// (issue261-a2-caixa-07783d5-parecer.md): a decisão de cash_batch, com
// permissão real resolvida a partir de RBAC persistido (identity.seed_rbac_groups,
// não um gate simulado), reexamina lote, itens e destino no mesmo commit da
// decisão (applyCashBatchDecision -> requireCashBatchScope +
// requireCashBatchSessionsScope). Cobre: decisão positiva com a permissão
// concedida persistida; decisor sem a concessão real negado por
// PERMISSION_DENIED; e lote cujo item teve a empresa da sessão alterada
// entre o pedido e a decisão (reexame de item/destino) negado sem gravar
// decisão, sem versionar o lote, sem auditoria de sucesso e sem outbox.
func TestCashBatchDecisionRBACPostgres(t *testing.T) {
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
	t.Cleanup(admin.Close)
	outboxRepository, err := outbox.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := finance.NewRepository(database, finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	tenant := uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO identity.tenant (id,name,document,regime,status) VALUES ($1,$2,$2,'economic_group','active')`,
		tenant, "cashbatch-rbac-"+tenant.String()); err != nil {
		t.Fatal(err)
	}
	var companyA uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id,document,name,kind,status)
		VALUES ($1,$2,'Empresa A RBAC','funeral','active') RETURNING id`,
		tenant, "cnpj-cashbatch-rbac-"+tenant.String()).Scan(&companyA); err != nil {
		t.Fatal(err)
	}
	var companyB uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO identity.company (tenant_id,document,name,kind,status)
		VALUES ($1,$2,'Empresa B RBAC','funeral','active') RETURNING id`,
		tenant, "cnpj-cashbatch-rbac-b-"+tenant.String()).Scan(&companyB); err != nil {
		t.Fatal(err)
	}

	requesterID, deciderID, unauthorizedID := uuid.New(), uuid.New(), uuid.New()
	for id, email := range map[uuid.UUID]string{
		requesterID: "requester@cashbatch-rbac.teste", deciderID: "decider@cashbatch-rbac.teste", unauthorizedID: "unauthorized@cashbatch-rbac.teste",
	} {
		if _, err := admin.Exec(ctx, `INSERT INTO identity.app_user (id,tenant_id,email,name,status) VALUES ($1,$2,$3,$3,'active')`,
			id, tenant, email); err != nil {
			t.Fatalf("criar usuário: %v", err)
		}
	}
	if _, err := admin.Exec(ctx, `INSERT INTO identity.role (tenant_id,code,name) VALUES ($1,'owner','Owner'),($1,'viewer','Viewer')`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO identity.user_role (tenant_id,user_id,role_id)
		SELECT tenant_id, CASE code WHEN 'owner' THEN $2::uuid ELSE $3::uuid END, id
		FROM identity.role WHERE tenant_id=$1 AND code IN ('owner','viewer')`,
		tenant, deciderID, unauthorizedID); err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, `SELECT identity.seed_rbac_groups($1)`, tenant); err != nil {
		t.Fatal(err)
	}
	var grants int
	if err := admin.QueryRow(ctx, `
		SELECT count(*) FROM identity.group_permission p
		JOIN identity.access_group g ON g.tenant_id=p.tenant_id AND g.id=p.group_id
		WHERE p.tenant_id=$1 AND p.module_code='finance' AND p.action='approve_cash_batch'`, tenant).Scan(&grants); err != nil || grants == 0 {
		t.Fatalf("seed RBAC não concedeu approve_cash_batch: grants=%d err=%v", grants, err)
	}

	newPoint := func(name string, companyID uuid.UUID) uuid.UUID {
		id := uuid.New()
		if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_point (id,tenant_id,company_id,code,name,status)
			VALUES ($1,$2,$3,$4,$4,'active')`, id, tenant, companyID, name); err != nil {
			t.Fatalf("ponto %s: %v", name, err)
		}
		return id
	}
	newClosedSession := func(pointID uuid.UUID) uuid.UUID {
		id := uuid.New()
		if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_session
			(id,tenant_id,user_id,point_id,opened_at,closed_at,opening_amount,status,expected_amount,counted_amount,difference_amount,requires_approval)
			VALUES ($1,$2,$3,$4,now()-interval '1 hour',now(),100.00,'closed',100.00,100.00,0,false)`,
			id, tenant, requesterID, pointID); err != nil {
			t.Fatalf("sessão fechada: %v", err)
		}
		return id
	}
	newPendingBatch := func(companyID, sessionID, destinationID uuid.UUID) uuid.UUID {
		batchID := uuid.New()
		var destination any
		if destinationID != uuid.Nil {
			destination = destinationID
		}
		if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_batch
			(id,tenant_id,company_id,destination_session_id,status,requires_approval,idempotency_key,expected_amount,counted_amount,difference_amount)
			VALUES ($1,$2,$3,$4,'draft',false,$5,100.00,90.00,-10.00)`,
			batchID, tenant, companyID, destination, "lote-"+batchID.String()); err != nil {
			t.Fatalf("lote: %v", err)
		}
		if _, err := admin.Exec(ctx, `INSERT INTO finance.cash_batch_item
			(tenant_id,batch_id,session_id,expected_amount,counted_amount,difference_amount)
			VALUES ($1,$2,$3,100.00,100.00,0)`, tenant, batchID, sessionID); err != nil {
			t.Fatalf("item do lote: %v", err)
		}
		return batchID
	}
	newApproval := func(batchID, companyID uuid.UUID) uuid.UUID {
		var approvalID uuid.UUID
		if err := admin.QueryRow(ctx, `INSERT INTO finance.approval
			(tenant_id,company_id,kind,subject_type,subject_id,amount,expected_amount,counted_amount,difference_amount,reason_code,requested_by,idempotency_key)
			VALUES ($1,$2,'cash_batch','cash_batch',$3,10.00,100.00,90.00,-10.00,'batch_difference',$4,$5)
			RETURNING id`,
			tenant, companyID, batchID, requesterID, "cashbatch-rbac-"+uuid.NewString()).Scan(&approvalID); err != nil {
			t.Fatalf("aprovação: %v", err)
		}
		if _, err := admin.Exec(ctx, `UPDATE finance.cash_batch SET approval_id=$3, requires_approval=true, status='pending_approval'
			WHERE tenant_id=$1 AND id=$2`, tenant, batchID, approvalID); err != nil {
			t.Fatalf("vincular approval_id ao lote: %v", err)
		}
		return approvalID
	}

	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	decider := auth.Principal{Subject: "decider", TenantID: tenant, UserID: deciderID, CompanyID: companyA, MFAAuthenticated: true}
	unauthorized := auth.Principal{Subject: "unauthorized", TenantID: tenant, UserID: unauthorizedID, CompanyID: companyA, MFAAuthenticated: true}
	gate := thresholdTestGate{
		cashTestGate: cashTestGate{"Bearer decider": decider, "Bearer unauthorized": unauthorized},
		resolver:     identities,
	}
	handler := httpserver.New(logger, httpserver.Options{
		Authenticator:       gate,
		AuthenticatedRoutes: scopedApprovalRoutes(repo),
	}).Handler()

	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := admin.QueryRow(ctx, query, args...).Scan(&n); err != nil {
			t.Fatalf("contar: %v", err)
		}
		return n
	}

	// Decisor sem a concessão real de approve_cash_batch (RBAC persistido
	// resolve a negativa, não um gate simulado): 403 PERMISSION_DENIED.
	pointA1 := newPoint("ponto-a1", companyA)
	sessionA1 := newClosedSession(pointA1)
	batch1 := newPendingBatch(companyA, sessionA1, uuid.Nil)
	approval1 := newApproval(batch1, companyA)
	decisionsBefore := count(`SELECT count(*) FROM finance.approval_decision WHERE tenant_id=$1`, tenant)
	res := cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+approval1.String()+"/decision", "unauthorized", "", `{"decision":"approved"}`)
	assertCashHTTP(t, res, 403, "PERMISSION_DENIED")
	if got := count(`SELECT count(*) FROM finance.approval_decision WHERE tenant_id=$1`, tenant); got != decisionsBefore {
		t.Fatalf("decisão sem permissão real gravou decisão: antes=%d depois=%d", decisionsBefore, got)
	}

	// Reexame de item/destino (P3 do reteste cc0c0e2: "o destino não é
	// configurado e o teste aceita qualquer status diferente de 200"). O lote
	// tem um destino explícito na empresa A; entre o pedido e a decisão, a
	// empresa do PONTO DO DESTINO (não do item) muda para B. A decisão com
	// RBAC real concedido deve ser negada exatamente por
	// requireCashBatchSessionsScope reexaminando o destino persistido —
	// 409 CASH_BATCH_SESSION_INELIGIBLE, sem versionar o lote, sem decisão,
	// auditoria de sucesso ou outbox.
	pointA2 := newPoint("ponto-a2", companyA)
	sessionA2 := newClosedSession(pointA2)
	destinationPointA2 := newPoint("ponto-a2-destino", companyA)
	destinationA2 := newClosedSession(destinationPointA2)
	batch2 := newPendingBatch(companyA, sessionA2, destinationA2)
	approval2 := newApproval(batch2, companyA)
	if _, err := admin.Exec(ctx, `UPDATE finance.cash_point SET company_id=$3 WHERE tenant_id=$1 AND id=$2`,
		tenant, destinationPointA2, companyB); err != nil {
		t.Fatalf("divergir empresa do ponto de destino: %v", err)
	}
	versionBefore := count(`SELECT version FROM finance.cash_batch WHERE tenant_id=$1 AND id=$2`, tenant, batch2)
	decisionsBefore = count(`SELECT count(*) FROM finance.approval_decision WHERE tenant_id=$1`, tenant)
	auditBefore := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_decided' AND outcome='success'`, tenant)
	outboxBefore := count(`SELECT count(*) FROM outbox.event WHERE tenant_id=$1 AND event_type='finance.approval.decided'`, tenant)
	res = cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+approval2.String()+"/decision", "decider", "", `{"decision":"approved"}`)
	assertCashHTTPEnvelope(t, res, 409, "CASH_BATCH_SESSION_INELIGIBLE", "sessão inelegível para o lote de caixa")
	if got := count(`SELECT version FROM finance.cash_batch WHERE tenant_id=$1 AND id=$2`, tenant, batch2); got != versionBefore {
		t.Fatalf("decisão negada versionou o lote: antes=%d depois=%d", versionBefore, got)
	}
	if got := count(`SELECT count(*) FROM finance.approval_decision WHERE tenant_id=$1`, tenant); got != decisionsBefore {
		t.Fatalf("decisão negada gravou decisão: antes=%d depois=%d", decisionsBefore, got)
	}
	if got := count(`SELECT count(*) FROM audit.log WHERE tenant_id=$1 AND action='finance.payment.approval_decided' AND outcome='success'`, tenant); got != auditBefore {
		t.Fatalf("decisão negada gravou auditoria de sucesso: antes=%d depois=%d", auditBefore, got)
	}
	if got := count(`SELECT count(*) FROM outbox.event WHERE tenant_id=$1 AND event_type='finance.approval.decided'`, tenant); got != outboxBefore {
		t.Fatalf("decisão negada publicou outbox: antes=%d depois=%d", outboxBefore, got)
	}
	var batchStatus string
	if err := admin.QueryRow(ctx, `SELECT status FROM finance.cash_batch WHERE tenant_id=$1 AND id=$2`, tenant, batch2).Scan(&batchStatus); err != nil {
		t.Fatal(err)
	}
	if batchStatus != "pending_approval" {
		t.Fatalf("lote com item divergente deveria permanecer pending_approval: %q", batchStatus)
	}

	// Caminho positivo: RBAC real concedido, lote/itens coerentes — decisão
	// aprova, versiona o lote e fecha.
	pointA3 := newPoint("ponto-a3", companyA)
	sessionA3 := newClosedSession(pointA3)
	batch3 := newPendingBatch(companyA, sessionA3, uuid.Nil)
	approval3 := newApproval(batch3, companyA)
	res = cashHTTPRequest(ctx, handler, "POST", "/v1/finance/approvals/"+approval3.String()+"/decision", "decider", "", `{"decision":"approved"}`)
	assertCashHTTP(t, res, 200, "")
	if got := count(`SELECT count(*) FROM finance.approval_decision WHERE tenant_id=$1 AND approval_id=$2`, tenant, approval3); got != 1 {
		t.Fatalf("decisão aprovada deveria gravar 1 decisão; obtive %d", got)
	}
	if err := admin.QueryRow(ctx, `SELECT status FROM finance.cash_batch WHERE tenant_id=$1 AND id=$2`, tenant, batch3).Scan(&batchStatus); err != nil {
		t.Fatal(err)
	}
	if batchStatus != "closed" {
		t.Fatalf("lote aprovado deveria ficar closed; status=%q", batchStatus)
	}

	t.Cleanup(func() {
		cleanupCtx := context.Background()
		for _, statement := range []string{
			"ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve",
			"ALTER TABLE finance.cash_batch_method DISABLE TRIGGER cash_batch_method_history_preserve",
			"ALTER TABLE finance.cash_batch_item DISABLE TRIGGER cash_batch_item_history_preserve",
			"ALTER TABLE finance.cash_batch DISABLE TRIGGER cash_batch_history_preserve",
			"ALTER TABLE finance.cash_session DISABLE TRIGGER cash_session_history_preserve",
			"ALTER TABLE finance.cash_point DISABLE TRIGGER cash_point_history_preserve",
			"ALTER TABLE finance.approval_decision DISABLE TRIGGER approval_decision_append_only",
			"ALTER TABLE finance.approval DISABLE TRIGGER approval_append_only",
			"ALTER TABLE audit.log DISABLE TRIGGER audit_log_append_only",
		} {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Errorf("cleanup (disable): %v", err)
				return
			}
		}
		ids := []uuid.UUID{tenant}
		for _, statement := range []string{
			"DELETE FROM outbox.event WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch_method WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch_item WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.approval_decision WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_batch WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.approval WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_session WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM finance.cash_point WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM audit.log WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
		} {
			if _, err := admin.Exec(cleanupCtx, statement, ids); err != nil {
				t.Errorf("cleanup: %v", err)
				return
			}
		}
		for _, statement := range []string{
			"ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve",
			"ALTER TABLE finance.cash_batch_method ENABLE TRIGGER cash_batch_method_history_preserve",
			"ALTER TABLE finance.cash_batch_item ENABLE TRIGGER cash_batch_item_history_preserve",
			"ALTER TABLE finance.cash_batch ENABLE TRIGGER cash_batch_history_preserve",
			"ALTER TABLE finance.cash_session ENABLE TRIGGER cash_session_history_preserve",
			"ALTER TABLE finance.cash_point ENABLE TRIGGER cash_point_history_preserve",
			"ALTER TABLE finance.approval_decision ENABLE TRIGGER approval_decision_append_only",
			"ALTER TABLE finance.approval ENABLE TRIGGER approval_append_only",
			"ALTER TABLE audit.log ENABLE TRIGGER audit_log_append_only",
		} {
			if _, err := admin.Exec(cleanupCtx, statement); err != nil {
				t.Errorf("cleanup (enable): %v", err)
				return
			}
		}
	})
}
