package identity

import (
	"context"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// LoginAuditResult enumera os valores aceitos por identity.login_audit.result
// (migration 0041). Nunca inclui email, senha, token ou IP (ADR 0048 §11).
type LoginAuditResult string

const (
	LoginAuditSuccess            LoginAuditResult = "success"
	LoginAuditInvalidCredentials LoginAuditResult = "invalid_credentials"
	LoginAuditLocked             LoginAuditResult = "locked"
	LoginAuditPendingAuth        LoginAuditResult = "pending_auth"
	LoginAuditRefreshReuseDetect LoginAuditResult = "refresh_reuse_detected"
	LoginAuditLogout             LoginAuditResult = "logout"
	LoginAuditRevoke             LoginAuditResult = "revoke"
	// LoginAuditCompanySelectionRequired é gravado quando a senha confere e
	// o cliente não informou companyId, mas o usuário tem mais de uma
	// empresa vinculada (AUTH-01D.0, migration 0043): nem sucesso (nenhum
	// token emitido), nem falha de credencial.
	LoginAuditCompanySelectionRequired LoginAuditResult = "company_selection_required"
	// LoginAuditNoPermission é gravado quando a senha confere mas o usuário
	// não tem nenhum grupo com permissão efetiva (ADR 0056 §4, RBAC-01B):
	// cobre indistintamente "sem grupo" e "grupo sem permissão" — nenhum
	// token é emitido e a resposta HTTP é idêntica nos dois casos.
	LoginAuditNoPermission LoginAuditResult = "no_permission"
	// LoginAuditDisabled é gravado quando a senha confere mas o usuário foi
	// desativado administrativamente (RBAC-01C, migration 0056).
	LoginAuditDisabled LoginAuditResult = "disabled"
)

// WriteLoginAudit grava uma linha de auditoria sem PII. ctx precisa carregar
// o tenant resolvido; só é chamada quando exatamente um tenant foi resolvido
// para a tentativa (ADR 0048 §5/§11).
func (r *Repository) WriteLoginAudit(ctx context.Context, userID uuid.UUID, result LoginAuditResult) error {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return err
	}
	return r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO identity.login_audit (tenant_id, user_id, result)
			VALUES ($1, $2, $3)`,
			tenantID, userID, string(result))
		return err
	})
}
