package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Escopo financeiro de CNPJ do usuÃ¡rio (#259, FIN-UI-01; decisÃ£o 4 de
// docs/design/financeiro-decisoes-2026-12-10.md): independente do escopo de
// permissÃ£o RBAC (ADR 0056) e do vÃ­nculo de login identity.user_company
// (ADR 0048 Â§5, migration 0032) â€” ver comentÃ¡rio da migration 0073 para o
// porquÃª da tabela separada. A aplicaÃ§Ã£o deste escopo em cada consulta do
// Financeiro (RLS/filtro por empresa) Ã© a #261, dependente desta fatia.

const (
	// FinanceScopeGlobal: vÃª todo o tenant e filtra por empresa nas telas do
	// Financeiro. NÃ£o depende de identity.user_finance_company.
	FinanceScopeGlobal = "global"
	// FinanceScopeRestricted: sÃ³ vÃª as empresas explicitamente listadas em
	// identity.user_finance_company. Lista vazia Ã© fail-closed: nenhuma
	// empresa visÃ­vel atÃ© o gestor configurar. UsuÃ¡rio novo nasce "global"
	// (migration 0073); restringir a CNPJs especÃ­ficos Ã© opt-in do gestor.
	FinanceScopeRestricted = "restricted"

	maxFinanceScopeCompanies = 100
)

var (
	// ErrFinanceScopeInvalid: scope fora de {global, restricted}, ou lista de
	// empresas duplicada/acima do limite.
	ErrFinanceScopeInvalid = errors.New("escopo financeiro invÃ¡lido")
	// ErrFinanceScopeEscalation: o administrador tentou conceder escopo
	// financeiro maior que o prÃ³prio â€” mesma regra de subconjunto do ADR 0056
	// Â§2 (rework #146), aplicada aqui Ã  visibilidade de CNPJ em vez de Ã
	// permissÃ£o de mÃ³dulo/aÃ§Ã£o.
	ErrFinanceScopeEscalation = errors.New("administrador nÃ£o pode conceder escopo financeiro maior que o prÃ³prio")
)

// FinanceScope Ã© o escopo financeiro persistido de um usuÃ¡rio.
type FinanceScope struct {
	UserID            uuid.UUID
	Scope             string
	CompanyIDs        []uuid.UUID
	PermissionVersion int
}

// GetUserFinanceScope lÃª o escopo financeiro vigente de um usuÃ¡rio do tenant
// do contexto.
func (r *Repository) GetUserFinanceScope(ctx context.Context, userID uuid.UUID) (FinanceScope, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return FinanceScope{}, err
	}
	result := FinanceScope{UserID: userID}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			SELECT finance_scope, permission_version
			  FROM identity.app_user
			 WHERE tenant_id = $1 AND id = $2`, tenantID, userID).
			Scan(&result.Scope, &result.PermissionVersion); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT company_id
			  FROM identity.user_finance_company
			 WHERE tenant_id = $1 AND user_id = $2
			 ORDER BY company_id`, tenantID, userID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var companyID uuid.UUID
			if err := rows.Scan(&companyID); err != nil {
				return err
			}
			result.CompanyIDs = append(result.CompanyIDs, companyID)
		}
		return rows.Err()
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return FinanceScope{}, ErrAccessUserNotFound
	}
	if err != nil {
		return FinanceScope{}, fmt.Errorf("consultar escopo financeiro: %w", err)
	}
	return result, nil
}

// SetUserFinanceScope persiste o escopo financeiro de um usuÃ¡rio do tenant do
// contexto, aplicando a regra de subconjunto: o administrador autenticado
// (actorUserID) sÃ³ concede global se ele prÃ³prio tem global, e sÃ³ concede
// empresa que ele prÃ³prio alcanÃ§a (ou qualquer empresa do tenant, se global).
// CNPJ fora do tenant falha com ErrCompanyNotAllowed, igual ao login e Ã
// atribuiÃ§Ã£o de grupo (fatia 1 da fila RBAC/Financeiro, 07/12/2026).
//
// idempotencyKey segue o mesmo contrato de CreateAccessGroupIdempotent/
// CreateAccessUserIdempotent (rework #146): o fingerprint do pedido fica em
// identity.group_mutation_idempotency; replay com o MESMO corpo devolve o
// mesmo resultado sem repetir a escrita, replay da MESMA chave com corpo
// DIFERENTE falha com ErrGroupIdempotencyConflict (409) em vez de aplicar o
// novo corpo em silÃªncio (decisÃ£o do LÃ­der, 10/12/2026).
func (r *Repository) SetUserFinanceScope(ctx context.Context, idempotencyKey string, actorUserID, targetUserID uuid.UUID, scope string, companyIDs []uuid.UUID) (FinanceScope, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return FinanceScope{}, err
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" || len([]rune(key)) > 200 {
		return FinanceScope{}, fmt.Errorf("%w: idempotencyKey obrigatÃ³ria", ErrFinanceScopeInvalid)
	}
	if scope != FinanceScopeGlobal && scope != FinanceScopeRestricted {
		return FinanceScope{}, fmt.Errorf("%w: scope deve ser global ou restricted", ErrFinanceScopeInvalid)
	}
	if len(companyIDs) > maxFinanceScopeCompanies {
		return FinanceScope{}, fmt.Errorf("%w: no mÃ¡ximo %d empresas", ErrFinanceScopeInvalid, maxFinanceScopeCompanies)
	}
	normalized, err := normalizeFinanceScopeCompanies(companyIDs)
	if err != nil {
		return FinanceScope{}, err
	}
	if err := r.ensureUserExists(ctx, tenantID, targetUserID); err != nil {
		return FinanceScope{}, err
	}
	for _, companyID := range normalized {
		if err := r.ensureCompanyInTenant(ctx, tenantID, companyID); err != nil {
			return FinanceScope{}, err
		}
	}

	actor, err := r.GetUserFinanceScope(ctx, actorUserID)
	if err != nil {
		return FinanceScope{}, err
	}
	target, err := r.GetUserFinanceScope(ctx, targetUserID)
	if err != nil {
		return FinanceScope{}, err
	}
	if err := ensureFinanceScopeNoEscalation(actor, target, scope, normalized); err != nil {
		return FinanceScope{}, err
	}

	const operation = "set_user_finance_scope"
	fingerprintCompanyIDs := make([]string, len(normalized))
	for i, id := range normalized {
		fingerprintCompanyIDs[i] = id.String()
	}
	hash := mutationRequestHash(operation, struct {
		TargetUserID string   `json:"targetUserId"`
		Scope        string   `json:"scope"`
		CompanyIDs   []string `json:"companyIds"`
	}{targetUserID.String(), scope, fingerprintCompanyIDs})

	var result FinanceScope
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO identity.group_mutation_idempotency (tenant_id, idempotency_key, operation, request_hash)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`,
			tenantID, key, operation, hash); err != nil {
			return fmt.Errorf("reservar idempotÃªncia de escopo financeiro: %w", err)
		}

		var storedOperation, storedHash string
		var cachedResult []byte
		if err := tx.QueryRow(ctx, `
			SELECT operation, request_hash, result
			  FROM identity.group_mutation_idempotency
			 WHERE tenant_id = $1 AND idempotency_key = $2
			 FOR UPDATE`, tenantID, key).Scan(&storedOperation, &storedHash, &cachedResult); err != nil {
			return fmt.Errorf("ler idempotÃªncia de escopo financeiro: %w", err)
		}
		if storedOperation != operation || storedHash != hash {
			return ErrGroupIdempotencyConflict
		}
		if cachedResult != nil {
			return json.Unmarshal(cachedResult, &result)
		}

		if err := tx.QueryRow(ctx, `
			SELECT out_user_id, out_finance_scope, out_permission_version
			  FROM identity.set_user_finance_scope($1, $2, $3, $4)`,
			tenantID, targetUserID, scope, normalized).
			Scan(&result.UserID, &result.Scope, &result.PermissionVersion); err != nil {
			return fmt.Errorf("definir escopo financeiro: %w", err)
		}
		result.CompanyIDs = normalized
		if scope == FinanceScopeGlobal {
			result.CompanyIDs = nil
		}

		encoded, err := json.Marshal(result)
		if err != nil {
			return fmt.Errorf("serializar replay de escopo financeiro: %w", err)
		}
		command, err := tx.Exec(ctx, `
			UPDATE identity.group_mutation_idempotency
			   SET result = $3
			 WHERE tenant_id = $1 AND idempotency_key = $2`, tenantID, key, encoded)
		if err != nil || command.RowsAffected() != 1 {
			if err == nil {
				err = errors.New("registro de idempotÃªncia de escopo financeiro ausente")
			}
			return fmt.Errorf("gravar replay de escopo financeiro: %w", err)
		}
		return nil
	})
	if err != nil {
		return FinanceScope{}, err
	}
	return result, nil
}

// ensureFinanceScopeNoEscalation Ã© a regra de subconjunto (ADR 0056 Â§2,
// aplicada ao escopo financeiro): quem nÃ£o Ã© global sÃ³ pode conceder
// "restricted" com empresas que ele prÃ³prio alcanÃ§a; sÃ³ quem Ã© global pode
// conceder "global" a outro usuÃ¡rio. TambÃ©m cobre o caso P2 do parecer sobre
// fcb2a0b: um administrador restrito nÃ£o pode reduzir, remover nem
// substituir o escopo de um alvo que jÃ¡ Ã© mais amplo que o seu prÃ³prio â€”
// essa verificaÃ§Ã£o roda ANTES de considerar o scope/companyIDs pedidos,
// porque o prÃ³prio alcance a mudar jÃ¡ Ã© privilÃ©gio demais.
func ensureFinanceScopeNoEscalation(actor, target FinanceScope, targetScope string, targetCompanyIDs []uuid.UUID) error {
	if actor.Scope == FinanceScopeGlobal {
		return nil
	}
	allowed := make(map[uuid.UUID]struct{}, len(actor.CompanyIDs))
	for _, id := range actor.CompanyIDs {
		allowed[id] = struct{}{}
	}
	isSubsetOfActor := func(ids []uuid.UUID) bool {
		for _, id := range ids {
			if _, ok := allowed[id]; !ok {
				return false
			}
		}
		return true
	}
	if target.Scope == FinanceScopeGlobal || !isSubsetOfActor(target.CompanyIDs) {
		return fmt.Errorf("%w: alvo jÃ¡ tem escopo financeiro maior que o administrador", ErrFinanceScopeEscalation)
	}
	if targetScope == FinanceScopeGlobal {
		return fmt.Errorf("%w: administrador sem escopo global nÃ£o concede escopo global", ErrFinanceScopeEscalation)
	}
	if !isSubsetOfActor(targetCompanyIDs) {
		return fmt.Errorf("%w: empresa fora do alcance do administrador", ErrFinanceScopeEscalation)
	}
	return nil
}

// ListSelectableFinanceCompanies devolve as empresas que o gestor autenticado
// (actorUserID) pode atribuir a OUTRO usuÃ¡rio via SetUserFinanceScope/
// CreateAccessUserIdempotent: todas as empresas do tenant se o gestor Ã©
// global, ou sÃ³ a lista explÃ­cita do prÃ³prio gestor se restricted (#259,
// item 5 â€” a tela deixa de descobrir o limite tentando e recebendo 403
// FINANCE_SCOPE_ESCALATION).
func (r *Repository) ListSelectableFinanceCompanies(ctx context.Context, actorUserID uuid.UUID) ([]Company, error) {
	actor, err := r.GetUserFinanceScope(ctx, actorUserID)
	if err != nil {
		return nil, err
	}
	var allowedIDs []uuid.UUID
	if actor.Scope == FinanceScopeGlobal {
		allowedIDs, err = r.ListTenantCompanyIDs(ctx)
		if err != nil {
			return nil, err
		}
	} else {
		allowedIDs = actor.CompanyIDs
	}
	if len(allowedIDs) == 0 {
		return []Company{}, nil
	}
	return r.listCompaniesByID(ctx, allowedIDs)
}

func normalizeFinanceScopeCompanies(companyIDs []uuid.UUID) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]struct{}, len(companyIDs))
	normalized := make([]uuid.UUID, 0, len(companyIDs))
	for _, id := range companyIDs {
		if id == uuid.Nil {
			return nil, fmt.Errorf("%w: companyId vazio na lista", ErrFinanceScopeInvalid)
		}
		if _, dup := seen[id]; dup {
			return nil, fmt.Errorf("%w: empresa duplicada na lista", ErrFinanceScopeInvalid)
		}
		seen[id] = struct{}{}
		normalized = append(normalized, id)
	}
	sort.Slice(normalized, func(i, j int) bool { return normalized[i].String() < normalized[j].String() })
	return normalized, nil
}

// ResolveFinanceCompanyScope implementa auth.FinanceScopeResolver (#261,
// FIN-UI-02): lê o escopo persistido do ator no tenant do contexto, uma vez
// por requisição, sem cache. O Financeiro consome este contrato público e não
// lê tabelas de identity diretamente.
func (r *Repository) ResolveFinanceCompanyScope(ctx context.Context, tenantID, userID uuid.UUID) (platformauth.FinanceCompanyScope, error) {
	if tenantID == uuid.Nil || userID == uuid.Nil {
		return platformauth.FinanceCompanyScope{}, fmt.Errorf("%w: tenant/usuário obrigatórios", ErrFinanceScopeInvalid)
	}
	ctxTenant := db.WithTenant(ctx, tenantID)
	scope, err := r.GetUserFinanceScope(ctxTenant, userID)
	if err != nil {
		return platformauth.FinanceCompanyScope{}, fmt.Errorf("resolver escopo financeiro: %w", err)
	}
	if scope.Scope == FinanceScopeGlobal {
		return platformauth.FinanceCompanyScope{Global: true}, nil
	}
	return platformauth.FinanceCompanyScope{CompanyIDs: scope.CompanyIDs}, nil
}
