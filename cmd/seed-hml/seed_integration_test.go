package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// seedFixture segue o mesmo padrão de internal/modules/identity: pool de
// aplicação (amparius_app, sob RLS, igual a produção) e pool administrativo
// só para limpeza.
type seedFixture struct {
	ctx       context.Context
	database  *db.DB
	adminPool *pgxpool.Pool
	repo      *identity.Repository
	tenantIDs []uuid.UUID
}

func newSeedFixture(t *testing.T) *seedFixture {
	t.Helper()
	dsn := os.Getenv("AMPA_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("AMPA_TEST_POSTGRES_DSN não definido")
	}
	adminDSN := os.Getenv("AMPA_TEST_POSTGRES_ADMIN_DSN")
	if adminDSN == "" {
		t.Skip("AMPA_TEST_POSTGRES_ADMIN_DSN não definido; fixtures exigem cleanup administrativo")
	}

	ctx := context.Background()
	database, err := db.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	adminPool, err := pgxpool.New(ctx, adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(adminPool.Close)
	if err := adminPool.Ping(ctx); err != nil {
		t.Fatal(err)
	}

	repo, err := identity.NewRepository(database)
	if err != nil {
		t.Fatal(err)
	}

	f := &seedFixture{ctx: ctx, database: database, adminPool: adminPool, repo: repo}
	t.Cleanup(func() { f.cleanup(t) })
	return f
}

func (f *seedFixture) cleanup(t *testing.T) {
	t.Helper()
	if len(f.tenantIDs) == 0 {
		return
	}
	ctx := context.Background()
	tx, err := f.adminPool.Begin(ctx)
	if err != nil {
		t.Errorf("cleanup: abrir transação administrativa: %v", err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	statements := []string{
		"DELETE FROM identity.credential_token WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.login_audit WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.refresh_token WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.user_company WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.onboarding_request WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.user_role WHERE tenant_id = ANY($1::uuid[])",
		// user_group/group_permission/access_group referenciam app_user e passaram
		// a existir em todo onboarding (migration 0051, RBAC-01B): saem antes.
		"DELETE FROM identity.user_group WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.group_permission WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.access_group WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.app_user WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.role WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.establishment WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.company WHERE tenant_id = ANY($1::uuid[])",
		"DELETE FROM identity.tenant WHERE id = ANY($1::uuid[])",
	}
	for _, statement := range statements {
		if _, err = tx.Exec(ctx, statement, f.tenantIDs); err != nil {
			t.Errorf("cleanup: %s: %v", statement, err)
			return
		}
	}
	if err = tx.Commit(ctx); err != nil {
		t.Errorf("cleanup: commit: %v", err)
	}
}

func testParams(email string) params {
	return params{
		ownerEmail:      email,
		ownerName:       "Dono de Teste",
		tenantName:      defaultTenantName,
		tenantDocument:  defaultTenantDocument + "-" + strings.ReplaceAll(email, "@", "-"),
		companyName:     defaultCompanyName,
		companyDocument: defaultCompanyDocument + "-" + strings.ReplaceAll(email, "@", "-"),
		companyKind:     defaultCompanyKind,
		establishName:   defaultEstablishmentName,
		establishDoc:    defaultEstablishmentDocument + "-" + strings.ReplaceAll(email, "@", "-"),
		street:          defaultStreet,
		number:          defaultNumber,
		city:            defaultCity,
		state:           defaultState,
		zip:             defaultZip,
		tokenTTL:        time.Hour,
	}
}

// TestSeed_FirstRunIssuesToken cobre a primeira execução: tenant/empresa/dono
// criados, status pending_auth e um token de bootstrap emitido.
func TestSeed_FirstRunIssuesToken(t *testing.T) {
	f := newSeedFixture(t)
	email := "owner.seed-test-1@amparius.invalid"
	p := testParams(email)

	outcome, err := Seed(f.ctx, f.repo, p)
	if err != nil {
		t.Fatal(err)
	}
	f.tenantIDs = append(f.tenantIDs, outcome.TenantID)

	if outcome.OwnerStatus != "pending_auth" {
		t.Fatalf("status = %q, esperado pending_auth", outcome.OwnerStatus)
	}
	if !outcome.TokenIssued || outcome.TokenPurpose != "bootstrap" {
		t.Fatalf("esperava token de bootstrap emitido, outcome=%+v", outcome)
	}
	if outcome.Token == "" {
		t.Fatal("token vazio")
	}
}

// TestSeed_Idempotent cobre a reexecução com o mesmo e-mail: nenhum
// tenant/usuário duplicado e, por padrão (sem -reissue-token), nenhum novo
// token quando já existe um token de bootstrap utilizável.
func TestSeed_Idempotent(t *testing.T) {
	f := newSeedFixture(t)
	email := "owner.seed-test-2@amparius.invalid"
	p := testParams(email)

	first, err := Seed(f.ctx, f.repo, p)
	if err != nil {
		t.Fatal(err)
	}
	f.tenantIDs = append(f.tenantIDs, first.TenantID)
	if !first.TokenIssued {
		t.Fatal("primeira execução deveria emitir token")
	}

	second, err := Seed(f.ctx, f.repo, p)
	if err != nil {
		t.Fatal(err)
	}

	if second.TenantID != first.TenantID || second.CompanyID != first.CompanyID || second.OwnerUserID != first.OwnerUserID {
		t.Fatalf("reexecução não é idempotente: first=%+v second=%+v", first, second)
	}
	if second.TokenIssued {
		t.Fatal("reexecução sem -reissue-token não deveria emitir token novo quando já existe um utilizável")
	}

	var tenantCount int
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT count(*) FROM identity.tenant WHERE id = $1`, first.TenantID,
	).Scan(&tenantCount); err != nil {
		t.Fatal(err)
	}
	if tenantCount != 1 {
		t.Fatalf("tenant duplicado: count=%d", tenantCount)
	}

	var tokenCount int
	if err := f.adminPool.QueryRow(f.ctx,
		`SELECT count(*) FROM identity.credential_token WHERE tenant_id = $1 AND user_id = $2`,
		first.TenantID, first.OwnerUserID,
	).Scan(&tokenCount); err != nil {
		t.Fatal(err)
	}
	if tokenCount != 1 {
		t.Fatalf("esperava exatamente 1 token de credencial, encontrou %d", tokenCount)
	}
}

// TestSeed_ReissueExplicit cobre a emissão de um segundo token só quando
// -reissue-token é passado explicitamente, e que o token em si é de uso
// único (duas emissões produzem valores diferentes).
func TestSeed_ReissueExplicit(t *testing.T) {
	f := newSeedFixture(t)
	email := "owner.seed-test-3@amparius.invalid"
	p := testParams(email)

	first, err := Seed(f.ctx, f.repo, p)
	if err != nil {
		t.Fatal(err)
	}
	f.tenantIDs = append(f.tenantIDs, first.TenantID)

	p.reissueToken = true
	second, err := Seed(f.ctx, f.repo, p)
	if err != nil {
		t.Fatal(err)
	}

	if !second.TokenIssued {
		t.Fatal("esperava token emitido com -reissue-token")
	}
	if second.Token == first.Token {
		t.Fatal("token reemitido é idêntico ao primeiro; token deveria ser único por emissão")
	}
}

// TestSeed_ActiveUserNeedsExplicitFlag cobre o caso do usuário já ativo
// (bootstrap já concluído): sem -reissue-token nenhum token de recovery é
// emitido.
func TestSeed_ActiveUserNeedsExplicitFlag(t *testing.T) {
	f := newSeedFixture(t)
	email := "owner.seed-test-4@amparius.invalid"
	p := testParams(email)

	first, err := Seed(f.ctx, f.repo, p)
	if err != nil {
		t.Fatal(err)
	}
	f.tenantIDs = append(f.tenantIDs, first.TenantID)

	// Ativa a senha pelo mesmo caminho de POST /v1/auth/bootstrap/complete,
	// via identity.complete_credential (CompleteCredential), sem depender de
	// LoginService neste pacote.
	hash, algo := "$argon2id$v=19$m=65536,t=1,p=4$dGVzdA$dGVzdA", "argon2id-v1"
	ctxTenant := db.WithTenant(f.ctx, first.TenantID)
	_, _, err = f.repo.CompleteCredential(ctxTenant, first.Token, "bootstrap", hash, algo)
	if err != nil {
		t.Fatal(err)
	}

	second, err := Seed(f.ctx, f.repo, p)
	if err != nil {
		t.Fatal(err)
	}
	if second.OwnerStatus != "active" {
		t.Fatalf("status = %q, esperado active após completar bootstrap", second.OwnerStatus)
	}
	if second.TokenIssued {
		t.Fatal("usuário ativo sem -reissue-token não deveria receber token novo")
	}

	p.reissueToken = true
	third, err := Seed(f.ctx, f.repo, p)
	if err != nil {
		t.Fatal(err)
	}
	if !third.TokenIssued || third.TokenPurpose != "recovery" {
		t.Fatalf("esperava token de recovery com -reissue-token, outcome=%+v", third)
	}
}

// TestPrintOutcome_NoTokenLeakageOnSkip garante que, quando nenhum token é
// emitido, a saída não inventa nem expõe nenhum valor de token.
func TestPrintOutcome_NoTokenLeakageOnSkip(t *testing.T) {
	outcome := SeedOutcome{
		TenantID:    uuid.New(),
		CompanyID:   uuid.New(),
		OwnerUserID: uuid.New(),
		OwnerStatus: "active",
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	printOutcome(w, outcome)
	w.Close()

	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "TOKEN=") {
		t.Fatalf("saída não deveria conter TOKEN= quando nenhum token foi emitido: %q", out)
	}
}
