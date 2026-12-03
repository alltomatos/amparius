package identity_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestUIPreferenceDefaultsAndScopesByTenantRLS cobre AUTH-01D §10.1
// (docs/design/ux-navegacao-modulos-client-web.md §8, critérios 1-3): valor
// padrão sem linha salva, upsert idempotente, e isolamento por tenant sob
// RLS real (não bypass), igual ao padrão de
// TestCompanyBelongsToTenantScopesByTenantAndRLS.
func TestUIPreferenceDefaultsAndScopesByTenantRLS(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido; sem cleanup administrativo")
	}

	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	var role string
	var bypass bool
	if err := database.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT current_user, rolsuper OR rolbypassrls
			  FROM pg_roles WHERE rolname = current_user`).Scan(&role, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || bypass {
		t.Fatalf("integração exige papel sem SUPERUSER/BYPASSRLS; role=%s bypass=%v", role, bypass)
	}

	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	var tenantIDs []uuid.UUID
	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		tx, cleanupErr := adminPool.Begin(cleanupCtx)
		if cleanupErr != nil {
			t.Errorf("abrir cleanup: %v", cleanupErr)
			return
		}
		defer func() { _ = tx.Rollback(cleanupCtx) }()
		for _, statement := range []string{
			"DELETE FROM identity.ui_preference WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])",
			// user_group/group_permission/access_group referenciam app_user e passaram
		// a existir em todo onboarding (migration 0051, RBAC-01B): precisam sair antes.
		"DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.establishment WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
			"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
		} {
			if _, cleanupErr = tx.Exec(cleanupCtx, statement, tenantIDs); cleanupErr != nil {
				break
			}
		}
		if cleanupErr == nil {
			cleanupErr = tx.Commit(cleanupCtx)
		}
		if cleanupErr != nil {
			t.Errorf("cleanup administrativo: %v", cleanupErr)
		}
	})

	repository, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	first, err := repository.Onboard(ctx, identity.DevelopmentRequest("test-company-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	tenantIDs = append(tenantIDs, first.TenantID)
	second, err := repository.Onboard(ctx, identity.DevelopmentRequest("test-company-"+uuid.NewString()))
	if err != nil {
		t.Fatal(err)
	}
	tenantIDs = append(tenantIDs, second.TenantID)

	ctxA := db.WithTenant(ctx, first.TenantID)

	// 1. Sem linha salva, o padrão é "top" (nunca erro, nunca "sidebar" por
	// acidente), critério de aceite CW-04 item 2 ("vem do servidor").
	pref, err := repository.GetUIPreference(ctxA, first.OwnerUserID)
	if err != nil {
		t.Fatalf("GetUIPreference sem linha salva não deveria falhar: %v", err)
	}
	if pref.NavMode != identity.NavModeTop {
		t.Fatalf("padrão esperado %q, obtido %q", identity.NavModeTop, pref.NavMode)
	}
	if pref.Locale != identity.LocalePtBR {
		t.Fatalf("locale padrão esperado %q, obtido %q", identity.LocalePtBR, pref.Locale)
	}

	// 2. PutUIPreference grava e GetUIPreference devolve o valor persistido
	// (upsert), critério CW-04 item 1/2.
	saved, err := repository.PutUIPreference(ctxA, first.OwnerUserID, identity.NavModeSidebar)
	if err != nil {
		t.Fatalf("PutUIPreference válido não deveria falhar: %v", err)
	}
	if saved.NavMode != identity.NavModeSidebar {
		t.Fatalf("esperado %q, obtido %q", identity.NavModeSidebar, saved.NavMode)
	}
	pref, err = repository.GetUIPreference(ctxA, first.OwnerUserID)
	if err != nil || pref.NavMode != identity.NavModeSidebar {
		t.Fatalf("valor persistido deveria ser lido de volta: pref=%+v err=%v", pref, err)
	}

	// 3. Upsert idempotente: salvar de novo não duplica linha nem falha.
	resaved, err := repository.PutUIPreference(ctxA, first.OwnerUserID, identity.NavModeTop)
	if err != nil || resaved.NavMode != identity.NavModeTop {
		t.Fatalf("upsert deveria sobrescrever sem erro: resaved=%+v err=%v", resaved, err)
	}

	// 4. navMode inválido é rejeitado antes de tocar o banco.
	if _, err := repository.PutUIPreference(ctxA, first.OwnerUserID, "lateral"); err == nil {
		t.Fatal("navMode inválido deveria ser rejeitado")
	}

	// 4b. Locale: atualização parcial grava só o locale e preserva navMode;
	// valor fora da lista e corpo sem campo são rejeitados antes do banco.
	es419 := identity.LocaleEs419
	localized, err := repository.PutUIPreferenceFields(ctxA, first.OwnerUserID, nil, &es419)
	if err != nil {
		t.Fatalf("PutUIPreferenceFields com locale válido não deveria falhar: %v", err)
	}
	if localized.Locale != identity.LocaleEs419 || localized.NavMode != identity.NavModeTop {
		t.Fatalf("locale/navMode inesperados: %+v", localized)
	}
	pref, err = repository.GetUIPreference(ctxA, first.OwnerUserID)
	if err != nil || pref.Locale != identity.LocaleEs419 {
		t.Fatalf("locale persistido deveria ser lido de volta: pref=%+v err=%v", pref, err)
	}
	invalidLocale := "en-US"
	if _, err := repository.PutUIPreferenceFields(ctxA, first.OwnerUserID, nil, &invalidLocale); !errors.Is(err, identity.ErrInvalidLocale) {
		t.Fatalf("locale inválido deveria devolver ErrInvalidLocale, obtido %v", err)
	}
	if _, err := repository.PutUIPreferenceFields(ctxA, first.OwnerUserID, nil, nil); !errors.Is(err, identity.ErrEmptyUIPreference) {
		t.Fatalf("corpo sem campos deveria devolver ErrEmptyUIPreference, obtido %v", err)
	}

	// 5. Isolamento por tenant sob RLS real: a preferência do tenant A nunca
	// aparece lida a partir do contexto do tenant B, nem mesmo por acidente
	// de mesmo user_id coincidente (aqui os user_id já são distintos, mas o
	// ponto crítico é que a query nunca escapa do tenant do contexto).
	ctxB := db.WithTenant(ctx, second.TenantID)
	prefB, err := repository.GetUIPreference(ctxB, first.OwnerUserID)
	if err != nil {
		t.Fatalf("leitura cross-tenant não deve gerar erro de RLS, só não encontrar nada: %v", err)
	}
	if prefB.NavMode != identity.NavModeTop {
		t.Fatalf("tenant B não deveria ver a preferência 'sidebar' salva no tenant A; obtido %q", prefB.NavMode)
	}
	if prefB.Locale != identity.LocalePtBR {
		t.Fatalf("tenant B não deveria ver o locale de A; obtido %q", prefB.Locale)
	}

	// 6. Contexto sem tenant falha (fail-closed), igual ao padrão já usado em
	// CompanyBelongsToTenant.
	if _, err := repository.GetUIPreference(context.Background(), first.OwnerUserID); err == nil {
		t.Fatal("contexto sem tenant deveria falhar")
	}
	if _, err := repository.PutUIPreference(context.Background(), first.OwnerUserID, identity.NavModeTop); err == nil {
		t.Fatal("contexto sem tenant deveria falhar")
	}
	ptBR := identity.LocalePtBR
	if _, err := repository.PutUIPreferenceFields(context.Background(), first.OwnerUserID, nil, &ptBR); err == nil {
		t.Fatal("contexto sem tenant deveria falhar ao gravar locale")
	}
}
