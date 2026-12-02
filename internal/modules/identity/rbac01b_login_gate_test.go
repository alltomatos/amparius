package identity_test

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

// TestRBAC01BLoginSemPermissaoNÃ£oEmiteToken cobre o critÃ©rio (5) da ADR 0056
// Â§VerificaÃ§Ã£o: login sem grupo e login com grupo sem permissÃ£o devolvem o
// MESMO erro, gravam `no_permission` e nÃ£o criam sessÃ£o nova (nenhum refresh
// token) â€” sem distinguir qual dos dois casos ocorreu (RBAC-01B / #146).
func TestRBAC01BLoginSemPermissaoNaoEmiteToken(t *testing.T) {
	f := newLoginFixture(t)
	assertNoBypassRLS(t, f.database)

	owner := f.onboard(t, "rbac01b-sem-permissao-"+uuid.NewString())
	const password = "Senha-Forte-RBAC-01B-9!"
	f.activate(t, owner, password)

	countRefresh := func(t *testing.T) int {
		t.Helper()
		var total int
		if err := f.adminPool.QueryRow(context.Background(),
			`SELECT count(*) FROM identity.refresh_token WHERE tenant_id = $1 AND user_id = $2`,
			owner.TenantID, owner.OwnerUserID).Scan(&total); err != nil {
			t.Fatal(err)
		}
		return total
	}
	lastAudit := func(t *testing.T) string {
		t.Helper()
		var result string
		if err := f.adminPool.QueryRow(context.Background(),
			`SELECT result FROM identity.login_audit
			  WHERE tenant_id = $1 AND user_id = $2
			  ORDER BY at DESC, result DESC LIMIT 1`,
			owner.TenantID, owner.OwnerUserID).Scan(&result); err != nil {
			t.Fatal(err)
		}
		return result
	}

	t.Run("usuario sem nenhum grupo", func(t *testing.T) {
		if _, err := f.adminPool.Exec(context.Background(),
			`DELETE FROM identity.user_group WHERE tenant_id = $1 AND user_id = $2`,
			owner.TenantID, owner.OwnerUserID); err != nil {
			t.Fatal(err)
		}
		before := countRefresh(t)
		_, err := f.service.Login(f.ctx, "owner.dev@amparius.invalid", password, owner.CompanyID, "198.51.100.90")
		if !errors.Is(err, identity.ErrNoPermission) {
			t.Fatalf("login sem grupo deveria ser ErrNoPermission, veio %v", err)
		}
		if after := countRefresh(t); after != before {
			t.Fatalf("login sem permissÃ£o nÃ£o pode emitir refresh token: antes=%d depois=%d", before, after)
		}
		if result := lastAudit(t); result != string(identity.LoginAuditNoPermission) {
			t.Fatalf("auditoria = %q, esperado no_permission", result)
		}
	})

	t.Run("grupo sem nenhuma permissao", func(t *testing.T) {
		// Mesmo cenÃ¡rio pelo outro caminho: existe vÃ­nculo de grupo, mas o
		// grupo nÃ£o tem nenhuma group_permission. A resposta precisa ser
		// idÃªntica Ã  de "sem grupo".
		emptyGroupID := uuid.Must(uuid.NewV7())
		ctx := context.Background()
		if _, err := f.adminPool.Exec(ctx,
			`INSERT INTO identity.access_group (id, tenant_id, code, name)
			 VALUES ($1, $2, $3, 'Grupo vazio RBAC-01B')`,
			emptyGroupID, owner.TenantID, "rbac01b_vazio_"+emptyGroupID.String()[:8]); err != nil {
			t.Fatal(err)
		}
		if _, err := f.adminPool.Exec(ctx,
			`INSERT INTO identity.user_group (tenant_id, user_id, group_id) VALUES ($1, $2, $3)`,
			owner.TenantID, owner.OwnerUserID, emptyGroupID); err != nil {
			t.Fatal(err)
		}
		before := countRefresh(t)
		_, err := f.service.Login(f.ctx, "owner.dev@amparius.invalid", password, owner.CompanyID, "198.51.100.91")
		if !errors.Is(err, identity.ErrNoPermission) {
			t.Fatalf("login com grupo sem permissÃ£o deveria ser ErrNoPermission, veio %v", err)
		}
		if after := countRefresh(t); after != before {
			t.Fatalf("login com grupo sem permissÃ£o nÃ£o pode emitir refresh token: antes=%d depois=%d", before, after)
		}
		if result := lastAudit(t); result != string(identity.LoginAuditNoPermission) {
			t.Fatalf("auditoria = %q, esperado no_permission", result)
		}
	})

	// A sessÃ£o anterior (emitida no activate) continua revogÃ¡vel: nada nesta
	// fatia transforma "sem permissÃ£o" em sucesso parcial.
	if _, err := f.service.Refresh(f.ctx, "token-invalido-qualquer", nil, ""); !errors.Is(err, identity.ErrRefreshInvalid) {
		t.Fatalf("refresh de token invÃ¡lido deveria ser ErrRefreshInvalid, veio %v", err)
	}
}

// TestRBAC01BPverDivergenteRevogaFamilia cobre o critÃ©rio (4): alterar
// user_group/group_permission incrementa permission_version; o token emitido
// antes carrega o `pver` antigo, a prÃ³xima requisiÃ§Ã£o Ã© recusada (403) e a
// famÃ­lia de refresh Ã© revogada â€” o cliente precisa logar de novo.
func TestRBAC01BPverDivergenteRevogaFamilia(t *testing.T) {
	f := newLoginFixture(t)
	assertNoBypassRLS(t, f.database)

	owner := f.onboard(t, "rbac01b-pver-"+uuid.NewString())
	const password = "Senha-Forte-RBAC-01B-7!"
	f.activate(t, owner, password)

	keys, err := platformauth.NewEnvKeyProvider(testSigningSeed(t), "kid-test", "", "")
	if err != nil {
		t.Fatal(err)
	}
	issuer, err := platformauth.NewTenantIssuer(keys, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	service := identity.NewLoginService(f.repo, issuer)

	session, err := service.Login(f.ctx, "owner.dev@amparius.invalid", password, owner.CompanyID, "198.51.100.92")
	if err != nil {
		t.Fatalf("login inicial: %v", err)
	}

	identityFromToken, err := issuer.Verify(context.Background(), session.AccessToken)
	if err != nil {
		t.Fatalf("verificar token emitido: %v", err)
	}
	if identityFromToken.PermissionVersion < 1 {
		t.Fatalf("claim pver deveria ser >= 1, veio %d", identityFromToken.PermissionVersion)
	}

	// Alterar a matriz de permissÃµes do grupo do owner incrementa a versÃ£o
	// na mesma transaÃ§Ã£o (trigger da migration 0048).
	ctx := context.Background()
	if _, err := f.adminPool.Exec(ctx, `
		INSERT INTO identity.group_permission (tenant_id, group_id, module_code, action)
		SELECT $1, ug.group_id, 'party', 'read'
		  FROM identity.user_group AS ug
		 WHERE ug.tenant_id = $1 AND ug.user_id = $2`,
		owner.TenantID, owner.OwnerUserID); err != nil {
		t.Fatal(err)
	}

	policy, err := platformauth.DefaultRolePolicy()
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := platformauth.NewService(issuer, nil, f.repo, f.repo, policy, slog.Default(), platformauth.MFAPolicyDisabled)
	if err != nil {
		t.Fatal(err)
	}
	authenticator.SetPermissionVersionChecker(f.repo)

	principal := platformauth.Principal{
		UserID:            owner.OwnerUserID,
		TenantID:          owner.TenantID,
		CompanyID:         owner.CompanyID,
		MFAAuthenticated:  true,
		PermissionVersion: identityFromToken.PermissionVersion,
	}
	if err := authenticator.CheckPermissionVersion(db.WithTenant(f.ctx, owner.TenantID), principal); !errors.Is(err, platformauth.ErrPermissionVersionMismatch) {
		t.Fatalf("pver antigo deveria divergir do persistido, veio %v", err)
	}
	if err := authenticator.RevokeSessions(db.WithTenant(f.ctx, owner.TenantID), principal, "permission_version_mismatch"); err != nil {
		t.Fatalf("revogar sessÃµes: %v", err)
	}

	var revoked int
	if err := f.adminPool.QueryRow(ctx, `
		SELECT count(*) FROM identity.refresh_token
		 WHERE tenant_id = $1 AND user_id = $2
		   AND revoked_at IS NOT NULL AND revoked_reason = 'permission_version_mismatch'`,
		owner.TenantID, owner.OwnerUserID).Scan(&revoked); err != nil {
		t.Fatal(err)
	}
	if revoked == 0 {
		t.Fatal("famÃ­lia de refresh token nÃ£o foi revogada apÃ³s divergÃªncia de pver")
	}

	// O refresh da sessÃ£o antiga nÃ£o pode mais emitir token novo.
	if _, err := service.Refresh(f.ctx, session.RefreshToken, nil, ""); err == nil {
		t.Fatal("refresh de famÃ­lia revogada nÃ£o pode emitir nova sessÃ£o")
	}
}
