package finance_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"strings"
)

func TestOnboardingSeedCategoriesPostgres(t *testing.T) {
	dsn, adminDSN := os.Getenv("AMPA_TEST_POSTGRES_DSN"), os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if dsn == "" || adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN e AMPA_TEST_POSTGRES_ADMIN_DSN são necessários")
	}
	ctx := context.Background()
	app, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	admin, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	repo, err := identity.NewRepository(app)
	if err != nil {
		t.Fatal(err)
	}

	type category struct {
		code, name, direction string
		order                 int
	}
	// Contrato de produto: docs/design/financeiro-272-categorias-gerenciais.md, §1.
	expected := []category{
		{"salarios_encargos", "Salários e encargos", "payable", 10},
		{"aluguel", "Aluguel", "payable", 20},
		{"agua_luz_telefone", "Água, luz, telefone e internet", "payable", 30},
		{"materiais_escritorio", "Materiais de escritório", "payable", 40},
		{"manutencao_predial", "Manutenção predial", "payable", 50},
		{"marketing_publicidade", "Marketing e publicidade", "payable", 60},
		{"impostos_taxas", "Impostos e taxas", "payable", 70},
		{"tarifas_bancarias", "Tarifas bancárias", "payable", 80},
		{"combustivel_veiculos", "Combustível e veículos", "payable", 90},
		{"seguros", "Seguros", "payable", 100},
		{"servicos_terceiros", "Serviços de terceiros", "payable", 110},
		{"vendas_avulsas", "Vendas avulsas", "receivable", 120},
		{"juros_multas_recebidos", "Juros e multas recebidos", "receivable", 125},
		{"outras_receitas", "Outras receitas", "receivable", 130},
		{"outras_despesas", "Outras despesas", "payable", 140},
		{"servicos_funerarios", "Serviços funerários", "receivable", 200},
		{"planos_funerarios", "Planos funerários (assinatura)", "receivable", 210},
		{"urnas_caixoes", "Urnas e caixões", "payable", 220},
		{"transporte_funebre", "Transporte fúnebre", "payable", 230},
		{"preparacao_tanatopraxia", "Preparação e tanatopraxia", "payable", 240},
		{"flores_coroas_funeral", "Flores e coroas (funeral)", "payable", 250},
		{"taxas_cartorio_documentos", "Taxas de cartório e documentos", "payable", 260},
		{"venda_jazigos", "Venda de jazigos e gavetas", "receivable", 300},
		{"taxa_manutencao_perpetua", "Taxa de manutenção perpétua", "receivable", 310},
		{"servicos_exumacao_translado", "Exumação e translado", "receivable", 320},
		{"construcao_reforma_jazigo", "Construção e reforma de jazigo", "payable", 330},
		{"jardinagem_limpeza", "Jardinagem e limpeza de área", "payable", 340},
		{"venda_flores_arranjos", "Venda de flores e arranjos", "receivable", 400},
		{"compra_flores_insumos", "Compra de flores e insumos", "payable", 410},
		{"entrega_frete", "Entrega e frete", "both", 420},
		{"refrigeracao_conservacao", "Refrigeração e conservação", "payable", 430},
	}
	assertSeed := func(tenant uuid.UUID, altered bool) {
		t.Helper()
		rows, err := admin.Query(ctx, `SELECT code,name,direction_hint,display_order,company_id,origin,status
   FROM finance.category WHERE tenant_id=$1 ORDER BY display_order,code`, tenant)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		index := 0
		for rows.Next() {
			var got category
			var company *uuid.UUID
			var origin, status string
			if err := rows.Scan(&got.code, &got.name, &got.direction, &got.order, &company, &origin, &status); err != nil {
				t.Fatal(err)
			}
			if index >= len(expected) {
				t.Fatalf("tenant %s: categoria excedente %+v", tenant, got)
			}
			want, wantStatus := expected[index], "active"
			if altered && want.code == "salarios_encargos" {
				want.name, wantStatus = "Folha ajustada", "inactive"
			}
			if got != want || company != nil || origin != "seed" || status != wantStatus {
				t.Fatalf("tenant %s: categoria %+v company=%v origin=%s status=%s, esperado %+v global seed %s", tenant, got, company, origin, status, want, wantStatus)
			}
			index++
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		if index != len(expected) {
			t.Fatalf("tenant %s: %d categorias, esperadas %d", tenant, index, len(expected))
		}
	}

	request := identity.DevelopmentRequest("seed-company-" + uuid.NewString())
	complete, err := repo.Onboard(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	cleanupOnboardedTenants(t, admin, []uuid.UUID{complete.TenantID})
	assertSeed(complete.TenantID, false)

	noCompanyRequest := identity.DevelopmentRequest("seed-no-company-" + uuid.NewString())
	onboardWithoutCompany := func() identity.TenantProvisionResult {
		t.Helper()
		var result identity.TenantProvisionResult
		err := app.WithSystemTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT tenant_id,owner_user_id FROM identity.create_onboarding_without_company($1,$2,$3,$4,$5)`,
				noCompanyRequest.OnboardingKey, noCompanyRequest.TenantName, noCompanyRequest.TenantDocument,
				noCompanyRequest.OwnerEmail, noCompanyRequest.OwnerName).Scan(&result.TenantID, &result.OwnerUserID)
		})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	noCompany := onboardWithoutCompany()
	cleanupOnboardedTenants(t, admin, []uuid.UUID{noCompany.TenantID})
	assertSeed(noCompany.TenantID, false)

	for _, account := range []identity.TenantProvisionResult{{TenantID: complete.TenantID, OwnerUserID: complete.OwnerUserID}, noCompany} {
		var groups, ownerMembership int
		if err := admin.QueryRow(ctx, `SELECT
   (SELECT count(*) FROM identity.access_group WHERE tenant_id=$1 AND code IN ('owner','access_manager') AND system_group),
   (SELECT count(*) FROM identity.user_group ug JOIN identity.access_group g
    ON g.tenant_id=ug.tenant_id AND g.id=ug.group_id
    WHERE ug.tenant_id=$1 AND ug.user_id=$2 AND g.code='owner')`, account.TenantID, account.OwnerUserID).Scan(&groups, &ownerMembership); err != nil {
			t.Fatal(err)
		}
		if groups != 2 || ownerMembership != 1 {
			t.Fatalf("tenant %s: grupos RBAC=%d, vínculos ao grupo owner=%d", account.TenantID, groups, ownerMembership)
		}
	}
	var ownerLinked bool
	if err := admin.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identity.user_company WHERE tenant_id=$1 AND user_id=$2 AND company_id=$3)`,
		complete.TenantID, complete.OwnerUserID, complete.CompanyID).Scan(&ownerLinked); err != nil {
		t.Fatal(err)
	}
	if !ownerLinked {
		t.Fatal("onboarding completo sem vínculo owner-empresa")
	}
	var companyCount, establishmentCount, linkCount int
	if err := admin.QueryRow(ctx, `SELECT
  (SELECT count(*) FROM identity.company WHERE tenant_id=$1),
  (SELECT count(*) FROM identity.establishment WHERE tenant_id=$1),
  (SELECT count(*) FROM identity.user_company WHERE tenant_id=$1)`, noCompany.TenantID).Scan(&companyCount, &establishmentCount, &linkCount); err != nil {
		t.Fatal(err)
	}
	if companyCount != 0 || establishmentCount != 0 || linkCount != 0 {
		t.Fatalf("onboarding sem empresa: empresas=%d estabelecimentos=%d vínculos=%d", companyCount, establishmentCount, linkCount)
	}

	replay, err := repo.Onboard(ctx, request)
	if err != nil || replay != complete {
		t.Fatalf("replay onboarding completo: %+v, %v", replay, err)
	}
	if replay := onboardWithoutCompany(); replay != noCompany {
		t.Fatalf("replay onboarding sem empresa: %+v", replay)
	}
	assertSeed(complete.TenantID, false)
	assertSeed(noCompany.TenantID, false)

	reseed := func(tenant uuid.UUID) {
		t.Helper()
		if _, err := admin.Exec(ctx, `SELECT finance.seed_categories($1)`, tenant); err != nil {
			t.Fatalf("reseed como dono: %v", err)
		}
	}
	reseed(complete.TenantID)
	assertSeed(complete.TenantID, false)
	tag, err := admin.Exec(ctx, `UPDATE finance.category SET name='Folha ajustada',status='inactive'
  WHERE tenant_id=$1 AND company_id IS NULL AND code='salarios_encargos'`, complete.TenantID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("alterar seed: %v (%s)", err, tag)
	}
	reseed(complete.TenantID)
	assertSeed(complete.TenantID, true)

	// A lacuna torna observável qualquer efeito de uma execução indevida.
	tag, err = admin.Exec(ctx, `DELETE FROM finance.category WHERE tenant_id=$1 AND company_id IS NULL AND code='salarios_encargos'`, noCompany.TenantID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("preparar lacuna: %v (%s)", err, tag)
	}
	err = app.WithTenantTx(db.WithTenant(ctx, noCompany.TenantID), func(ctx context.Context, tx pgx.Tx) error {
		var role string
		var elevated bool
		if err := tx.QueryRow(ctx, `SELECT current_user,rolsuper OR rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&role, &elevated); err != nil {
			return err
		}
		if role != "amparius_app" || elevated {
			t.Errorf("papel de teste inesperado: %s, elevado=%t", role, elevated)
		}
		_, err := tx.Exec(ctx, `SELECT finance.seed_categories($1)`, noCompany.TenantID)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("seed como amparius_app: esperado 42501, obtido %v", err)
	}
	var count int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM finance.category WHERE tenant_id=$1`, noCompany.TenantID).Scan(&count); err != nil || count != len(expected)-1 {
		t.Fatalf("categorias após tentativa negada: %d, erro=%v", count, err)
	}
	reseed(noCompany.TenantID)
	assertSeed(noCompany.TenantID, false)
	tag, err = admin.Exec(ctx, `DELETE FROM finance.category WHERE tenant_id=$1 AND code='salarios_encargos'`, noCompany.TenantID)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("preparar colisão: %v (%s)", err, tag)
	}
	var custom uuid.UUID
	if err := admin.QueryRow(ctx, `INSERT INTO finance.category(tenant_id,code,name,direction_hint)
 VALUES($1,'folha_custom','Salários e encargos','both') RETURNING id`, noCompany.TenantID).Scan(&custom); err != nil {
		t.Fatal(err)
	}
	config, err := pgx.ParseConfig(adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	var diagnostic string
	config.OnNotice = func(_ *pgconn.PgConn, notice *pgconn.Notice) { diagnostic = notice.Message }
	conn, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err = conn.Exec(ctx, `SELECT finance.seed_categories($1)`, noCompany.TenantID); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diagnostic, "1 categorias de seed ausentes") || !strings.Contains(diagnostic, "salarios_encargos") {
		t.Fatalf("diagnóstico: %q", diagnostic)
	}
	var kept, seedCount int
	if err := admin.QueryRow(ctx, `SELECT count(*) FILTER(WHERE id=$2 AND name='Salários e encargos' AND origin='custom'),
  count(*) FILTER(WHERE origin='seed'),count(*) FROM finance.category WHERE tenant_id=$1`, noCompany.TenantID, custom).Scan(&kept, &seedCount, &count); err != nil {
		t.Fatal(err)
	}
	if kept != 1 || seedCount != 30 || count != 31 {
		t.Fatalf("colisão: custom=%d seed=%d total=%d", kept, seedCount, count)
	}

}
