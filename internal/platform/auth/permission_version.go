package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// ErrPermissionVersionCheckFailed é a falha de leitura da versão de
// permissão persistida (banco indisponível etc.). Distinta de
// ErrPermissionDenied e de uma divergência de versão genuína: o chamador
// deve bloquear (fail-closed) sem reportá-la como "sessão revogada".
var ErrPermissionVersionCheckFailed = errors.New("falha ao verificar versão de permissão")

// ErrPermissionVersionMismatch é a divergência entre o `pver` do token e
// identity.app_user.permission_version (ADR 0056 §3): o token foi emitido
// antes de uma mudança de grupo/permissão e não pode mais ser aceito.
var ErrPermissionVersionMismatch = errors.New("versão de permissão divergente")

// PermissionVersionChecker lê a versão de permissão persistida do usuário e
// revoga as sessões dele quando o token apresentado estiver desatualizado
// (ADR 0056 §3, RBAC-01B). A implementação real (internal/modules/identity)
// consulta identity.app_user.permission_version sob RLS e revoga todas as
// famílias de refresh token do usuário.
type PermissionVersionChecker interface {
	PermissionVersion(ctx context.Context, tenantID, userID uuid.UUID) (int, error)
	RevokeSessions(ctx context.Context, tenantID, userID uuid.UUID, reason string) error
}

// SetPermissionVersionChecker pluga a verificação de `pver` (ADR 0056 §3) no
// serviço de autenticação. Chamado uma única vez no bootstrap; sem ele,
// CheckPermissionVersion nunca encontra divergência (comportamento anterior,
// ADR 0024, inalterado) — nenhuma rota existente passa a exigir pver sem
// configuração explícita.
func (s *Service) SetPermissionVersionChecker(checker PermissionVersionChecker) {
	if s == nil {
		return
	}
	s.versions = checker
}

// CheckPermissionVersion compara a claim `pver` do principal com a versão
// persistida. Sem checker configurado, não há o que comparar e a chamada é
// um no-op que nunca bloqueia (mesma ressalva de SetPermissionVersionChecker
// acima). Erro de leitura é ErrPermissionVersionCheckFailed (fail-closed,
// distinto de "sem permissão" e de "versão divergente").
func (s *Service) CheckPermissionVersion(ctx context.Context, principal Principal) error {
	if s == nil || s.versions == nil {
		return nil
	}
	if principal.TenantID == uuid.Nil || principal.UserID == uuid.Nil {
		return ErrScopeForbidden
	}
	current, err := s.versions.PermissionVersion(ctx, principal.TenantID, principal.UserID)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrPermissionVersionCheckFailed, err)
	}
	if current != principal.PermissionVersion {
		return ErrPermissionVersionMismatch
	}
	return nil
}

// RevokeSessions encerra todas as sessões do principal (todas as famílias de
// refresh token) após uma divergência de `pver` detectada em uma requisição
// autenticada (ADR 0056 §3): o token apresentado não pode ser aceito de novo
// e o cliente precisa logar outra vez.
func (s *Service) RevokeSessions(ctx context.Context, principal Principal, reason string) error {
	if s == nil || s.versions == nil {
		return nil
	}
	return s.versions.RevokeSessions(ctx, principal.TenantID, principal.UserID, reason)
}
