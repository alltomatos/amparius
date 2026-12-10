package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/alltomatos/amparius/internal/modules/party"
	platformauth "github.com/alltomatos/amparius/internal/platform/auth"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	// ErrCompanyAlreadyRegistered indica que o tenant já tem ao menos uma
	// empresa (matriz) e não aceita outra pela rota de primeiro cadastro.
	ErrCompanyAlreadyRegistered = errors.New("identity: tenant já tem empresa cadastrada")
	// ErrCompanyNotRegistered indica que o tenant ainda não tem matriz — bloqueio
	// de módulos operacionais (FIN-UI-00, issue #260).
	ErrCompanyNotRegistered = errors.New("identity: tenant sem empresa cadastrada")
	// ErrInvalidCompanyRequest indica campo obrigatório ausente ou CNPJ inválido.
	ErrInvalidCompanyRequest = errors.New("identity: cadastro de empresa inválido")
	// ErrEstablishmentCompanyNotFound indica companyId inexistente no tenant.
	ErrEstablishmentCompanyNotFound = errors.New("identity: empresa não encontrada no tenant")
)

// RegisterCompanyInput é o cadastro da matriz (issue #260, regra 1 do
// Ronaldo 10/12/2026): a primeira empresa cadastrada no tenant. O documento é
// validado com dígito verificador (party.NormalizeCNPJ) antes de qualquer
// escrita; nenhuma emissão fiscal real ocorre nesta fatia.
type RegisterCompanyInput struct {
	Document              string
	Name                  string
	Kind                  string
	EstablishmentDocument string
	EstablishmentName     string
	Street                string
	Number                string
	City                  string
	State                 string
	Zip                   string
}

// RegisterCompanyResult identifica a empresa e o estabelecimento matriz
// criados.
type RegisterCompanyResult struct {
	CompanyID       uuid.UUID
	EstablishmentID uuid.UUID
}

// TenantHasCompany responde se o tenant do contexto já tem ao menos uma
// empresa não excluída — é a checagem usada pelo bloqueio server-side dos
// módulos operacionais (issue #260: "até existir matriz, bloquear Financeiro
// e os demais módulos, inclusive na API").
func (r *Repository) TenantHasCompany(ctx context.Context) (bool, error) {
	var exists bool
	err := r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM identity.company
				 WHERE tenant_id = current_setting('app.tenant_id')::uuid
				   AND deleted_at IS NULL
			)`).Scan(&exists)
	})
	if err != nil {
		return false, fmt.Errorf("verificar empresa do tenant: %w", err)
	}
	return exists, nil
}

// RegisterCompany cadastra a matriz do tenant. Falha com
// ErrCompanyAlreadyRegistered se o tenant já tiver qualquer empresa — a
// concorrência entre duas requisições de cadastro da primeira empresa é
// serializada por pg_advisory_xact_lock na chave do tenant (issue #260: "sem
// duplicar a matriz" sob concorrência).
func (r *Repository) RegisterCompany(ctx context.Context, idempotencyKey string, in RegisterCompanyInput) (RegisterCompanyResult, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return RegisterCompanyResult{}, err
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" || len([]rune(key)) > 200 {
		return RegisterCompanyResult{}, fmt.Errorf("%w: idempotency key ausente ou excede 200 caracteres", ErrInvalidCompanyRequest)
	}
	companyDoc, err := party.NormalizeCNPJ(in.Document)
	if err != nil {
		return RegisterCompanyResult{}, fmt.Errorf("%w: documento da empresa: %v", ErrInvalidCompanyRequest, err)
	}
	establishmentDoc := companyDoc
	if strings.TrimSpace(in.EstablishmentDocument) != "" {
		establishmentDoc, err = party.NormalizeCNPJ(in.EstablishmentDocument)
		if err != nil {
			return RegisterCompanyResult{}, fmt.Errorf("%w: documento do estabelecimento matriz: %v", ErrInvalidCompanyRequest, err)
		}
	}
	name := strings.TrimSpace(in.Name)
	kind := strings.TrimSpace(in.Kind)
	establishmentName := strings.TrimSpace(in.EstablishmentName)
	if establishmentName == "" {
		establishmentName = name
	}
	if name == "" || kind == "" || establishmentName == "" {
		return RegisterCompanyResult{}, fmt.Errorf("%w: name, kind e establishmentName são obrigatórios", ErrInvalidCompanyRequest)
	}

	const operation = "register_company"
	hash := mutationRequestHash(operation, struct {
		CompanyDoc          string
		EstablishmentDoc    string
		Name, Kind, EstName string
	}{companyDoc, establishmentDoc, name, kind, establishmentName})

	var result RegisterCompanyResult
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		// Serializa concorrência entre duas tentativas de cadastrar a primeira
		// empresa do mesmo tenant: a trava libera no commit/rollback da
		// transação (issue #260: "sem duplicar a matriz" sob concorrência).
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, tenantID.String()); err != nil {
			return fmt.Errorf("travar cadastro de empresa do tenant: %w", err)
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO identity.group_mutation_idempotency (tenant_id, idempotency_key, operation, request_hash)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`,
			tenantID, key, operation, hash); err != nil {
			return fmt.Errorf("reservar idempotência de cadastro de empresa: %w", err)
		}
		var storedOperation, storedHash string
		var cachedResult []byte
		if err := tx.QueryRow(ctx, `
			SELECT operation, request_hash, result
			  FROM identity.group_mutation_idempotency
			 WHERE tenant_id = $1 AND idempotency_key = $2
			 FOR UPDATE`, tenantID, key).Scan(&storedOperation, &storedHash, &cachedResult); err != nil {
			return fmt.Errorf("ler idempotência de cadastro de empresa: %w", err)
		}
		if storedOperation != operation || storedHash != hash {
			return ErrGroupIdempotencyConflict
		}
		if cachedResult != nil {
			return json.Unmarshal(cachedResult, &result)
		}

		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM identity.company
				 WHERE tenant_id = $1 AND deleted_at IS NULL
			)`, tenantID).Scan(&exists); err != nil {
			return fmt.Errorf("verificar empresa existente: %w", err)
		}
		if exists {
			return ErrCompanyAlreadyRegistered
		}

		if err := tx.QueryRow(ctx, `
			INSERT INTO identity.company (tenant_id, document, name, kind, status)
			VALUES ($1, $2, $3, $4, 'active')
			RETURNING id`, tenantID, companyDoc, name, kind).Scan(&result.CompanyID); err != nil {
			return fmt.Errorf("cadastrar empresa: %w", err)
		}

		if err := tx.QueryRow(ctx, `
			INSERT INTO identity.establishment
				(tenant_id, company_id, document, name, street, number, city, state, zip, is_headquarters, status)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, true, 'active')
			RETURNING id`,
			tenantID, result.CompanyID, establishmentDoc, establishmentName,
			strings.TrimSpace(in.Street), strings.TrimSpace(in.Number),
			strings.TrimSpace(in.City), strings.TrimSpace(in.State), strings.TrimSpace(in.Zip),
		).Scan(&result.EstablishmentID); err != nil {
			return fmt.Errorf("cadastrar estabelecimento matriz: %w", err)
		}

		encoded, err := json.Marshal(result)
		if err != nil {
			return fmt.Errorf("serializar replay de cadastro de empresa: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE identity.group_mutation_idempotency
			   SET result = $3
			 WHERE tenant_id = $1 AND idempotency_key = $2`, tenantID, key, encoded); err != nil {
			return fmt.Errorf("gravar replay de cadastro de empresa: %w", err)
		}
		return nil
	})
	if err != nil {
		return RegisterCompanyResult{}, err
	}
	return result, nil
}

// RegisterBranchInput é o cadastro de uma filial (estabelecimento adicional)
// de uma empresa já existente no tenant (issue #260, regra 2).
type RegisterBranchInput struct {
	CompanyID uuid.UUID
	Document  string
	Name      string
	Street    string
	Number    string
	City      string
	State     string
	Zip       string
}

// RegisterBranch cadastra uma filial (estabelecimento, is_headquarters=false)
// sob uma empresa (matriz) já cadastrada no tenant. Falha com
// ErrEstablishmentCompanyNotFound se o companyId não existir no tenant.
func (r *Repository) RegisterBranch(ctx context.Context, idempotencyKey string, in RegisterBranchInput) (uuid.UUID, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	key := strings.TrimSpace(idempotencyKey)
	if key == "" || len([]rune(key)) > 200 {
		return uuid.Nil, fmt.Errorf("%w: idempotency key ausente ou excede 200 caracteres", ErrInvalidCompanyRequest)
	}
	if in.CompanyID == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: companyId é obrigatório", ErrInvalidCompanyRequest)
	}
	doc, err := party.NormalizeCNPJ(in.Document)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: documento da filial: %v", ErrInvalidCompanyRequest, err)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return uuid.Nil, fmt.Errorf("%w: name é obrigatório", ErrInvalidCompanyRequest)
	}

	const operation = "register_branch"
	hash := mutationRequestHash(operation, struct {
		CompanyID uuid.UUID
		Doc, Name string
	}{in.CompanyID, doc, name})

	var establishmentID uuid.UUID
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `
			INSERT INTO identity.group_mutation_idempotency (tenant_id, idempotency_key, operation, request_hash)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`,
			tenantID, key, operation, hash); err != nil {
			return fmt.Errorf("reservar idempotência de cadastro de filial: %w", err)
		}
		var storedOperation, storedHash string
		var cachedResult []byte
		if err := tx.QueryRow(ctx, `
			SELECT operation, request_hash, result
			  FROM identity.group_mutation_idempotency
			 WHERE tenant_id = $1 AND idempotency_key = $2
			 FOR UPDATE`, tenantID, key).Scan(&storedOperation, &storedHash, &cachedResult); err != nil {
			return fmt.Errorf("ler idempotência de cadastro de filial: %w", err)
		}
		if storedOperation != operation || storedHash != hash {
			return ErrGroupIdempotencyConflict
		}
		if cachedResult != nil {
			return json.Unmarshal(cachedResult, &establishmentID)
		}

		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM identity.company
				 WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL
			)`, tenantID, in.CompanyID).Scan(&exists); err != nil {
			return fmt.Errorf("verificar empresa da filial: %w", err)
		}
		if !exists {
			return ErrEstablishmentCompanyNotFound
		}

		if err := tx.QueryRow(ctx, `
			INSERT INTO identity.establishment
				(tenant_id, company_id, document, name, street, number, city, state, zip, is_headquarters, status)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, false, 'active')
			RETURNING id`,
			tenantID, in.CompanyID, doc, name,
			strings.TrimSpace(in.Street), strings.TrimSpace(in.Number),
			strings.TrimSpace(in.City), strings.TrimSpace(in.State), strings.TrimSpace(in.Zip),
		).Scan(&establishmentID); err != nil {
			return fmt.Errorf("cadastrar filial: %w", err)
		}

		encoded, err := json.Marshal(establishmentID)
		if err != nil {
			return fmt.Errorf("serializar replay de cadastro de filial: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE identity.group_mutation_idempotency
			   SET result = $3
			 WHERE tenant_id = $1 AND idempotency_key = $2`, tenantID, key, encoded); err != nil {
			return fmt.Errorf("gravar replay de cadastro de filial: %w", err)
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return establishmentID, nil
}

// RequireTenantCompany envolve um http.Handler de módulo operacional (ex.:
// Financeiro) e nega o acesso quando o tenant ainda não tem empresa
// cadastrada (issue #260, regra 1: "bloquear todos os módulos operacionais,
// inclusive Financeiro, até existir a matriz — também na API"). A mensagem
// distingue quem tem permissão para configurar (identity:write) de quem não
// tem, igual ao comportamento pedido para a tela.
func RequireTenantCompany(repo *Repository, gate platformauth.Gate, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hasCompany, err := repo.TenantHasCompany(r.Context())
		if err != nil {
			writeCompanyGateError(w, http.StatusServiceUnavailable, "TENANT_COMPANY_CHECK_FAILED",
				"falha ao verificar o cadastro de empresa do tenant")
			return
		}
		if hasCompany {
			next.ServeHTTP(w, r)
			return
		}

		canConfigure := false
		if principal, err := platformauth.PrincipalFromContext(r.Context()); err == nil {
			canConfigure = gate.Allows(principal, platformauth.PermissionIdentityWrite)
		}
		if canConfigure {
			writeCompanyGateError(w, http.StatusConflict, "TENANT_COMPANY_NOT_REGISTERED",
				"A empresa ainda não foi cadastrada; cadastre em Configurações > Empresa antes de usar este módulo.")
			return
		}
		writeCompanyGateError(w, http.StatusConflict, "TENANT_COMPANY_NOT_REGISTERED",
			"A empresa ainda não foi cadastrada. Peça a um administrador para concluir o cadastro.")
	})
}

func writeCompanyGateError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "message": message})
}
