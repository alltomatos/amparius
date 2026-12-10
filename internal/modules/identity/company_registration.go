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
	// ErrCompanyNotRegistered indica que o tenant ainda não tem matriz apta —
	// bloqueio de módulos operacionais (FIN-UI-00, issue #260, ADR 0062).
	ErrCompanyNotRegistered = errors.New("identity: tenant sem empresa cadastrada")
	// ErrInvalidCompanyRequest indica campo obrigatório ausente ou CNPJ inválido.
	ErrInvalidCompanyRequest = errors.New("identity: cadastro de empresa inválido")
	// ErrEstablishmentCompanyNotFound indica companyId inexistente no tenant.
	ErrEstablishmentCompanyNotFound = errors.New("identity: empresa não encontrada no tenant")
	// ErrCompanyDocumentNotSanitized indica empresa legada cujo documento não
	// normaliza: a raiz não pode ser provada, então a filial é recusada até o
	// saneamento (parecer de reteste #260-A, P2 — fail-closed).
	ErrCompanyDocumentNotSanitized = errors.New("identity: empresa com documento inválido exige saneamento antes de cadastrar filial")
	// ErrCompanyWriteDenied indica que a revalidação transacional de
	// identity.company:write falhou (revogação entre o handler e a escrita).
	ErrCompanyWriteDenied = errors.New("identity: sem permissão para escrever empresa")
	// ErrCompanyWriteScopeUnsupported indica concessão apenas com
	// record_scope "own": o autorizador HTTP a recusa (403
	// RECORD_SCOPE_UNSUPPORTED) e a revalidação transacional aplica a mesma
	// política.
	ErrCompanyWriteScopeUnsupported = errors.New("identity: record_scope own sem suporte na escrita de empresa")
)

// Origens aceitas na trilha auditável (#286). São valores do sistema, nunca
// texto livre do chamador; a função SQL recebe um enum com os mesmos valores.
const (
	AuditOriginAPI        = "api"
	AuditOriginPanel      = "panel"
	AuditOriginBackoffice = "backoffice"
	AuditOriginMigration  = "migration"
)

func validAuditOrigin(origin string) bool {
	switch origin {
	case AuditOriginAPI, AuditOriginPanel, AuditOriginBackoffice, AuditOriginMigration:
		return true
	}
	return false
}

// registerCompanyFunctionErrCode e registerBranchFunctionErrCode são os
// ERRCODE emitidos por identity.register_company_headquarters e
// identity.register_establishment_branch (migration 0069) para distinguir
// "já existe matriz" / "empresa não encontrada" de qualquer outra falha de
// banco, sem depender da mensagem textual do PL/pgSQL.
const (
	registerCompanyFunctionErrCode = "P0001"
	registerBranchFunctionErrCode  = "P0002"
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
	// ActingUserID é o gestor autenticado que cadastra a primeira matriz
	// (#260-A2): dentro da mesma transação ele é vinculado em
	// identity.user_company, para a sessão restrita passar a valer com escopo
	// de empresa após o refresh. Zero em chamadas internas/testes antigos.
	ActingUserID uuid.UUID
	// Origin alimenta a trilha auditável (#286) e é um valor do sistema
	// (AuditOrigin*), nunca texto livre. Vazio em chamadas internas/testes sem
	// ator; com ator, precisa ser um valor válido.
	Origin string
}

// RegisterCompanyResult identifica a empresa e o estabelecimento matriz
// criados.
type RegisterCompanyResult struct {
	CompanyID       uuid.UUID
	EstablishmentID uuid.UUID
}

// TenantHasCompany responde se o tenant do contexto tem matriz apta (ADR
// 0062): empresa ativa, com documento que passa em party.NormalizeCNPJ (não
// um placeholder legado de hml) e com ao menos um estabelecimento matriz
// ativo. É o único predicado consultado pelo bloqueio server-side dos
// módulos operacionais (RequireTenantCompany) e pela tela
// (GET /v1/identity/company) — issue #260: "até existir matriz apta,
// bloquear Financeiro e os demais módulos, inclusive na API".
func (r *Repository) TenantHasCompany(ctx context.Context) (bool, error) {
	var (
		document        string
		status          string
		hasHeadquarters bool
		found           bool
	)
	err := r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `
			SELECT c.document, c.status,
			       EXISTS (
			           SELECT 1 FROM identity.establishment AS e
			            WHERE e.tenant_id = c.tenant_id
			              AND e.company_id = c.id
			              AND e.is_headquarters
			              AND e.deleted_at IS NULL
			              AND e.status = 'active'
			       )
			  FROM identity.company AS c
			 WHERE c.tenant_id = current_setting('app.tenant_id')::uuid
			   AND c.deleted_at IS NULL
			 ORDER BY c.created_at ASC
			 LIMIT 1`)
		switch err := row.Scan(&document, &status, &hasHeadquarters); err {
		case nil:
			found = true
			return nil
		case pgx.ErrNoRows:
			return nil
		default:
			return err
		}
	})
	if err != nil {
		return false, fmt.Errorf("verificar empresa do tenant: %w", err)
	}
	if !found || status != "active" || !hasHeadquarters {
		return false, nil
	}
	if _, err := party.NormalizeCNPJ(document); err != nil {
		return false, nil
	}
	return true, nil
}

// RegisterCompany cadastra a matriz do tenant. Falha com
// ErrCompanyAlreadyRegistered se o tenant já tiver qualquer empresa (mesmo
// suspensa ou com documento placeholder: substituir um cadastro incompleto é
// saneamento, não um novo POST — ADR 0062). A concorrência entre duas
// requisições de cadastro da primeira empresa é serializada por
// pg_advisory_xact_lock na chave do tenant (issue #260: "sem duplicar a
// matriz" sob concorrência). A escrita em identity.company/establishment
// passa por identity.register_company_headquarters (migration 0069):
// amparius_app não tem INSERT direto nessas tabelas.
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
	// A matriz é sempre a raiz da própria empresa (ADR 0007 §7): nunca um
	// CNPJ de outra entidade legal.
	if party.Root(establishmentDoc) != party.Root(companyDoc) {
		return RegisterCompanyResult{}, fmt.Errorf("%w: documento do estabelecimento matriz tem raiz diferente da empresa", ErrInvalidCompanyRequest)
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
	street := strings.TrimSpace(in.Street)
	number := strings.TrimSpace(in.Number)
	city := strings.TrimSpace(in.City)
	state := strings.TrimSpace(in.State)
	zip := strings.TrimSpace(in.Zip)

	const operation = "register_company"
	if in.ActingUserID != uuid.Nil && !validAuditOrigin(in.Origin) {
		return RegisterCompanyResult{}, fmt.Errorf("%w: origem de auditoria inválida", ErrInvalidCompanyRequest)
	}
	// O hash cobre todo campo persistido (endereço incluso): repetir a
	// mesma chave com um endereço diferente deve ser tratado como conflito
	// de idempotência, não como replay silencioso do endereço antigo
	// (parecer #260-A, achado P2 "idempotência não considera endereço").
	hash := mutationRequestHash(operation, struct {
		CompanyDoc, EstablishmentDoc     string
		Name, Kind, EstName              string
		Street, Number, City, State, Zip string
	}{companyDoc, establishmentDoc, name, kind, establishmentName, street, number, city, state, zip})

	var result RegisterCompanyResult
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		// Serializa concorrência entre duas tentativas de cadastrar a primeira
		// empresa do mesmo tenant: a trava libera no commit/rollback da
		// transação (issue #260: "sem duplicar a matriz" sob concorrência).
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, tenantID.String()); err != nil {
			return fmt.Errorf("travar cadastro de empresa do tenant: %w", err)
		}
		// #286: revalida identity.company:write DENTRO da transação, depois da
		// trava e antes de qualquer escrita. Fecha a janela entre a checagem
		// do handler e a transação (revogação no meio da requisição).
		if in.ActingUserID != uuid.Nil {
			if err := ensureCompanyWritePermissionTx(ctx, tx, tenantID, in.ActingUserID, uuid.Nil); err != nil {
				return err
			}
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

		if err := tx.QueryRow(ctx, `
			SELECT company_id, establishment_id
			  FROM identity.register_company_headquarters($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			tenantID, companyDoc, name, kind, establishmentDoc, establishmentName,
			street, number, city, state, zip,
		).Scan(&result.CompanyID, &result.EstablishmentID); err != nil {
			if isPgErrorCode(err, registerCompanyFunctionErrCode) {
				return ErrCompanyAlreadyRegistered
			}
			return fmt.Errorf("cadastrar empresa: %w", err)
		}

		// #260-A2: a primeira matriz vincula o gestor que a cadastrou, na
		// mesma transação. Fixa o vínculo efetivo e não concede nada além
		// disso; o refresh seguinte emite a sessão com escopo de empresa.
		if in.ActingUserID != uuid.Nil {
			if _, err := tx.Exec(ctx, `SELECT identity.link_user_company($1, $2, $3)`,
				tenantID, in.ActingUserID, result.CompanyID); err != nil {
				return fmt.Errorf("vincular gestor à empresa: %w", err)
			}
			// #286: trilha na mesma transação da escrita, só IDs opacos e
			// correlação gerada pelo servidor.
			if err := recordCompanyAudit(ctx, tx, tenantID, in.ActingUserID, "register_company",
				in.Origin, result.CompanyID, result.EstablishmentID); err != nil {
				return err
			}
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
	// ActingUserID/Origin alimentam a trilha auditável (#286). Zero/vazio em
	// chamadas internas/testes: sem ator autenticado a trilha não é gravada.
	ActingUserID uuid.UUID
	Origin       string
}

// RegisterBranch cadastra uma filial (estabelecimento, is_headquarters=false)
// sob uma empresa (matriz) já cadastrada no tenant. Falha com
// ErrEstablishmentCompanyNotFound se o companyId não existir no tenant, e
// com ErrInvalidCompanyRequest se a raiz do documento da filial não
// corresponder à raiz do documento da empresa (ADR 0007 §7: filial é a
// mesma entidade legal, não outro CNPJ). A escrita passa por
// identity.register_establishment_branch (migration 0069).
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
	street := strings.TrimSpace(in.Street)
	number := strings.TrimSpace(in.Number)
	city := strings.TrimSpace(in.City)
	state := strings.TrimSpace(in.State)
	zip := strings.TrimSpace(in.Zip)

	const operation = "register_branch"
	if in.ActingUserID != uuid.Nil && !validAuditOrigin(in.Origin) {
		return uuid.Nil, fmt.Errorf("%w: origem de auditoria inválida", ErrInvalidCompanyRequest)
	}
	hash := mutationRequestHash(operation, struct {
		CompanyID                        uuid.UUID
		Doc, Name                        string
		Street, Number, City, State, Zip string
	}{in.CompanyID, doc, name, street, number, city, state, zip})

	var establishmentID uuid.UUID
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		// #286 (reteste 49afb94): mesma ordem da matriz — trava do tenant
		// ANTES de qualquer leitura de autorização. Assim uma revogação que
		// chegue depois espera o commit ou é vista pela leitura a seguir.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1::text))`, tenantID.String()); err != nil {
			return fmt.Errorf("travar cadastro de filial do tenant: %w", err)
		}
		// Revalida a escrita contra a empresa-alvo dentro da transação.
		if in.ActingUserID != uuid.Nil {
			if err := ensureCompanyWritePermissionTx(ctx, tx, tenantID, in.ActingUserID, in.CompanyID); err != nil {
				return err
			}
		}
		// A raiz da filial precisa ser a mesma raiz da empresa-matriz: lido
		// da empresa persistida, não do que o cliente informou para ela.
		var companyDoc string
		if err := tx.QueryRow(ctx, `
			SELECT document FROM identity.company
			 WHERE tenant_id = $1 AND id = $2 AND deleted_at IS NULL`,
			tenantID, in.CompanyID).Scan(&companyDoc); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrEstablishmentCompanyNotFound
			}
			return fmt.Errorf("ler documento da empresa: %w", err)
		}
		// Fail-closed (parecer de reteste #260-A, P2): empresa legada com
		// documento que não normaliza (ex.: placeholder de hml) não permite
		// provar a raiz. Até o saneamento, a filial é recusada com erro
		// específico em vez de pular a checagem e aceitar outra entidade legal.
		normalizedCompanyDoc, err := party.NormalizeCNPJ(companyDoc)
		if err != nil {
			return fmt.Errorf("%w: documento da empresa não normaliza", ErrCompanyDocumentNotSanitized)
		}
		if party.Root(doc) != party.Root(normalizedCompanyDoc) {
			return fmt.Errorf("%w: documento da filial tem raiz diferente da empresa", ErrInvalidCompanyRequest)
		}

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

		if err := tx.QueryRow(ctx, `
			SELECT establishment_id
			  FROM identity.register_establishment_branch($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			tenantID, in.CompanyID, doc, name, street, number, city, state, zip,
		).Scan(&establishmentID); err != nil {
			if isPgErrorCode(err, registerBranchFunctionErrCode) {
				return ErrEstablishmentCompanyNotFound
			}
			return fmt.Errorf("cadastrar filial: %w", err)
		}

		if in.ActingUserID != uuid.Nil {
			// #286: mesma transação da escrita; só IDs opacos e correlação
			// gerada pelo servidor.
			if err := recordCompanyAudit(ctx, tx, tenantID, in.ActingUserID, "register_branch",
				in.Origin, in.CompanyID, establishmentID); err != nil {
				return err
			}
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

// recordCompanyAudit grava a trilha da escrita administrativa na mesma
// transação da empresa/filial (#286). Só IDs opacos, operação, resultado e
// origem do sistema; a correlação é gerada pelo servidor no INSERT. Nunca
// aceita CNPJ, nome, endereço, corpo bruto ou correlação do cliente.
func recordCompanyAudit(ctx context.Context, tx pgx.Tx, tenantID, actorID uuid.UUID, operation, origin string, companyID, establishmentID uuid.UUID) error {
	if !validAuditOrigin(origin) {
		return fmt.Errorf("%w: origem de auditoria inválida", ErrInvalidCompanyRequest)
	}
	if _, err := tx.Exec(ctx, `
		SELECT identity.record_company_registration_audit(
			$1, $2, $3, 'created', $4::identity.company_registration_audit_origin, $5, $6)`,
		tenantID, actorID, operation, origin, companyID, establishmentID); err != nil {
		return fmt.Errorf("registrar trilha de cadastro de empresa: %w", err)
	}
	return nil
}

// ensureCompanyWritePermissionTx revalida identity.company:write dentro da
// transação da escrita (#286), depois da trava de tenant e antes de qualquer
// INSERT. A leitura usa FOR SHARE nas linhas de user_group/group_permission
// que fundamentam a decisão: uma revogação concorrente espera o commit ou uma
// revogação já confirmada é vista aqui. O escopo segue a mesma política do
// autorizador HTTP: qualquer concessão "all" autoriza; apenas "own" é recusada
// com ErrCompanyWriteScopeUnsupported. targetCompanyID zero exige concessão
// global (primeira matriz); um UUID aceita concessão global ou daquela
// empresa.
func ensureCompanyWritePermissionTx(ctx context.Context, tx pgx.Tx, tenantID, userID, targetCompanyID uuid.UUID) error {
	var target any
	if targetCompanyID != uuid.Nil {
		target = targetCompanyID
	}
	rows, err := tx.Query(ctx, `
		SELECT gp.record_scope
		  FROM identity.user_group AS ug
		  JOIN identity.group_permission AS gp
		    ON gp.tenant_id = ug.tenant_id AND gp.group_id = ug.group_id
		 WHERE ug.tenant_id = $1 AND ug.user_id = $2
		   AND gp.module_code = 'identity.company' AND gp.action = 'write'
		   AND (
		       ($3::uuid IS NULL AND ug.company_id IS NULL AND gp.company_id IS NULL)
		       OR
		       ($3::uuid IS NOT NULL
		        AND (ug.company_id IS NULL OR ug.company_id = $3)
		        AND (gp.company_id IS NULL OR gp.company_id = $3))
		   )
		 FOR SHARE OF ug, gp`, tenantID, userID, target)
	if err != nil {
		return fmt.Errorf("verificar permissão de escrita de empresa: %w", err)
	}
	defer rows.Close()

	allowedAll := false
	sawOwn := false
	for rows.Next() {
		var scope string
		if err := rows.Scan(&scope); err != nil {
			return fmt.Errorf("ler escopo da permissão de escrita: %w", err)
		}
		switch scope {
		case platformauth.RecordScopeAll:
			allowedAll = true
		case platformauth.RecordScopeOwn:
			sawOwn = true
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("ler permissões de escrita de empresa: %w", err)
	}
	if allowedAll {
		return nil
	}
	if sawOwn {
		return ErrCompanyWriteScopeUnsupported
	}
	return ErrCompanyWriteDenied
}

// isPgErrorCode reconhece o ERRCODE emitido pelas funções SECURITY DEFINER
// de cadastro de empresa/filial (migration 0069), sem acoplar em texto de
// mensagem de erro do PL/pgSQL.
func isPgErrorCode(err error, code string) bool {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) {
		return pgErr.SQLState() == code
	}
	return false
}

// RequireTenantCompany envolve um http.Handler de módulo operacional (ex.:
// Financeiro) e nega o acesso quando o tenant ainda não tem matriz apta (ADR
// 0062) — issue #260, regra 1: "bloquear todos os módulos operacionais,
// inclusive Financeiro, até existir a matriz — também na API". A mensagem
// distingue quem tem permissão para configurar (identity.company:write) de
// quem não tem, igual ao comportamento pedido para a tela.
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
		if principal, err := platformauth.PrincipalFromContextAllowRestricted(r.Context()); err == nil {
			// #286: mensagem e acesso usam a MESMA permissão efetiva
			// (identity.company:write). Sem gate efetivo, falha fechado: a
			// mensagem é a de quem não configura, nunca a política estática.
			if effective, ok := gate.(platformauth.EffectiveGate); ok {
				ctxTenant := db.WithTenant(r.Context(), principal.TenantID)
				if eff, err := effective.AllowsEffective(ctxTenant, principal, platformauth.PermissionIdentityCompanyWrite); err == nil {
					canConfigure = eff.Allowed
				}
			}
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
