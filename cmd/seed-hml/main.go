// Comando seed-hml: utilitário de homologação que semeia o primeiro
// tenant/usuário dono quando não existe nenhuma credencial em hml
// (ADR 0048 §12, docs/operations/hml-login-publicacao.md §4, opção A).
//
// O DSN do PostgreSQL vem só de variável de ambiente (AMPA_SEED_POSTGRES_DSN);
// nunca é aceito como argumento nem é logado. O papel usado na conexão deve
// ser amparius_app (NOSUPERUSER NOBYPASSRLS) — o mesmo papel de produção —
// porque identity.create_onboarding e identity.complete_credential são
// SECURITY DEFINER e já concedem a superfície mínima necessária; usar o papel
// administrativo aqui estaria fora do que a fatia precisa.
//
// Idempotente: a chave de onboarding é derivada do e-mail do dono, então
// repetir a execução para o mesmo e-mail não duplica tenant/usuário. Se o
// usuário já existir, nenhum token novo é emitido a menos que -reissue-token
// seja passado explicitamente. O token de uso único só existe em memória
// durante esta execução e é impresso em stdout uma única vez — nunca em log,
// arquivo ou repositório.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/alltomatos/amparius/internal/modules/identity"
	"github.com/alltomatos/amparius/internal/platform/db"
	"github.com/google/uuid"
)

const (
	defaultTenantName            = "Amparius Homologação"
	defaultTenantDocument        = "HML-TENANT-AMPARIUS"
	defaultCompanyName           = "Amparius Funerária Homologação"
	defaultCompanyDocument       = "00.000.000/0000-HML"
	defaultCompanyKind           = "funeral"
	defaultEstablishmentName     = "Amparius Fortaleza Homologação"
	defaultEstablishmentDocument = "00.000.000/0001-HML"
	defaultStreet                = "Rua de Homologação"
	defaultNumber                = "000"
	defaultCity                  = "Fortaleza"
	defaultState                 = "CE"
	defaultZip                   = "60000-000"
	defaultTokenTTL              = 24 * time.Hour

	onboardingKeyPrefix = "hml-seed/v1:"
)

type params struct {
	ownerEmail      string
	ownerName       string
	tenantName      string
	tenantDocument  string
	companyName     string
	companyDocument string
	companyKind     string
	establishName   string
	establishDoc    string
	street          string
	number          string
	city            string
	state           string
	zip             string
	tokenTTL        time.Duration
	reissueToken    bool
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "seed-hml: erro fatal: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr *os.File) error {
	p, dsn, err := parseParams(args, stderr)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	database, err := db.New(ctx, dsn)
	if err != nil {
		return fmt.Errorf("conectar ao postgres: %w", err)
	}
	defer database.Close()

	repo, err := identity.NewRepository(database)
	if err != nil {
		return fmt.Errorf("preparar repositório de identidade: %w", err)
	}

	outcome, err := Seed(ctx, repo, p)
	if err != nil {
		return err
	}

	printOutcome(stdout, outcome)
	return nil
}

func parseParams(args []string, stderr *os.File) (params, string, error) {
	fs := flag.NewFlagSet("seed-hml", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var p params
	fs.StringVar(&p.ownerEmail, "owner-email", lookupEnv("SEED_OWNER_EMAIL", ""), "e-mail do primeiro usuário dono (obrigatório; também SEED_OWNER_EMAIL)")
	fs.StringVar(&p.ownerName, "owner-name", lookupEnv("SEED_OWNER_NAME", ""), "nome do primeiro usuário dono (obrigatório; também SEED_OWNER_NAME)")
	fs.StringVar(&p.tenantName, "tenant-name", lookupEnv("SEED_TENANT_NAME", defaultTenantName), "nome do tenant")
	fs.StringVar(&p.tenantDocument, "tenant-document", lookupEnv("SEED_TENANT_DOCUMENT", defaultTenantDocument), "documento do tenant")
	fs.StringVar(&p.companyName, "company-name", lookupEnv("SEED_COMPANY_NAME", defaultCompanyName), "nome da empresa sede")
	fs.StringVar(&p.companyDocument, "company-document", lookupEnv("SEED_COMPANY_DOCUMENT", defaultCompanyDocument), "documento da empresa sede")
	fs.StringVar(&p.companyKind, "company-kind", lookupEnv("SEED_COMPANY_KIND", defaultCompanyKind), "tipo da empresa")
	fs.StringVar(&p.establishName, "establishment-name", lookupEnv("SEED_ESTABLISHMENT_NAME", defaultEstablishmentName), "nome do estabelecimento sede")
	fs.StringVar(&p.establishDoc, "establishment-document", lookupEnv("SEED_ESTABLISHMENT_DOCUMENT", defaultEstablishmentDocument), "documento do estabelecimento sede")
	fs.StringVar(&p.street, "street", lookupEnv("SEED_STREET", defaultStreet), "logradouro")
	fs.StringVar(&p.number, "number", lookupEnv("SEED_NUMBER", defaultNumber), "número")
	fs.StringVar(&p.city, "city", lookupEnv("SEED_CITY", defaultCity), "cidade")
	fs.StringVar(&p.state, "state", lookupEnv("SEED_STATE", defaultState), "UF")
	fs.StringVar(&p.zip, "zip", lookupEnv("SEED_ZIP", defaultZip), "CEP")
	fs.DurationVar(&p.tokenTTL, "token-ttl", defaultTokenTTL, "validade do token de bootstrap/recovery emitido")
	fs.BoolVar(&p.reissueToken, "reissue-token", false, "reemite token mesmo se o usuário já existir (SEED_REISSUE_TOKEN=true)")

	if err := fs.Parse(args); err != nil {
		return params{}, "", err
	}

	if lookupEnvBool("SEED_REISSUE_TOKEN") {
		p.reissueToken = true
	}

	p.ownerEmail = strings.ToLower(strings.TrimSpace(p.ownerEmail))
	p.ownerName = strings.TrimSpace(p.ownerName)
	if p.ownerEmail == "" {
		return params{}, "", errors.New("owner-email obrigatório (flag -owner-email ou env SEED_OWNER_EMAIL)")
	}
	if p.ownerName == "" {
		return params{}, "", errors.New("owner-name obrigatório (flag -owner-name ou env SEED_OWNER_NAME)")
	}

	dsn := os.Getenv("AMPA_SEED_POSTGRES_DSN")
	if strings.TrimSpace(dsn) == "" {
		return params{}, "", errors.New("AMPA_SEED_POSTGRES_DSN obrigatório (variável de ambiente; nunca argumento)")
	}

	return p, dsn, nil
}

func lookupEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func lookupEnvBool(key string) bool {
	v, ok := os.LookupEnv(key)
	return ok && (v == "1" || strings.EqualFold(v, "true"))
}

// SeedOutcome resume o resultado sem nenhum dado sensível além do token
// emitido nesta execução (que o chamador deve imprimir uma única vez e nunca
// persistir).
type SeedOutcome struct {
	TenantID     uuid.UUID
	CompanyID    uuid.UUID
	OwnerUserID  uuid.UUID
	OwnerStatus  string
	TokenIssued  bool
	TokenPurpose string
	Token        string
	TokenExpires time.Time
}

// Seed cria (de forma idempotente) o tenant/empresa/usuário dono e, conforme
// o estado atual e a flag reissueToken, emite um token de uso único.
func Seed(ctx context.Context, repo *identity.Repository, p params) (SeedOutcome, error) {
	onboardingKey := deriveOnboardingKey(p.ownerEmail)

	result, err := repo.Onboard(ctx, identity.OnboardingRequest{
		OnboardingKey:         onboardingKey,
		TenantName:            p.tenantName,
		TenantDocument:        p.tenantDocument,
		CompanyDocument:       p.companyDocument,
		CompanyName:           p.companyName,
		CompanyKind:           p.companyKind,
		EstablishmentDocument: p.establishDoc,
		EstablishmentName:     p.establishName,
		Street:                p.street,
		Number:                p.number,
		City:                  p.city,
		State:                 p.state,
		Zip:                   p.zip,
		OwnerEmail:            p.ownerEmail,
		OwnerName:             p.ownerName,
	})
	if err != nil {
		return SeedOutcome{}, fmt.Errorf("onboarding idempotente: %w", err)
	}

	ctx = db.WithTenant(ctx, result.TenantID)

	status, err := repo.OwnerStatus(ctx, result.OwnerUserID)
	if err != nil {
		return SeedOutcome{}, fmt.Errorf("ler status do usuário dono: %w", err)
	}

	outcome := SeedOutcome{
		TenantID:    result.TenantID,
		CompanyID:   result.CompanyID,
		OwnerUserID: result.OwnerUserID,
		OwnerStatus: status,
	}

	switch status {
	case "pending_auth":
		usable, err := repo.HasUsableCredentialToken(ctx, result.OwnerUserID, "bootstrap")
		if err != nil {
			return SeedOutcome{}, fmt.Errorf("verificar token de bootstrap existente: %w", err)
		}
		// Primeira execução (nenhum token utilizável ainda) emite sempre;
		// reexecuções só emitem de novo com -reissue-token, para não deixar
		// vários tokens válidos acumulados sem necessidade.
		if usable && !p.reissueToken {
			break
		}
		token, expiresAt, err := repo.IssueCredentialToken(ctx, result.OwnerUserID, "bootstrap", p.tokenTTL)
		if err != nil {
			return SeedOutcome{}, fmt.Errorf("emitir token de bootstrap: %w", err)
		}
		outcome.TokenIssued = true
		outcome.TokenPurpose = "bootstrap"
		outcome.Token = token
		outcome.TokenExpires = expiresAt
	case "active":
		if !p.reissueToken {
			break
		}
		token, expiresAt, err := repo.IssueCredentialToken(ctx, result.OwnerUserID, "recovery", p.tokenTTL)
		if err != nil {
			return SeedOutcome{}, fmt.Errorf("emitir token de recovery: %w", err)
		}
		outcome.TokenIssued = true
		outcome.TokenPurpose = "recovery"
		outcome.Token = token
		outcome.TokenExpires = expiresAt
	}

	return outcome, nil
}

func deriveOnboardingKey(ownerEmail string) string {
	digest := sha256.Sum256([]byte(onboardingKeyPrefix + ownerEmail))
	return onboardingKeyPrefix + hex.EncodeToString(digest[:])
}

func printOutcome(w *os.File, o SeedOutcome) {
	fmt.Fprintln(w, "seed-hml: concluído")
	fmt.Fprintf(w, "  tenant_id=%s\n", o.TenantID)
	fmt.Fprintf(w, "  company_id=%s\n", o.CompanyID)
	fmt.Fprintf(w, "  owner_user_id=%s\n", o.OwnerUserID)
	fmt.Fprintf(w, "  owner_status=%s\n", o.OwnerStatus)
	if !o.TokenIssued {
		fmt.Fprintln(w, "  token: nenhum emitido (usuário já ativo; use -reissue-token para forçar)")
		return
	}
	fmt.Fprintln(w, "  ATENÇÃO: o token abaixo só é exibido agora. Não há outra forma de recuperá-lo.")
	fmt.Fprintf(w, "  token_purpose=%s expires_at=%s\n", o.TokenPurpose, o.TokenExpires.Format(time.RFC3339))
	fmt.Fprintf(w, "  TOKEN=%s\n", o.Token)
}
