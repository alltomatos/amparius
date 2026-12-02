package identity_test

import (
	"context"
	"strings"
	"testing"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestRBAC01BDefinerRejeitaTenantArbitrario cobre o bloqueador 5 do rework:
// as funções SECURITY DEFINER que recebem tenant por parâmetro
// (create_invite, link_user_groups_from_roles, migration 0052) só operam o
// tenant do contexto da sessão. amparius_app no tenant A não pode criar
// usuário nem vínculo no tenant B.
func TestRBAC01BDefinerRejeitaTenantArbitrario(t *testing.T) {
	f := newLoginFixture(t)
	tenantA := f.onboard(t, "rbac01b-definer-a-"+uuid.NewString())
	tenantB := f.onboard(t, "rbac01b-definer-b-"+uuid.NewString())

	ctxA := db.WithTenant(f.ctx, tenantA.TenantID)
	emailForB := "intruso-" + uuid.NewString() + "@rbac01b.invalid"

	call := func(ctx context.Context, statement string, args ...any) error {
		t.Helper()
		return f.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, statement, args...)
			return err
		})
	}
	countUsersB := func() int {
		t.Helper()
		var total int
		if err := f.adminPool.QueryRow(context.Background(),
			`SELECT count(*) FROM identity.app_user WHERE tenant_id = $1 AND email = $2`,
			tenantB.TenantID, emailForB).Scan(&total); err != nil {
			t.Fatal(err)
		}
		return total
	}

	t.Run("create_invite no tenant B a partir do contexto A falha", func(t *testing.T) {
		err := call(ctxA,
			`SELECT * FROM identity.create_invite($1, $2, $3, $4::text[], $5::uuid[])`,
			tenantB.TenantID, emailForB, "Intruso", []string{"owner"}, []uuid.UUID{tenantB.CompanyID})
		if err == nil {
			t.Fatal("create_invite com tenant arbitrário deveria falhar")
		}
		if !strings.Contains(err.Error(), "tenant") && !strings.Contains(err.Error(), "42501") {
			t.Fatalf("erro deveria indicar divergência de tenant, veio: %v", err)
		}
		if countUsersB() != 0 {
			t.Fatal("tenant B foi alterado por chamada cross-tenant")
		}
	})

	t.Run("link_user_groups_from_roles no tenant B a partir do contexto A falha", func(t *testing.T) {
		before := countLinks(t, f, tenantB.TenantID, tenantB.OwnerUserID)
		err := call(ctxA, `SELECT identity.link_user_groups_from_roles($1, $2)`,
			tenantB.TenantID, tenantB.OwnerUserID)
		if err == nil {
			t.Fatal("link_user_groups_from_roles com tenant arbitrário deveria falhar")
		}
		if after := countLinks(t, f, tenantB.TenantID, tenantB.OwnerUserID); after != before {
			t.Fatalf("vínculos do tenant B mudaram: antes=%d depois=%d", before, after)
		}
	})

	t.Run("funções continuam funcionando no próprio tenant", func(t *testing.T) {
		// Caminho real do convite: repositório com o contexto do próprio tenant.
		userID, err := f.repo.CreateInvite(ctxA, "convidado-"+uuid.NewString()+"@rbac01b.invalid",
			"Convidado", []string{"owner"}, []uuid.UUID{tenantA.CompanyID})
		if err != nil {
			t.Fatalf("convite no próprio tenant deveria funcionar: %v", err)
		}
		if countLinks(t, f, tenantA.TenantID, userID) == 0 {
			t.Fatal("convite no próprio tenant deveria criar o vínculo de grupo do papel")
		}
	})
}

func countLinks(t *testing.T, f *loginFixture, tenantID, userID uuid.UUID) int {
	t.Helper()
	var total int
	if err := f.adminPool.QueryRow(context.Background(),
		`SELECT count(*) FROM identity.user_group WHERE tenant_id = $1 AND user_id = $2`,
		tenantID, userID).Scan(&total); err != nil {
		t.Fatal(err)
	}
	return total
}
