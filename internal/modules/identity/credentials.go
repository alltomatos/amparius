package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	// loginLockoutThreshold e loginLockoutWindow implementam o bloqueio de
	// 5 tentativas/15 min decidido no ADR 0048 §6. O contador autoritativo é
	// failed_attempts/locked_until em identity.app_user: nunca falha aberto.
	loginLockoutThreshold = 5
	loginLockoutWindow    = 15 * time.Minute
)

var (
	// ErrCredentialTokenNotFound cobre token inexistente ou com finalidade
	// divergente (bootstrap vs. recovery): a resposta HTTP não distingue os
	// dois casos de um token já expirado, pois tokens são imprevisíveis.
	ErrCredentialTokenNotFound = errors.New("token de credencial não encontrado")
	ErrCredentialTokenExpired  = errors.New("token de credencial expirado")
	ErrCredentialTokenConsumed = errors.New("token de credencial já utilizado")
	ErrInviteRoleUnknown       = errors.New("papel de convite desconhecido")
)

// LoginCandidate é uma linha de identity.resolve_login_candidates (ADR 0048
// §5): nunca inclui email ou name.
type LoginCandidate struct {
	TenantID       uuid.UUID
	UserID         uuid.UUID
	PasswordHash   string
	PasswordAlgo   string
	Status         string
	FailedAttempts int
	LockedUntil    *time.Time
}

// Locked informa se o candidato está bloqueado neste instante.
func (c LoginCandidate) Locked() bool {
	return c.LockedUntil != nil && c.LockedUntil.After(time.Now().UTC())
}

// ResolveLoginCandidates chama a função SECURITY DEFINER que resolve o(s)
// tenant(s) do e-mail informado, sem exigir BYPASSRLS para amparius_app.
func (r *Repository) ResolveLoginCandidates(ctx context.Context, email string) ([]LoginCandidate, error) {
	var candidates []LoginCandidate
	err := r.database.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT tenant_id, user_id, password_hash, password_algo, status,
			       failed_attempts, locked_until
			  FROM identity.resolve_login_candidates($1)`, email)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var candidate LoginCandidate
			var passwordHash, passwordAlgo *string
			if err := rows.Scan(&candidate.TenantID, &candidate.UserID, &passwordHash,
				&passwordAlgo, &candidate.Status, &candidate.FailedAttempts, &candidate.LockedUntil); err != nil {
				return err
			}
			if passwordHash != nil {
				candidate.PasswordHash = *passwordHash
			}
			if passwordAlgo != nil {
				candidate.PasswordAlgo = *passwordAlgo
			}
			candidates = append(candidates, candidate)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("resolver candidatos de login: %w", err)
	}
	return candidates, nil
}

// RecordLoginFailure incrementa failed_attempts e aplica o bloqueio de 15
// minutos ao cruzar o limiar. ctx precisa carregar o tenant do candidato
// (db.WithTenant) antes da chamada.
func (r *Repository) RecordLoginFailure(ctx context.Context, userID uuid.UUID) error {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return err
	}
	return r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE identity.app_user
			   SET failed_attempts = failed_attempts + 1,
			       locked_until = CASE
			           WHEN failed_attempts + 1 >= $3
			               THEN now() + make_interval(mins => $4)
			           ELSE locked_until
			       END
			 WHERE tenant_id = $1 AND id = $2`,
			tenantID, userID, loginLockoutThreshold, int(loginLockoutWindow.Minutes()))
		return err
	})
}

// PasswordRehash carrega um novo hash a persistir no login bem-sucedido
// quando VerifyPassword sinaliza needsRehash (parâmetros argon2id atualizados).
type PasswordRehash struct {
	Hash string
	Algo string
}

// RecordLoginSuccess zera o contador de bloqueio e fixa auth_subject =
// id::text (o subject usado pelo emissor de tenant é o próprio UUID do
// usuário). rehash é opcional.
func (r *Repository) RecordLoginSuccess(ctx context.Context, userID uuid.UUID, rehash *PasswordRehash) error {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return err
	}
	return r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if rehash != nil {
			_, err := tx.Exec(ctx, `
				UPDATE identity.app_user
				   SET failed_attempts = 0, locked_until = NULL, auth_subject = id::text,
				       password_hash = $3, password_algo = $4, password_updated_at = now()
				 WHERE tenant_id = $1 AND id = $2`,
				tenantID, userID, rehash.Hash, rehash.Algo)
			return err
		}
		_, err := tx.Exec(ctx, `
			UPDATE identity.app_user
			   SET failed_attempts = 0, locked_until = NULL, auth_subject = id::text
			 WHERE tenant_id = $1 AND id = $2`,
			tenantID, userID)
		return err
	})
}

// PasswordHashForUser lê o hash atual do usuário já autenticado, usado por
// POST /v1/auth/revoke para exigir reautenticação por senha. ctx precisa
// carregar o tenant já resolvido pelo middleware de autenticação.
func (r *Repository) PasswordHashForUser(ctx context.Context, userID uuid.UUID) (hash, algo string, err error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return "", "", err
	}
	var h, a *string
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT password_hash, password_algo FROM identity.app_user
			 WHERE tenant_id = $1 AND id = $2`, tenantID, userID).Scan(&h, &a)
	})
	if err != nil {
		return "", "", fmt.Errorf("ler hash de senha: %w", err)
	}
	if h != nil {
		hash = *h
	}
	if a != nil {
		algo = *a
	}
	return hash, algo, nil
}

// IssueCredentialToken cria um token de bootstrap/recuperação de uso único.
// O valor cru só existe nesta chamada: o banco guarda apenas o hash.
func (r *Repository) IssueCredentialToken(ctx context.Context, userID uuid.UUID, purpose string, ttl time.Duration) (raw string, expiresAt time.Time, err error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	raw, hash, err := generateOpaqueToken()
	if err != nil {
		return "", time.Time{}, err
	}
	expiresAt = time.Now().UTC().Add(ttl)
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO identity.credential_token (tenant_id, user_id, token_hash, purpose, expires_at)
			VALUES ($1, $2, $3, $4, $5)`,
			tenantID, userID, hash, purpose, expiresAt)
		return err
	})
	if err != nil {
		return "", time.Time{}, fmt.Errorf("emitir token de credencial: %w", err)
	}
	return raw, expiresAt, nil
}

// CompleteCredential consome o token (bootstrap ou recovery) e ativa a nova
// senha em uma única transação no banco (identity.complete_credential),
// eliminando a corrida entre resolver e consumir o mesmo token.
func (r *Repository) CompleteCredential(ctx context.Context, rawToken, purpose, passwordHash, passwordAlgo string) (tenantID, userID uuid.UUID, err error) {
	tokenHash := hashOpaqueToken(rawToken)
	err = r.database.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT tenant_id, user_id FROM identity.complete_credential($1, $2, $3, $4)`,
			tokenHash, purpose, passwordHash, passwordAlgo).Scan(&tenantID, &userID)
	})
	if err != nil {
		return uuid.Nil, uuid.Nil, classifyCredentialTokenError(err)
	}
	return tenantID, userID, nil
}

// CredentialTokenInfo descreve o estado de um token de bootstrap/recovery sem
// consumi-lo. Usado para resolver a seleção de empresa (AUTH-01D.0,
// company_selection_required) antes de gravar a senha — fatia 2 da fila
// RBAC/Acessos (decisão do Ronaldo, 07/12/2026): o convite multi-empresa
// precisa da lista de empresas para montar a resposta de seleção, mas sem
// consumir o token enquanto o cliente não escolher.
type CredentialTokenInfo struct {
	TenantID   uuid.UUID
	UserID     uuid.UUID
	Purpose    string
	ExpiresAt  time.Time
	ConsumedAt *time.Time
}

// PeekCredentialToken lê o token pelo hash (identity.resolve_credential_token,
// SECURITY DEFINER) sem marcá-lo como consumido. ErrCredentialTokenNotFound
// quando o hash não existe; expiração/consumo já registrados são decididos
// pelo chamador a partir de ExpiresAt/ConsumedAt, para poder resolver a
// empresa antes de decidir se o token ainda é válido.
func (r *Repository) PeekCredentialToken(ctx context.Context, rawToken string) (CredentialTokenInfo, error) {
	tokenHash := hashOpaqueToken(rawToken)
	var info CredentialTokenInfo
	err := r.database.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT tenant_id, user_id, purpose, expires_at, consumed_at
			  FROM identity.resolve_credential_token($1)`, tokenHash).
			Scan(&info.TenantID, &info.UserID, &info.Purpose, &info.ExpiresAt, &info.ConsumedAt)
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CredentialTokenInfo{}, ErrCredentialTokenNotFound
		}
		return CredentialTokenInfo{}, fmt.Errorf("resolver token de credencial: %w", err)
	}
	return info, nil
}

func classifyCredentialTokenError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch {
		case strings.Contains(pgErr.Message, "nao encontrado"):
			return fmt.Errorf("%w: %s", ErrCredentialTokenNotFound, pgErr.Message)
		case strings.Contains(pgErr.Message, "finalidade divergente"):
			return fmt.Errorf("%w: %s", ErrCredentialTokenNotFound, pgErr.Message)
		case strings.Contains(pgErr.Message, "ja consumido"):
			return fmt.Errorf("%w: %s", ErrCredentialTokenConsumed, pgErr.Message)
		case strings.Contains(pgErr.Message, "expirado"):
			return fmt.Errorf("%w: %s", ErrCredentialTokenExpired, pgErr.Message)
		}
	}
	return fmt.Errorf("concluir credencial: %w", err)
}

// OwnerStatus lê o status atual (pending_auth/active) do usuário informado.
// Usado por utilitários de seed para decidir se um token ainda precisa ser
// emitido. ctx precisa carregar o tenant (db.WithTenant).
func (r *Repository) OwnerStatus(ctx context.Context, userID uuid.UUID) (string, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return "", err
	}
	var status string
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT status FROM identity.app_user
			 WHERE tenant_id = $1 AND id = $2`, tenantID, userID).Scan(&status)
	})
	if err != nil {
		return "", fmt.Errorf("ler status do usuário: %w", err)
	}
	return status, nil
}

// HasUsableCredentialToken informa se existe, para o usuário e finalidade
// informados, um token ainda não consumido e ainda não expirado. Usado para
// evitar emitir tokens redundantes em reexecuções idempotentes de seed. ctx
// precisa carregar o tenant (db.WithTenant).
func (r *Repository) HasUsableCredentialToken(ctx context.Context, userID uuid.UUID, purpose string) (bool, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return false, err
	}
	var exists bool
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM identity.credential_token
				 WHERE tenant_id = $1 AND user_id = $2 AND purpose = $3
				   AND consumed_at IS NULL AND expires_at > now()
			)`, tenantID, userID, purpose).Scan(&exists)
	})
	if err != nil {
		return false, fmt.Errorf("verificar token de credencial utilizável: %w", err)
	}
	return exists, nil
}

// CreateInvite cria o usuário convidado (pending_auth) com papéis e empresas
// vinculados via identity.create_invite (SECURITY DEFINER), já que
// identity.user_role/identity.user_company só concedem SELECT a
// amparius_app. ctx precisa carregar o tenant do convidante.
func (r *Repository) CreateInvite(ctx context.Context, email, name string, roleCodes []string, companyIDs []uuid.UUID) (uuid.UUID, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	var userID uuid.UUID
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT user_id FROM identity.create_invite($1, $2, $3, $4, $5)`,
			tenantID, email, name, roleCodes, companyIDs).Scan(&userID); err != nil {
			return err
		}
		// A autorização lê identity.user_group, não identity.user_role: sem
		// este vínculo o convidado criaria senha e não conseguiria logar
		// ("sem permissão de acesso"). Mesma transação do convite para não
		// deixar usuário inutilizável em caso de falha (ADR 0056 §4,
		// migration 0050).
		_, err := tx.Exec(ctx, `SELECT identity.link_user_groups_from_roles($1, $2)`, tenantID, userID)
		return err
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && strings.Contains(pgErr.Message, "papel desconhecido") {
			return uuid.Nil, fmt.Errorf("%w: %s", ErrInviteRoleUnknown, pgErr.Message)
		}
		return uuid.Nil, fmt.Errorf("criar convite: %w", err)
	}
	return userID, nil
}
