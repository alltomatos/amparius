// Package finance implementa o acesso explícito às tabelas do módulo financeiro.
package finance

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/audit"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrOutboxRequired é devolvido quando uma operação que precisa publicar um
// evento de domínio (ADR 0058 §9) é chamada sem WithOutboxEvents configurado.
var ErrOutboxRequired = errors.New("repositório de outbox não configurado para publicar evento de domínio")

var (
	ErrNotFound              = errors.New("registro financeiro não encontrado")
	ErrInvalidAmount         = errors.New("valor monetário inválido")
	ErrTenantMismatch        = errors.New("tenant da entidade diverge do contexto")
	ErrInvalidIdempotencyKey = errors.New("chave de idempotencia invalida")
	ErrIdempotencyConflict   = errors.New("chave de idempotencia reutilizada com conteudo diferente")
	ErrVersionConflict       = errors.New("versao do titulo divergente: recarregue e tente novamente")
	ErrInvalidReasonCode     = errors.New("motivo de reclassificacao invalido")
	// ErrInvalidDuplicateQuery recusa a consulta de duplicata sem os campos
	// mínimos (contraparte, valor e vencimento) ou com valor inválido.
	ErrInvalidDuplicateQuery = errors.New("consulta de duplicata invalida")
	// ErrPartyValidationUnavailable indica que a criação recebeu party_id sem
	// resolvedor de contraparte configurado; falha fechado em vez de gravar
	// referência não validada.
	ErrPartyValidationUnavailable = errors.New("finance: validação de contraparte não configurada")
)

// reasonCodePattern restringe o motivo da reclassificação a um código de
// vocabulário controlado: a auditoria (AGENTS.md §9.4/§9.5) não pode carregar
// texto livre que vire PII por acidente.
var reasonCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)

type Account struct {
	ID, TenantID, ParentID   uuid.UUID
	Code, Name, Type, Status string
}
type Title struct {
	CostCenterName, CostCenterStatus               *string
	CategoryID                                     uuid.UUID
	CategoryName, CategoryStatus                   *string
	ID, TenantID, PartyID, CostCenterID, CompanyID uuid.UUID
	Direction                                      string
	AmountCents                                    int64
	DueDate                                        time.Time
	Status, Origin, Description, IdempotencyKey    string
	Version                                        int
	// PartyName vem do serviço público do módulo Party (Repository.Names),
	// nunca de JOIN direto em party.party (AGENTS.md §4). Vazio quando
	// PartyID é nulo ou não resolve no tenant.
	PartyName string
	// Installments é entrada transitória de CreateTitle: as parcelas a
	// inserir na mesma transação do título. Em CreateTitleIdempotent o replay
	// devolve as parcelas persistidas sob a mesma chave. Nunca é preenchido
	// pelas leituras de título.
	Installments []Installment
}
type Installment struct {
	ID, TenantID, TitleID uuid.UUID
	Number                int
	AmountCents           int64
	DueDate               time.Time
	Status                string
}
type InstallmentBalance struct {
	Installment
	PaidCents    int64
	BalanceCents int64
}
type TitleBalance struct {
	AmountCents  int64
	PaidCents    int64
	BalanceCents int64
}
type Payment struct {
	ID, TenantID, InstallmentID, BankAccountID uuid.UUID
	CashSessionID                              uuid.UUID
	AmountCents                                int64
	// PrincipalAmountCents é a parte do pagamento que abate o principal da
	// parcela (ADR 0058 §1.1); o restante é multa/juros, detalhado em
	// finance.settlement. Para pagamentos fora da baixa com encargo (legado),
	// é igual a AmountCents.
	PrincipalAmountCents              int64
	PaidAt                            time.Time
	Method, Reference, IdempotencyKey string
	// ApprovalID é a aprovação consumida por esta baixa quando o pagamento
	// excede o teto vigente (ADR 0058 §3, FIN-03C); uuid.Nil quando a baixa
	// não precisou de aprovação.
	ApprovalID uuid.UUID
}
type CashSession struct {
	ToleranceAppliedCents                                          *int64
	ToleranceAppliedLevel                                          *string
	ID, TenantID, UserID                                           uuid.UUID
	OpenedAt, ClosedAt                                             *time.Time
	OpeningAmountCents                                             int64
	Status                                                         string
	ExpectedAmountCents, CountedAmountCents, DifferenceAmountCents *int64
	ClosedBy                                                       uuid.UUID
	CloseNote                                                      string
	// PointID é o ponto de caixa (finance.cash_point) onde a sessão foi
	// aberta; obrigatório para sessões novas (ADR 0058 §6.2).
	PointID uuid.UUID
	// RequiresApproval/ApprovalID ligam a sessão ao pedido cash_close quando o
	// fechamento excede a tolerância vigente (ADR 0058 §6.1). Sessões antigas
	// ficam com requires_approval = false e approval_id nulo.
	RequiresApproval bool
	ApprovalID       uuid.UUID
	// OpenedByName is resolved via the Identity module's public service
	// (AppUserNameResolver), never by querying identity.app_user directly
	// (AGENTS.md §4); it stays empty when unresolved.
	OpenedByName string
}
type CashMovement struct {
	ID, TenantID, SessionID uuid.UUID
	Kind                    string
	AmountCents             int64
	Reason, IdempotencyKey  string
	OccurredAt              time.Time
	// ActorUserID is the authenticated requester, used only to enforce that
	// movements are recorded by whoever opened the session; it is never
	// persisted on finance.cash_movement.
	ActorUserID uuid.UUID
}
type LedgerEntry struct {
	ID, TenantID, AccountID, SourceID uuid.UUID
	Competence                        time.Time
	DebitCents, CreditCents           int64
	Source                            string
}

// AppUserNameResolver é o contrato que Financeiro usa para obter nome de
// usuário pelo serviço público do módulo Identity, sem SELECT direto em
// identity.app_user (AGENTS.md §4). Implementado por *identity.Repository.
type AppUserNameResolver interface {
	AppUserNames(ctx context.Context, tenantID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// PartyNameResolver é o contrato que Financeiro usa para obter o nome da
// contraparte pelo serviço público do módulo Party, sem JOIN direto em
// party.party (AGENTS.md §4). Implementado por *party.Repository.
type PartyNameResolver interface {
	Names(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// PartyExistenceResolver é o contrato que Financeiro usa para validar, no
// tenant do contexto, a contraparte informada na criação do título. O modelo
// atual de party é tenant-wide (não tem CNPJ); a validação de escopo continua
// sendo a da empresa do título. Implementado por *party.Repository.
type PartyExistenceResolver interface {
	Exists(ctx context.Context, id uuid.UUID) (bool, error)
}

type Repository struct {
	costCenterAccess costCenterCompanyAccess
	database         *db.DB
	logger           *slog.Logger
	metrics          *observability.Metrics
	userNames        AppUserNameResolver
	partyNames       PartyNameResolver
	partyExists      PartyExistenceResolver
	outboxEvents     *outbox.Repository
	// cashToleranceGranularEnabled é o valor de CASH_TOLERANCE_GRANULAR_ENABLED
	// (ADR 0068, "rollout"): default false (zero value), nunca publica nem
	// resolve tolerância por ponto/empresa — só tenant-wide.
	cashToleranceGranularEnabled bool
}

type RepositoryOption func(*Repository)

func WithCashSessionObservability(logger *slog.Logger, metrics *observability.Metrics) RepositoryOption {
	return func(repo *Repository) {
		repo.logger = logger
		repo.metrics = metrics
		metrics.AddCounter(cashDifferenceCounter, nil, 0)
		metrics.AddCounter(identityNameLookupFailureCounter, nil, 0)
		for _, action := range []string{"created", "renamed", "deactivated", "reactivated"} {
			metrics.AddCounter(categoryMutationCounter, map[string]string{"action": action}, 0)
		}
		metrics.AddCounter(titleCategoryReclassificationCounter, nil, 0)
		metrics.AddCounter(bankAccountMutationCounter, map[string]string{"action": "created"}, 0)
	}
}

// WithAppUserNameResolver injeta o serviço público do módulo Identity usado
// para preencher CashSession.OpenedByName. Sem essa opção, o nome fica vazio.
func WithAppUserNameResolver(resolver AppUserNameResolver) RepositoryOption {
	return func(repo *Repository) {
		repo.userNames = resolver
	}
}

// WithPartyNameResolver injeta o serviço público do módulo Party usado para
// preencher Title.PartyName. Sem essa opção, PartyName fica vazio.
func WithPartyNameResolver(resolver PartyNameResolver) RepositoryOption {
	return func(repo *Repository) {
		repo.partyNames = resolver
	}
}

// WithPartyExistenceResolver injeta o serviço público do módulo Party usado
// para validar party_id na criação de título. Sem essa opção, criar título
// com party_id falha fechado (ErrPartyValidationUnavailable); título sem
// contraparte continua permitido.
func WithPartyExistenceResolver(resolver PartyExistenceResolver) RepositoryOption {
	return func(repo *Repository) {
		repo.partyExists = resolver
	}
}

// WithOutboxEvents injeta o repositório de outbox usado para publicar
// eventos de domínio (ex.: finance.approval.decided, ADR 0058 §9) na mesma
// transação da escrita que os gera. Sem essa opção, DecideApproval falha com
// ErrOutboxRequired em vez de decidir silenciosamente sem publicar o evento.
func WithOutboxEvents(events *outbox.Repository) RepositoryOption {
	return func(repo *Repository) {
		repo.outboxEvents = events
	}
}

// WithCashToleranceGranularEnabled liga a tolerância de caixa granular por
// ponto/empresa (ADR 0068). Default (sem esta opção) é desligado: só
// tolerância tenant-wide é publicada/resolvida e a rota granular fica
// indisponível (CASH_TOLERANCE_GRANULAR_ENABLED=false).
func WithCashToleranceGranularEnabled(enabled bool) RepositoryOption {
	return func(repo *Repository) {
		repo.cashToleranceGranularEnabled = enabled
	}
}

func NewRepository(database *db.DB, options ...RepositoryOption) (*Repository, error) {
	if database == nil {
		return nil, errors.New("banco nulo")
	}
	repo := &Repository{database: database}
	for _, option := range options {
		option(repo)
	}
	return repo, nil
}

// resolvePartyNames preenche PartyName nos títulos via PartyNameResolver.
// Sem resolver configurado ou sem party_id, os nomes ficam vazios.
func (r *Repository) resolvePartyNames(ctx context.Context, items []Title) error {
	if r.partyNames == nil {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(items))
	seen := map[uuid.UUID]bool{}
	for _, item := range items {
		if item.PartyID != uuid.Nil && !seen[item.PartyID] {
			seen[item.PartyID] = true
			ids = append(ids, item.PartyID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	names, err := r.partyNames.Names(ctx, ids)
	if err != nil {
		return fmt.Errorf("resolver nomes de party: %w", err)
	}
	for i := range items {
		items[i].PartyName = names[items[i].PartyID]
	}
	return nil
}

func tenantFor(ctx context.Context, entityTenant uuid.UUID) (uuid.UUID, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	if entityTenant != uuid.Nil && entityTenant != tenantID {
		return uuid.Nil, ErrTenantMismatch
	}
	return tenantID, nil
}

func validateAmount(cents int64, positive bool) error {
	if positive && cents <= 0 {
		return ErrInvalidAmount
	}
	if !positive && cents < 0 {
		return ErrInvalidAmount
	}
	return nil
}

func centsToNumeric(cents int64) (string, error) {
	if cents == math.MinInt64 {
		return "", ErrInvalidAmount
	}
	negative := cents < 0
	if negative {
		cents = -cents
	}
	value := fmt.Sprintf("%d.%02d", cents/100, cents%100)
	if negative {
		value = "-" + value
	}
	return value, nil
}

func numericToCents(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, ErrInvalidAmount
	}
	negative := strings.HasPrefix(value, "-")
	value = strings.TrimPrefix(value, "-")
	if value == "" || strings.HasPrefix(value, "+") {
		return 0, ErrInvalidAmount
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, ErrInvalidAmount
	}
	frac := "00"
	if len(parts) == 2 {
		frac = parts[1]
		if len(frac) > 2 {
			return 0, ErrInvalidAmount
		}
	}
	frac += strings.Repeat("0", 2-len(frac))
	whole, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return 0, ErrInvalidAmount
	}
	fraction, err := strconv.ParseUint(frac, 10, 64)
	if err != nil {
		return 0, ErrInvalidAmount
	}
	if whole > uint64(math.MaxInt64)/100 || whole*100 > uint64(math.MaxInt64)-fraction {
		return 0, ErrInvalidAmount
	}
	result := int64(whole*100 + fraction)
	if negative {
		result = -result
	}
	return result, nil
}

func optionalUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}
func optionalString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
func idempotencyKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len([]rune(value)) > 200 {
		return "", ErrInvalidIdempotencyKey
	}
	return value, nil
}
func listLimit(limit int) int {
	if limit <= 0 || limit > 1000 {
		return 100
	}
	return limit
}

func (r *Repository) CreateAccount(ctx context.Context, account Account) (Account, error) {
	tenantID, err := tenantFor(ctx, account.TenantID)
	if err != nil {
		return Account{}, err
	}
	account.TenantID = tenantID
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO finance.account (tenant_id,parent_id,code,name,type,status) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, tenantID, optionalUUID(account.ParentID), account.Code, account.Name, account.Type, account.Status).Scan(&account.ID)
	})
	if err != nil {
		return Account{}, fmt.Errorf("criar conta: %w", err)
	}
	return account, nil
}

func (r *Repository) GetAccountByID(ctx context.Context, id uuid.UUID) (Account, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return Account{}, err
	}
	var result Account
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id,tenant_id,COALESCE(parent_id,'00000000-0000-0000-0000-000000000000'::uuid),code,name,type,status FROM finance.account WHERE id=$1 AND tenant_id=$2`, id, tenantID).Scan(&result.ID, &result.TenantID, &result.ParentID, &result.Code, &result.Name, &result.Type, &result.Status)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, ErrNotFound
	}
	if err != nil {
		return Account{}, fmt.Errorf("buscar conta: %w", err)
	}
	return result, nil
}

func (r *Repository) ListAccounts(ctx context.Context, limit int) ([]Account, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result := []Account{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id,tenant_id,COALESCE(parent_id,'00000000-0000-0000-0000-000000000000'::uuid),code,name,type,status FROM finance.account WHERE tenant_id=$1 ORDER BY code,id LIMIT $2`, tenantID, listLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Account
			if err := rows.Scan(&item.ID, &item.TenantID, &item.ParentID, &item.Code, &item.Name, &item.Type, &item.Status); err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar contas: %w", err)
	}
	return result, nil
}

// requireExistingParty valida a contraparte informada dentro do tenant do
// contexto via serviço público do módulo Party. Sem party_id não há o que
// validar. Sem resolvedor configurado, a criação com party_id falha fechado:
// o módulo nunca persiste referência de contraparte não verificada.
func (r *Repository) requireExistingParty(ctx context.Context, partyID uuid.UUID) error {
	if partyID == uuid.Nil {
		return nil
	}
	if r.partyExists == nil {
		return ErrPartyValidationUnavailable
	}
	exists, err := r.partyExists.Exists(ctx, partyID)
	if err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	return nil
}

func (r *Repository) CreateTitle(ctx context.Context, title Title) (Title, error) {
	if strings.TrimSpace(title.IdempotencyKey) != "" {
		return r.CreateTitleIdempotent(ctx, title.IdempotencyKey, title)
	}
	if err := requireFinanceCompany(ctx, title.CompanyID); err != nil {
		return Title{}, err
	}
	tenantID, err := tenantFor(ctx, title.TenantID)
	if err != nil {
		return Title{}, err
	}
	if err := r.requireExistingParty(ctx, title.PartyID); err != nil {
		return Title{}, err
	}
	amount, err := centsToNumeric(title.AmountCents)
	if err != nil {
		return Title{}, err
	}
	title.TenantID = tenantID
	installments := title.Installments
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		title.CategoryName, err = lockTitleCategory(ctx, tx, tenantID, title.CompanyID, title.CategoryID)
		if err != nil {
			return err
		}
		setCreatedCategoryStatus(&title)
		if err := validateTitleCostCenter(ctx, tx, &title); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO finance.title (tenant_id,direction,party_id,cost_center_id,company_id,amount,due_date,status,origin,description,idempotency_key,category_id) VALUES ($1,$2,$3,$4,$5,$6::numeric,$7,$8,$9,$10,$11,$12) RETURNING id,version`, tenantID, title.Direction, optionalUUID(title.PartyID), optionalUUID(title.CostCenterID), optionalUUID(title.CompanyID), amount, title.DueDate, title.Status, title.Origin, optionalString(title.Description), optionalString(title.IdempotencyKey), optionalUUID(title.CategoryID)).Scan(&title.ID, &title.Version); err != nil {
			return err
		}
		return insertTitleInstallments(ctx, tx, tenantID, title.ID, installments)
	})
	if err != nil {
		return Title{}, fmt.Errorf("criar título: %w", err)
	}
	return title, nil
}

// CreateTitleIdempotent cria ou devolve o mesmo título (e o mesmo conjunto de
// parcelas) para uma chave estável. A gravação do título e das parcelas ocorre
// na mesma transação; o replay não grava nada e devolve o estado persistido.
// A comparação impede que uma chave seja reutilizada para outra cobrança: título
// ou parcelas divergentes devolvem ErrIdempotencyConflict.
func (r *Repository) CreateTitleIdempotent(ctx context.Context, key string, title Title) (Title, error) {
	if err := requireFinanceCompany(ctx, title.CompanyID); err != nil {
		return Title{}, err
	}
	tenantID, err := tenantFor(ctx, title.TenantID)
	if err != nil {
		return Title{}, err
	}
	if err := r.requireExistingParty(ctx, title.PartyID); err != nil {
		return Title{}, err
	}
	key, err = idempotencyKey(key)
	if err != nil {
		return Title{}, err
	}
	amount, err := centsToNumeric(title.AmountCents)
	if err != nil {
		return Title{}, err
	}
	title.TenantID, title.IdempotencyKey = tenantID, key
	requested := title
	var storedInstallments []Installment
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockFinanceKey(ctx, tx, tenantID, "title-create", key); err != nil {
			return err
		}
		existing, err := scanTitle(tx.QueryRow(ctx, "SELECT "+categoryTitleProjection+" WHERE t.tenant_id=$1 AND t.idempotency_key=$2", tenantID, key))
		if err == nil {
			title = existing
			storedInstallments, err = titleInstallmentsWithinTx(ctx, tx, tenantID, title.ID)
			return err
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		title.CategoryName, err = lockTitleCategory(ctx, tx, tenantID, title.CompanyID, title.CategoryID)
		if err != nil {
			return err
		}
		setCreatedCategoryStatus(&title)
		if err := validateTitleCostCenter(ctx, tx, &title); err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO finance.title
   (tenant_id,company_id,direction,party_id,cost_center_id,amount,due_date,status,origin,description,idempotency_key,category_id)
   VALUES ($1,$2,$3,$4,$5,$6::numeric,$7,$8,$9,$10,$11,$12) RETURNING id,version`,
			tenantID, optionalUUID(title.CompanyID), title.Direction, optionalUUID(title.PartyID), optionalUUID(title.CostCenterID),
			amount, title.DueDate, title.Status, title.Origin, optionalString(title.Description), key, optionalUUID(title.CategoryID)).Scan(&title.ID, &title.Version)
		if err != nil {
			return err
		}
		storedInstallments = requested.Installments
		return insertTitleInstallments(ctx, tx, tenantID, title.ID, requested.Installments)
	})
	if err != nil {
		return Title{}, fmt.Errorf("criar titulo idempotente: %w", err)
	}
	if title.CompanyID != requested.CompanyID ||
		title.Direction != requested.Direction || title.PartyID != requested.PartyID ||
		title.CostCenterID != requested.CostCenterID || title.CategoryID != requested.CategoryID ||
		title.DueDate.UTC().Format("2006-01-02") != requested.DueDate.UTC().Format("2006-01-02") || title.Status != requested.Status ||
		title.Origin != requested.Origin || title.AmountCents != requested.AmountCents ||
		title.Description != requested.Description ||
		!sameInstallmentSet(requested.Installments, storedInstallments) {
		return Title{}, ErrIdempotencyConflict
	}
	title.Installments = storedInstallments
	return title, nil
}

// sameInstallmentSet compara o conjunto pedido com o persistido pela chave,
// ignorando a ordem de entrada: número, valor e vencimento precisam coincidir.
// O replay só é idempotente quando o corpo inteiro (título e parcelas) é igual.
func sameInstallmentSet(requested, stored []Installment) bool {
	if len(requested) != len(stored) {
		return false
	}
	ordered := append([]Installment(nil), requested...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Number < ordered[j].Number })
	for i := range ordered {
		if ordered[i].Number != stored[i].Number ||
			ordered[i].AmountCents != stored[i].AmountCents ||
			ordered[i].DueDate.UTC().Format("2006-01-02") != stored[i].DueDate.UTC().Format("2006-01-02") {
			return false
		}
	}
	return true
}

// titleInstallmentsWithinTx lê as parcelas do título na transação corrente,
// em ordem estável por número, para o replay idempotente devolver exatamente o
// conjunto gravado na primeira requisição.
func titleInstallmentsWithinTx(ctx context.Context, tx pgx.Tx, tenantID, titleID uuid.UUID) ([]Installment, error) {
	rows, err := tx.Query(ctx, `SELECT id,tenant_id,title_id,number,amount::text,due_date,status FROM finance.installment WHERE tenant_id=$1 AND title_id=$2 ORDER BY number,id`, tenantID, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []Installment{}
	for rows.Next() {
		var item Installment
		var amount string
		if err := rows.Scan(&item.ID, &item.TenantID, &item.TitleID, &item.Number, &amount, &item.DueDate, &item.Status); err != nil {
			return nil, err
		}
		item.AmountCents, err = numericToCents(amount)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (r *Repository) GetTitleByID(ctx context.Context, id uuid.UUID) (Title, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return Title{}, err
	}
	var result Title

	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := requireTitleScope(ctx, tx, tenantID, id); err != nil {
			return err
		}

		result, err = readCategorizedTitle(ctx, tx, tenantID, id)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Title{}, ErrNotFound
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrFinanceScopeDenied) {
		return Title{}, err
	}
	if err != nil {
		return Title{}, fmt.Errorf("buscar título: %w", err)
	}

	items := []Title{result}
	r.resolveOtherCompanyCostCenters(ctx, tenantID, items)
	if err := r.resolvePartyNames(ctx, items); err != nil {
		return Title{}, err
	}
	return items[0], nil
}

// financeAuditRetention é o prazo mínimo de guarda de documentos contábeis e
// fiscais no Brasil (5 anos, art. 174 do CTN / Lei 5.172/1966); aplicado à
// trilha de reclassificação de centro de custo por não haver política de
// retenção de LGPD associada (o detalhe não contém dado pessoal).
const financeAuditRetention = 5 * 365 * 24 * time.Hour

// ReclassifyTitleCostCenter troca o centro de custo de um título já existente
// (decisão de Ronaldo — opção B da issue #147: reclassificação permitida
// somente com grant restrito e trilha auditada). O grant de `amparius_app`
// cobre apenas cost_center_id, updated_at e version (migration 0054); a
// concorrência é controlada por versão esperada e a chamada é idempotente por
// chave: repetir a mesma chave com o mesmo destino devolve o mesmo resultado,
// com conteúdo diferente devolve ErrIdempotencyConflict.
func (r *Repository) ReclassifyTitleCostCenter(ctx context.Context, idempotencyKeyValue string, titleID, newCostCenterID uuid.UUID, expectedVersion int, reasonCode string) (Title, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return Title{}, err
	}
	if titleID == uuid.Nil {
		return Title{}, ErrNotFound
	}
	key, err := idempotencyKey(idempotencyKeyValue)
	if err != nil {
		return Title{}, err
	}
	reasonCode = strings.TrimSpace(reasonCode)
	if !reasonCodePattern.MatchString(reasonCode) {
		return Title{}, ErrInvalidReasonCode
	}
	var result Title
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		companyID, err := titleCompanyInScope(ctx, tx, tenantID, titleID)
		if err != nil {
			return err
		}
		active, _ := db.CompanyFromContext(ctx)
		if companyID == uuid.Nil || companyID != active {
			return financeCompanyMismatch{companyID: companyID}
		}
		if err := lockFinanceKey(ctx, tx, tenantID, "title-cost-center-reclassify", key); err != nil {
			return err
		}
		existing, err := scanTitle(tx.QueryRow(ctx, "SELECT "+categoryTitleProjection+" WHERE t.tenant_id=$1 AND t.cost_center_reclass_idempotency_key=$2", tenantID, key))
		if err == nil {
			if existing.ID != titleID || existing.CostCenterID != newCostCenterID {
				return ErrIdempotencyConflict
			}
			if existing.Status == "cancelled" {
				return errTitleCancelled
			}
			result = existing
			return nil
		}
		if !errors.Is(err, ErrNotFound) {
			return err
		}
		var before uuid.UUID
		var currentVersion int
		var status string
		lookupErr := tx.QueryRow(ctx, `SELECT COALESCE(cost_center_id,'00000000-0000-0000-0000-000000000000'::uuid),version,status
			FROM finance.title WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, titleID).Scan(&before, &currentVersion, &status)
		if errors.Is(lookupErr, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if lookupErr != nil {
			return lookupErr
		}
		if status == "cancelled" {
			return errTitleCancelled
		}
		if currentVersion != expectedVersion {
			return ErrVersionConflict
		}
		if _, _, err := readTitleCostCenter(ctx, tx, tenantID, companyID, newCostCenterID); err != nil {
			return err
		}
		tag, updateErr := tx.Exec(ctx, `UPDATE finance.title
            SET cost_center_id=$1, cost_center_reclass_idempotency_key=$2, updated_at=statement_timestamp(), version=version+1
            WHERE tenant_id=$3 AND id=$4 AND version=$5`, optionalUUID(newCostCenterID), key, tenantID, titleID, expectedVersion)
		if updateErr != nil {
			return updateErr
		}
		if tag.RowsAffected() != 1 {
			return ErrNotFound
		}
		updated, err := readCategorizedTitle(ctx, tx, tenantID, titleID)
		if err != nil {
			return err
		}
		detail := fmt.Sprintf(`{"before_cost_center_id":%q,"after_cost_center_id":%q,"reason_code":%q,"expected_version":%d}`,
			optionalIDString(before), optionalIDString(newCostCenterID), reasonCode, expectedVersion)
		if _, auditErr := audit.AppendTx(ctx, tx, audit.Entry{
			Action:         costCenterReclassifiedAction,
			ResourceType:   "finance.title",
			ResourceID:     titleID,
			Outcome:        audit.OutcomeSuccess,
			Detail:         []byte(detail),
			RetentionUntil: time.Now().UTC().Add(financeAuditRetention),
		}); auditErr != nil {
			return auditErr
		}
		result = updated
		return nil
	})
	if err != nil {
		return Title{}, err
	}
	return result, nil
}

func optionalIDString(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

func setCreatedCategoryStatus(title *Title) {
	if title.CategoryID != uuid.Nil {
		status := "active"
		title.CategoryStatus = &status
	}
}

func scanTitle(row pgx.Row) (Title, error) {
	var item Title
	var amount string
	var categoryID *uuid.UUID
	err := row.Scan(&item.ID, &item.TenantID, &item.CompanyID, &item.PartyID, &item.CostCenterID, &item.Direction, &amount, &item.DueDate, &item.Status, &item.Origin, &item.Description, &item.IdempotencyKey, &item.Version, &categoryID, &item.CategoryName, &item.CategoryStatus, &item.CostCenterName, &item.CostCenterStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return Title{}, ErrNotFound
	}
	if err != nil {
		return Title{}, err
	}
	if categoryID != nil {
		item.CategoryID = *categoryID
	}
	item.AmountCents, err = numericToCents(amount)
	if err != nil {
		return Title{}, err
	}
	return item, nil
}

func (r *Repository) ListTitles(ctx context.Context, limit int) ([]Title, error) {
	return r.listTitles(ctx, TitleListFilter{}, listLimit(limit))
}

func (r *Repository) ListTitlePage(ctx context.Context, filter TitleListFilter) ([]Title, *TitleListPosition, error) {
	limit := listLimit(filter.Limit)
	items, err := r.listTitles(ctx, filter, limit+1)
	if err != nil || len(items) <= limit {
		return items, nil, err
	}
	last := items[limit-1]
	return items[:limit], &TitleListPosition{DueDate: last.DueDate, ID: last.ID}, nil
}

func (r *Repository) listTitles(ctx context.Context, filter TitleListFilter, limit int) ([]Title, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result := []Title{}
	var afterDate *time.Time
	var afterID *uuid.UUID
	if filter.After != nil {
		afterDate, afterID = &filter.After.DueDate, &filter.After.ID
	}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		scopeCompanyIDs, err := financeScopeFilter(ctx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT "+categoryTitleProjection+`
   WHERE t.tenant_id=$1
     AND ($2='' OR t.status=$2)
     AND ($3='' OR t.direction=$3)
     AND ($4::date IS NULL OR t.due_date >= $4)
     AND ($5::date IS NULL OR t.due_date <= $5)
     AND ($6::date IS NULL OR (t.due_date,t.id) > ($6,$7::uuid))
     AND ($9::uuid[] IS NULL OR t.company_id = ANY($9))
   ORDER BY t.due_date,t.id
   LIMIT $8`, tenantID, filter.Status, filter.Direction, filter.DueFrom, filter.DueTo, afterDate, afterID, limit, scopeCompanyIDs)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanTitle(rows)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar títulos: %w", err)
	}
	r.resolveOtherCompanyCostCenters(ctx, tenantID, result)
	if err := r.resolvePartyNames(ctx, result); err != nil {
		return nil, err
	}
	return result, nil
}

// insertTitleInstallments grava as parcelas de um título recém-criado na
// mesma transação (ADR 0058, "Fontes e criação"): sem ele o título nasce
// sem parcela, deixando a baixa inalcançável.
func insertTitleInstallments(ctx context.Context, tx pgx.Tx, tenantID, titleID uuid.UUID, installments []Installment) error {
	for _, installment := range installments {
		amount, err := centsToNumeric(installment.AmountCents)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO finance.installment (tenant_id,title_id,number,amount,due_date,status) VALUES ($1,$2,$3,$4::numeric,$5,$6)`, tenantID, titleID, installment.Number, amount, installment.DueDate, installment.Status); err != nil {
			return err
		}
	}
	return nil
}

func (r *Repository) CreateInstallment(ctx context.Context, item Installment) (Installment, error) {
	tenantID, err := tenantFor(ctx, item.TenantID)
	if err != nil {
		return Installment{}, err
	}
	amount, err := centsToNumeric(item.AmountCents)
	if err != nil {
		return Installment{}, err
	}
	item.TenantID = tenantID
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := requireTitleScope(ctx, tx, tenantID, item.TitleID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO finance.installment (tenant_id,title_id,number,amount,due_date,status) VALUES ($1,$2,$3,$4::numeric,$5,$6) RETURNING id`, tenantID, item.TitleID, item.Number, amount, item.DueDate, item.Status).Scan(&item.ID)
	})
	if err != nil {
		return Installment{}, fmt.Errorf("criar parcela: %w", err)
	}
	return item, nil
}

func (r *Repository) GetInstallmentByID(ctx context.Context, id uuid.UUID) (Installment, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return Installment{}, err
	}
	var item Installment
	var amount string
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id,tenant_id,title_id,number,amount::text,due_date,status FROM finance.installment WHERE id=$1 AND tenant_id=$2`, id, tenantID).Scan(&item.ID, &item.TenantID, &item.TitleID, &item.Number, &amount, &item.DueDate, &item.Status)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Installment{}, ErrNotFound
	}
	if err != nil {
		return Installment{}, fmt.Errorf("buscar parcela: %w", err)
	}
	item.AmountCents, err = numericToCents(amount)
	if err != nil {
		return Installment{}, fmt.Errorf("converter parcela: %w", err)
	}
	return item, nil
}

func (r *Repository) ListInstallments(ctx context.Context, titleID uuid.UUID, limit int) ([]Installment, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result := []Installment{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id,tenant_id,title_id,number,amount::text,due_date,status FROM finance.installment WHERE tenant_id=$1 AND ($2='00000000-0000-0000-0000-000000000000'::uuid OR title_id=$2) ORDER BY number,id LIMIT $3`, tenantID, titleID, listLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item Installment
			var amount string
			if err := rows.Scan(&item.ID, &item.TenantID, &item.TitleID, &item.Number, &amount, &item.DueDate, &item.Status); err != nil {
				return err
			}
			item.AmountCents, err = numericToCents(amount)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar parcelas: %w", err)
	}
	return result, nil
}

func settlementBalance(amount, paid int64) int64 {
	if paid < 0 {
		paid = 0
	}
	if paid >= amount {
		return 0
	}
	return amount - paid
}

// installmentPrincipalReductionSQL é a ÚNICA definição da fórmula de redução
// de principal de uma parcela (ADR 0058 §1.1; ADR 0066 §4.2; reworks #4/#5):
// por pagamento, baixas com settlement usam o principal líquido de desconto
// (principal_paid + principal_written_off); baixas legadas sem settlement caem
// para payment.principal_amount; o total de cada pagamento é líquido de
// finance.payment_reversal.principal_restored (estorno devolve principal ao
// saldo). É soma simples, independente da ordem de paid_at/gravação. Espera a
// linha externa aliased `i` com (tenant_id, id) e devolve uma linha por
// pagamento da parcela. Consumida por ListInstallmentBalances, GetTitleBalance,
// ProjectCashFlow e installmentPrincipalBefore (prévia/baixa AR, AP e retomada).
const installmentPrincipalReductionSQL = `SELECT pay.installment_id,
       SUM(COALESCE(s.principal_paid + s.principal_written_off, pay.principal_amount)
           - COALESCE(rev.restored, 0)) AS total
FROM finance.payment pay
LEFT JOIN finance.settlement s ON s.tenant_id=pay.tenant_id AND s.payment_id=pay.id
LEFT JOIN LATERAL (
    SELECT SUM(r.principal_restored) AS restored
    FROM finance.payment_reversal r
    WHERE r.tenant_id=pay.tenant_id AND r.payment_id=pay.id
) rev ON true
WHERE pay.tenant_id=i.tenant_id AND pay.installment_id=i.id
GROUP BY pay.installment_id`

func (r *Repository) ListInstallmentBalances(ctx context.Context, titleID uuid.UUID, limit int) ([]InstallmentBalance, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result := []InstallmentBalance{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := requireTitleScopeOrEmpty(ctx, tx, tenantID, titleID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT i.id,i.tenant_id,i.title_id,i.number,i.amount::text,i.due_date,i.status,
			       COALESCE(p.paid,'0')::text, (i.amount - COALESCE(reduction.total,0))::text
			FROM finance.installment i
			LEFT JOIN (
				SELECT pay.installment_id, SUM(pay.amount - COALESCE(rev.reversed, 0)) AS paid
				FROM finance.payment pay
				JOIN finance.installment pi ON pi.id=pay.installment_id AND pi.tenant_id=pay.tenant_id
				LEFT JOIN LATERAL (
					SELECT SUM(r.payment_amount_reversed) AS reversed
					FROM finance.payment_reversal r
					WHERE r.tenant_id=pay.tenant_id AND r.payment_id=pay.id
				) rev ON true
				WHERE pay.tenant_id=$1 AND ($2='00000000-0000-0000-0000-000000000000'::uuid OR pi.title_id=$2)
				GROUP BY pay.installment_id
			) p ON p.installment_id=i.id
			LEFT JOIN LATERAL (`+installmentPrincipalReductionSQL+`) reduction ON reduction.installment_id=i.id
			WHERE i.tenant_id=$1 AND ($2='00000000-0000-0000-0000-000000000000'::uuid OR i.title_id=$2)
			ORDER BY i.number,i.id
			LIMIT $3`, tenantID, titleID, listLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item InstallmentBalance
			var amount, paid, balance string
			if err := rows.Scan(&item.ID, &item.TenantID, &item.TitleID, &item.Number, &amount, &item.DueDate, &item.Status, &paid, &balance); err != nil {
				return err
			}
			item.AmountCents, err = numericToCents(amount)
			if err != nil {
				return err
			}
			// PaidCents preserva a semântica legada (dinheiro recebido/pago em
			// caixa), líquido de estornos (ADR 0066 §4.2/§7.2); o saldo segue o
			// principal residual (ADR 0058 §1.1), que já desconta o principal
			// quitado via desconto, não só o dinheiro pago.
			item.PaidCents, err = numericToCents(paid)
			if err != nil {
				return err
			}
			item.BalanceCents, err = numericToCents(balance)
			if err != nil {
				return err
			}
			if item.BalanceCents < 0 {
				item.BalanceCents = 0
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar saldo das parcelas: %w", err)
	}
	return result, nil
}

func (r *Repository) GetTitleBalance(ctx context.Context, titleID uuid.UUID) (TitleBalance, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return TitleBalance{}, err
	}
	var amount, paid, balance string
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := requireTitleScope(ctx, tx, tenantID, titleID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `
			SELECT t.amount::text,
			       COALESCE((SELECT SUM(p.amount - COALESCE((
			                     SELECT SUM(r.payment_amount_reversed) FROM finance.payment_reversal r
			                     WHERE r.tenant_id=p.tenant_id AND r.payment_id=p.id),0))
			                 FROM finance.payment p
			                 JOIN finance.installment pi ON pi.tenant_id=p.tenant_id AND pi.id=p.installment_id
			                 WHERE p.tenant_id=t.tenant_id AND pi.title_id=t.id),0)::text,
			       COALESCE((SELECT SUM(i.amount - COALESCE(reduction.total,0))
			                 FROM finance.installment i
			                 LEFT JOIN LATERAL (`+installmentPrincipalReductionSQL+`) reduction ON reduction.installment_id=i.id
			                 WHERE i.tenant_id=t.tenant_id AND i.title_id=t.id),0)::text
			FROM finance.title t
			WHERE t.id=$1 AND t.tenant_id=$2`, titleID, tenantID).Scan(&amount, &paid, &balance)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return TitleBalance{}, ErrNotFound
	}
	if err != nil {
		return TitleBalance{}, fmt.Errorf("buscar saldo do título: %w", err)
	}
	result := TitleBalance{}
	result.AmountCents, err = numericToCents(amount)
	if err != nil {
		return TitleBalance{}, fmt.Errorf("converter título: %w", err)
	}
	result.PaidCents, err = numericToCents(paid)
	if err != nil {
		return TitleBalance{}, fmt.Errorf("converter pagamentos do título: %w", err)
	}
	// BalanceCents segue o principal residual (ADR 0058 §1.1): quitação com
	// desconto zera o saldo mesmo com dinheiro pago menor que o valor do
	// título. PaidCents preserva a semântica legada de dinheiro pago.
	result.BalanceCents, err = numericToCents(balance)
	if err != nil {
		return TitleBalance{}, fmt.Errorf("converter saldo do título: %w", err)
	}
	if result.BalanceCents < 0 {
		result.BalanceCents = 0
	}
	return result, nil
}

func (r *Repository) CreatePayment(ctx context.Context, payment Payment) (Payment, error) {
	if payment.IdempotencyKey == "" {
		payment.IdempotencyKey = "legacy:" + uuid.NewString()
	}
	return r.CreatePaymentIdempotent(ctx, payment.IdempotencyKey, payment)
}

func (r *Repository) CreatePaymentIdempotent(ctx context.Context, key string, payment Payment) (Payment, error) {
	tenantID, err := tenantFor(ctx, payment.TenantID)
	if err != nil {
		return Payment{}, err
	}
	if err := validateAmount(payment.AmountCents, true); err != nil {
		return Payment{}, err
	}
	key, err = idempotencyKey(key)
	if err != nil {
		return Payment{}, err
	}
	amount, err := centsToNumeric(payment.AmountCents)
	if err != nil {
		return Payment{}, err
	}
	payment.TenantID = tenantID
	payment.IdempotencyKey = key
	var result Payment
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockFinanceKey(ctx, tx, tenantID, "payment", key); err != nil {
			return err
		}
		if err := requireInstallmentScope(ctx, tx, tenantID, payment.InstallmentID); err != nil {
			return err
		}
		titleCompany, err := installmentCompanyID(ctx, tx, tenantID, payment.InstallmentID)
		if err != nil {
			return err
		}
		result, err = paymentByKey(ctx, tx, tenantID, key)
		if err == nil {
			if err := requirePaymentReferencesScope(ctx, tx, tenantID, result.CashSessionID, result.BankAccountID, titleCompany); err != nil {
				return err
			}
			if payment.CashSessionID != result.CashSessionID ||
				(payment.CashSessionID != uuid.Nil && !matchesLinkedPayment(payment, result)) {
				return ErrIdempotencyConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := requirePaymentReferencesScope(ctx, tx, tenantID, payment.CashSessionID, payment.BankAccountID, titleCompany); err != nil {
			return err
		}
		if payment.CashSessionID != uuid.Nil {
			if err := requireOpenCashSession(ctx, tx, tenantID, payment.CashSessionID); err != nil {
				return err
			}
		}
		result, err = scanPayment(tx.QueryRow(ctx, `
			INSERT INTO finance.payment (tenant_id,installment_id,bank_account_id,amount,principal_amount,paid_at,method,reference,idempotency_key,session_id)
			VALUES ($1,$2,$3,$4::numeric,$4::numeric,COALESCE(NULLIF($5::timestamptz,'0001-01-01 00:00:00+00'::timestamptz),now()),$6,$7,$8,$9)
			ON CONFLICT (tenant_id,idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING
			RETURNING `+paymentColumns, tenantID, payment.InstallmentID, optionalUUID(payment.BankAccountID), amount,
			payment.PaidAt, payment.Method, optionalString(payment.Reference), key, optionalUUID(payment.CashSessionID)))
		if errors.Is(err, pgx.ErrNoRows) {
			result, err = paymentByKey(ctx, tx, tenantID, key)
			if err == nil && (payment.CashSessionID != result.CashSessionID ||
				(payment.CashSessionID != uuid.Nil && !matchesLinkedPayment(payment, result))) {
				return ErrIdempotencyConflict
			}
		}
		return err
	})
	if err != nil {
		return Payment{}, fmt.Errorf("criar pagamento: %w", err)
	}
	return result, nil
}

const paymentColumns = `id,tenant_id,installment_id,COALESCE(bank_account_id,'00000000-0000-0000-0000-000000000000'::uuid),
	(amount * 100)::bigint,(principal_amount * 100)::bigint,paid_at,method,COALESCE(reference,''),idempotency_key,
	COALESCE(session_id,'00000000-0000-0000-0000-000000000000'::uuid),
	COALESCE(approval_id,'00000000-0000-0000-0000-000000000000'::uuid)`

func scanPayment(row pgx.Row) (Payment, error) {
	var item Payment
	err := row.Scan(&item.ID, &item.TenantID, &item.InstallmentID, &item.BankAccountID,
		&item.AmountCents, &item.PrincipalAmountCents, &item.PaidAt, &item.Method, &item.Reference, &item.IdempotencyKey, &item.CashSessionID,
		&item.ApprovalID)
	return item, err
}

func paymentByKey(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) (Payment, error) {
	return scanPayment(tx.QueryRow(ctx, `SELECT `+paymentColumns+
		` FROM finance.payment WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID, key))
}

func matchesLinkedPayment(input, stored Payment) bool {
	return input.InstallmentID == stored.InstallmentID && input.BankAccountID == stored.BankAccountID &&
		input.AmountCents == stored.AmountCents && input.Method == stored.Method && input.Reference == stored.Reference &&
		(input.PaidAt.IsZero() || input.PaidAt.Truncate(time.Microsecond).Equal(stored.PaidAt))
}

func (r *Repository) GetPaymentByIdempotencyKey(ctx context.Context, key string) (Payment, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return Payment{}, err
	}
	key, err = idempotencyKey(key)
	if err != nil {
		return Payment{}, err
	}
	var payment Payment
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		payment, err = paymentByKey(ctx, tx, tenantID, key)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Payment{}, ErrNotFound
	}
	if err != nil {
		return Payment{}, fmt.Errorf("buscar pagamento: %w", err)
	}
	return payment, nil
}

func (r *Repository) CreateCashSession(ctx context.Context, item CashSession) (CashSession, error) {
	tenantID, err := tenantFor(ctx, item.TenantID)
	if err != nil {
		return CashSession{}, err
	}
	amount, err := centsToNumeric(item.OpeningAmountCents)
	if err != nil {
		return CashSession{}, err
	}
	item.TenantID = tenantID
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		// Caminho de desenvolvimento sem ponto explícito usa o ponto 'legacy'
		// do tenant, criado pela migration 0062; a rota de produção exige
		// point_id (ADR 0058 §6.2).
		pointID := item.PointID
		if pointID == uuid.Nil {
			// Caminho de desenvolvimento sem ponto explícito usa o ponto
			// 'legacy' do tenant (criado sob demanda para tenants posteriores
			// à migration 0062); a rota de produção exige point_id
			// (ADR 0058 §6.2).
			lookupErr := tx.QueryRow(ctx, `SELECT id FROM finance.cash_point
				WHERE tenant_id=$1 AND code='legacy' AND company_id IS NULL`, tenantID).Scan(&pointID)
			if errors.Is(lookupErr, pgx.ErrNoRows) {
				if _, err := tx.Exec(ctx, `INSERT INTO finance.cash_point (tenant_id, company_id, code, name, status)
					VALUES ($1,NULL,'legacy','Caixa legado','active') ON CONFLICT DO NOTHING`, tenantID); err != nil {
					return err
				}
				lookupErr = tx.QueryRow(ctx, `SELECT id FROM finance.cash_point
					WHERE tenant_id=$1 AND code='legacy' AND company_id IS NULL`, tenantID).Scan(&pointID)
			}
			if lookupErr != nil {
				return lookupErr
			}
		}
		if _, err := requireCashPointScope(ctx, tx, tenantID, pointID); err != nil {
			return err
		}
		item, err = scanCashSession(tx.QueryRow(ctx, `INSERT INTO finance.cash_session
			(tenant_id,user_id,opening_amount,status,point_id,closed_at,expected_amount,counted_amount,difference_amount)
			VALUES ($1,$2,$3::numeric,$4,$5,CASE WHEN $4='closed' THEN now() END,
			        CASE WHEN $4='closed' THEN $3::numeric END, CASE WHEN $4='closed' THEN $3::numeric END,
			        CASE WHEN $4='closed' THEN 0 END) RETURNING `+cashSessionColumns,
			tenantID, optionalUUID(item.UserID), amount, item.Status, pointID))
		return err
	})
	if err != nil {
		return CashSession{}, fmt.Errorf("criar sessão de caixa: %w", err)
	}
	return item, nil
}
func (r *Repository) GetCashSessionByID(ctx context.Context, id uuid.UUID) (CashSession, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashSession{}, err
	}
	var item CashSession
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := requireCashSessionScope(ctx, tx, tenantID, id); err != nil {
			return err
		}
		var err error
		item, err = scanCashSession(tx.QueryRow(ctx, `SELECT `+cashSessionColumns+
			` FROM finance.cash_session WHERE id=$1 AND tenant_id=$2`, id, tenantID))
		return err
	})
	if err != nil {
		return CashSession{}, fmt.Errorf("buscar sessão de caixa: %w", err)
	}
	// Nome fora da transação (E4) e como enriquecimento opcional: falha do
	// Identity devolve a sessão sem nome, nunca erro de leitura.
	item.OpenedByName = r.appUserNameOrEmpty(ctx, tenantID, item.UserID, "cash_session_get")
	return item, nil
}
func (r *Repository) CreateCashMovement(ctx context.Context, item CashMovement) (CashMovement, error) {
	if item.IdempotencyKey == "" {
		item.IdempotencyKey = "legacy:" + uuid.NewString()
	}
	return r.CreateCashMovementIdempotent(ctx, item.IdempotencyKey, item)
}

func (r *Repository) CreateCashMovementIdempotent(ctx context.Context, key string, item CashMovement) (CashMovement, error) {
	return r.recordCashMovement(ctx, key, item, false)
}

func (r *Repository) RecordCashMovement(ctx context.Context, key string, item CashMovement) (CashMovement, error) {
	return r.recordCashMovement(ctx, key, item, true)
}

func (r *Repository) recordCashMovement(ctx context.Context, key string, item CashMovement, strictReplay bool) (CashMovement, error) {
	tenantID, err := tenantFor(ctx, item.TenantID)
	if err != nil {
		return CashMovement{}, err
	}
	if err := validateAmount(item.AmountCents, true); err != nil {
		return CashMovement{}, err
	}
	key, err = idempotencyKey(key)
	if err != nil {
		return CashMovement{}, err
	}
	amount, err := centsToNumeric(item.AmountCents)
	if err != nil {
		return CashMovement{}, err
	}
	item.TenantID = tenantID
	item.IdempotencyKey = key
	var result CashMovement
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := requireCashSessionScope(ctx, tx, tenantID, item.SessionID); err != nil {
			return err
		}
		if err := lockFinanceKey(ctx, tx, tenantID, "cash-movement", key); err != nil {
			return err
		}
		var err error
		result, err = cashMovementByKey(ctx, tx, tenantID, key)
		if err == nil {
			if _, err := requireCashSessionScope(ctx, tx, tenantID, result.SessionID); err != nil {
				return err
			}
			return checkCashMovementReplay(ctx, tx, tenantID, item, result, strictReplay)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := requireOpenCashSessionOwnedBy(ctx, tx, tenantID, item.SessionID, item.ActorUserID); err != nil {
			return err
		}
		result, err = scanCashMovement(tx.QueryRow(ctx, `INSERT INTO finance.cash_movement
			(tenant_id,session_id,kind,amount,reason,occurred_at,idempotency_key)
			VALUES ($1,$2,$3,$4::numeric,$5,COALESCE(NULLIF($6::timestamptz,'0001-01-01 00:00:00+00'::timestamptz),now()),$7)
			ON CONFLICT (tenant_id,idempotency_key) WHERE idempotency_key IS NOT NULL DO NOTHING RETURNING `+cashMovementColumns,
			tenantID, item.SessionID, item.Kind, amount, item.Reason, item.OccurredAt, key))
		if errors.Is(err, pgx.ErrNoRows) {
			result, err = cashMovementByKey(ctx, tx, tenantID, key)
			if err == nil {
				if _, err := requireCashSessionScope(ctx, tx, tenantID, result.SessionID); err != nil {
					return err
				}
				return checkCashMovementReplay(ctx, tx, tenantID, item, result, strictReplay)
			}
		}
		return err
	})
	if err != nil {
		return CashMovement{}, fmt.Errorf("criar movimento de caixa: %w", err)
	}
	return result, nil
}

// checkCashMovementReplay valida o replay de uma chave de idempotência já
// usada. Em modo estrito, um ator diferente de quem abriu a sessão recebe
// ErrCashSessionNotOpener (403), nunca o movimento já registrado por outra
// pessoa; só então os demais campos são comparados para detectar conflito.
func checkCashMovementReplay(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, input, stored CashMovement, strict bool) error {
	if strict {
		openedBy, err := sessionOwnerID(ctx, tx, tenantID, stored.SessionID)
		if err != nil {
			return err
		}
		if openedBy != input.ActorUserID {
			return ErrCashSessionNotOpener
		}
	}
	if strict && (input.SessionID != stored.SessionID || input.Kind != stored.Kind ||
		input.AmountCents != stored.AmountCents || input.Reason != stored.Reason ||
		(!input.OccurredAt.IsZero() && !input.OccurredAt.Truncate(time.Microsecond).Equal(stored.OccurredAt))) {
		return ErrIdempotencyConflict
	}
	return nil
}

func sessionOwnerID(ctx context.Context, tx pgx.Tx, tenantID, sessionID uuid.UUID) (uuid.UUID, error) {
	var openedBy uuid.UUID
	err := tx.QueryRow(ctx, `SELECT COALESCE(user_id, '00000000-0000-0000-0000-000000000000'::uuid)
		FROM finance.cash_session WHERE tenant_id=$1 AND id=$2`, tenantID, sessionID).Scan(&openedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	return openedBy, err
}

const cashMovementColumns = `id,tenant_id,session_id,kind,(amount * 100)::bigint,reason,occurred_at,COALESCE(idempotency_key,'')`

func scanCashMovement(row pgx.Row) (CashMovement, error) {
	var item CashMovement
	err := row.Scan(&item.ID, &item.TenantID, &item.SessionID, &item.Kind,
		&item.AmountCents, &item.Reason, &item.OccurredAt, &item.IdempotencyKey)
	return item, err
}

func cashMovementByKey(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) (CashMovement, error) {
	return scanCashMovement(tx.QueryRow(ctx, `SELECT `+cashMovementColumns+
		` FROM finance.cash_movement WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID, key))
}

func (r *Repository) GetCashMovementByIdempotencyKey(ctx context.Context, key string) (CashMovement, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return CashMovement{}, err
	}
	key, err = idempotencyKey(key)
	if err != nil {
		return CashMovement{}, err
	}
	var item CashMovement
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		item, err = cashMovementByKey(ctx, tx, tenantID, key)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return CashMovement{}, ErrNotFound
	}
	if err != nil {
		return CashMovement{}, fmt.Errorf("buscar movimento de caixa: %w", err)
	}
	return item, nil
}
func (r *Repository) ListCashMovements(ctx context.Context, sessionID uuid.UUID, limit int) ([]CashMovement, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result := []CashMovement{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := requireCashSessionScope(ctx, tx, tenantID, sessionID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT `+cashMovementColumns+` FROM finance.cash_movement WHERE tenant_id=$1 AND session_id=$2 ORDER BY occurred_at,id LIMIT $3`, tenantID, sessionID, listLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			item, err := scanCashMovement(rows)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar movimentos de caixa: %w", err)
	}
	return result, nil
}

func (r *Repository) CreateLedgerEntry(ctx context.Context, item LedgerEntry) (LedgerEntry, error) {
	tenantID, err := tenantFor(ctx, item.TenantID)
	if err != nil {
		return LedgerEntry{}, err
	}
	debit, err := centsToNumeric(item.DebitCents)
	if err != nil {
		return LedgerEntry{}, err
	}
	credit, err := centsToNumeric(item.CreditCents)
	if err != nil {
		return LedgerEntry{}, err
	}
	if (item.DebitCents == 0) == (item.CreditCents == 0) {
		return LedgerEntry{}, ErrInvalidAmount
	}
	item.TenantID = tenantID
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `INSERT INTO finance.ledger_entry (tenant_id,account_id,competence,debit,credit,source,source_id) VALUES ($1,$2,$3,$4::numeric,$5::numeric,$6,$7) RETURNING id`, tenantID, item.AccountID, item.Competence, debit, credit, item.Source, optionalUUID(item.SourceID)).Scan(&item.ID)
	})
	if err != nil {
		return LedgerEntry{}, fmt.Errorf("criar lançamento: %w", err)
	}
	return item, nil
}
func (r *Repository) ListLedgerEntries(ctx context.Context, accountID uuid.UUID, limit int) ([]LedgerEntry, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return nil, err
	}
	result := []LedgerEntry{}
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id,tenant_id,account_id,competence,debit::text,credit::text,source,COALESCE(source_id,'00000000-0000-0000-0000-000000000000'::uuid) FROM finance.ledger_entry WHERE tenant_id=$1 AND ($2='00000000-0000-0000-0000-000000000000'::uuid OR account_id=$2) ORDER BY competence,id LIMIT $3`, tenantID, accountID, listLimit(limit))
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item LedgerEntry
			var debit, credit string
			if err := rows.Scan(&item.ID, &item.TenantID, &item.AccountID, &item.Competence, &debit, &credit, &item.Source, &item.SourceID); err != nil {
				return err
			}
			item.DebitCents, err = numericToCents(debit)
			if err != nil {
				return err
			}
			item.CreditCents, err = numericToCents(credit)
			if err != nil {
				return err
			}
			result = append(result, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, fmt.Errorf("listar lançamentos: %w", err)
	}
	return result, nil
}
