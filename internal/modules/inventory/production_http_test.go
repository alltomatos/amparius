package inventory_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/inventory"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/auth"
	httpserver "github.com/alltomatos/amparius/internal/platform/http"
	"github.com/google/uuid"
)

// TestInventoryHTTP* cobre as 7 rotas públicas de estoque (INV-01C #143) com
// um serviço falso, sem Postgres: status codes, mapeamento de erro de
// domínio para código HTTP, Idempotency-Key ausente/inválida e rejeição de
// campo desconhecido no corpo. Segue o padrão de
// finance/cash_session_http_test.go (httpserver.Options.AuthenticatedRoutes).

const (
	invEntries     = "/v1/inventory/entries"
	invExits       = "/v1/inventory/exits"
	invAdjustments = "/v1/inventory/adjustments"
	invConsumption = "/v1/inventory/consumption-requests"
)

type invTestGate map[string]auth.Principal

func (g invTestGate) Authenticate(_ context.Context, bearer string) (auth.Principal, error) {
	if principal, ok := g[bearer]; ok {
		return principal, nil
	}
	return auth.Principal{}, auth.ErrInvalidBearer
}

func (g invTestGate) Allows(p auth.Principal, permission auth.Permission) bool {
	return p.Subject != "reader" || permission == auth.PermissionInventoryRead
}

func invTestPrincipal(tenant, user uuid.UUID, subject string) auth.Principal {
	return auth.Principal{Subject: subject, TenantID: tenant, UserID: user, CompanyID: uuid.New(), MFAAuthenticated: true}
}

func invTestHandler(service inventory.InventoryOperationalService, gate invTestGate) http.Handler {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return httpserver.New(logger, httpserver.Options{
		Authenticator: gate, AuthenticatedRoutes: inventory.AuthenticatedRoutes(service),
	}).Handler()
}

func invHTTPRequest(handler http.Handler, method, path, token, key, body string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	return res
}

func assertInvHTTP(t *testing.T, res *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if res.Code != status {
		t.Fatalf("status=%d, esperado=%d, corpo=%s", res.Code, status, res.Body)
	}
	if code != "" {
		var result struct{ Code string }
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil || result.Code != code {
			t.Fatalf("código esperado=%s, corpo=%s", code, res.Body)
		}
	}
}

// invFakeService é um double completo de InventoryOperationalService: cada
// operação devolve um erro configurável, permitindo testar o mapeamento de
// erro -> HTTP sem depender do banco.
type invFakeService struct {
	err               error
	movement          inventory.StockMovement
	event             outbox.Event
	balance           int64
	costCents         int64
	lastConsumption   inventory.ConsumptionRequest
	lastConsumptionOK bool
}

func (f *invFakeService) RecordEntry(context.Context, inventory.EntryRequest) (inventory.StockMovement, error) {
	if f.err != nil {
		return inventory.StockMovement{}, f.err
	}
	return f.movement, nil
}
func (f *invFakeService) RecordExit(context.Context, inventory.ExitRequest) (inventory.StockMovement, error) {
	if f.err != nil {
		return inventory.StockMovement{}, f.err
	}
	return f.movement, nil
}
func (f *invFakeService) RecordAdjustment(context.Context, inventory.AdjustmentRequest) (inventory.StockMovement, error) {
	if f.err != nil {
		return inventory.StockMovement{}, f.err
	}
	return f.movement, nil
}
func (f *invFakeService) RequestConsumption(_ context.Context, req inventory.ConsumptionRequest) (outbox.Event, error) {
	if f.err != nil {
		return outbox.Event{}, f.err
	}
	f.lastConsumption = req
	f.lastConsumptionOK = true
	return f.event, nil
}
func (f *invFakeService) GetMovementByID(context.Context, uuid.UUID) (inventory.StockMovement, error) {
	if f.err != nil {
		return inventory.StockMovement{}, f.err
	}
	return f.movement, nil
}
func (f *invFakeService) GetBalance(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	return f.balance, nil
}
func (f *invFakeService) GetItemCostCents(context.Context, uuid.UUID) (int64, error) {
	if f.err != nil {
		return 0, f.err
	}
	return f.costCents, nil
}

func newInvFakeMovement() inventory.StockMovement {
	return inventory.StockMovement{
		ID: uuid.New(), WarehouseID: uuid.New(), CatalogItemID: uuid.New(),
		Kind: inventory.KindIn, Direction: inventory.DirectionIn, Quantity: 10,
		OccurredOn: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), IdempotencyKey: "key",
		CreatedAt: time.Now().UTC(),
	}
}

func invEntryBody(warehouse, item, supplier uuid.UUID) string {
	return `{"warehouse_id":"` + warehouse.String() + `","catalog_item_id":"` + item.String() + `",` +
		`"lot_code":"","pack_quantity":2,"unit_cost_cents":200,"supplier_party_id":"` + supplier.String() + `",` +
		`"document_number":"NF-1","occurred_on":"2026-12-01"}`
}

func invExitBody(warehouse, item uuid.UUID) string {
	return `{"warehouse_id":"` + warehouse.String() + `","catalog_item_id":"` + item.String() + `",` +
		`"quantity":1,"reason":"venda","occurred_on":"2026-12-01"}`
}

func invAdjustmentBody(warehouse, item uuid.UUID) string {
	return `{"warehouse_id":"` + warehouse.String() + `","catalog_item_id":"` + item.String() + `",` +
		`"direction":"in","quantity":1,"reason":"ajuste","occurred_on":"2026-12-01"}`
}

func invConsumptionBody(warehouse, item, reference uuid.UUID) string {
	return `{"warehouse_id":"` + warehouse.String() + `","catalog_item_id":"` + item.String() + `",` +
		`"quantity":1,"reference_type":"funeral.service_order","reference_id":"` + reference.String() + `"}`
}

// TestInventoryHTTPRoutesHappyPath prova as 7 rotas públicas respondendo o
// status esperado com um serviço falho que nunca erra.
func TestInventoryHTTPRoutesHappyPath(t *testing.T) {
	owner := invTestPrincipal(uuid.New(), uuid.New(), "owner")
	fake := &invFakeService{movement: newInvFakeMovement(), event: outbox.Event{ID: uuid.New(), EventType: "inventory.consumption.requested"}, balance: 42, costCents: 777}
	handler := invTestHandler(fake, invTestGate{"Bearer owner": owner})
	warehouse, item, supplier, reference := uuid.New(), uuid.New(), uuid.New(), uuid.New()

	for _, tc := range []struct {
		name, method, path, key, body string
		status                        int
	}{
		{"entries", "POST", invEntries, "k1", invEntryBody(warehouse, item, supplier), http.StatusCreated},
		{"exits", "POST", invExits, "k2", invExitBody(warehouse, item), http.StatusCreated},
		{"adjustments", "POST", invAdjustments, "k3", invAdjustmentBody(warehouse, item), http.StatusCreated},
		{"consumption-requests", "POST", invConsumption, "k4", invConsumptionBody(warehouse, item, reference), http.StatusAccepted},
		{"movements/{id}", "GET", "/v1/inventory/movements/" + fake.movement.ID.String(), "", "", http.StatusOK},
		{"balance", "GET", "/v1/inventory/balance?warehouse_id=" + warehouse.String() + "&catalog_item_id=" + item.String(), "", "", http.StatusOK},
		{"items/{id}/cost", "GET", "/v1/inventory/items/" + item.String() + "/cost", "", "", http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res := invHTTPRequest(handler, tc.method, tc.path, "owner", tc.key, tc.body)
			assertInvHTTP(t, res, tc.status, "")
		})
	}

	if !fake.lastConsumptionOK || fake.lastConsumption.ReferenceID != reference {
		t.Fatalf("pedido de consumo não repassou reference_id: %#v", fake.lastConsumption)
	}

	balanceRes := invHTTPRequest(handler, "GET", "/v1/inventory/balance?warehouse_id="+warehouse.String()+"&catalog_item_id="+item.String(), "owner", "", "")
	var balanceBody struct{ Quantity int64 `json:"quantity"` }
	if err := json.Unmarshal(balanceRes.Body.Bytes(), &balanceBody); err != nil || balanceBody.Quantity != 42 {
		t.Fatalf("saldo retornado = %#v", balanceBody)
	}
	costRes := invHTTPRequest(handler, "GET", "/v1/inventory/items/"+item.String()+"/cost", "owner", "", "")
	var costBody struct {
		AverageCostCents int64 `json:"average_cost_cents"`
	}
	if err := json.Unmarshal(costRes.Body.Bytes(), &costBody); err != nil || costBody.AverageCostCents != 777 {
		t.Fatalf("custo médio retornado = %#v", costBody)
	}
}

// TestInventoryHTTPErrorMapping prova o mapeamento de cada erro de domínio
// para o status/código HTTP documentado em http.go.
func TestInventoryHTTPErrorMapping(t *testing.T) {
	owner := invTestPrincipal(uuid.New(), uuid.New(), "owner")
	warehouse, item, supplier := uuid.New(), uuid.New(), uuid.New()

	for _, tc := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"not-found", inventory.ErrNotFound, http.StatusNotFound, "INVENTORY_REFERENCE_NOT_FOUND"},
		{"item-setting-not-found", inventory.ErrItemSettingNotFound, http.StatusNotFound, "INVENTORY_REFERENCE_NOT_FOUND"},
		{"idempotency-conflict", inventory.ErrIdempotencyConflict, http.StatusConflict, "IDEMPOTENCY_CONFLICT"},
		{"insufficient-balance", inventory.ErrInsufficientBalance, http.StatusConflict, "INSUFFICIENT_BALANCE"},
		{"zero-cost-basis", inventory.ErrZeroCostBasis, http.StatusConflict, "ZERO_COST_BASIS"},
		{"invalid-quantity", inventory.ErrInvalidQuantity, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"unit-cost-required", inventory.ErrUnitCostRequired, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"lot-required", inventory.ErrLotRequired, http.StatusBadRequest, "VALIDATION_ERROR"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &invFakeService{err: tc.err}
			handler := invTestHandler(fake, invTestGate{"Bearer owner": owner})
			res := invHTTPRequest(handler, "POST", invEntries, "owner", "k-"+tc.name, invEntryBody(warehouse, item, supplier))
			assertInvHTTP(t, res, tc.status, tc.code)
		})
	}
}

// TestInventoryHTTPIdempotencyKeyValidation prova que entries/exits/
// adjustments exigem Idempotency-Key (ausente ou > 200 runes rejeitada com
// 400 VALIDATION_ERROR), e que consumption-requests aceita sem chave (gera a
// sua própria, determinística, no caso de uso).
func TestInventoryHTTPIdempotencyKeyValidation(t *testing.T) {
	owner := invTestPrincipal(uuid.New(), uuid.New(), "owner")
	warehouse, item, supplier, reference := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tooLong := strings.Repeat("a", 201)

	for _, route := range []struct {
		name, path, body string
	}{
		{"entries", invEntries, invEntryBody(warehouse, item, supplier)},
		{"exits", invExits, invExitBody(warehouse, item)},
		{"adjustments", invAdjustments, invAdjustmentBody(warehouse, item)},
	} {
		t.Run(route.name+"/sem-chave", func(t *testing.T) {
			fake := &invFakeService{movement: newInvFakeMovement()}
			handler := invTestHandler(fake, invTestGate{"Bearer owner": owner})
			res := invHTTPRequest(handler, "POST", route.path, "owner", "", route.body)
			assertInvHTTP(t, res, http.StatusBadRequest, "VALIDATION_ERROR")
		})
		t.Run(route.name+"/chave-muito-longa", func(t *testing.T) {
			fake := &invFakeService{movement: newInvFakeMovement()}
			handler := invTestHandler(fake, invTestGate{"Bearer owner": owner})
			res := invHTTPRequest(handler, "POST", route.path, "owner", tooLong, route.body)
			assertInvHTTP(t, res, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}

	t.Run("consumption-requests/sem-chave-e-aceita", func(t *testing.T) {
		fake := &invFakeService{event: outbox.Event{ID: uuid.New(), EventType: "inventory.consumption.requested"}}
		handler := invTestHandler(fake, invTestGate{"Bearer owner": owner})
		res := invHTTPRequest(handler, "POST", invConsumption, "owner", "", invConsumptionBody(warehouse, item, reference))
		assertInvHTTP(t, res, http.StatusAccepted, "")
	})
}

// TestInventoryHTTPRejectsUnknownField prova que o decodificador estrito
// rejeita campo desconhecido no corpo em cada rota de escrita.
func TestInventoryHTTPRejectsUnknownField(t *testing.T) {
	owner := invTestPrincipal(uuid.New(), uuid.New(), "owner")
	warehouse, item, supplier, reference := uuid.New(), uuid.New(), uuid.New(), uuid.New()

	withExtraField := func(body string) string {
		return strings.TrimSuffix(body, "}") + `,"campo_desconhecido":true}`
	}

	for _, tc := range []struct {
		name, path, key, body string
	}{
		{"entries", invEntries, "k1", invEntryBody(warehouse, item, supplier)},
		{"exits", invExits, "k2", invExitBody(warehouse, item)},
		{"adjustments", invAdjustments, "k3", invAdjustmentBody(warehouse, item)},
		{"consumption-requests", invConsumption, "", invConsumptionBody(warehouse, item, reference)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &invFakeService{movement: newInvFakeMovement(), event: outbox.Event{EventType: "inventory.consumption.requested"}}
			handler := invTestHandler(fake, invTestGate{"Bearer owner": owner})
			res := invHTTPRequest(handler, "POST", tc.path, "owner", tc.key, withExtraField(tc.body))
			assertInvHTTP(t, res, http.StatusBadRequest, "VALIDATION_ERROR")
		})
	}
}

// TestInventoryHTTPAuthAndScope prova autenticação/permissão: sem token,
// bearer inválido, leitor sem inventory:write e rota de leitura liberada
// para o leitor.
func TestInventoryHTTPAuthAndScope(t *testing.T) {
	owner := invTestPrincipal(uuid.New(), uuid.New(), "owner")
	reader := invTestPrincipal(owner.TenantID, uuid.New(), "reader")
	fake := &invFakeService{movement: newInvFakeMovement(), balance: 1}
	handler := invTestHandler(fake, invTestGate{"Bearer owner": owner, "Bearer reader": reader})
	warehouse, item, supplier := uuid.New(), uuid.New(), uuid.New()

	if res := invHTTPRequest(handler, "GET", "/v1/inventory/balance?warehouse_id="+warehouse.String()+"&catalog_item_id="+item.String(), "", "", ""); res.Code != http.StatusUnauthorized {
		t.Fatalf("sem token = %d, esperado 401", res.Code)
	}
	if res := invHTTPRequest(handler, "GET", "/v1/inventory/balance?warehouse_id="+warehouse.String()+"&catalog_item_id="+item.String(), "invalido", "", ""); res.Code != http.StatusUnauthorized {
		t.Fatalf("bearer inválido = %d, esperado 401", res.Code)
	}
	if res := invHTTPRequest(handler, "POST", invEntries, "reader", "k", invEntryBody(warehouse, item, supplier)); res.Code != http.StatusForbidden {
		t.Fatalf("leitor tentando escrever = %d, esperado 403", res.Code)
	}
	if res := invHTTPRequest(handler, "GET", "/v1/inventory/balance?warehouse_id="+warehouse.String()+"&catalog_item_id="+item.String(), "reader", "", ""); res.Code != http.StatusOK {
		t.Fatalf("leitor consultando saldo = %d, esperado 200", res.Code)
	}
}
