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
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestRBAC01AGroupsEffectivePermissions prova o contrato de dados da ADR
// 0056 / RBAC-01A (#144) com amparius_app NOSUPERUSER/NOBYPASSRLS: semente
// idempotente a partir de identity.role/user_role, unicidade de vínculo,
// soma de permissões de dois grupos, escopo por empresa, record_scope
// 'all'/'own', access_manager sem finance.*, CHECK de login_audit com
// 'no_permission', isolamento absoluto entre dois tenants e ausência de
// acesso para usuário sem grupo/permissão.
//
// Comando reproduzível (Postgres descartável, AMPA_TEST_POSTGRES_DSN com o
// papel amparius_app e AMPA_TEST_POSTGRES_ADMIN_DSN com o papel dono):
//
//	go test ./internal/modules/identity/... -run TestRBAC01AGroupsEffectivePermissions -v -count=1
func TestRBAC01AGroupsEffectivePermissions(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN nao definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN nao definido")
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
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&role, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || bypass {
		t.Fatalf("teste precisa usar amparius_app sem BYPASSRLS; role=%s bypass=%v", role, bypass)
	}

	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}

	repository, err := identity.NewRepository(database)
	if err != nil {
		adminPool.Close()
		t.Fatal(err)
	}

	tenant1, err := repository.Onboard(ctx, identity.DevelopmentRequest("rbac01a-t1-"+uuid.NewString()))
	if err != nil {
		adminPool.Close()
		t.Fatalf("onboard tenant 1: %v", err)
	}
	tenant2, err := repository.Onboard(ctx, identity.DevelopmentRequest("rbac01a-t2-"+uuid.NewString()))
	if err != nil {
		adminPool.Close()
		t.Fatalf("onboard tenant 2: %v", err)
	}

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		ids := []uuid.UUID{tenant1.TenantID, tenant2.TenantID}
		for _, statement := range []string{
			`DELETE FROM identity.login_audit WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.establishment WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])`,
			`DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])`,
		} {
			if _, err := adminPool.Exec(cleanupCtx, statement, ids); err != nil {
				t.Errorf("cleanup RBAC-01A (%s): %v", statement, err)
				return
			}
		}
	})

	ctx1 := db.WithTenant(ctx, tenant1.TenantID)
	ctx2 := db.WithTenant(ctx, tenant2.TenantID)

	appTx := func(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
		return database.WithTenantTx(ctx, fn)
	}

	// Segunda empresa no tenant 1, para o teste de escopo por empresa.
	companyB := uuid.Must(uuid.NewV7())
	if _, err := adminPool.Exec(ctx,
		`INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
		 VALUES ($1, $2, $3, $4, 'funeral', 'active')`,
		companyB, tenant1.TenantID, "cnpj-rbac01a-b-"+companyB.String(), "Empresa B RBAC-01A"); err != nil {
		t.Fatalf("criar segunda empresa: %v", err)
	}

	// Segundo usuário no tenant 1, sem nenhum grupo ainda (para os testes de
	// soma de permissões, escopo e "sem acesso").
	memberID := uuid.Must(uuid.NewV7())
	memberEmail := "member-" + memberID.String() + "@rbac01a.invalid"
	if _, err := adminPool.Exec(ctx,
		`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
		 VALUES ($1, $2, $3, 'Membro RBAC-01A', 'active')`,
		memberID, tenant1.TenantID, memberEmail); err != nil {
		t.Fatalf("criar segundo usuario: %v", err)
	}

	// seed_rbac_groups é bootstrap administrativo (SECURITY DEFINER, recebe
	// tenant_id arbitrário): só o dono da migração (adminPool) pode chamá-la.
	// amparius_app nunca recebe EXECUTE nela (ver subteste 10).
	seedAsAdmin := func(t *testing.T, tenantID uuid.UUID) {
		t.Helper()
		if _, err := adminPool.Exec(ctx, `SELECT identity.seed_rbac_groups($1)`, tenantID); err != nil {
			t.Fatalf("seed_rbac_groups: %v", err)
		}
	}

	t.Run("1 semente idempotente a partir de role/user_role", func(t *testing.T) {
		seedAsAdmin(t, tenant1.TenantID)
		seedAsAdmin(t, tenant1.TenantID) // segunda chamada: não pode duplicar.

		var ownerGroupCount, accessManagerCount int
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			if err := tx.QueryRow(ctx,
				`SELECT count(*) FROM identity.access_group WHERE tenant_id = $1 AND code = 'owner'`,
				tenant1.TenantID).Scan(&ownerGroupCount); err != nil {
				return err
			}
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM identity.access_group WHERE tenant_id = $1 AND code = 'access_manager'`,
				tenant1.TenantID).Scan(&accessManagerCount)
		}); err != nil {
			t.Fatal(err)
		}
		if ownerGroupCount != 1 || accessManagerCount != 1 {
			t.Fatalf("semente duplicou grupos: owner=%d access_manager=%d", ownerGroupCount, accessManagerCount)
		}

		var userGroupCount int
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM identity.user_group ug
				  JOIN identity.access_group g ON g.id = ug.group_id
				 WHERE ug.tenant_id = $1 AND ug.user_id = $2 AND g.code = 'owner'`,
				tenant1.TenantID, tenant1.OwnerUserID).Scan(&userGroupCount)
		}); err != nil {
			t.Fatal(err)
		}
		if userGroupCount != 1 {
			t.Fatalf("owner deveria ter exatamente 1 vinculo ao grupo owner, veio %d", userGroupCount)
		}

		seedAsAdmin(t, tenant2.TenantID)
	})

	t.Run("2 unicidade de vinculo usuario-grupo", func(t *testing.T) {
		var groupID uuid.UUID
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT id FROM identity.access_group WHERE tenant_id = $1 AND code = 'owner'`,
				tenant1.TenantID).Scan(&groupID)
		}); err != nil {
			t.Fatal(err)
		}
		err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.user_group (tenant_id, user_id, group_id) VALUES ($1, $2, $3)`,
				tenant1.TenantID, tenant1.OwnerUserID, groupID)
			return err
		})
		expectPgErrorRBAC(t, err, "23505")
	})

	var financeGroupID, catalogGroupID uuid.UUID

	t.Run("3 soma de permissoes de dois grupos", func(t *testing.T) {
		createGroup := func(code string) uuid.UUID {
			var id uuid.UUID
			if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
				return tx.QueryRow(ctx,
					`INSERT INTO identity.access_group (tenant_id, code, name) VALUES ($1, $2, $3) RETURNING id`,
					tenant1.TenantID, code, "Grupo "+code).Scan(&id)
			}); err != nil {
				t.Fatalf("criar grupo %s: %v", code, err)
			}
			return id
		}
		financeGroupID = createGroup("rbac01a_finance_reader")
		catalogGroupID = createGroup("rbac01a_catalog_reader")

		grant := func(groupID uuid.UUID, module, action string) {
			if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx,
					`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action)
					 VALUES ($1, $2, $3, $4)`,
					tenant1.TenantID, groupID, module, action)
				return err
			}); err != nil {
				t.Fatalf("conceder %s:%s: %v", module, action, err)
			}
		}
		grant(financeGroupID, "finance", "read")
		grant(catalogGroupID, "catalog", "read")

		assign := func(groupID uuid.UUID) {
			if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx,
					`INSERT INTO identity.user_group (tenant_id, user_id, group_id) VALUES ($1, $2, $3)`,
					tenant1.TenantID, memberID, groupID)
				return err
			}); err != nil {
				t.Fatalf("atribuir grupo: %v", err)
			}
		}
		assign(financeGroupID)
		assign(catalogGroupID)

		// Permissao efetiva = uniao dos grupos do usuario: finance:read E
		// catalog:read, mesmo vindo de grupos diferentes.
		effective := map[string]bool{}
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			rows, err := tx.Query(ctx,
				`SELECT DISTINCT gp.module_code, gp.action
				   FROM identity.group_permission gp
				   JOIN identity.user_group ug
				     ON ug.tenant_id = gp.tenant_id AND ug.group_id = gp.group_id
				  WHERE ug.tenant_id = $1 AND ug.user_id = $2`,
				tenant1.TenantID, memberID)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var module, action string
				if err := rows.Scan(&module, &action); err != nil {
					return err
				}
				effective[module+":"+action] = true
			}
			return rows.Err()
		}); err != nil {
			t.Fatal(err)
		}
		if !effective["finance:read"] || !effective["catalog:read"] {
			t.Fatalf("permissao efetiva deveria somar os dois grupos, veio %v", effective)
		}
	})

	t.Run("4 escopo por empresa", func(t *testing.T) {
		var scopedGroupID uuid.UUID
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`INSERT INTO identity.access_group (tenant_id, code, name) VALUES ($1, $2, $3) RETURNING id`,
				tenant1.TenantID, "rbac01a_company_scoped", "Grupo escopado").Scan(&scopedGroupID)
		}); err != nil {
			t.Fatalf("criar grupo escopado: %v", err)
		}

		// Permissao concedida apenas para a empresa B do tenant 1.
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id)
				 VALUES ($1, $2, 'funeral', 'write', $3)`,
				tenant1.TenantID, scopedGroupID, companyB)
			return err
		}); err != nil {
			t.Fatalf("conceder permissao escopada por empresa: %v", err)
		}

		// FK composta (tenant, company) bloqueia empresa de outro tenant.
		err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, company_id)
				 VALUES ($1, $2, 'funeral', 'write', $3)`,
				tenant1.TenantID, scopedGroupID, tenant2.CompanyID)
			return err
		})
		expectPgErrorRBAC(t, err, "23503")

		// A permissao efetiva para a empresa A (company_id NULL ou = A) nao
		// inclui a concedida so para a empresa B.
		var countForCompanyA int
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM identity.group_permission
				  WHERE tenant_id = $1 AND group_id = $2
				    AND (company_id IS NULL OR company_id = $3)`,
				tenant1.TenantID, scopedGroupID, tenant1.CompanyID).Scan(&countForCompanyA)
		}); err != nil {
			t.Fatal(err)
		}
		if countForCompanyA != 0 {
			t.Fatalf("permissao da empresa B nao pode valer para a empresa A, contagem=%d", countForCompanyA)
		}
		var countForCompanyB int
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM identity.group_permission
				  WHERE tenant_id = $1 AND group_id = $2
				    AND (company_id IS NULL OR company_id = $3)`,
				tenant1.TenantID, scopedGroupID, companyB).Scan(&countForCompanyB)
		}); err != nil {
			t.Fatal(err)
		}
		if countForCompanyB != 1 {
			t.Fatalf("permissao da empresa B deveria valer na propria empresa B, contagem=%d", countForCompanyB)
		}
	})

	t.Run("5 record_scope all por padrao, own so explicito", func(t *testing.T) {
		var defaultScope string
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT record_scope FROM identity.group_permission
				  WHERE tenant_id = $1 AND group_id = $2 AND module_code = 'finance' AND action = 'read'`,
				tenant1.TenantID, financeGroupID).Scan(&defaultScope)
		}); err != nil {
			t.Fatal(err)
		}
		if defaultScope != "all" {
			t.Fatalf("escopo padrao deveria ser 'all', veio %q", defaultScope)
		}

		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, record_scope)
				 VALUES ($1, $2, 'funeral', 'read', 'own')`,
				tenant1.TenantID, catalogGroupID)
			return err
		}); err != nil {
			t.Fatalf("conceder escopo own explicito: %v", err)
		}

		err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action, record_scope)
				 VALUES ($1, $2, 'funeral', 'read', 'invalid')`,
				tenant1.TenantID, catalogGroupID)
			return err
		})
		expectPgErrorRBAC(t, err, "23514")
	})

	t.Run("6 access_manager sem permissao finance", func(t *testing.T) {
		var financeCount int
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM identity.group_permission gp
				   JOIN identity.access_group g ON g.id = gp.group_id
				  WHERE gp.tenant_id = $1 AND g.code = 'access_manager'
				    AND gp.module_code LIKE 'finance%'`,
				tenant1.TenantID).Scan(&financeCount)
		}); err != nil {
			t.Fatal(err)
		}
		if financeCount != 0 {
			t.Fatalf("access_manager nao pode ter nenhuma permissao finance.*, encontrou %d", financeCount)
		}

		var identityPermCount int
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM identity.group_permission gp
				   JOIN identity.access_group g ON g.id = gp.group_id
				  WHERE gp.tenant_id = $1 AND g.code = 'access_manager'
				    AND gp.module_code LIKE 'identity%'`,
				tenant1.TenantID).Scan(&identityPermCount)
		}); err != nil {
			t.Fatal(err)
		}
		if identityPermCount == 0 {
			t.Fatal("access_manager deveria administrar identity.group/user/user_group/group_permission")
		}
	})

	t.Run("7 login_audit aceita no_permission sem PII", func(t *testing.T) {
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.login_audit (tenant_id, user_id, result)
				 VALUES ($1, $2, 'no_permission')`,
				tenant1.TenantID, memberID)
			return err
		}); err != nil {
			t.Fatalf("inserir login_audit com no_permission: %v", err)
		}

		err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.login_audit (tenant_id, user_id, result)
				 VALUES ($1, $2, 'resultado_invalido')`,
				tenant1.TenantID, memberID)
			return err
		})
		expectPgErrorRBAC(t, err, "23514")
	})

	t.Run("8 isolamento absoluto entre tenants", func(t *testing.T) {
		tables := []string{"identity.access_group", "identity.group_permission", "identity.user_group"}
		for _, table := range tables {
			var crossFromTenant2 int
			if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
				return tx.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE tenant_id = $1`, tenant2.TenantID).Scan(&crossFromTenant2)
			}); err != nil {
				t.Fatal(err)
			}
			if crossFromTenant2 != 0 {
				t.Fatalf("tenant 1 nao pode ver linhas do tenant 2 em %s, viu %d", table, crossFromTenant2)
			}

			var crossFromTenant1 int
			if err := appTx(ctx2, func(ctx context.Context, tx pgx.Tx) error {
				return tx.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE tenant_id = $1`, tenant1.TenantID).Scan(&crossFromTenant1)
			}); err != nil {
				t.Fatal(err)
			}
			if crossFromTenant1 != 0 {
				t.Fatalf("tenant 2 nao pode ver linhas do tenant 1 em %s, viu %d", table, crossFromTenant1)
			}

			var ownRows int
			if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
				return tx.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&ownRows)
			}); err != nil {
				t.Fatal(err)
			}
			if ownRows == 0 {
				t.Fatalf("tenant 1 deveria ver as proprias linhas em %s", table)
			}
		}

		// Usuario do tenant 1 com permissao 'all' (owner) continua sem ver
		// nenhum dado do tenant 2 mesmo possuindo escopo "all": isolamento de
		// tenant e anterior e absoluto, independente da permissao concedida.
		var ownerSeesOtherTenantUsers int
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM identity.app_user WHERE tenant_id = $1`, tenant2.TenantID).Scan(&ownerSeesOtherTenantUsers)
		}); err != nil {
			t.Fatal(err)
		}
		if ownerSeesOtherTenantUsers != 0 {
			t.Fatalf("owner do tenant 1 nao pode ver usuarios do tenant 2, viu %d", ownerSeesOtherTenantUsers)
		}
	})

	t.Run("9 ausencia de acesso sem grupo ou permissao", func(t *testing.T) {
		noGroupUserID := uuid.Must(uuid.NewV7())
		if _, err := adminPool.Exec(ctx,
			`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
			 VALUES ($1, $2, $3, 'Sem Grupo RBAC-01A', 'active')`,
			noGroupUserID, tenant1.TenantID, "no-group-"+noGroupUserID.String()+"@rbac01a.invalid"); err != nil {
			t.Fatalf("criar usuario sem grupo: %v", err)
		}

		var groupCount int
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM identity.user_group WHERE tenant_id = $1 AND user_id = $2`,
				tenant1.TenantID, noGroupUserID).Scan(&groupCount)
		}); err != nil {
			t.Fatal(err)
		}
		if groupCount != 0 {
			t.Fatalf("usuario novo nao deveria ter nenhum grupo, veio %d", groupCount)
		}

		var effectivePermissionCount int
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM identity.group_permission gp
				   JOIN identity.user_group ug
				     ON ug.tenant_id = gp.tenant_id AND ug.group_id = gp.group_id
				  WHERE ug.tenant_id = $1 AND ug.user_id = $2`,
				tenant1.TenantID, noGroupUserID).Scan(&effectivePermissionCount)
		}); err != nil {
			t.Fatal(err)
		}
		if effectivePermissionCount != 0 {
			t.Fatalf("usuario sem grupo nao pode ter permissao efetiva, veio %d", effectivePermissionCount)
		}
	})

	t.Run("10 amparius_app nao pode executar seed_rbac_groups (bootstrap-only)", func(t *testing.T) {
		var countBefore int
		if err := appTx(ctx2, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM identity.access_group WHERE tenant_id = $1`, tenant2.TenantID).Scan(&countBefore)
		}); err != nil {
			t.Fatal(err)
		}

		// Tentativa de um usuario do tenant 1 chamar a funcao de seed passando
		// o tenant_id do tenant 2 (ataque de escalonamento cross-tenant via
		// SECURITY DEFINER). Deve ser negado antes de qualquer efeito.
		err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `SELECT identity.seed_rbac_groups($1)`, tenant2.TenantID)
			return err
		})
		expectPgErrorRBAC(t, err, "42501")

		err = appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `SELECT identity.seed_rbac_groups_all_tenants()`)
			return err
		})
		expectPgErrorRBAC(t, err, "42501")

		var countAfter int
		if err := appTx(ctx2, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM identity.access_group WHERE tenant_id = $1`, tenant2.TenantID).Scan(&countAfter)
		}); err != nil {
			t.Fatal(err)
		}
		if countAfter != countBefore {
			t.Fatalf("tentativa negada nao pode ter efeito: antes=%d depois=%d", countBefore, countAfter)
		}
	})

	t.Run("11 permission_version invalida todos os usuarios afetados", func(t *testing.T) {
		groupX := uuid.Must(uuid.NewV7())
		groupY := uuid.Must(uuid.NewV7())
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			for _, g := range []uuid.UUID{groupX, groupY} {
				if _, err := tx.Exec(ctx,
					`INSERT INTO identity.access_group (tenant_id, id, code, name) VALUES ($1, $2, $3, $4)`,
					tenant1.TenantID, g, "rbac01a_pver_"+g.String(), "Grupo pver"); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatalf("criar grupos X/Y: %v", err)
		}

		userU1 := uuid.Must(uuid.NewV7())
		userU2 := uuid.Must(uuid.NewV7())
		for _, u := range []uuid.UUID{userU1, userU2} {
			if _, err := adminPool.Exec(ctx,
				`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
				 VALUES ($1, $2, $3, 'Usuario pver', 'active')`,
				u, tenant1.TenantID, "pver-"+u.String()+"@rbac01a.invalid"); err != nil {
				t.Fatalf("criar usuario pver: %v", err)
			}
		}

		versionOf := func(userID uuid.UUID) int {
			var v int
			if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
				return tx.QueryRow(ctx,
					`SELECT permission_version FROM identity.app_user WHERE tenant_id = $1 AND id = $2`,
					tenant1.TenantID, userID).Scan(&v)
			}); err != nil {
				t.Fatal(err)
			}
			return v
		}

		// U1 no grupo X, U2 fora de qualquer grupo.
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.user_group (tenant_id, user_id, group_id) VALUES ($1, $2, $3)`,
				tenant1.TenantID, userU1, groupX)
			return err
		}); err != nil {
			t.Fatalf("atribuir U1 ao grupo X: %v", err)
		}

		versionU1Before := versionOf(userU1)
		versionU2Before := versionOf(userU2)

		// Caso A: mover o vinculo de usuario de U1 para U2 (mesmo grupo X).
		// Ambos perderam/ganharam o grupo e precisam ser invalidados.
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`UPDATE identity.user_group SET user_id = $1 WHERE tenant_id = $2 AND user_id = $3 AND group_id = $4`,
				userU2, tenant1.TenantID, userU1, groupX)
			return err
		}); err != nil {
			t.Fatalf("mover vinculo U1 -> U2: %v", err)
		}
		if v := versionOf(userU1); v <= versionU1Before {
			t.Fatalf("U1 deveria ser invalidado ao perder o vinculo (movido para U2): antes=%d depois=%d", versionU1Before, v)
		}
		if v := versionOf(userU2); v <= versionU2Before {
			t.Fatalf("U2 deveria ser invalidado ao ganhar o vinculo (movido de U1): antes=%d depois=%d", versionU2Before, v)
		}

		versionU2Before = versionOf(userU2)

		// Caso B: mover a permissao do grupo X para o grupo Y, com U2 vinculado
		// a X. Como nao ha permissao ainda em group_permission para X/Y, criamos
		// uma e movemos o group_id para provar que os usuarios do grupo ANTIGO
		// (X) e NOVO (Y) sao ambos invalidados.
		var permID uuid.UUID
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action)
				 VALUES ($1, $2, 'catalog', 'read') RETURNING id`,
				tenant1.TenantID, groupX).Scan(&permID)
		}); err != nil {
			t.Fatalf("conceder permissao inicial no grupo X: %v", err)
		}

		versionU2Before = versionOf(userU2)

		// U3 no grupo Y, para provar que ele tambem e invalidado ao receber a
		// permissao movida.
		userU3 := uuid.Must(uuid.NewV7())
		if _, err := adminPool.Exec(ctx,
			`INSERT INTO identity.app_user (id, tenant_id, email, name, status)
			 VALUES ($1, $2, $3, 'Usuario pver 3', 'active')`,
			userU3, tenant1.TenantID, "pver3-"+userU3.String()+"@rbac01a.invalid"); err != nil {
			t.Fatalf("criar usuario U3: %v", err)
		}
		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO identity.user_group (tenant_id, user_id, group_id) VALUES ($1, $2, $3)`,
				tenant1.TenantID, userU3, groupY)
			return err
		}); err != nil {
			t.Fatalf("atribuir U3 ao grupo Y: %v", err)
		}

		versionU2Before = versionOf(userU2)
		versionU3Before := versionOf(userU3)

		if err := appTx(ctx1, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`UPDATE identity.group_permission SET group_id = $1 WHERE tenant_id = $2 AND id = $3`,
				groupY, tenant1.TenantID, permID)
			return err
		}); err != nil {
			t.Fatalf("mover permissao X -> Y: %v", err)
		}
		if v := versionOf(userU2); v <= versionU2Before {
			t.Fatalf("U2 (grupo X, perdeu a permissao) deveria ser invalidado: antes=%d depois=%d", versionU2Before, v)
		}
		if v := versionOf(userU3); v <= versionU3Before {
			t.Fatalf("U3 (grupo Y, ganhou a permissao) deveria ser invalidado: antes=%d depois=%d", versionU3Before, v)
		}
	})
}

func expectPgErrorRBAC(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil {
		t.Fatalf("esperava erro PostgreSQL %s, veio nil", code)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("esperava erro PostgreSQL %s, veio %v", code, err)
	}
	if pgErr.Code != code {
		t.Fatalf("SQLSTATE %s, esperava %s: %v", pgErr.Code, code, err)
	}
}
