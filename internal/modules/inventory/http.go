package inventory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/alltomatos/amparius/internal/platform/observability"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

const maxInventoryBodyBytes = 1 << 20

// InventoryOperationalService é o contrato autenticado do estoque (INV-01C
// #143): entrada, saída, ajuste, gancho de consumo e leitura de saldo/custo.
// Empresa e tenant vêm sempre do contexto autenticado, nunca do corpo.
type InventoryOperationalService interface {
	RecordEntry(context.Context, EntryRequest) (StockMovement, error)
	RecordExit(context.Context, ExitRequest) (StockMovement, error)
	RecordAdjustment(context.Context, AdjustmentRequest) (StockMovement, error)
	RequestConsumption(context.Context, ConsumptionRequest) (outbox.Event, error)
	GetMovementByID(context.Context, uuid.UUID) (StockMovement, error)
	GetBalance(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (int64, error)
	GetItemCostCents(context.Context, uuid.UUID) (int64, error)
}

type inventoryHandler struct{ service InventoryOperationalService }

// AuthenticatedRoutes monta as rotas produtivas de estoque com as permissões
// inventory:read/write.
func AuthenticatedRoutes(service InventoryOperationalService) []httpserver.AuthenticatedRoute {
	h := inventoryHandler{service: service}
	return []httpserver.AuthenticatedRoute{
		{Pattern: "POST /v1/inventory/entries", Permission: auth.PermissionInventoryWrite, Handler: h.available(h.createEntry)},
		{Pattern: "POST /v1/inventory/exits", Permission: auth.PermissionInventoryWrite, Handler: h.available(h.createExit)},
		{Pattern: "POST /v1/inventory/adjustments", Permission: auth.PermissionInventoryWrite, Handler: h.available(h.createAdjustment)},
		{Pattern: "POST /v1/inventory/consumption-requests", Permission: auth.PermissionInventoryWrite, Handler: h.available(h.createConsumptionRequest)},
		{Pattern: "GET /v1/inventory/movements/{id}", Permission: auth.PermissionInventoryRead, Handler: h.available(h.getMovement)},
		{Pattern: "GET /v1/inventory/balance", Permission: auth.PermissionInventoryRead, Handler: h.available(h.getBalance)},
		{Pattern: "GET /v1/inventory/items/{id}/cost", Permission: auth.PermissionInventoryRead, Handler: h.available(h.getItemCost)},
	}
}

func (h inventoryHandler) available(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if h.service == nil {
			writeInventoryError(w, r, http.StatusServiceUnavailable, "INVENTORY_UNAVAILABLE", "estoque indisponível")
			return
		}
		next(w, r)
	})
}

type entryPayload struct {
	WarehouseID     string  `json:"warehouse_id"`
	CatalogItemID   string  `json:"catalog_item_id"`
	LotCode         string  `json:"lot_code"`
	ExpiresOn       *string `json:"expires_on"`
	PackQuantity    int64   `json:"pack_quantity"`
	UnitCostCents   int64   `json:"unit_cost_cents"`
	SupplierPartyID string  `json:"supplier_party_id"`
	DocumentNumber  string  `json:"document_number"`
	OccurredOn      string  `json:"occurred_on"`
	CostCenterID    string  `json:"cost_center_id"`
}

func (h inventoryHandler) createEntry(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len([]rune(key)) > 200 {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "Idempotency-Key inválida")
		return
	}
	payload, err := decodeInventoryBody[entryPayload](w, r)
	if err != nil {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "entrada inválida")
		return
	}
	warehouseID, err1 := uuid.Parse(strings.TrimSpace(payload.WarehouseID))
	catalogItemID, err2 := uuid.Parse(strings.TrimSpace(payload.CatalogItemID))
	supplierID, err3 := uuid.Parse(strings.TrimSpace(payload.SupplierPartyID))
	occurredOn, err4 := parseCivilDate(payload.OccurredOn)
	costCenterID, err5 := optionalInventoryUUID(payload.CostCenterID)
	expiresOn, err6 := optionalCivilDate(payload.ExpiresOn)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || err6 != nil {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "entrada inválida")
		return
	}
	req := EntryRequest{
		WarehouseID: warehouseID, CatalogItemID: catalogItemID, LotCode: payload.LotCode,
		ExpiresOn: expiresOn, PackQuantity: payload.PackQuantity, UnitCostCents: payload.UnitCostCents,
		SupplierPartyID: supplierID, DocumentNumber: payload.DocumentNumber, OccurredOn: occurredOn,
		CostCenterID: costCenterID, IdempotencyKey: key,
	}
	created, err := h.service.RecordEntry(r.Context(), req)
	if err != nil {
		writeInventoryServiceError(w, r, err)
		return
	}
	writeInventoryJSON(w, http.StatusCreated, movementResponse(created))
}

type exitPayload struct {
	WarehouseID   string `json:"warehouse_id"`
	CatalogItemID string `json:"catalog_item_id"`
	Quantity      int64  `json:"quantity"`
	Reason        string `json:"reason"`
	OccurredOn    string `json:"occurred_on"`
	CostCenterID  string `json:"cost_center_id"`
}

func (h inventoryHandler) createExit(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len([]rune(key)) > 200 {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "Idempotency-Key inválida")
		return
	}
	payload, err := decodeInventoryBody[exitPayload](w, r)
	if err != nil {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "saída inválida")
		return
	}
	warehouseID, err1 := uuid.Parse(strings.TrimSpace(payload.WarehouseID))
	catalogItemID, err2 := uuid.Parse(strings.TrimSpace(payload.CatalogItemID))
	occurredOn, err3 := parseCivilDate(payload.OccurredOn)
	costCenterID, err4 := optionalInventoryUUID(payload.CostCenterID)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "saída inválida")
		return
	}
	req := ExitRequest{
		WarehouseID: warehouseID, CatalogItemID: catalogItemID, Quantity: payload.Quantity,
		Reason: payload.Reason, OccurredOn: occurredOn, CostCenterID: costCenterID, IdempotencyKey: key,
	}
	created, err := h.service.RecordExit(r.Context(), req)
	if err != nil {
		writeInventoryServiceError(w, r, err)
		return
	}
	writeInventoryJSON(w, http.StatusCreated, movementResponse(created))
}

type adjustmentPayload struct {
	WarehouseID   string `json:"warehouse_id"`
	CatalogItemID string `json:"catalog_item_id"`
	LotCode       string `json:"lot_code"`
	Direction     string `json:"direction"`
	Quantity      int64  `json:"quantity"`
	Reason        string `json:"reason"`
	OccurredOn    string `json:"occurred_on"`
	CostCenterID  string `json:"cost_center_id"`
}

func (h inventoryHandler) createAdjustment(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len([]rune(key)) > 200 {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "Idempotency-Key inválida")
		return
	}
	payload, err := decodeInventoryBody[adjustmentPayload](w, r)
	if err != nil {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "ajuste inválido")
		return
	}
	warehouseID, err1 := uuid.Parse(strings.TrimSpace(payload.WarehouseID))
	catalogItemID, err2 := uuid.Parse(strings.TrimSpace(payload.CatalogItemID))
	occurredOn, err3 := parseCivilDate(payload.OccurredOn)
	costCenterID, err4 := optionalInventoryUUID(payload.CostCenterID)
	direction := Direction(strings.TrimSpace(payload.Direction))
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || (direction != DirectionIn && direction != DirectionOut) {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "ajuste inválido")
		return
	}
	req := AdjustmentRequest{
		WarehouseID: warehouseID, CatalogItemID: catalogItemID, LotCode: payload.LotCode,
		Direction: direction, Quantity: payload.Quantity, Reason: payload.Reason,
		OccurredOn: occurredOn, CostCenterID: costCenterID, IdempotencyKey: key,
	}
	created, err := h.service.RecordAdjustment(r.Context(), req)
	if err != nil {
		writeInventoryServiceError(w, r, err)
		return
	}
	writeInventoryJSON(w, http.StatusCreated, movementResponse(created))
}

type consumptionPayload struct {
	WarehouseID   string `json:"warehouse_id"`
	CatalogItemID string `json:"catalog_item_id"`
	Quantity      int64  `json:"quantity"`
	ReferenceType string `json:"reference_type"`
	ReferenceID   string `json:"reference_id"`
}

func (h inventoryHandler) createConsumptionRequest(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	payload, err := decodeInventoryBody[consumptionPayload](w, r)
	if err != nil {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "pedido de consumo inválido")
		return
	}
	warehouseID, err1 := uuid.Parse(strings.TrimSpace(payload.WarehouseID))
	catalogItemID, err2 := uuid.Parse(strings.TrimSpace(payload.CatalogItemID))
	referenceID, err3 := uuid.Parse(strings.TrimSpace(payload.ReferenceID))
	if err1 != nil || err2 != nil || err3 != nil {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "pedido de consumo inválido")
		return
	}
	req := ConsumptionRequest{
		WarehouseID: warehouseID, CatalogItemID: catalogItemID, Quantity: payload.Quantity,
		ReferenceType: payload.ReferenceType, ReferenceID: referenceID, IdempotencyKey: key,
	}
	event, err := h.service.RequestConsumption(r.Context(), req)
	if err != nil {
		writeInventoryServiceError(w, r, err)
		return
	}
	writeInventoryJSON(w, http.StatusAccepted, map[string]any{
		"id":         event.ID,
		"event_type": event.EventType,
	})
}

func (h inventoryHandler) getMovement(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de movimento inválido")
		return
	}
	item, err := h.service.GetMovementByID(r.Context(), id)
	if err != nil {
		writeInventoryServiceError(w, r, err)
		return
	}
	writeInventoryJSON(w, http.StatusOK, movementResponse(item))
}

func (h inventoryHandler) getBalance(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	warehouseID, err1 := uuid.Parse(strings.TrimSpace(query.Get("warehouse_id")))
	catalogItemID, err2 := uuid.Parse(strings.TrimSpace(query.Get("catalog_item_id")))
	lotID, err3 := optionalInventoryUUID(query.Get("lot_id"))
	if err1 != nil || err2 != nil || err3 != nil {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "parâmetros de saldo inválidos")
		return
	}
	quantity, err := h.service.GetBalance(r.Context(), warehouseID, catalogItemID, lotID)
	if err != nil {
		writeInventoryServiceError(w, r, err)
		return
	}
	writeInventoryJSON(w, http.StatusOK, map[string]any{"quantity": quantity})
}

func (h inventoryHandler) getItemCost(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(strings.TrimSpace(r.PathValue("id")))
	if err != nil || id == uuid.Nil {
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "id de item inválido")
		return
	}
	cents, err := h.service.GetItemCostCents(r.Context(), id)
	if err != nil {
		writeInventoryServiceError(w, r, err)
		return
	}
	writeInventoryJSON(w, http.StatusOK, map[string]any{"average_cost_cents": cents})
}

func movementResponse(item StockMovement) map[string]any {
	response := map[string]any{
		"id":              item.ID,
		"warehouse_id":    item.WarehouseID,
		"catalog_item_id": item.CatalogItemID,
		"kind":            item.Kind,
		"direction":       item.Direction,
		"quantity":        item.Quantity,
		"occurred_on":     item.OccurredOn.Format("2006-01-02"),
		"idempotency_key": item.IdempotencyKey,
		"created_at":      item.CreatedAt,
	}
	if item.LotID != uuid.Nil {
		response["lot_id"] = item.LotID
	}
	if item.HasUnitCost {
		response["unit_cost_cents"] = item.UnitCostCents
	}
	if item.CostCenterID != uuid.Nil {
		response["cost_center_id"] = item.CostCenterID
	}
	if item.SupplierPartyID != uuid.Nil {
		response["supplier_party_id"] = item.SupplierPartyID
	}
	if item.DocumentNumber != "" {
		response["document_number"] = item.DocumentNumber
	}
	if item.Reason != "" {
		response["reason"] = item.Reason
	}
	return response
}

func parseCivilDate(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, errors.New("data obrigatória")
	}
	return time.Parse("2006-01-02", value)
}

func optionalCivilDate(value *string) (*time.Time, error) {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil, nil
	}
	parsed, err := parseCivilDate(*value)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func optionalInventoryUUID(value string) (uuid.UUID, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return uuid.Nil, nil
	}
	return uuid.Parse(value)
}

func writeInventoryServiceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrItemSettingNotFound):
		writeInventoryError(w, r, http.StatusNotFound, "INVENTORY_REFERENCE_NOT_FOUND", "referência de estoque não encontrada neste tenant")
	case errors.Is(err, ErrIdempotencyConflict):
		writeInventoryError(w, r, http.StatusConflict, "IDEMPOTENCY_CONFLICT", "chave de idempotência reutilizada com conteúdo diferente")
	case errors.Is(err, ErrInsufficientBalance):
		writeInventoryError(w, r, http.StatusConflict, "INSUFFICIENT_BALANCE", "saldo insuficiente para a operação")
	case errors.Is(err, ErrZeroCostBasis):
		writeInventoryError(w, r, http.StatusConflict, "ZERO_COST_BASIS", "base de cálculo do custo médio é zero")
	case errors.Is(err, ErrInvalidQuantity), errors.Is(err, ErrInvalidIdempotencyKey), errors.Is(err, ErrTenantMismatch),
		errors.Is(err, ErrUnitCostRequired), errors.Is(err, ErrReasonRequired), errors.Is(err, ErrLotRequired),
		errors.Is(err, ErrLotNotAllowed), errors.Is(err, ErrExpiryRequired), errors.Is(err, ErrExpiryNotAllowed),
		errors.Is(err, ErrSupplierRequired), errors.Is(err, ErrDocumentRequired), errors.Is(err, ErrLotExpiryMismatch):
		writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "dados de estoque inválidos")
	default:
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			switch pgErr.Code {
			case "23503":
				writeInventoryError(w, r, http.StatusNotFound, "INVENTORY_REFERENCE_NOT_FOUND", "referência de estoque não encontrada neste tenant")
				return
			case "23505":
				writeInventoryError(w, r, http.StatusConflict, "INVENTORY_CONFLICT", "registro de estoque já existe")
				return
			case "23514", "22003":
				writeInventoryError(w, r, http.StatusBadRequest, "VALIDATION_ERROR", "dados de estoque inválidos")
				return
			case "P0001":
				writeInventoryError(w, r, http.StatusConflict, "INVENTORY_CONFLICT", "operação de estoque rejeitada")
				return
			}
		}
		writeInventoryError(w, r, http.StatusServiceUnavailable, "INVENTORY_UNAVAILABLE", "estoque indisponível")
	}
}

func decodeInventoryBody[T any](w http.ResponseWriter, r *http.Request) (T, error) {
	var result T
	r.Body = http.MaxBytesReader(w, r.Body, maxInventoryBodyBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var raw json.RawMessage
	if err := decoder.Decode(&raw); err != nil {
		return result, err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return result, errors.New("corpo deve ser objeto JSON")
	}
	strict := json.NewDecoder(bytes.NewReader(trimmed))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&result); err != nil {
		return result, err
	}
	return result, nil
}

func writeInventoryError(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	writeInventoryJSON(w, status, map[string]any{
		"code":    code,
		"message": message,
		"details": map[string]any{},
		"traceId": observability.TraceIDFromContext(r.Context()),
	})
}

func writeInventoryJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
