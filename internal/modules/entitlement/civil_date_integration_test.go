package entitlement_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/entitlement"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestLicenseValidityEndsAtSaoPauloMidnight prova o efeito observável do fuso
// (issue #182): licença com valid_to 10/03 continua ativa às 23:59:59 BRT e
// expira às 00:00 BRT de 11/03. Com a régua UTC o Check falhava já às 21:00
// BRT, porque 23:59:59 BRT de 10/03 é 11/03 em UTC.
func TestLicenseValidityEndsAtSaoPauloMidnight(t *testing.T) {
	dsn := os.Getenv("AMPA_CONTROL_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_CONTROL_POSTGRES_DSN não definido; integração do control plane não executada")
	}
	adminDSN := os.Getenv("AMPA_CONTROL_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_CONTROL_POSTGRES_ADMIN_DSN não definido; sem cleanup administrativo não se cria licença")
	}
	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(database.Close)
	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}

	tenantID, companyID := uuid.New(), uuid.New()
	resolver := tenantCompanyResolver{companyID: tenantID}
	checker, err := entitlement.NewChecker(database, entitlement.WithCompanyResolver(resolver))
	if err != nil {
		t.Fatal(err)
	}
	service, err := entitlement.NewService(database)
	if err != nil {
		t.Fatal(err)
	}
	cleanup := func() {
		_, err := adminPool.Exec(context.Background(),
			`DELETE FROM entitlement.license_assignment WHERE tenant_id = $1`, tenantID)
		adminPool.Close()
		if err != nil {
			t.Errorf("cleanup licença do tenant %s: %v", tenantID, err)
		}
	}
	t.Cleanup(cleanup)
	if err := database.WithTenantTx(db.WithTenant(ctx, tenantID), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO entitlement.license_assignment
			(tenant_id, module_code, company_id, valid_from, valid_to, status)
			VALUES ($1,$2,$3,'2026-01-01','2026-03-10','active')`,
			tenantID, entitlement.ModuleFuneral, companyID)
		return err
	}); err != nil {
		t.Fatal(err)
	}

	ctxCompany := db.WithCompany(db.WithTenant(ctx, tenantID), companyID)
	brt := time.FixedZone("BRT", -3*60*60)

	lastSecond := time.Date(2026, 3, 10, 23, 59, 59, 0, brt)
	if err := checker.Check(ctxCompany, entitlement.ModuleFuneral, lastSecond); err != nil {
		t.Fatalf("licença válida até 23:59:59 BRT de 10/03 deveria liberar, veio %v (a régua UTC expira às 21:00 BRT)", err)
	}
	nextMidnight := time.Date(2026, 3, 11, 0, 0, 0, 0, brt)
	if err := checker.Check(ctxCompany, entitlement.ModuleFuneral, nextMidnight); !errors.Is(err, entitlement.ErrModuleDisabled) {
		t.Fatalf("licença deveria expirar às 00:00 BRT de 11/03, veio %v", err)
	}

	// O mesmo limite aparece na fotografia de módulos: active na última
	// fração do dia local e expired no primeiro instante do dia seguinte.
	statusAt := func(at time.Time) string {
		t.Helper()
		page, err := service.ListForCompany(db.WithTenant(ctx, tenantID), companyID, at, "", 100)
		if err != nil {
			t.Fatalf("listar entitlements em %s: %v", at.Format(time.RFC3339), err)
		}
		for _, item := range page.Items {
			if item.ModuleCode == entitlement.ModuleFuneral {
				return item.Status
			}
		}
		t.Fatalf("módulo funeral ausente da listagem em %s", at.Format(time.RFC3339))
		return ""
	}
	if got := statusAt(lastSecond); got != entitlement.StatusActive {
		t.Fatalf("status em 23:59:59 BRT = %q, esperado %q", got, entitlement.StatusActive)
	}
	if got := statusAt(nextMidnight); got != "expired" {
		t.Fatalf("status em 00:00 BRT de 11/03 = %q, esperado \"expired\"", got)
	}
}
