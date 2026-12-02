// Package inventory implementa o estoque operacional do Amparius (ADR 0055).
//
// A fatia INV-01B (#142) entregou o schema (migration 0047). Esta fatia,
// INV-01C (#143), entrega os casos de uso Go: entrada manual, saída manual,
// ajuste de perda/vencimento, custo médio ponderado móvel por empresa+item,
// saída FEFO, idempotência por Idempotency-Key e o gancho de evento
// inventory.consumption.requested v1. Composição automática de kit, fiscal,
// OFX/CNAB, ledger e RBAC (#144-#146) ficam fora desta fatia.
package inventory

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var (
	// ErrNotFound indica referência de estoque ausente no tenant/empresa do contexto.
	ErrNotFound = errors.New("registro de estoque não encontrado")
	// ErrInvalidQuantity indica quantidade zero, negativa ou que não converte em inteiro.
	ErrInvalidQuantity = errors.New("quantidade de estoque inválida")
	// ErrTenantMismatch indica entidade de outro tenant no contexto.
	ErrTenantMismatch = errors.New("tenant do movimento diverge do contexto")
	// ErrInvalidIdempotencyKey indica Idempotency-Key ausente ou fora do limite.
	ErrInvalidIdempotencyKey = errors.New("Idempotency-Key inválida")
	// ErrIdempotencyConflict indica chave reutilizada com corpo diferente.
	ErrIdempotencyConflict = errors.New("Idempotency-Key reutilizada com conteúdo diferente")
	// ErrUnitCostRequired indica entrada manual sem preço (não pode corromper a média).
	ErrUnitCostRequired = errors.New("entrada manual exige unit_cost")
	// ErrReasonRequired indica saída manual ou ajuste sem motivo.
	ErrReasonRequired = errors.New("movimento exige reason")
	// ErrLotRequired indica item lot_tracked sem lote informado.
	ErrLotRequired = errors.New("item com lot_tracked exige lote")
	// ErrLotNotAllowed indica lote informado para item sem lot_tracked.
	ErrLotNotAllowed = errors.New("item sem lot_tracked não aceita lote")
	// ErrExpiryRequired indica item expiry_required sem validade no lote.
	ErrExpiryRequired = errors.New("item com expiry_required exige validade no lote")
	// ErrExpiryNotAllowed indica validade informada para item sem expiry_required.
	ErrExpiryNotAllowed = errors.New("item sem expiry_required não aceita validade no lote")
	// ErrItemSettingNotFound indica item sem configuração de estoque na empresa.
	ErrItemSettingNotFound = errors.New("item sem configuração de estoque na empresa")
	// ErrInsufficientBalance indica saldo insuficiente para saída/ajuste online.
	ErrInsufficientBalance = errors.New("saldo insuficiente para a saída")
	// ErrExpiredLot indica tentativa de consumir lote vencido na data da operação.
	ErrExpiredLot = errors.New("lote vencido na data da operação")
	// ErrZeroCostBasis indica entrada sobre base de saldo+quantidade igual a zero,
	// o que impediria calcular a nova média sem inventar um valor.
	ErrZeroCostBasis = errors.New("base de cálculo do custo médio é zero")
	// ErrSupplierRequired indica entrada manual sem fornecedor.
	ErrSupplierRequired = errors.New("entrada manual exige supplier_party_id")
	// ErrDocumentRequired indica entrada manual sem número de documento.
	ErrDocumentRequired = errors.New("entrada manual exige document_number")
)

// MovementKind identifica o tipo de movimento de estoque.
type MovementKind string

const (
	KindIn         MovementKind = "in"
	KindOut        MovementKind = "out"
	KindAdjustment MovementKind = "adjustment"
)

// Direction identifica o sentido físico do movimento.
type Direction string

const (
	DirectionIn  Direction = "in"
	DirectionOut Direction = "out"
)

// ItemSetting é a configuração de estoque de um catalog_item numa empresa.
type ItemSetting struct {
	ID, TenantID, CompanyID, CatalogItemID uuid.UUID
	LotTracked, ExpiryRequired, Active     bool
	PackFactor                             int
	UnitBase                               string
}

// Warehouse é um depósito de uma empresa (CNPJ).
type Warehouse struct {
	ID, TenantID, CompanyID uuid.UUID
	Code, Name              string
	Active                  bool
}

// StockLot é um lote de item, com validade opcional.
type StockLot struct {
	ID, TenantID, CompanyID, CatalogItemID uuid.UUID
	LotCode                                string
	ExpiresOn                              *time.Time
	CreatedAt                              time.Time
}

// StockMovement é o registro append-only de entrada/saída/ajuste.
type StockMovement struct {
	ID, TenantID, CompanyID, WarehouseID, CatalogItemID uuid.UUID
	LotID                                               uuid.UUID
	Kind                                                MovementKind
	Direction                                           Direction
	Quantity                                            int64
	UnitCostCents                                       int64
	HasUnitCost                                         bool
	CostCenterID                                        uuid.UUID
	SupplierPartyID                                     uuid.UUID
	DocumentNumber                                      string
	OccurredOn                                          time.Time
	Reason                                              string
	IdempotencyKey                                      string
	CreatedAt                                           time.Time
}

// ItemCost é o custo médio ponderado móvel por empresa+item.
type ItemCost struct {
	TenantID, CompanyID, CatalogItemID uuid.UUID
	AverageCostCents                   int64
	UpdatedAt                          time.Time
}

// StockBalance é o saldo por depósito+item(+lote).
type StockBalance struct {
	TenantID, CompanyID, WarehouseID, CatalogItemID uuid.UUID
	LotID                                           uuid.UUID
	Quantity                                        int64
}

// EntryRequest é a entrada manual (ADR 0055 decisão 4): fornecedor, documento,
// data e preço obrigatórios; fator de embalagem aplicado antes de gravar.
type EntryRequest struct {
	WarehouseID     uuid.UUID
	CatalogItemID   uuid.UUID
	LotCode         string // obrigatório quando o item é lot_tracked
	ExpiresOn       *time.Time
	PackQuantity    int64 // quantidade em unidades de compra; convertida por pack_factor
	UnitCostCents   int64
	SupplierPartyID uuid.UUID
	DocumentNumber  string
	OccurredOn      time.Time
	CostCenterID    uuid.UUID
	IdempotencyKey  string
}

// ExitRequest é a saída manual (ADR 0055 decisão 5): motivo obrigatório na
// jornada online; quantidade já em unidade base, consumida por FEFO quando o
// item é lot_tracked.
type ExitRequest struct {
	WarehouseID    uuid.UUID
	CatalogItemID  uuid.UUID
	Quantity       int64
	Reason         string
	OccurredOn     time.Time
	CostCenterID   uuid.UUID
	IdempotencyKey string
}

// AdjustmentRequest é o ajuste de perda/vencimento: motivo sempre obrigatório,
// direção explícita (ganho ou perda).
type AdjustmentRequest struct {
	WarehouseID    uuid.UUID
	CatalogItemID  uuid.UUID
	LotCode        string
	Direction      Direction
	Quantity       int64
	Reason         string
	OccurredOn     time.Time
	CostCenterID   uuid.UUID
	IdempotencyKey string
}

// ConsumptionRequest é o gancho de evento para consumo automático por serviço
// (ADR 0055 decisão 5): a composição de kit e a baixa automática ficam para a
// fatia de floricultura; esta fatia só registra e publica o pedido.
type ConsumptionRequest struct {
	WarehouseID    uuid.UUID
	CatalogItemID  uuid.UUID
	Quantity       int64
	ReferenceType  string // ex.: "funeral.service_order"
	ReferenceID    uuid.UUID
	IdempotencyKey string
}

// EventAppender permite manter o movimento e o evento de outbox na mesma
// transação (atomicidade), seguindo o padrão do módulo funeral.
type EventAppender interface {
	AppendTx(context.Context, pgx.Tx, outbox.Event) (outbox.Event, error)
}

type Repository struct {
	database   *db.DB
	eventStore EventAppender
}

func NewRepository(database *db.DB, eventStore EventAppender) (*Repository, error) {
	if database == nil {
		return nil, errors.New("banco de estoque nulo")
	}
	if eventStore == nil {
		return nil, errors.New("outbox do estoque nulo")
	}
	return &Repository{database: database, eventStore: eventStore}, nil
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

func idempotencyKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len([]rune(value)) > 200 {
		return "", ErrInvalidIdempotencyKey
	}
	return value, nil
}

// lockInventoryKey serializa submissões da mesma chave antes de qualquer
// leitura de saldo/custo que dependa de estado mutável (mesmo padrão do
// financeiro: pg_advisory_xact_lock + unicidade em repouso).
func lockInventoryKey(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, operation, key string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, operation+":"+tenantID.String()+":"+key)
	return err
}

func centsToNumeric(cents int64) (string, error) {
	if cents == math.MinInt64 {
		return "", ErrInvalidQuantity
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
		return 0, ErrInvalidQuantity
	}
	negative := strings.HasPrefix(value, "-")
	value = strings.TrimPrefix(value, "-")
	if value == "" || strings.HasPrefix(value, "+") {
		return 0, ErrInvalidQuantity
	}
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" {
		return 0, ErrInvalidQuantity
	}
	frac := "00"
	if len(parts) == 2 {
		frac = parts[1]
		if len(frac) > 2 {
			return 0, ErrInvalidQuantity
		}
	}
	frac += strings.Repeat("0", 2-len(frac))
	whole, err := strconv.ParseUint(parts[0], 10, 64)
	if err != nil {
		return 0, ErrInvalidQuantity
	}
	fraction, err := strconv.ParseUint(frac, 10, 64)
	if err != nil {
		return 0, ErrInvalidQuantity
	}
	if whole > uint64(math.MaxInt64)/100 || whole*100 > uint64(math.MaxInt64)-fraction {
		return 0, ErrInvalidQuantity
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

// weightedAverageCents calcula a nova média ponderada móvel em centavos, com
// arredondamento comercial (half up) em centavos, conforme ADR 0055 §4. A
// base é o saldo da empresa inteira (todos os depósitos e lotes), nunca só o
// depósito do movimento.
func weightedAverageCents(previousAverageCents, previousBalance, incomingQuantity, incomingUnitCostCents int64) (int64, error) {
	basis := previousBalance + incomingQuantity
	if basis == 0 {
		return 0, ErrZeroCostBasis
	}
	// numerator em centavos*unidades; divide pela base e arredonda half up.
	numerator := previousAverageCents*previousBalance + incomingUnitCostCents*incomingQuantity
	negative := (numerator < 0) != (basis < 0)
	absNumerator, absBasis := numerator, basis
	if absNumerator < 0 {
		absNumerator = -absNumerator
	}
	if absBasis < 0 {
		absBasis = -absBasis
	}
	result := (absNumerator + absBasis/2) / absBasis
	if negative {
		result = -result
	}
	return result, nil
}
