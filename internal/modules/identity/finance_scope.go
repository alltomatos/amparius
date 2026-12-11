package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Escopo financeiro de CNPJ do usuário (#259, FIN-UI-01; decisão 4 de
// docs/design/financeiro-decisoes-2026-12-10.md): independente do escopo de
// permissão RBAC (ADR 0056) e do vínculo de login identity.user_company
// (ADR 0048 §5, migration 0032) — ver comentário da migration 0073 para o
// porquê da tabela separada. A aplicação deste escopo em cada consulta do
// Financeiro (RLS/filtro por empresa) é a #261, dependente desta fatia.

const (
	// FinanceScopeGlobal: vê todo o tenant e filtra por empresa nas telas do
	// Financeiro. Não depende de identity.user_finance_company.
	FinanceScopeGlobal = "global"
	// FinanceScopeRestricted: só vê as empresas explicitamente listadas em
	// identity.user_finance_company. Lista vazia é fail-closed: nenhuma
	// empresa visível até o gestor configurar. Usuário novo nasce "global"
	// (migration 0073); restringir a CNPJs específicos é opt-in do gestor.
	FinanceScopeRestricted = "restricted"

	maxFinanceScopeCompanies = 100
)

var (
	// ErrFinanceScopeInvalid: scope fora de {global, restricted}, ou lista de
	// empresas duplicada/acima do limite.
	ErrFinanceScopeInvalid = errors.New("escopo financeiro inválido")
	// ErrFinanceScopeEscalation: o administrador tentou conceder escopo
	// financeiro maior que o próprio — mesma regra de subconjunto do ADR 0056
	// §2 (rework #146), aplicada aqui à visibilidade de CNPJ em vez de à
	// permissão de módulo/ação.
	ErrFinanceScopeEscalation = errors.New("administrador não pode conceder escopo financeiro maior que o próprio")
)

// FinanceScope é o escopo financeiro persistido de um usuário.
type FinanceScope struct {
	UserID            uuid.UUID
	Scope             string
	CompanyIDs        []uuid.UUID
	PermissionVersion int
}

// GetUserFinanceScope lê o escopo financeiro vigente de um usuário do tenant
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

// SetUserFinanceScope persiste o escopo financeiro de um usuário do tenant do
// contexto, aplicando a regra de subconjunto: o administrador autenticado
// (actorUserID) só concede global se ele próprio tem global, e só concede
// empresa que ele próprio alcança (ou qualquer empresa do tenant, se global).
// CNPJ fora do tenant falha com ErrCompanyNotAllowed, igual ao login e à
// atribuição de grupo (fatia 1 da fila RBAC/Financeiro, 07/12/2026).
//
// idempotencyKey segue o mesmo contrato de CreateAccessGroupIdempotent/
// CreateAccessUserIdempotent (rework #146): o fingerprint do pedido fica em
// identity.group_mutation_idempotency; replay com o MESMO corpo devolve o
// mesmo resultado sem repetir a escrita, replay da MESMA chave com corpo
// DIFERENTE falha com ErrGroupIdempotencyConflict (409) em vez de aplicar o
// novo corpo em silêncio (decisão do Líder, 10/12/2026).
func (r *Repository) SetUserFinanceScope(ctx context.Context, idempotencyKey string, actorUserID, targetUserID uuid.UUID, scope string, companyIDs []uuid.UUID) (FinanceScope, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return FinanceScope{}, err
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" || len([]rune(key)) > 200 {
		return FinanceScope{}, fmt.Errorf("%w: idempotencyKey obrigatória", ErrFinanceScopeInvalid)
	}
	if scope != FinanceScopeGlobal && scope != FinanceScopeRestricted {
		return FinanceScope{}, fmt.Errorf("%w: scope deve ser global ou restricted", ErrFinanceScopeInvalid)
	}
	if len(companyIDs) > maxFinanceScopeCompanies {
		return FinanceScope{}, fmt.Errorf("%w: no máximo %d empresas", ErrFinanceScopeInvalid, maxFinanceScopeCompanies)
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
			return fmt.Errorf("reservar idempotência de escopo financeiro: %w", err)
		}

		var storedOperation, storedHash string
		var cachedResult []byte
		if err := tx.QueryRow(ctx, `
			SELECT operation, request_hash, result
			  FROM identity.group_mutation_idempotency
			 WHERE tenant_id = $1 AND idempotency_key = $2
			 FOR UPDATE`, tenantID, key).Scan(&storedOperation, &storedHash, &cachedResult); err != nil {
			return fmt.Errorf("ler idempotência de escopo financeiro: %w", err)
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
				err = errors.New("registro de idempotência de escopo financeiro ausente")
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

// ensureFinanceScopeNoEscalation é a regra de subconjunto (ADR 0056 §2,
// aplicada ao escopo financeiro): quem não é global só pode conceder
// "restricted" com empresas que ele próprio alcança; só quem é global pode
// conceder "global" a outro usuário. Também cobre o caso P2 do parecer sobre
// fcb2a0b: um administrador restrito não pode reduzir, remover nem
// substituir o escopo de um alvo que já é mais amplo que o seu próprio —
// essa verificação roda ANTES de considerar o scope/companyIDs pedidos,
// porque o próprio alcance a mudar já é privilégio demais.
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
		return fmt.Errorf("%w: alvo já tem escopo financeiro maior que o administrador", ErrFinanceScopeEscalation)
	}
	if targetScope == FinanceScopeGlobal {
		return fmt.Errorf("%w: administrador sem escopo global não concede escopo global", ErrFinanceScopeEscalation)
	}
	if !isSubsetOfActor(targetCompanyIDs) {
		return fmt.Errorf("%w: empresa fora do alcance do administrador", ErrFinanceScopeEscalation)
	}
	return nil
}

// ListSelectableFinanceCompanies devolve as empresas que o gestor autenticado
// (actorUserID) pode atribuir a OUTRO usuário via SetUserFinanceScope/
// CreateAccessUserIdempotent: todas as empresas do tenant se o gestor é
// global, ou só a lista explícita do próprio gestor se restricted (#259,
// item 5 — a tela deixa de descobrir o limite tentando e recebendo 403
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
