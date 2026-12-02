package inventory_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/inventory"
	"github.com/alltomatos/amparius/internal/modules/outbox"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestInventoryUseCases prova os casos de uso Go da INV-01C (#143) sobre o
// schema real (migration 0047), com amparius_app: entrada com fator de
// embalagem, FEFO com lote vencido, media ponderada entre duas entradas e uma
// saida, saldo insuficiente bloqueado antes de gravar, idempotencia (replay
// identico vs. conflito 409) e isolamento por tenant/empresa.
func TestInventoryUseCases(t *testing.T) {
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN nao definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN nao definido")
	}

	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
		t.Fatal(err)
	}

	outboxRepository, err := outbox.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	repository, err := inventory.NewRepository(database, outboxRepository)
	if err != nil {
		t.Fatal(err)
	}

	insertTenant := func(name string) uuid.UUID {
		id := uuid.New()
		if _, err := adminPool.Exec(ctx,
			`INSERT INTO identity.tenant (id, name, document, regime, status)
			 VALUES ($1, $2, $3, 'economic_group', 'active')`,
			id, name+" "+id.String(), "doc-"+id.String()); err != nil {
			adminPool.Close()
			t.Fatalf("criar tenant: %v", err)
		}
		return id
	}
	tenant1 := insertTenant("INV-01C")
	tenant2 := insertTenant("INV-01C outro")

	createCompany := func(tenantID uuid.UUID, name string) uuid.UUID {
		id := uuid.New()
		if _, err := adminPool.Exec(ctx,
			`INSERT INTO identity.company (id, tenant_id, document, name, kind, status)
			 VALUES ($1, $2, $3, $4, 'funeral', 'active')`,
			id, tenantID, "cnpj-"+id.String(), name); err != nil {
			t.Fatalf("criar empresa %s: %v", name, err)
		}
		return id
	}
	companyA := createCompany(tenant1, "Empresa A")
	companyOther := createCompany(tenant2, "Empresa outro tenant")

	createParty := func(tenantID uuid.UUID, name string) uuid.UUID {
		id := uuid.New()
		if _, err := adminPool.Exec(ctx,
			`INSERT INTO party.party (id, tenant_id, kind, name, document, status)
			 VALUES ($1, $2, 'company', $3, $4, 'active')`,
			id, tenantID, name, "doc-party-"+id.String()); err != nil {
			t.Fatalf("criar fornecedor %s: %v", name, err)
		}
		return id
	}
	supplier := createParty(tenant1, "Fornecedor INV-01C")

	createItem := func(tenantID uuid.UUID, name string) uuid.UUID {
		id := uuid.New()
		if _, err := adminPool.Exec(ctx,
			`INSERT INTO catalog.catalog_item (id, tenant_id, kind, name, unit)
			 VALUES ($1, $2, 'product', $3, 'unit')`,
			id, tenantID, name); err != nil {
			t.Fatalf("criar item %s: %v", name, err)
		}
		return id
	}
	itemPackaged := createItem(tenant1, "Luva descartavel (caixa)")
	itemLot := createItem(tenant1, "Flor gipsofilia (lote)")
	itemOtherTenant := createItem(tenant2, "Item de outro tenant")

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		// outbox.event/event_attempt são append-only por desenho (AGENTS.md);
		// o gatilho é desligado só aqui, como cleanup administrativo de teste,
		// igual ao padrão do módulo funeral.
		for _, statement := range []string{
			`ALTER TABLE outbox.event_attempt DISABLE TRIGGER event_attempt_append_only`,
			`ALTER TABLE outbox.event DISABLE TRIGGER event_history_preserve`,
			`DELETE FROM outbox.event_attempt WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM outbox.event WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.stock_movement WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.stock_balance WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.item_cost WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.stock_lot WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.item_setting WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.warehouse WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM party.party WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM catalog.catalog_item WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM identity.company WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM identity.tenant WHERE id IN ($1, $2)`,
			`ALTER TABLE outbox.event_attempt ENABLE TRIGGER event_attempt_append_only`,
			`ALTER TABLE outbox.event ENABLE TRIGGER event_history_preserve`,
		} {
			var err error
			if strings.HasPrefix(statement, "ALTER TABLE") {
				_, err = adminPool.Exec(cleanupCtx, statement)
			} else {
				_, err = adminPool.Exec(cleanupCtx, statement, tenant1, tenant2)
			}
			if err != nil {
				t.Errorf("cleanup INV-01C: %v", err)
				return
			}
		}
	})

	ctxA := db.WithCompany(db.WithTenant(ctx, tenant1), companyA)
	ctxOther := db.WithCompany(db.WithTenant(ctx, tenant2), companyOther)

	warehouseA := mustCreateWarehouse(t, database, ctxA, companyA, "A1")

	mustInsertSetting(t, database, ctxA, companyA, itemPackaged, false, false, 50, "un")
	mustInsertSetting(t, database, ctxA, companyA, itemLot, true, true, 1, "g")

	entryCtx := ctxA

	// 1) Entrada manual com fator de embalagem: 2 caixas de 50 -> 100 unidades base.
	t.Run("entrada aplica pack_factor e exige preco e fornecedor", func(t *testing.T) {
		entry := inventory.EntryRequest{
			WarehouseID: warehouseA, CatalogItemID: itemPackaged, PackQuantity: 2,
			UnitCostCents: 200, SupplierPartyID: supplier, DocumentNumber: "NF-1001",
			OccurredOn: civilDate(2026, 12, 1), IdempotencyKey: uniqueInvKey("entrada-pack"),
		}
		movement, err := repository.RecordEntry(entryCtx, entry)
		if err != nil {
			t.Fatalf("entrada: %v", err)
		}
		if movement.Quantity != 100 {
			t.Fatalf("quantidade base = %d, esperado 100", movement.Quantity)
		}
		balance, err := repository.GetBalance(entryCtx, warehouseA, itemPackaged, uuid.Nil)
		if err != nil {
			t.Fatalf("saldo: %v", err)
		}
		if balance != 100 {
			t.Fatalf("saldo = %d, esperado 100", balance)
		}

		// Sem preco deve falhar e nao alterar nada.
		noPrice := entry
		noPrice.UnitCostCents = 0
		noPrice.IdempotencyKey = uniqueInvKey("entrada-sem-preco")
		if _, err := repository.RecordEntry(entryCtx, noPrice); !errors.Is(err, inventory.ErrUnitCostRequired) {
			t.Fatalf("esperava ErrUnitCostRequired, veio %v", err)
		}

		// Sem fornecedor deve falhar.
		noSupplier := entry
		noSupplier.SupplierPartyID = uuid.Nil
		noSupplier.IdempotencyKey = uniqueInvKey("entrada-sem-fornecedor")
		if _, err := repository.RecordEntry(entryCtx, noSupplier); !errors.Is(err, inventory.ErrSupplierRequired) {
			t.Fatalf("esperava ErrSupplierRequired, veio %v", err)
		}
	})

	// 2) Media ponderada entre duas entradas e consistencia apos uma saida.
	t.Run("media ponderada entre entradas e saida nao altera a media", func(t *testing.T) {
		key1 := uniqueInvKey("media-entrada-1")
		if _, err := repository.RecordEntry(entryCtx, inventory.EntryRequest{
			WarehouseID: warehouseA, CatalogItemID: itemPackaged, PackQuantity: 1, UnitCostCents: 1000,
			SupplierPartyID: supplier, DocumentNumber: "NF-2001", OccurredOn: civilDate(2026, 12, 1), IdempotencyKey: key1,
		}); err != nil {
			t.Fatalf("entrada 1: %v", err)
		}
		key2 := uniqueInvKey("media-entrada-2")
		if _, err := repository.RecordEntry(entryCtx, inventory.EntryRequest{
			WarehouseID: warehouseA, CatalogItemID: itemPackaged, PackQuantity: 1, UnitCostCents: 1001,
			SupplierPartyID: supplier, DocumentNumber: "NF-2002", OccurredOn: civilDate(2026, 12, 1), IdempotencyKey: key2,
		}); err != nil {
			t.Fatalf("entrada 2: %v", err)
		}
		costBeforeExit, err := repository.GetItemCostCents(entryCtx, itemPackaged)
		if err != nil {
			t.Fatalf("custo antes da saida: %v", err)
		}

		exitKey := uniqueInvKey("media-saida")
		movement, err := repository.RecordExit(entryCtx, inventory.ExitRequest{
			WarehouseID: warehouseA, CatalogItemID: itemPackaged, Quantity: 10,
			Reason: "venda", OccurredOn: civilDate(2026, 12, 1), IdempotencyKey: exitKey,
		})
		if err != nil {
			t.Fatalf("saida: %v", err)
		}
		if movement.UnitCostCents != costBeforeExit {
			t.Fatalf("saida registrou custo %d, esperado custo vigente %d", movement.UnitCostCents, costBeforeExit)
		}
		costAfterExit, err := repository.GetItemCostCents(entryCtx, itemPackaged)
		if err != nil {
			t.Fatalf("custo depois da saida: %v", err)
		}
		if costAfterExit != costBeforeExit {
			t.Fatalf("saida alterou a media: antes %d depois %d", costBeforeExit, costAfterExit)
		}
	})

	// 3) FEFO com dois lotes, um vencido: a saida deve consumir o lote valido.
	t.Run("FEFO nao consome lote vencido", func(t *testing.T) {
		warehouseLot := mustCreateWarehouse(t, database, ctxA, companyA, "LOT")
		expired := civilDate(2026, 1, 1)
		valid := civilDate(2027, 1, 1)

		expiredEntry := uniqueInvKey("fefo-vencido")
		if _, err := repository.RecordEntry(entryCtx, inventory.EntryRequest{
			WarehouseID: warehouseLot, CatalogItemID: itemLot, LotCode: "LOTE-VENCIDO", ExpiresOn: &expired,
			PackQuantity: 10, UnitCostCents: 500, SupplierPartyID: supplier, DocumentNumber: "NF-3001",
			OccurredOn: civilDate(2025, 12, 1), IdempotencyKey: expiredEntry,
		}); err != nil {
			t.Fatalf("entrada lote vencido: %v", err)
		}
		validEntry := uniqueInvKey("fefo-valido")
		if _, err := repository.RecordEntry(entryCtx, inventory.EntryRequest{
			WarehouseID: warehouseLot, CatalogItemID: itemLot, LotCode: "LOTE-VALIDO", ExpiresOn: &valid,
			PackQuantity: 10, UnitCostCents: 500, SupplierPartyID: supplier, DocumentNumber: "NF-3002",
			OccurredOn: civilDate(2026, 6, 1), IdempotencyKey: validEntry,
		}); err != nil {
			t.Fatalf("entrada lote valido: %v", err)
		}

		exitKey := uniqueInvKey("fefo-saida")
		movement, err := repository.RecordExit(entryCtx, inventory.ExitRequest{
			WarehouseID: warehouseLot, CatalogItemID: itemLot, Quantity: 5,
			Reason: "venda", OccurredOn: civilDate(2026, 12, 1), IdempotencyKey: exitKey,
		})
		if err != nil {
			t.Fatalf("saida FEFO: %v", err)
		}
		if movement.LotID == uuid.Nil {
			t.Fatal("saida deveria referenciar um lote")
		}

		balanceExpired, err := lotBalance(database, ctxA, warehouseLot, itemLot, "LOTE-VENCIDO")
		if err != nil {
			t.Fatalf("saldo lote vencido: %v", err)
		}
		if balanceExpired != 10 {
			t.Fatalf("lote vencido deveria permanecer intacto (10), veio %d", balanceExpired)
		}
		balanceValid, err := lotBalance(database, ctxA, warehouseLot, itemLot, "LOTE-VALIDO")
		if err != nil {
			t.Fatalf("saldo lote valido: %v", err)
		}
		if balanceValid != 5 {
			t.Fatalf("lote valido deveria ter sido consumido para 5, veio %d", balanceValid)
		}
	})

	// 4) Saida online bloqueia saldo insuficiente antes de gravar qualquer coisa.
	t.Run("saida bloqueia saldo insuficiente antes de gravar", func(t *testing.T) {
		warehouseEmpty := mustCreateWarehouse(t, database, ctxA, companyA, "VAZIO")

		key := uniqueInvKey("saldo-insuficiente")
		_, err := repository.RecordExit(entryCtx, inventory.ExitRequest{
			WarehouseID: warehouseEmpty, CatalogItemID: itemLot, Quantity: 1,
			Reason: "venda", OccurredOn: civilDate(2026, 12, 1), IdempotencyKey: key,
		})
		if !errors.Is(err, inventory.ErrInsufficientBalance) {
			t.Fatalf("esperava ErrInsufficientBalance, veio %v", err)
		}
		if _, err := repository.GetMovementByIdempotencyKey(entryCtx, key); !errors.Is(err, inventory.ErrNotFound) {
			t.Fatalf("saida bloqueada nao deveria ter gravado movimento, veio %v", err)
		}
	})

	// 5) Idempotencia: replay identico devolve o mesmo movimento; corpo
	// diferente com a mesma chave devolve ErrIdempotencyConflict (409).
	t.Run("idempotencia: replay identico vs conflito", func(t *testing.T) {
		key := uniqueInvKey("idempotencia")
		entry := inventory.EntryRequest{
			WarehouseID: warehouseA, CatalogItemID: itemPackaged, PackQuantity: 1, UnitCostCents: 300,
			SupplierPartyID: supplier, DocumentNumber: "NF-4001", OccurredOn: civilDate(2026, 12, 1), IdempotencyKey: key,
		}
		first, err := repository.RecordEntry(entryCtx, entry)
		if err != nil {
			t.Fatalf("primeira entrada: %v", err)
		}
		second, err := repository.RecordEntry(entryCtx, entry)
		if err != nil {
			t.Fatalf("replay identico nao deveria falhar: %v", err)
		}
		if first.ID != second.ID {
			t.Fatalf("replay deveria devolver o mesmo movimento: %s != %s", first.ID, second.ID)
		}

		conflicting := entry
		conflicting.UnitCostCents = 999
		if _, err := repository.RecordEntry(entryCtx, conflicting); !errors.Is(err, inventory.ErrIdempotencyConflict) {
			t.Fatalf("esperava ErrIdempotencyConflict, veio %v", err)
		}
	})

	// 6) Isolamento por tenant/empresa: item de outro tenant nao e visivel.
	t.Run("isolamento por tenant: item de outro tenant nao e acessivel", func(t *testing.T) {
		key := uniqueInvKey("isolamento")
		_, err := repository.RecordEntry(ctxOther, inventory.EntryRequest{
			WarehouseID: warehouseA, CatalogItemID: itemOtherTenant, PackQuantity: 1, UnitCostCents: 100,
			SupplierPartyID: supplier, DocumentNumber: "NF-5001", OccurredOn: civilDate(2026, 12, 1), IdempotencyKey: key,
		})
		if err == nil {
			t.Fatal("entrada deveria falhar: deposito pertence a outro tenant")
		}
	})

	// 7) Evento de consumo v1 e publicado na outbox, sem PII.
	t.Run("evento inventory.consumption.requested e publicado", func(t *testing.T) {
		referenceID := uuid.New()
		event, err := repository.RequestConsumption(entryCtx, inventory.ConsumptionRequest{
			WarehouseID: warehouseA, CatalogItemID: itemPackaged, Quantity: 3,
			ReferenceType: "funeral.service_order", ReferenceID: referenceID,
			IdempotencyKey: uniqueInvKey("consumo"),
		})
		if err != nil {
			t.Fatalf("publicar evento de consumo: %v", err)
		}
		if event.EventType != "inventory.consumption.requested" {
			t.Fatalf("event_type = %q, esperado inventory.consumption.requested", event.EventType)
		}
		if event.Version != 1 {
			t.Fatalf("version = %d, esperado 1", event.Version)
		}
	})

	// 8) Teste de contrato dedicado: fixa event_type, version, aggregate_type,
	// aggregate_id e payload do evento inventory.consumption.requested v1
	// (ADR 0055 §5), conforme AGENTS.md §5. Campo novo no payload é opcional
	// e não quebra este contrato; remoção ou mudança de tipo de campo
	// existente quebra e exige nova versão do evento.
	t.Run("contrato do evento inventory.consumption.requested v1", func(t *testing.T) {
		referenceID := uuid.New()
		event, err := repository.RequestConsumption(entryCtx, inventory.ConsumptionRequest{
			WarehouseID: warehouseA, CatalogItemID: itemPackaged, Quantity: 7,
			ReferenceType: "funeral.service_order", ReferenceID: referenceID,
			IdempotencyKey: uniqueInvKey("contrato-consumo"),
		})
		if err != nil {
			t.Fatalf("publicar evento de consumo: %v", err)
		}

		if event.EventType != "inventory.consumption.requested" {
			t.Fatalf("event_type = %q, esperado %q", event.EventType, "inventory.consumption.requested")
		}
		if event.Version != 1 {
			t.Fatalf("version = %d, esperado 1", event.Version)
		}
		if event.AggregateType != "inventory.consumption_request" {
			t.Fatalf("aggregate_type = %q, esperado %q", event.AggregateType, "inventory.consumption_request")
		}
		if event.AggregateID != referenceID {
			t.Fatalf("aggregate_id = %s, esperado %s (reference_id)", event.AggregateID, referenceID)
		}
		if event.TenantID != tenant1 {
			t.Fatalf("tenant_id do evento = %s, esperado %s", event.TenantID, tenant1)
		}

		var payload struct {
			WarehouseID   uuid.UUID `json:"warehouse_id"`
			CatalogItemID uuid.UUID `json:"catalog_item_id"`
			Quantity      int64     `json:"quantity"`
			ReferenceType string    `json:"reference_type"`
			ReferenceID   uuid.UUID `json:"reference_id"`
			CompanyID     uuid.UUID `json:"company_id"`
		}
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatalf("payload não é JSON válido: %v (%s)", err, event.Payload)
		}
		if payload.WarehouseID != warehouseA {
			t.Fatalf("payload.warehouse_id = %s, esperado %s", payload.WarehouseID, warehouseA)
		}
		if payload.CatalogItemID != itemPackaged {
			t.Fatalf("payload.catalog_item_id = %s, esperado %s", payload.CatalogItemID, itemPackaged)
		}
		if payload.Quantity != 7 {
			t.Fatalf("payload.quantity = %d, esperado 7", payload.Quantity)
		}
		if payload.ReferenceType != "funeral.service_order" {
			t.Fatalf("payload.reference_type = %q, esperado %q", payload.ReferenceType, "funeral.service_order")
		}
		if payload.ReferenceID != referenceID {
			t.Fatalf("payload.reference_id = %s, esperado %s", payload.ReferenceID, referenceID)
		}
		if payload.CompanyID != companyA {
			t.Fatalf("payload.company_id = %s, esperado %s", payload.CompanyID, companyA)
		}

		var rawPayload map[string]json.RawMessage
		if err := json.Unmarshal(event.Payload, &rawPayload); err != nil {
			t.Fatalf("payload bruto inválido: %v", err)
		}
		allowedFields := map[string]bool{
			"warehouse_id": true, "catalog_item_id": true, "quantity": true,
			"reference_type": true, "reference_id": true, "company_id": true,
		}
		for field := range rawPayload {
			if !allowedFields[field] {
				t.Fatalf("payload do evento v1 contém campo não contratado: %s", field)
			}
			if strings.Contains(field, "name") || strings.Contains(field, "document") || strings.Contains(field, "cpf") {
				t.Fatalf("payload do evento v1 parece conter PII: %s", field)
			}
		}
	})
}

func civilDate(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func uniqueInvKey(prefix string) string {
	return "inv01c-" + prefix + "-" + uuid.NewString()
}

func mustCreateWarehouse(t *testing.T, database *db.DB, tenantCtx context.Context, companyID uuid.UUID, code string) uuid.UUID {
	t.Helper()
	tenantID, err := db.TenantFromContext(tenantCtx)
	if err != nil {
		t.Fatalf("tenant no contexto: %v", err)
	}
	var id uuid.UUID
	if err := database.WithTenantTx(tenantCtx, func(txCtx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(txCtx,
			`INSERT INTO inventory.warehouse (tenant_id, company_id, code, name) VALUES ($1, $2, $3, $4) RETURNING id`,
			tenantID, companyID, code+"-"+uuid.NewString()[:8], "Deposito "+code).Scan(&id)
	}); err != nil {
		t.Fatalf("criar deposito %s: %v", code, err)
	}
	return id
}

func mustInsertSetting(t *testing.T, database *db.DB, tenantCtx context.Context, companyID, itemID uuid.UUID, lotTracked, expiryRequired bool, packFactor int, unitBase string) {
	t.Helper()
	tenantID, err := db.TenantFromContext(tenantCtx)
	if err != nil {
		t.Fatalf("tenant no contexto: %v", err)
	}
	if err := database.WithTenantTx(tenantCtx, func(txCtx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(txCtx,
			`INSERT INTO inventory.item_setting
			 (tenant_id, company_id, catalog_item_id, lot_tracked, expiry_required, pack_factor, unit_base)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)
			 ON CONFLICT (tenant_id, company_id, catalog_item_id) DO NOTHING`,
			tenantID, companyID, itemID, lotTracked, expiryRequired, packFactor, unitBase)
		return err
	}); err != nil {
		t.Fatalf("criar item_setting: %v", err)
	}
}

func lotBalance(database *db.DB, tenantCtx context.Context, warehouseID, itemID uuid.UUID, lotCode string) (int64, error) {
	var quantity int64
	err := database.WithTenantTx(tenantCtx, func(txCtx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(txCtx,
			`SELECT b.quantity FROM inventory.stock_balance b
			 JOIN inventory.stock_lot l ON l.id = b.lot_id
			 WHERE b.warehouse_id = $1 AND b.catalog_item_id = $2 AND l.lot_code = $3`,
			warehouseID, itemID, lotCode).Scan(&quantity)
	})
	return quantity, err
}
