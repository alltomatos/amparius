package inventory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrLotExpiryMismatch indica que o lote informado já existe com validade
// diferente da enviada: o lote é identificado pelo código, não pode ter duas
// validades.
var ErrLotExpiryMismatch = errors.New("lote existente com validade diferente da informada")

func requireContext(ctx context.Context) (tenantID, companyID uuid.UUID, err error) {
	tenantID, err = db.TenantFromContext(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	companyID, err = db.CompanyFromContext(ctx)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return tenantID, companyID, nil
}

// RecordEntry registra uma entrada manual: fornecedor, documento, data e
// preço são obrigatórios (ADR 0055 §5); o fator de embalagem é aplicado antes
// de gravar; a média ponderada móvel é recalculada sobre o saldo da empresa
// inteira. Replay da mesma Idempotency-Key devolve o movimento original;
// chave reutilizada com corpo diferente falha com ErrIdempotencyConflict.
func (r *Repository) RecordEntry(ctx context.Context, req EntryRequest) (StockMovement, error) {
	tenantID, companyID, err := requireContext(ctx)
	if err != nil {
		return StockMovement{}, err
	}
	key, err := idempotencyKey(req.IdempotencyKey)
	if err != nil {
		return StockMovement{}, err
	}
	if req.SupplierPartyID == uuid.Nil {
		return StockMovement{}, ErrSupplierRequired
	}
	if strings.TrimSpace(req.DocumentNumber) == "" {
		return StockMovement{}, ErrDocumentRequired
	}
	if req.OccurredOn.IsZero() {
		return StockMovement{}, fmt.Errorf("%w: occurred_on obrigatório", ErrInvalidQuantity)
	}
	if req.PackQuantity <= 0 {
		return StockMovement{}, ErrInvalidQuantity
	}
	// Entrada manual sem preço não pode corromper a média: falha explícita.
	if req.UnitCostCents <= 0 {
		return StockMovement{}, ErrUnitCostRequired
	}

	var result StockMovement
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockInventoryKey(ctx, tx, tenantID, "inventory-movement", key); err != nil {
			return err
		}
		existing, err := movementByKey(ctx, tx, tenantID, key)
		if err == nil {
			if !entryMatchesReplay(req, existing) {
				return ErrIdempotencyConflict
			}
			result = existing
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		setting, err := getItemSetting(ctx, tx, tenantID, companyID, req.CatalogItemID)
		if err != nil {
			return err
		}
		if !setting.Active {
			return fmt.Errorf("%w: item inativo para estoque", ErrItemSettingNotFound)
		}

		baseQuantity := req.PackQuantity * int64(setting.PackFactor)
		if setting.PackFactor != 0 && baseQuantity/int64(setting.PackFactor) != req.PackQuantity {
			return ErrInvalidQuantity
		}

		lotID, err := resolveEntryLot(ctx, tx, tenantID, companyID, setting, req.CatalogItemID, req.LotCode, req.ExpiresOn)
		if err != nil {
			return err
		}

		totalBalance, err := lockCompanyItemBalance(ctx, tx, tenantID, companyID, req.CatalogItemID)
		if err != nil {
			return err
		}
		previousAverage, err := lockItemCost(ctx, tx, tenantID, companyID, req.CatalogItemID)
		if err != nil {
			return err
		}
		newAverage, err := weightedAverageCents(previousAverage, totalBalance, baseQuantity, req.UnitCostCents)
		if err != nil {
			return err
		}
		if err := upsertItemCost(ctx, tx, tenantID, companyID, req.CatalogItemID, newAverage); err != nil {
			return err
		}
		if err := adjustBalance(ctx, tx, tenantID, companyID, req.WarehouseID, req.CatalogItemID, lotID, baseQuantity); err != nil {
			return err
		}

		unitCost := req.UnitCostCents
		movement := StockMovement{
			TenantID: tenantID, CompanyID: companyID, WarehouseID: req.WarehouseID,
			CatalogItemID: req.CatalogItemID, LotID: lotID, Kind: KindIn, Direction: DirectionIn,
			Quantity: baseQuantity, UnitCostCents: unitCost, HasUnitCost: true,
			CostCenterID: req.CostCenterID, SupplierPartyID: req.SupplierPartyID,
			DocumentNumber: req.DocumentNumber, OccurredOn: req.OccurredOn, IdempotencyKey: key,
		}
		result, err = insertMovement(ctx, tx, movement)
		return err
	})
	if err != nil {
		return StockMovement{}, err
	}
	return result, nil
}

func entryMatchesReplay(req EntryRequest, stored StockMovement) bool {
	return stored.Kind == KindIn && stored.WarehouseID == req.WarehouseID &&
		stored.CatalogItemID == req.CatalogItemID && stored.SupplierPartyID == req.SupplierPartyID &&
		stored.DocumentNumber == req.DocumentNumber && stored.CostCenterID == req.CostCenterID &&
		stored.OccurredOn.UTC().Format("2006-01-02") == req.OccurredOn.UTC().Format("2006-01-02") &&
		stored.UnitCostCents == req.UnitCostCents
}

// RecordExit registra uma saída manual. Online, exige reason e bloqueia saldo
// insuficiente antes de gravar qualquer coisa; usa a média vigente só para
// registro no movimento, sem alterá-la. Item lot_tracked consome por FEFO
// (validade ascendente, created_at, id), nunca um lote vencido na data da
// operação.
func (r *Repository) RecordExit(ctx context.Context, req ExitRequest) (StockMovement, error) {
	tenantID, companyID, err := requireContext(ctx)
	if err != nil {
		return StockMovement{}, err
	}
	key, err := idempotencyKey(req.IdempotencyKey)
	if err != nil {
		return StockMovement{}, err
	}
	if strings.TrimSpace(req.Reason) == "" {
		return StockMovement{}, ErrReasonRequired
	}
	if req.Quantity <= 0 {
		return StockMovement{}, ErrInvalidQuantity
	}
	if req.OccurredOn.IsZero() {
		return StockMovement{}, fmt.Errorf("%w: occurred_on obrigatório", ErrInvalidQuantity)
	}

	var result StockMovement
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockInventoryKey(ctx, tx, tenantID, "inventory-movement", key); err != nil {
			return err
		}
		existing, err := movementByKey(ctx, tx, tenantID, key)
		if err == nil {
			if !exitMatchesReplay(req, existing) {
				return ErrIdempotencyConflict
			}
			result = existing
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		setting, err := getItemSetting(ctx, tx, tenantID, companyID, req.CatalogItemID)
		if err != nil {
			return err
		}

		var lotID uuid.UUID
		if setting.LotTracked {
			lotID, err = pickFefoLot(ctx, tx, tenantID, companyID, req.WarehouseID, req.CatalogItemID, req.Quantity, req.OccurredOn)
			if err != nil {
				return err
			}
			if err := decrementBalance(ctx, tx, tenantID, req.WarehouseID, req.CatalogItemID, lotID, req.Quantity); err != nil {
				return err
			}
		} else {
			if err := decrementBalance(ctx, tx, tenantID, req.WarehouseID, req.CatalogItemID, uuid.Nil, req.Quantity); err != nil {
				return err
			}
		}

		currentAverage, err := readItemCost(ctx, tx, tenantID, companyID, req.CatalogItemID)
		if err != nil {
			return err
		}

		movement := StockMovement{
			TenantID: tenantID, CompanyID: companyID, WarehouseID: req.WarehouseID,
			CatalogItemID: req.CatalogItemID, LotID: lotID, Kind: KindOut, Direction: DirectionOut,
			Quantity: req.Quantity, UnitCostCents: currentAverage, HasUnitCost: true,
			CostCenterID: req.CostCenterID, Reason: req.Reason, OccurredOn: req.OccurredOn,
			IdempotencyKey: key,
		}
		result, err = insertMovement(ctx, tx, movement)
		return err
	})
	if err != nil {
		return StockMovement{}, err
	}
	return result, nil
}

func exitMatchesReplay(req ExitRequest, stored StockMovement) bool {
	return stored.Kind == KindOut && stored.WarehouseID == req.WarehouseID &&
		stored.CatalogItemID == req.CatalogItemID && stored.Quantity == req.Quantity &&
		stored.Reason == req.Reason && stored.CostCenterID == req.CostCenterID &&
		stored.OccurredOn.UTC().Format("2006-01-02") == req.OccurredOn.UTC().Format("2006-01-02")
}

// RecordAdjustment registra perda/vencimento (ou achado de estoque), sempre
// com motivo. Usa a média vigente sem alterá-la; nunca recalcula para trás.
func (r *Repository) RecordAdjustment(ctx context.Context, req AdjustmentRequest) (StockMovement, error) {
	tenantID, companyID, err := requireContext(ctx)
	if err != nil {
		return StockMovement{}, err
	}
	key, err := idempotencyKey(req.IdempotencyKey)
	if err != nil {
		return StockMovement{}, err
	}
	if strings.TrimSpace(req.Reason) == "" {
		return StockMovement{}, ErrReasonRequired
	}
	if req.Quantity <= 0 {
		return StockMovement{}, ErrInvalidQuantity
	}
	if req.Direction != DirectionIn && req.Direction != DirectionOut {
		return StockMovement{}, fmt.Errorf("%w: direction deve ser in ou out", ErrInvalidQuantity)
	}
	if req.OccurredOn.IsZero() {
		return StockMovement{}, fmt.Errorf("%w: occurred_on obrigatório", ErrInvalidQuantity)
	}

	var result StockMovement
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockInventoryKey(ctx, tx, tenantID, "inventory-movement", key); err != nil {
			return err
		}
		existing, err := movementByKey(ctx, tx, tenantID, key)
		if err == nil {
			if !adjustmentMatchesReplay(req, existing) {
				return ErrIdempotencyConflict
			}
			result = existing
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		setting, err := getItemSetting(ctx, tx, tenantID, companyID, req.CatalogItemID)
		if err != nil {
			return err
		}

		var lotID uuid.UUID
		if setting.LotTracked {
			if strings.TrimSpace(req.LotCode) == "" {
				return ErrLotRequired
			}
			lotID, err = findLotByCode(ctx, tx, tenantID, companyID, req.CatalogItemID, req.LotCode)
			if err != nil {
				return err
			}
		} else if strings.TrimSpace(req.LotCode) != "" {
			return ErrLotNotAllowed
		}

		delta := req.Quantity
		if req.Direction == DirectionOut {
			if err := decrementBalance(ctx, tx, tenantID, req.WarehouseID, req.CatalogItemID, lotID, req.Quantity); err != nil {
				return err
			}
		} else {
			if err := adjustBalance(ctx, tx, tenantID, companyID, req.WarehouseID, req.CatalogItemID, lotID, delta); err != nil {
				return err
			}
		}

		currentAverage, err := readItemCost(ctx, tx, tenantID, companyID, req.CatalogItemID)
		if err != nil {
			return err
		}

		movement := StockMovement{
			TenantID: tenantID, CompanyID: companyID, WarehouseID: req.WarehouseID,
			CatalogItemID: req.CatalogItemID, LotID: lotID, Kind: KindAdjustment, Direction: req.Direction,
			Quantity: req.Quantity, UnitCostCents: currentAverage, HasUnitCost: true,
			CostCenterID: req.CostCenterID, Reason: req.Reason, OccurredOn: req.OccurredOn,
			IdempotencyKey: key,
		}
		result, err = insertMovement(ctx, tx, movement)
		return err
	})
	if err != nil {
		return StockMovement{}, err
	}
	return result, nil
}

func adjustmentMatchesReplay(req AdjustmentRequest, stored StockMovement) bool {
	return stored.Kind == KindAdjustment && stored.WarehouseID == req.WarehouseID &&
		stored.CatalogItemID == req.CatalogItemID && stored.Quantity == req.Quantity &&
		stored.Direction == req.Direction && stored.Reason == req.Reason &&
		stored.CostCenterID == req.CostCenterID &&
		stored.OccurredOn.UTC().Format("2006-01-02") == req.OccurredOn.UTC().Format("2006-01-02")
}

// RequestConsumption publica o gancho de evento inventory.consumption.requested
// v1 (ADR 0055 §5). A composição automática de kit e a baixa efetiva do
// estoque ficam para a fatia de floricultura: esta fatia só registra o pedido
// de consumo de forma idempotente e assíncrona via outbox.
func (r *Repository) RequestConsumption(ctx context.Context, req ConsumptionRequest) (outbox.Event, error) {
	tenantID, companyID, err := requireContext(ctx)
	if err != nil {
		return outbox.Event{}, err
	}
	if req.Quantity <= 0 {
		return outbox.Event{}, ErrInvalidQuantity
	}
	if req.WarehouseID == uuid.Nil || req.CatalogItemID == uuid.Nil {
		return outbox.Event{}, fmt.Errorf("%w: warehouse_id/catalog_item_id obrigatórios", ErrInvalidQuantity)
	}
	referenceType := strings.TrimSpace(req.ReferenceType)
	if referenceType == "" || req.ReferenceID == uuid.Nil {
		return outbox.Event{}, fmt.Errorf("%w: reference_type/reference_id obrigatórios", ErrInvalidQuantity)
	}
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		req.IdempotencyKey = consumptionIdempotencyKey(req)
	}
	key, err := idempotencyKey(req.IdempotencyKey)
	if err != nil {
		return outbox.Event{}, err
	}

	payload, err := json.Marshal(map[string]any{
		"warehouse_id":    req.WarehouseID,
		"catalog_item_id": req.CatalogItemID,
		"quantity":        req.Quantity,
		"reference_type":  referenceType,
		"reference_id":    req.ReferenceID,
		"company_id":      companyID,
	})
	if err != nil {
		return outbox.Event{}, fmt.Errorf("serializar evento de consumo: %w", err)
	}

	var result outbox.Event
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		result, err = r.eventStore.AppendTx(ctx, tx, outbox.Event{
			TenantID:       tenantID,
			AggregateType:  "inventory.consumption_request",
			AggregateID:    req.ReferenceID,
			EventType:      "inventory.consumption.requested",
			Version:        1,
			Payload:        payload,
			IdempotencyKey: key,
		})
		return err
	})
	if err != nil {
		return outbox.Event{}, fmt.Errorf("publicar pedido de consumo: %w", err)
	}
	return result, nil
}

// GetMovementByID devolve o movimento do tenant/empresa do contexto.
func (r *Repository) GetMovementByID(ctx context.Context, id uuid.UUID) (StockMovement, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return StockMovement{}, err
	}
	var result StockMovement
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		result, err = scanMovement(tx.QueryRow(ctx, `SELECT `+movementColumns+` FROM inventory.stock_movement WHERE tenant_id=$1 AND id=$2`, tenantID, id))
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return StockMovement{}, ErrNotFound
	}
	if err != nil {
		return StockMovement{}, fmt.Errorf("buscar movimento: %w", err)
	}
	return result, nil
}

// GetMovementByIdempotencyKey devolve o movimento pela chave de idempotência.
func (r *Repository) GetMovementByIdempotencyKey(ctx context.Context, key string) (StockMovement, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return StockMovement{}, err
	}
	key, err = idempotencyKey(key)
	if err != nil {
		return StockMovement{}, err
	}
	var result StockMovement
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		result, err = movementByKey(ctx, tx, tenantID, key)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return StockMovement{}, ErrNotFound
	}
	if err != nil {
		return StockMovement{}, fmt.Errorf("buscar movimento por idempotency key: %w", err)
	}
	return result, nil
}

// GetBalance devolve o saldo de um item num depósito (sem lote informado,
// devolve o saldo da linha sem lote).
func (r *Repository) GetBalance(ctx context.Context, warehouseID, catalogItemID, lotID uuid.UUID) (int64, error) {
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		return 0, err
	}
	var quantity int64
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT quantity FROM inventory.stock_balance
			WHERE tenant_id=$1 AND warehouse_id=$2 AND catalog_item_id=$3 AND lot_id IS NOT DISTINCT FROM $4`,
			tenantID, warehouseID, catalogItemID, optionalUUID(lotID)).Scan(&quantity)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("buscar saldo: %w", err)
	}
	return quantity, nil
}

// GetItemCostCents devolve a média ponderada vigente de empresa+item, em
// centavos; devolve 0 quando o item nunca teve entrada.
func (r *Repository) GetItemCostCents(ctx context.Context, catalogItemID uuid.UUID) (int64, error) {
	tenantID, companyID, err := requireContext(ctx)
	if err != nil {
		return 0, err
	}
	var cents int64
	err = r.database.WithTenantTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		var readErr error
		cents, readErr = readItemCost(ctx, tx, tenantID, companyID, catalogItemID)
		return readErr
	})
	if err != nil {
		return 0, fmt.Errorf("buscar custo médio: %w", err)
	}
	return cents, nil
}

// --- acesso a dados interno (SQL explícito, sem ORM; AGENTS.md §3) ---

func getItemSetting(ctx context.Context, tx pgx.Tx, tenantID, companyID, catalogItemID uuid.UUID) (ItemSetting, error) {
	var setting ItemSetting
	err := tx.QueryRow(ctx, `SELECT id, tenant_id, company_id, catalog_item_id, lot_tracked, expiry_required, pack_factor, unit_base, active
		FROM inventory.item_setting WHERE tenant_id=$1 AND company_id=$2 AND catalog_item_id=$3`,
		tenantID, companyID, catalogItemID).Scan(&setting.ID, &setting.TenantID, &setting.CompanyID, &setting.CatalogItemID,
		&setting.LotTracked, &setting.ExpiryRequired, &setting.PackFactor, &setting.UnitBase, &setting.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return ItemSetting{}, ErrItemSettingNotFound
	}
	if err != nil {
		return ItemSetting{}, err
	}
	return setting, nil
}

func resolveEntryLot(ctx context.Context, tx pgx.Tx, tenantID, companyID uuid.UUID, setting ItemSetting, catalogItemID uuid.UUID, lotCode string, expiresOn *time.Time) (uuid.UUID, error) {
	lotCode = strings.TrimSpace(lotCode)
	if !setting.LotTracked {
		if lotCode != "" {
			return uuid.Nil, ErrLotNotAllowed
		}
		if expiresOn != nil {
			return uuid.Nil, ErrExpiryNotAllowed
		}
		return uuid.Nil, nil
	}
	if lotCode == "" {
		return uuid.Nil, ErrLotRequired
	}
	if setting.ExpiryRequired && expiresOn == nil {
		return uuid.Nil, ErrExpiryRequired
	}
	if !setting.ExpiryRequired && expiresOn != nil {
		return uuid.Nil, ErrExpiryNotAllowed
	}

	var lotID uuid.UUID
	var storedExpiry *time.Time
	err := tx.QueryRow(ctx, `SELECT id, expires_on FROM inventory.stock_lot
		WHERE tenant_id=$1 AND company_id=$2 AND catalog_item_id=$3 AND lot_code=$4`,
		tenantID, companyID, catalogItemID, lotCode).Scan(&lotID, &storedExpiry)
	if err == nil {
		if !sameDate(storedExpiry, expiresOn) {
			return uuid.Nil, ErrLotExpiryMismatch
		}
		return lotID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}

	err = tx.QueryRow(ctx, `INSERT INTO inventory.stock_lot (tenant_id, company_id, catalog_item_id, lot_code, expires_on)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenantID, companyID, catalogItemID, lotCode, expiresOn).Scan(&lotID)
	if err != nil {
		return uuid.Nil, err
	}
	return lotID, nil
}

func sameDate(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.UTC().Format("2006-01-02") == b.UTC().Format("2006-01-02")
}

func findLotByCode(ctx context.Context, tx pgx.Tx, tenantID, companyID, catalogItemID uuid.UUID, lotCode string) (uuid.UUID, error) {
	var lotID uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM inventory.stock_lot
		WHERE tenant_id=$1 AND company_id=$2 AND catalog_item_id=$3 AND lot_code=$4`,
		tenantID, companyID, catalogItemID, strings.TrimSpace(lotCode)).Scan(&lotID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	return lotID, nil
}

// pickFefoLot seleciona, sob FOR UPDATE, o lote mais antigo por validade que
// tenha saldo suficiente no depósito, nunca um lote vencido na data da
// operação (ADR 0055 §3).
func pickFefoLot(ctx context.Context, tx pgx.Tx, tenantID, companyID, warehouseID, catalogItemID uuid.UUID, quantity int64, occurredOn time.Time) (uuid.UUID, error) {
	var lotID uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT l.id
		FROM inventory.stock_lot l
		JOIN inventory.stock_balance b
			ON b.tenant_id = l.tenant_id AND b.warehouse_id = $4
			AND b.catalog_item_id = l.catalog_item_id AND b.lot_id = l.id
		WHERE l.tenant_id = $1 AND l.company_id = $2 AND l.catalog_item_id = $3
			AND (l.expires_on IS NULL OR l.expires_on >= $5::date)
			AND b.quantity >= $6
		ORDER BY l.expires_on ASC NULLS LAST, l.created_at ASC, l.id ASC
		LIMIT 1
		FOR UPDATE OF b`,
		tenantID, companyID, catalogItemID, warehouseID, occurredOn, quantity).Scan(&lotID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrInsufficientBalance
	}
	if err != nil {
		return uuid.Nil, err
	}
	return lotID, nil
}

func lockCompanyItemBalance(ctx context.Context, tx pgx.Tx, tenantID, companyID, catalogItemID uuid.UUID) (int64, error) {
	rows, err := tx.Query(ctx, `SELECT quantity FROM inventory.stock_balance
		WHERE tenant_id=$1 AND company_id=$2 AND catalog_item_id=$3 FOR UPDATE`,
		tenantID, companyID, catalogItemID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var total int64
	for rows.Next() {
		var quantity int64
		if err := rows.Scan(&quantity); err != nil {
			return 0, err
		}
		total += quantity
	}
	return total, rows.Err()
}

func lockItemCost(ctx context.Context, tx pgx.Tx, tenantID, companyID, catalogItemID uuid.UUID) (int64, error) {
	var average string
	err := tx.QueryRow(ctx, `SELECT average_cost::text FROM inventory.item_cost
		WHERE tenant_id=$1 AND company_id=$2 AND catalog_item_id=$3 FOR UPDATE`,
		tenantID, companyID, catalogItemID).Scan(&average)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return numericToCents(average)
}

func readItemCost(ctx context.Context, tx pgx.Tx, tenantID, companyID, catalogItemID uuid.UUID) (int64, error) {
	var average string
	err := tx.QueryRow(ctx, `SELECT average_cost::text FROM inventory.item_cost
		WHERE tenant_id=$1 AND company_id=$2 AND catalog_item_id=$3`,
		tenantID, companyID, catalogItemID).Scan(&average)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return numericToCents(average)
}

func upsertItemCost(ctx context.Context, tx pgx.Tx, tenantID, companyID, catalogItemID uuid.UUID, averageCents int64) error {
	average, err := centsToNumeric(averageCents)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO inventory.item_cost (tenant_id, company_id, catalog_item_id, average_cost)
		VALUES ($1,$2,$3,$4::numeric)
		ON CONFLICT (tenant_id, company_id, catalog_item_id)
		DO UPDATE SET average_cost=$4::numeric, updated_at=now()`,
		tenantID, companyID, catalogItemID, average)
	return err
}

func adjustBalance(ctx context.Context, tx pgx.Tx, tenantID, companyID, warehouseID, catalogItemID, lotID uuid.UUID, delta int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO inventory.stock_balance (tenant_id, company_id, warehouse_id, catalog_item_id, lot_id, quantity)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id, warehouse_id, catalog_item_id, lot_id)
		DO UPDATE SET quantity = inventory.stock_balance.quantity + $6, updated_at = now()`,
		tenantID, companyID, warehouseID, catalogItemID, optionalUUID(lotID), delta)
	return err
}

// decrementBalance bloqueia a linha de saldo e recusa saída que deixaria o
// saldo negativo antes de gravar qualquer coisa (jornada online, ADR 0055 §7).
func decrementBalance(ctx context.Context, tx pgx.Tx, tenantID, warehouseID, catalogItemID, lotID uuid.UUID, quantity int64) error {
	var current int64
	err := tx.QueryRow(ctx, `SELECT quantity FROM inventory.stock_balance
		WHERE tenant_id=$1 AND warehouse_id=$2 AND catalog_item_id=$3 AND lot_id IS NOT DISTINCT FROM $4
		FOR UPDATE`, tenantID, warehouseID, catalogItemID, optionalUUID(lotID)).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrInsufficientBalance
	}
	if err != nil {
		return err
	}
	if current < quantity {
		return ErrInsufficientBalance
	}
	_, err = tx.Exec(ctx, `UPDATE inventory.stock_balance SET quantity = quantity - $1, updated_at = now()
		WHERE tenant_id=$2 AND warehouse_id=$3 AND catalog_item_id=$4 AND lot_id IS NOT DISTINCT FROM $5`,
		quantity, tenantID, warehouseID, catalogItemID, optionalUUID(lotID))
	return err
}

const movementColumns = `id, tenant_id, company_id, warehouse_id, catalog_item_id,
	COALESCE(lot_id, '00000000-0000-0000-0000-000000000000'::uuid),
	kind, direction, quantity, unit_cost::text, (unit_cost IS NOT NULL),
	COALESCE(cost_center_id, '00000000-0000-0000-0000-000000000000'::uuid),
	COALESCE(supplier_party_id, '00000000-0000-0000-0000-000000000000'::uuid),
	COALESCE(document_number, ''), occurred_on, COALESCE(reason, ''), idempotency_key, created_at`

func scanMovement(row pgx.Row) (StockMovement, error) {
	var item StockMovement
	var unitCost *string
	if err := row.Scan(&item.ID, &item.TenantID, &item.CompanyID, &item.WarehouseID, &item.CatalogItemID,
		&item.LotID, &item.Kind, &item.Direction, &item.Quantity, &unitCost, &item.HasUnitCost,
		&item.CostCenterID, &item.SupplierPartyID, &item.DocumentNumber, &item.OccurredOn, &item.Reason,
		&item.IdempotencyKey, &item.CreatedAt); err != nil {
		return StockMovement{}, err
	}
	if unitCost != nil {
		cents, err := numericToCents(*unitCost)
		if err != nil {
			return StockMovement{}, err
		}
		item.UnitCostCents = cents
	}
	return item, nil
}

func movementByKey(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string) (StockMovement, error) {
	return scanMovement(tx.QueryRow(ctx, `SELECT `+movementColumns+` FROM inventory.stock_movement WHERE tenant_id=$1 AND idempotency_key=$2`, tenantID, key))
}

func insertMovement(ctx context.Context, tx pgx.Tx, movement StockMovement) (StockMovement, error) {
	var unitCost any
	if movement.HasUnitCost {
		value, err := centsToNumeric(movement.UnitCostCents)
		if err != nil {
			return StockMovement{}, err
		}
		unitCost = value
	}
	row := tx.QueryRow(ctx, `INSERT INTO inventory.stock_movement
		(tenant_id, company_id, warehouse_id, catalog_item_id, lot_id, kind, direction, quantity,
		 unit_cost, cost_center_id, supplier_party_id, document_number, occurred_on, reason, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::numeric,$10,$11,$12,$13,$14,$15)
		RETURNING `+movementColumns,
		movement.TenantID, movement.CompanyID, movement.WarehouseID, movement.CatalogItemID,
		optionalUUID(movement.LotID), string(movement.Kind), string(movement.Direction), movement.Quantity,
		unitCost, optionalUUID(movement.CostCenterID), optionalUUID(movement.SupplierPartyID),
		optionalString(movement.DocumentNumber), movement.OccurredOn, optionalString(movement.Reason), movement.IdempotencyKey)
	return scanMovement(row)
}

// consumptionIdempotencyKey deriva uma chave estável quando o chamador não
// fornece uma própria, a partir dos dados do pedido (sem PII).
func consumptionIdempotencyKey(req ConsumptionRequest) string {
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s:%s:%d:%s:%s", req.WarehouseID, req.CatalogItemID, req.Quantity, req.ReferenceType, req.ReferenceID)))
	return "inventory.consumption.requested:" + hex.EncodeToString(hash[:])[:32]
}
