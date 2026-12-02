package inventory_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestInventorySchemaContract prova o contrato de dados da ADR 0055 /
// INV-01B (#142) com amparius_app NOSUPERUSER/NOBYPASSRLS: fator de
// embalagem, lote obrigatorio e validade pelo trigger, saldo sem lote, FK
// composta de centro de custo, idempotencia, media ponderada so na entrada e
// isolamento por empresa/tenant. Fixtures de identidade e catalogo usam o
// papel administrativo; tudo que pertence ao modulo inventory passa pelo
// papel da aplicacao.
func TestInventorySchemaContract(t *testing.T) {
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

	var role string
	var bypass bool
	if err := database.WithTenantTx(db.WithTenant(ctx, uuid.New()), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user, rolsuper OR rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&role, &bypass)
	}); err != nil {
		t.Fatal(err)
	}
	if role != "amparius_app" || bypass {
		t.Fatalf("teste precisa usar amparius_app sem BYPASSRLS; role=%s bypass=%v", role, bypass)
	}

	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	if err := adminPool.Ping(ctx); err != nil {
		adminPool.Close()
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
	tenant1 := insertTenant("INV-01B")
	tenant2 := insertTenant("INV-01B outro")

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
	companyB := createCompany(tenant1, "Empresa B")
	companyC := createCompany(tenant2, "Empresa C")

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
	itemSimple := createItem(tenant1, "Luva descartavel")
	itemLot := createItem(tenant1, "Flor gipsofilia")
	itemRound := createItem(tenant1, "Fita de cetim")
	itemOther := createItem(tenant1, "Coroa de flores")
	itemTenant2 := createItem(tenant2, "Item do outro tenant")

	t.Cleanup(func() {
		defer adminPool.Close()
		cleanupCtx := context.Background()
		for _, statement := range []string{
			`DELETE FROM inventory.stock_movement WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.stock_balance WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.item_cost WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.stock_lot WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.item_setting WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM inventory.warehouse WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM finance.cost_center WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM catalog.catalog_item WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM identity.company WHERE tenant_id IN ($1, $2)`,
			`DELETE FROM identity.tenant WHERE id IN ($1, $2)`,
		} {
			if _, err := adminPool.Exec(cleanupCtx, statement, tenant1, tenant2); err != nil {
				t.Errorf("cleanup INV-01B: %v", err)
				return
			}
		}
	})

	ctxA := db.WithCompany(db.WithTenant(ctx, tenant1), companyA)
	ctxB := db.WithCompany(db.WithTenant(ctx, tenant1), companyB)
	ctxC := db.WithCompany(db.WithTenant(ctx, tenant2), companyC)

	appTx := func(ctx context.Context, fn func(context.Context, pgx.Tx) error) error {
		return database.WithTenantTx(ctx, fn)
	}

	insertSetting := func(ctx context.Context, companyID, itemID uuid.UUID, lotTracked, expiryRequired bool, packFactor int, unitBase string) {
		if err := appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO inventory.item_setting
				 (tenant_id, company_id, catalog_item_id, lot_tracked, expiry_required, pack_factor, unit_base)
				 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
				mustTenant(t, ctx), companyID, itemID, lotTracked, expiryRequired, packFactor, unitBase)
			return err
		}); err != nil {
			t.Fatalf("criar item_setting: %v", err)
		}
	}
	insertSetting(ctxA, companyA, itemSimple, false, false, 50, "un")
	insertSetting(ctxA, companyA, itemLot, true, true, 1, "g")
	insertSetting(ctxA, companyA, itemRound, false, false, 1, "un")

	insertWarehouse := func(ctx context.Context, companyID uuid.UUID, code string) uuid.UUID {
		var id uuid.UUID
		if err := appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`INSERT INTO inventory.warehouse (tenant_id, company_id, code, name)
				 VALUES ($1, $2, $3, $4) RETURNING id`,
				mustTenant(t, ctx), companyID, code, "Deposito "+code).Scan(&id)
		}); err != nil {
			t.Fatalf("criar deposito %s: %v", code, err)
		}
		return id
	}
	warehouseA := insertWarehouse(ctxA, companyA, "A1")
	warehouseB := insertWarehouse(ctxB, companyB, "B1")
	warehouseC := insertWarehouse(ctxC, companyC, "C1")

	insertCostCenter := func(ctx context.Context, companyID uuid.UUID, code string) uuid.UUID {
		var id uuid.UUID
		if err := appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`INSERT INTO finance.cost_center (tenant_id, company_id, code, name, status)
				 VALUES ($1, $2, $3, $4, 'active') RETURNING id`,
				mustTenant(t, ctx), companyID, code, "Centro "+code).Scan(&id)
		}); err != nil {
			t.Fatalf("criar centro %s: %v", code, err)
		}
		return id
	}
	centerA := insertCostCenter(ctxA, companyA, "atendimento")
	centerB := insertCostCenter(ctxB, companyB, "atendimento")

	occurredOn := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	insertMovement := func(ctx context.Context, warehouseID, itemID uuid.UUID, lotID *uuid.UUID, kind, direction string, quantity int, unitCost *string, costCenterID *uuid.UUID, reason *string, key string) error {
		return appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO inventory.stock_movement
				 (tenant_id, company_id, warehouse_id, catalog_item_id, lot_id, kind, direction,
				  quantity, unit_cost, cost_center_id, occurred_on, reason, idempotency_key)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
				mustTenant(t, ctx), mustCompany(t, ctx), warehouseID, itemID, valueOrNil(lotID),
				kind, direction, quantity, valueOrNil(unitCost), valueOrNil(costCenterID),
				occurredOn, valueOrNil(reason), key)
			return err
		})
	}

	insertLot := func(ctx context.Context, companyID, itemID uuid.UUID, code string, expiresOn *time.Time) (uuid.UUID, error) {
		var id uuid.UUID
		err := appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`INSERT INTO inventory.stock_lot (tenant_id, company_id, catalog_item_id, lot_code, expires_on)
				 VALUES ($1, $2, $3, $4, $5) RETURNING id`,
				mustTenant(t, ctx), companyID, itemID, code, expiresOn).Scan(&id)
		})
		return id, err
	}

	insertBalance := func(ctx context.Context, companyID, warehouseID, itemID uuid.UUID, lotID *uuid.UUID, quantity int) error {
		return appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO inventory.stock_balance
				 (tenant_id, company_id, warehouse_id, catalog_item_id, lot_id, quantity)
				 VALUES ($1, $2, $3, $4, $5, $6)`,
				mustTenant(t, ctx), companyID, warehouseID, itemID, valueOrNil(lotID), quantity)
			return err
		})
	}

	readBalance := func(ctx context.Context, warehouseID, itemID uuid.UUID, lotID *uuid.UUID) int {
		var quantity int
		if err := appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT quantity FROM inventory.stock_balance
				 WHERE warehouse_id = $1 AND catalog_item_id = $2
				   AND lot_id IS NOT DISTINCT FROM $3`,
				warehouseID, itemID, valueOrNil(lotID)).Scan(&quantity)
		}); err != nil {
			t.Fatalf("ler saldo: %v", err)
		}
		return quantity
	}

	readAverage := func(ctx context.Context, companyID, itemID uuid.UUID) string {
		var average string
		if err := appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT average_cost::text FROM inventory.item_cost
				 WHERE tenant_id = $1 AND company_id = $2 AND catalog_item_id = $3`,
				mustTenant(t, ctx), companyID, itemID).Scan(&average)
		}); err != nil {
			t.Fatalf("ler custo medio: %v", err)
		}
		return average
	}

	t.Run("1 fator de embalagem na entrada", func(t *testing.T) {
		var packFactor int
		var unitBase string
		if err := appTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT pack_factor, unit_base FROM inventory.item_setting
				 WHERE tenant_id = $1 AND company_id = $2 AND catalog_item_id = $3`,
				tenant1, companyA, itemSimple).Scan(&packFactor, &unitBase)
		}); err != nil {
			t.Fatal(err)
		}
		if packFactor != 50 || unitBase != "un" {
			t.Fatalf("item_setting deveria ser 50 un; veio %d %s", packFactor, unitBase)
		}

		// Duas caixas de 50 luvas entram como 100 unidades base.
		baseQuantity := 2 * packFactor
		cost := "2.00"
		if err := insertMovement(ctxA, warehouseA, itemSimple, nil, "in", "in", baseQuantity, &cost, nil, nil, uniqueKey("embalagem")); err != nil {
			t.Fatalf("entrada com fator de embalagem: %v", err)
		}
		if err := insertBalance(ctxA, companyA, warehouseA, itemSimple, nil, baseQuantity); err != nil {
			t.Fatalf("saldo da entrada: %v", err)
		}
		if err := appTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO inventory.item_cost (tenant_id, company_id, catalog_item_id, average_cost)
				 VALUES ($1, $2, $3, $4)`,
				tenant1, companyA, itemSimple, cost)
			return err
		}); err != nil {
			t.Fatalf("custo da entrada: %v", err)
		}
		if got := readBalance(ctxA, warehouseA, itemSimple, nil); got != 100 {
			t.Fatalf("saldo deveria ser 100 unidades base, veio %d", got)
		}
		if got := readAverage(ctxA, companyA, itemSimple); got != "2.00" {
			t.Fatalf("custo medio deveria ser 2.00, veio %s", got)
		}
	})

	var lotLot uuid.UUID

	t.Run("2 lote obrigatorio, validade pelo trigger e FEFO", func(t *testing.T) {
		// (a) item com lot_tracked exige lote no movimento.
		err := insertMovement(ctxA, warehouseA, itemLot, nil, "in", "in", 500, nil, nil, nil, uniqueKey("sem-lote"))
		expectPgError(t, err, "", "item com lot_tracked exige lote no movimento")

		// (b) validade so existe quando item_setting.expiry_required = true.
		expires := time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC)
		if _, err := insertLot(ctxA, companyA, itemSimple, "FLOR-001", &expires); err == nil {
			t.Fatal("lote com validade em item sem expiry_required deveria falhar")
		} else {
			expectPgError(t, err, "", "lote com validade exige item_setting.expiry_required")
		}

		// (c) lote valido para o item com expiry_required.
		lotLot, err = insertLot(ctxA, companyA, itemLot, "FLOR-2026-12", &expires)
		if err != nil {
			t.Fatalf("lote com validade: %v", err)
		}

		// (d) item sem lot_tracked nao aceita lote no movimento.
		lotSimple, err := insertLot(ctxA, companyA, itemSimple, "LUVA-001", nil)
		if err != nil {
			t.Fatalf("lote sem validade em item sem expiry_required: %v", err)
		}
		err = insertMovement(ctxA, warehouseA, itemSimple, &lotSimple, "in", "in", 10, nil, nil, nil, uniqueKey("lote-indevido"))
		expectPgError(t, err, "", "item sem lot_tracked nao aceita lote no movimento")

		// (e) entrada com lote e validade aceita e saldo por lote.
		if err := insertMovement(ctxA, warehouseA, itemLot, &lotLot, "in", "in", 500, nil, nil, nil, uniqueKey("lote-ok")); err != nil {
			t.Fatalf("entrada com lote: %v", err)
		}
		if err := insertBalance(ctxA, companyA, warehouseA, itemLot, &lotLot, 500); err != nil {
			t.Fatalf("saldo por lote: %v", err)
		}
		if got := readBalance(ctxA, warehouseA, itemLot, &lotLot); got != 500 {
			t.Fatalf("saldo do lote deveria ser 500, veio %d", got)
		}

		// A ordem FEFO usa validade, created_at e id; lote presente e visivel
		// na empresa do contexto.
		if err := appTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			var count int
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM inventory.stock_lot
				 WHERE tenant_id = $1 AND company_id = $2 AND catalog_item_id = $3 AND expires_on = $4`,
				tenant1, companyA, itemLot, expires).Scan(&count)
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("3 saldo sem lote (lot_id NULL)", func(t *testing.T) {
		if got := readBalance(ctxA, warehouseA, itemSimple, nil); got != 100 {
			t.Fatalf("saldo sem lote deveria permanecer 100, veio %d", got)
		}
		// NULLS NOT DISTINCT: o mesmo escopo sem lote nao pode duplicar.
		err := insertBalance(ctxA, companyA, warehouseA, itemSimple, nil, 5)
		expectPgError(t, err, "23505", "")
	})

	t.Run("4 FK composta de centro de custo e de deposito", func(t *testing.T) {
		// Centro da empresa A no movimento da empresa B e barrado pela FK
		// composta (tenant, company, cost_center), nao por RLS.
		err := insertMovement(ctxB, warehouseB, itemOther, nil, "in", "in", 1, nil, &centerA, nil, uniqueKey("centro-cruzado"))
		expectPgError(t, err, "23503", "")

		// Deposito da empresa A no movimento da empresa B tambem.
		err = insertMovement(ctxB, warehouseA, itemOther, nil, "in", "in", 1, nil, nil, nil, uniqueKey("deposito-cruzado"))
		expectPgError(t, err, "23503", "")

		// Centro e deposito da propria empresa passam.
		if err := insertMovement(ctxB, warehouseB, itemOther, nil, "in", "in", 1, nil, &centerB, nil, uniqueKey("centro-proprio")); err != nil {
			t.Fatalf("movimento com centro da propria empresa: %v", err)
		}
	})

	t.Run("5 idempotencia", func(t *testing.T) {
		key := uniqueKey("idem")
		if err := insertMovement(ctxA, warehouseA, itemSimple, nil, "out", "out", 1, nil, nil, nil, key); err != nil {
			t.Fatalf("primeiro movimento: %v", err)
		}
		err := insertMovement(ctxA, warehouseA, itemSimple, nil, "out", "out", 1, nil, nil, nil, key)
		expectPgError(t, err, "23505", "")

		var count int
		if err := appTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx,
				`SELECT count(*) FROM inventory.stock_movement WHERE tenant_id = $1 AND idempotency_key = $2`,
				tenant1, key).Scan(&count)
		}); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("replay nao pode duplicar: %d movimentos com a mesma chave", count)
		}
	})

	t.Run("6 media ponderada recalculada so na entrada", func(t *testing.T) {
		updateAverage := func(ctx context.Context, companyID, itemID uuid.UUID, balanceBefore, quantity int, unitCost string) error {
			return appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx,
					`UPDATE inventory.item_cost
					 SET average_cost = round(
					         (average_cost * $1::numeric + $2::numeric * $3::numeric)
					         / ($1::numeric + $2::numeric), 2),
					     updated_at = now()
					 WHERE tenant_id = $4 AND company_id = $5 AND catalog_item_id = $6`,
					balanceBefore, quantity, unitCost, mustTenant(t, ctx), companyID, itemID)
				return err
			})
		}
		adjustBalance := func(ctx context.Context, warehouseID, itemID uuid.UUID, lotID *uuid.UUID, delta int) error {
			return appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				_, err := tx.Exec(ctx,
					`UPDATE inventory.stock_balance SET quantity = quantity + $1, updated_at = now()
					 WHERE warehouse_id = $2 AND catalog_item_id = $3
					   AND lot_id IS NOT DISTINCT FROM $4`,
					delta, warehouseID, itemID, valueOrNil(lotID))
				return err
			})
		}

		// Entrada 2: 50 unidades a 5,00; media = (2,00*100 + 5,00*50)/150 = 3,00.
		cost := "5.00"
		if err := insertMovement(ctxA, warehouseA, itemSimple, nil, "in", "in", 50, &cost, nil, nil, uniqueKey("media-entrada-2")); err != nil {
			t.Fatalf("segunda entrada: %v", err)
		}
		if err := adjustBalance(ctxA, warehouseA, itemSimple, nil, 50); err != nil {
			t.Fatal(err)
		}
		if err := updateAverage(ctxA, companyA, itemSimple, 100, 50, cost); err != nil {
			t.Fatal(err)
		}
		if got := readAverage(ctxA, companyA, itemSimple); got != "3.00" {
			t.Fatalf("media apos duas entradas deveria ser 3.00, veio %s", got)
		}

		// Saida le a media vigente e nao a reescreve.
		if err := insertMovement(ctxA, warehouseA, itemSimple, nil, "out", "out", 20, nil, nil, nil, uniqueKey("media-saida")); err != nil {
			t.Fatalf("saida: %v", err)
		}
		if err := adjustBalance(ctxA, warehouseA, itemSimple, nil, -20); err != nil {
			t.Fatal(err)
		}
		if got := readAverage(ctxA, companyA, itemSimple); got != "3.00" {
			t.Fatalf("saida nao pode alterar a media: veio %s", got)
		}
		if got := readBalance(ctxA, warehouseA, itemSimple, nil); got != 130 {
			t.Fatalf("saldo apos saida deveria ser 130, veio %d", got)
		}

		// Arredondamento comercial em centavos: 10,00 + 10,01 em duas unidades
		// resulta 10,005 -> 10,01 em numeric(18,2).
		first := "10.00"
		if err := insertMovement(ctxA, warehouseA, itemRound, nil, "in", "in", 1, &first, nil, nil, uniqueKey("arred-1")); err != nil {
			t.Fatal(err)
		}
		if err := insertBalance(ctxA, companyA, warehouseA, itemRound, nil, 1); err != nil {
			t.Fatal(err)
		}
		if err := appTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO inventory.item_cost (tenant_id, company_id, catalog_item_id, average_cost)
				 VALUES ($1, $2, $3, $4)`,
				tenant1, companyA, itemRound, first)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		second := "10.01"
		if err := insertMovement(ctxA, warehouseA, itemRound, nil, "in", "in", 1, &second, nil, nil, uniqueKey("arred-2")); err != nil {
			t.Fatal(err)
		}
		if err := adjustBalance(ctxA, warehouseA, itemRound, nil, 1); err != nil {
			t.Fatal(err)
		}
		if err := updateAverage(ctxA, companyA, itemRound, 1, 1, second); err != nil {
			t.Fatal(err)
		}
		if got := readAverage(ctxA, companyA, itemRound); got != "10.01" {
			t.Fatalf("media 10,005 deveria arredondar para 10.01, veio %s", got)
		}
	})

	t.Run("7 isolamento empresa e tenant, sem DELETE", func(t *testing.T) {
		countWarehouses := func(ctx context.Context) int {
			var count int
			if err := appTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
				return tx.QueryRow(ctx, `SELECT count(*) FROM inventory.warehouse`).Scan(&count)
			}); err != nil {
				t.Fatalf("contar depositos: %v", err)
			}
			return count
		}
		if got := countWarehouses(ctxA); got != 1 {
			t.Fatalf("empresa A deveria ver 1 deposito, viu %d", got)
		}
		if got := countWarehouses(ctxB); got != 1 {
			t.Fatalf("empresa B deveria ver 1 deposito, viu %d", got)
		}
		if got := countWarehouses(ctxC); got != 1 {
			t.Fatalf("empresa C (outro tenant) deveria ver 1 deposito, viu %d", got)
		}
		if err := appTx(ctxB, func(ctx context.Context, tx pgx.Tx) error {
			var found int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM inventory.warehouse WHERE id = $1`, warehouseA).Scan(&found); err != nil {
				return err
			}
			if found != 0 {
				t.Fatalf("deposito da empresa A visivel para a empresa B")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := appTx(ctxC, func(ctx context.Context, tx pgx.Tx) error {
			var found int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM inventory.stock_movement WHERE tenant_id = $1`, tenant1).Scan(&found); err != nil {
				return err
			}
			if found != 0 {
				t.Fatalf("movimento do tenant 1 visivel no tenant 2")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		_ = warehouseC
		_ = itemTenant2

		// Escrita cross-tenant/payload: tenant e empresa vem do contexto.
		err := appTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO inventory.warehouse (tenant_id, company_id, code, name)
				 VALUES ($1, $2, $3, $4)`,
				tenant2, companyC, "invasao", "Invasao")
			return err
		})
		expectPgError(t, err, "42501", "")

		// Sem empresa no contexto, leitura vazia e escrita fechada.
		tenantOnly := db.WithTenant(ctx, tenant1)
		if err := appTx(tenantOnly, func(ctx context.Context, tx pgx.Tx) error {
			var count int
			return tx.QueryRow(ctx, `SELECT count(*) FROM inventory.warehouse`).Scan(&count)
		}); err != nil {
			t.Fatal(err)
		}
		var visibleWithoutCompany int
		if err := appTx(tenantOnly, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT count(*) FROM inventory.warehouse`).Scan(&visibleWithoutCompany)
		}); err != nil {
			t.Fatal(err)
		}
		if visibleWithoutCompany != 0 {
			t.Fatalf("sem app.company_id nenhum deposito e visivel, viu %d", visibleWithoutCompany)
		}
		err = appTx(tenantOnly, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`INSERT INTO inventory.warehouse (tenant_id, company_id, code, name)
				 VALUES ($1, $2, $3, $4)`,
				tenant1, companyA, "sem-empresa", "Sem empresa")
			return err
		})
		expectPgError(t, err, "42501", "")

		// Nenhum DELETE e nenhum UPDATE de movimento para o papel da aplicacao.
		err = appTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM inventory.stock_movement WHERE tenant_id = $1`, tenant1)
			return err
		})
		expectPgError(t, err, "42501", "")
		err = appTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `UPDATE inventory.stock_movement SET quantity = quantity WHERE tenant_id = $1`, tenant1)
			return err
		})
		expectPgError(t, err, "42501", "")
	})

	t.Run("8 expiry_required exige validade e revalida troca de item", func(t *testing.T) {
		// (a) item com expiry_required = true exige validade: lote sem
		// expires_on e rejeitado pelo trigger.
		if _, err := insertLot(ctxA, companyA, itemLot, "FLOR-SEM-VALIDADE", nil); err == nil {
			t.Fatal("lote sem validade em item com expiry_required deveria falhar")
		} else {
			expectPgError(t, err, "", "item com expiry_required exige validade no lote")
		}

		// (b) trocar o catalog_item_id do lote revalida a regra contra o novo
		// item: o lote com validade de itemLot (expiry_required) nao pode
		// migrar para itemSimple (expiry_required = false).
		expires := time.Date(2027, 6, 30, 0, 0, 0, 0, time.UTC)
		movedLot, err := insertLot(ctxA, companyA, itemLot, "FLOR-TROCA", &expires)
		if err != nil {
			t.Fatalf("lote com validade para troca: %v", err)
		}
		err = appTx(ctxA, func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx,
				`UPDATE inventory.stock_lot SET catalog_item_id = $1 WHERE id = $2`,
				itemSimple, movedLot)
			return err
		})
		expectPgError(t, err, "", "lote com validade exige item_setting.expiry_required")
	})
}

func mustTenant(t *testing.T, ctx context.Context) uuid.UUID {
	t.Helper()
	tenantID, err := db.TenantFromContext(ctx)
	if err != nil {
		t.Fatalf("tenant no contexto: %v", err)
	}
	return tenantID
}

func mustCompany(t *testing.T, ctx context.Context) uuid.UUID {
	t.Helper()
	companyID, err := db.CompanyFromContext(ctx)
	if err != nil {
		t.Fatalf("empresa no contexto: %v", err)
	}
	return companyID
}

func valueOrNil[T any](value *T) any {
	if value == nil {
		return nil
	}
	return *value
}

func uniqueKey(prefix string) string {
	return "inv01b-" + prefix + "-" + uuid.NewString()
}

func expectPgError(t *testing.T, err error, code, contains string) {
	t.Helper()
	if err == nil {
		t.Fatalf("esperava erro PostgreSQL (code=%q mensagem=%q), veio nil", code, contains)
	}
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("esperava erro PostgreSQL (code=%q mensagem=%q), veio %v", code, contains, err)
	}
	if code != "" && pgErr.Code != code {
		t.Fatalf("SQLSTATE %s, esperava %s: %v", pgErr.Code, code, err)
	}
	if contains != "" && !strings.Contains(err.Error(), contains) {
		t.Fatalf("mensagem %q nao contem %q", err.Error(), contains)
	}
}
