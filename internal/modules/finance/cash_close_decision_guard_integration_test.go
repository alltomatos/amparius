package finance_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/finance"
	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestCashCloseDecisionGuardPostgres prova, direto no repositório e contra
// Postgres real com amparius_app (sem BYPASSRLS), a matriz de estado da
// guarda pré-INSERT de cash_close (ADR 0068 D5.1, "Camada Go — guarda antes
// do INSERT"): só a sessão 'open'+requires_approval+vinculada exatamente ao
// pedido, na mesma empresa do ponto, tem autoria determinável; qualquer outro
// estado responde 403 único (ErrCashCloseAuthorIndeterminate), para aprovar e
// para rejeitar, antes de qualquer INSERT em finance.approval_decision.
func TestCashCloseDecisionGuardPostgres(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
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
	repository, err := finance.NewRepository(database, finance.WithOutboxEvents(outboxRepository))
	if err != nil {
		t.Fatal(err)
	}
	identities, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	onboarded, err := identities.Onboard(ctx, identity.DevelopmentRequest("cash-close-guard-matrix"))
	if err != nil {
		t.Fatalf("onboarding: %v", err)
	}
	tenantID, companyID, ownerID := onboarded.TenantID, onboarded.CompanyID, onboarded.OwnerUserID
	ctxTenant := testFinanceScope(db.WithTenant(ctx, tenantID))
	ctxA := testFinanceScope(db.WithCompany(ctxTenant, companyID))

	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		tx, err := admin.Begin(cleanupCtx)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		triggers := []string{
			"finance.cash_batch_item", "finance.cash_batch_method", "finance.cash_batch",
			"finance.cash_session_count", "finance.cash_point", "finance.cash_movement", "finance.payment",
			"finance.cash_session", "finance.cash_tolerance", "finance.approval_decision", "finance.approval",
			"outbox.event_attempt", "outbox.event", "audit.log",
		}
		for _, table := range triggers {
			if _, err := tx.Exec(cleanupCtx, "ALTER TABLE "+table+" DISABLE TRIGGER USER"); err != nil {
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
			"DELETE FROM outbox.event_attempt WHERE tenant_id=$1",
			"DELETE FROM outbox.event WHERE tenant_id=$1",
			"DELETE FROM audit.log WHERE tenant_id=$1",
			"DELETE FROM identity.credential_token WHERE tenant_id=$1",
			"DELETE FROM identity.group_mutation_idempotency WHERE tenant_id=$1",
			"DELETE FROM identity.user_group WHERE tenant_id=$1",
			"DELETE FROM identity.group_permission WHERE tenant_id=$1",
			"DELETE FROM identity.user_role WHERE tenant_id=$1",
			"DELETE FROM identity.role WHERE tenant_id=$1",
			"DELETE FROM identity.onboarding_request WHERE tenant_id=$1",
			"DELETE FROM identity.user_company WHERE tenant_id=$1",
			"DELETE FROM identity.login_audit WHERE tenant_id=$1",
			"DELETE FROM identity.refresh_token WHERE tenant_id=$1",
			"DELETE FROM identity.ui_preference WHERE tenant_id=$1",
			"DELETE FROM identity.app_user WHERE tenant_id=$1",
			"DELETE FROM identity.access_group WHERE tenant_id=$1",
			"DELETE FROM identity.establishment WHERE tenant_id=$1",
			"DELETE FROM identity.company WHERE tenant_id=$1",
			"DELETE FROM identity.tenant WHERE id=$1",
		} {
			if _, err := tx.Exec(cleanupCtx, statement, tenantID); err != nil {
				t.Errorf("cleanup %q: %v", statement, err)
				return
			}
		}
		for _, table := range triggers {
			if _, err := tx.Exec(cleanupCtx, "ALTER TABLE "+table+" ENABLE TRIGGER USER"); err != nil {
				t.Logf("enable trigger %s: %v", table, err)
			}
		}
		if err := tx.Commit(cleanupCtx); err != nil {
			t.Error(err)
		}
	})

	points, err := repository.ListCashPoints(ctxA)
	if err != nil {
		t.Fatal(err)
	}
	var pointID uuid.UUID
	for _, point := range points {
		if point.CompanyID == companyID {
			pointID = point.ID
			break
		}
	}
	if pointID == uuid.Nil {
		point, err := repository.CreateCashPoint(ctxA, finance.CashPoint{
			CompanyID: companyID, Code: "caixa-guard-matrix", Name: "Caixa matriz de guarda", Status: "active"})
		if err != nil {
			t.Fatalf("criar ponto: %v", err)
		}
		pointID = point.ID
	}

	otherUser := uuid.New()
	if _, err := admin.Exec(ctx, `INSERT INTO identity.app_user (id,tenant_id,name,email,status)
		VALUES ($1,$2,'Decisor Terceiro',$3,'active')`, otherUser, tenantID, "terceiro.guard+"+otherUser.String()+"@amparius.invalid"); err != nil {
		t.Fatalf("criar decisor terceiro: %v", err)
	}
	if _, err := admin.Exec(ctx, `INSERT INTO identity.user_company (tenant_id,user_id,company_id)
		VALUES ($1,$2,$3)`, tenantID, otherUser, companyID); err != nil {
		t.Fatalf("vincular decisor terceiro à empresa: %v", err)
	}

	// Caso A: sessão offline/relay sincronizada ('closed'+requires_approval
	// sem approval_id) — autoria sempre indeterminada, para aprovar e para
	// rejeitar, independente do decisor.
	offlineSession, err := repository.OpenCashSession(ctxA, "guard-offline-"+uuid.NewString(), finance.CashSession{
		UserID: ownerID, OpeningAmountCents: 1000, PointID: pointID})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.WithTenantTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE finance.cash_session SET
			status='closed', closed_at=statement_timestamp(), closed_by=$3,
			expected_amount=1000, counted_amount=900, difference_amount=-100,
			requires_approval=true, approval_id=NULL
			WHERE tenant_id=$1 AND id=$2`, tenantID, offlineSession.ID, ownerID)
		return err
	}); err != nil {
		t.Fatalf("sincronizar estado offline: %v", err)
	}
	offlineApprovalID := seedLegacyCashCloseApproval(t, admin, tenantID, companyID, offlineSession.ID, ownerID, "guard-offline-request-"+uuid.NewString())
	if _, _, err := repository.DecideApproval(ctxA, offlineApprovalID, otherUser, companyID, "approved", ""); !errors.Is(err, finance.ErrCashCloseAuthorIndeterminate) {
		t.Fatalf("A) aprovar offline por terceiro deveria ser ErrCashCloseAuthorIndeterminate, veio %v", err)
	}
	if _, _, err := repository.DecideApproval(ctxA, offlineApprovalID, otherUser, companyID, "rejected", ""); !errors.Is(err, finance.ErrCashCloseAuthorIndeterminate) {
		t.Fatalf("A) rejeitar offline por terceiro deveria ser ErrCashCloseAuthorIndeterminate, veio %v", err)
	}

	// Caso B: fluxo online íntegro — sessão 'open', requires_approval,
	// approval_id vinculado ao pedido, mesma empresa: terceiro decide com
	// sucesso (regressão), e o solicitante não pode se autoaprovar.
	onlineSession, err := repository.OpenCashSession(ctxA, "guard-online-"+uuid.NewString(), finance.CashSession{
		UserID: ownerID, OpeningAmountCents: 1000, PointID: pointID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repository.CloseCashSession(ctxA, onlineSession.ID, "guard-online-close-"+uuid.NewString(),
		finance.CashClosure{UserID: ownerID, CountedCents: 900}); err == nil {
		t.Fatalf("fechamento acima da tolerância deveria exigir aprovação (409)")
	}
	linkedOnline, err := repository.GetCashSessionByID(ctxA, onlineSession.ID)
	if err != nil {
		t.Fatal(err)
	}
	if linkedOnline.Status != "open" || linkedOnline.ApprovalID == uuid.Nil {
		t.Fatalf("B) sessão online deveria continuar aberta e vinculada a um pedido: %+v", linkedOnline)
	}
	onlineApprovalID := linkedOnline.ApprovalID

	if _, _, err := repository.DecideApproval(ctxA, onlineApprovalID, ownerID, companyID, "approved", ""); !errors.Is(err, finance.ErrSelfApprovalNotAllowed) {
		t.Fatalf("B) autoaprovação online deveria ser ErrSelfApprovalNotAllowed, veio %v", err)
	}
	if _, _, err := repository.DecideApproval(ctxA, onlineApprovalID, otherUser, companyID, "approved", ""); err != nil {
		t.Fatalf("B) decisão de terceiro no fluxo online deveria ser aceita: %v", err)
	}

	// Caso C: pedido cash_close cuja sessão já não existe mais no estado
	// esperado (vínculo quebrado: approval_id da sessão foi trocado para
	// outro pedido) — indeterminado mesmo com decisor correto.
	brokenSession, err := repository.OpenCashSession(ctxA, "guard-broken-"+uuid.NewString(), finance.CashSession{
		UserID: otherUser, OpeningAmountCents: 1000, PointID: pointID})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := repository.CloseCashSession(ctxA, brokenSession.ID, "guard-broken-close-"+uuid.NewString(),
		finance.CashClosure{UserID: otherUser, CountedCents: 900}); err == nil {
		t.Fatalf("fechamento acima da tolerância deveria exigir aprovação (409)")
	}
	linkedBroken, err := repository.GetCashSessionByID(ctxA, brokenSession.ID)
	if err != nil {
		t.Fatal(err)
	}
	brokenApprovalID := linkedBroken.ApprovalID
	if _, err := admin.Exec(ctx, `UPDATE finance.cash_session SET approval_id=NULL WHERE tenant_id=$1 AND id=$2`,
		tenantID, brokenSession.ID); err != nil {
		t.Fatalf("quebrar vínculo: %v", err)
	}
	if _, _, err := repository.DecideApproval(ctxA, brokenApprovalID, otherUser, companyID, "approved", ""); !errors.Is(err, finance.ErrCashCloseAuthorIndeterminate) {
		t.Fatalf("C) vínculo quebrado deveria ser ErrCashCloseAuthorIndeterminate, veio %v", err)
	}

	// Mesmo um pedido online com autoria persistida não autoriza decidir
	// sobre uma sessão que já chegou ao estado fechado.
	if _, err := admin.Exec(ctx, `UPDATE finance.cash_session SET status='closed',closed_at=statement_timestamp(),
       closed_by=$3,approval_id=$4,expected_amount=10,counted_amount=9,difference_amount=-1
       WHERE tenant_id=$1 AND id=$2`, tenantID, brokenSession.ID, otherUser, brokenApprovalID); err != nil {
		t.Fatal(err)
	}
	var performedBy uuid.UUID
	if err := admin.QueryRow(ctx, `SELECT performed_by FROM finance.approval WHERE tenant_id=$1 AND id=$2`, tenantID, brokenApprovalID).Scan(&performedBy); err != nil || performedBy != otherUser {
		t.Fatalf("performed_by da fixture: %s (%v)", performedBy, err)
	}
	if _, _, err := repository.DecideApproval(ctxA, brokenApprovalID, ownerID, companyID, "rejected", ""); !errors.Is(err, finance.ErrCashCloseAuthorIndeterminate) {
		t.Fatalf("sessão fechada com performed_by deveria recusar a decisão: %v", err)
	}

	// Caso D: replay de pedido já decidido (caso B, aprovado) continua
	// respondendo 409 já coberto por ErrApprovalAlreadyDecided, preservado
	// pela guarda (a guarda roda antes da checagem de decisão duplicada).
	if _, _, err := repository.DecideApproval(ctxA, onlineApprovalID, otherUser, companyID, "approved", ""); !errors.Is(err, finance.ErrApprovalAlreadyDecided) {
		t.Fatalf("D) replay de decisão já aplicada deveria ser ErrApprovalAlreadyDecided, veio %v", err)
	}
	closed, _, err := repository.CloseCashSession(ctxA, onlineSession.ID, "guard-online-complete-"+uuid.NewString(),
		finance.CashClosure{UserID: ownerID, CountedCents: 900, ApprovalID: onlineApprovalID})
	if err != nil || closed.Status != "closed" {
		t.Fatalf("concluir fechamento online aprovado: status=%s (%v)", closed.Status, err)
	}

}
