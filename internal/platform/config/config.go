// Package config carrega a configuração da aplicação a partir do ambiente.
//
// Nesta fase nenhuma conexão é aberta: os DSNs e endereços são apenas
// carregados e validados. Valores padrão são de desenvolvimento local e
// apontam para o docker-compose do repositório.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// ErrInvalidConfig classifica falhas de configuração.
var ErrInvalidConfig = errors.New("configuração inválida")

const (
	defaultEnv              = "development"
	defaultHTTPPort         = "8080"
	defaultLogLevel         = "info"
	defaultShutdownTimeout  = 15 * time.Second
	defaultReadinessTimeout = 2 * time.Second

	defaultPostgresDSN         = "postgres://amparius:amparius@localhost:5432/amparius?sslmode=disable"
	defaultRedisAddr           = "localhost:6379"
	defaultRabbitMQURL         = "amqp://amparius:amparius@localhost:5672/"
	defaultObjectStorageRegion = "auto"
	defaultHelpCatalogDir      = "dist/help"

	// Padrões do rate-limit geral da API (ADR 0060): conservadores,
	// leitura maior que escrita, por janela de 1 minuto. Pensados para uma
	// única instância do processo (ver ADR) — ajuste para baixo em ambientes
	// com muitos tenants pequenos compartilhando a mesma instância, ou para
	// cima só depois de medir o padrão real de uso.
	defaultRateLimitEnabled            = true
	defaultRateLimitWindow             = time.Minute
	defaultRateLimitReadPerIP          = 120
	defaultRateLimitWritePerIP         = 30
	defaultRateLimitReadPerTenantUser  = 600
	defaultRateLimitWritePerTenantUser = 120
	// defaultRateLimitReadPerPlatformUser/WritePerPlatformUser cobrem
	// /admin/v1/* (ADR 0040), chaveado por usuário de plataforma
	// (auth.PlatformPrincipal.UserID) em vez de tenant+usuário: é um painel
	// operado por poucos operadores, não por tenants, então o teto é mais
	// baixo que o de tenant+usuário comum.
	defaultRateLimitReadPerPlatformUser  = 120
	defaultRateLimitWritePerPlatformUser = 30
	// defaultRateLimitMaxKeys é o teto de chaves distintas mantidas em
	// memória por limitador (uma por classe: leitura/escrita × IP/
	// tenant+usuário/usuário de plataforma). Pensado para uma rajada de IPs
	// distintos (ex.: rotação de IP em um ataque) sem crescer o processo sem
	// limite; ver ADR 0060 (adendo) para a política de estouro.
	defaultRateLimitMaxKeys = 50_000
	// defaultRateLimitSweepInterval é o intervalo da varredura de fundo que
	// libera chaves ociosas (nunca revisitadas) antes do teto ser atingido.
	defaultRateLimitSweepInterval = 5 * time.Minute
)

// Config é a configuração imutável da aplicação.
//
// Contém potenciais segredos (DSNs, chaves); não registre a struct inteira em
// log. Logue apenas os campos não sensíveis que interessarem.
type Config struct {
	Env                 string
	HTTPPort            string
	APIMetricsPort      string
	LogLevel            string
	ShutdownTimeout     time.Duration
	ReadinessTimeout    time.Duration
	EnableDevOnboarding bool

	// Dependências externas: carregadas, ainda não conectadas.
	PostgresDSN string
	// ControlPlaneDSN é separado do banco da célula e só é usado pelo
	// enforcement de entitlement quando a superfície correspondente está ativa.
	ControlPlaneDSN string
	RedisAddr       string
	RabbitMQURL     string

	ObjectStorageEndpoint     string
	ObjectStorageRegion       string
	ObjectStorageBucket       string
	ObjectStorageAccessKey    string
	ObjectStorageSecretKey    string
	ObjectStorageUsePathStyle bool

	// AuthSigningKeySeed/AuthSigningKeyID e os campos "Previous" alimentam o
	// EnvKeyProvider de desenvolvimento/teste do emissor próprio de tenant
	// (ADR 0048 Lacuna 5: produção depende de um cofre/KMS real, fora desta
	// fatia). Ausentes, o autenticador do tenant fica nil e as rotas de
	// /v1/auth respondem 503 — nunca ficam propositalmente de fora de
	// validate(), para não impedir o boot sem a chave em ambientes que ainda
	// não precisam de autenticação de tenant.
	AuthSigningKeySeed         string
	AuthSigningKeyID           string
	AuthPreviousSigningKeySeed string
	AuthPreviousSigningKeyID   string

	// AuthTrustedProxyCIDRs lista os CIDRs de proxy reverso confiáveis para
	// que o rate-limit de login confie em X-Forwarded-For em vez de só no
	// peer TCP direto (correção #2 do parecer do Analista sobre AUTH-01B).
	// Vazio (padrão) ignora o cabeçalho sempre.
	AuthTrustedProxyCIDRs []string

	// HelpCatalogDir é o diretório com o artefato de ajuda contextual
	// gerado por scripts/help/build.mjs (index.json, pages/, manifest.sha256
	// — ADR 0057 §3). Conteúdo global do produto, sem tenant_id e sem
	// migration; ausente ou corrompido, as rotas /v1/help/* respondem 503
	// HELP_UNAVAILABLE sem impedir o boot do processo.
	HelpCatalogDir string

	// RateLimit* configura o rate-limit geral de /v1/* (ADR 0060): limites
	// por tenant+usuário (pós-autenticação) e por IP confiável
	// (pré-autenticação), separados entre leitura e escrita. Zero/negativo
	// em qualquer *PerIP/*PerTenantUser desativa esse limite específico.
	RateLimitEnabled            bool
	RateLimitWindow             time.Duration
	RateLimitReadPerIP          int
	RateLimitWritePerIP         int
	RateLimitReadPerTenantUser  int
	RateLimitWritePerTenantUser int
	// RateLimitReadPerPlatformUser/WritePerPlatformUser cobrem /admin/v1/*
	// (ADR 0040), chaveado por usuário de plataforma — cota própria, nunca
	// compartilhada com a de tenant+usuário.
	RateLimitReadPerPlatformUser  int
	RateLimitWritePerPlatformUser int
	// RateLimitMaxKeys limita quantas chaves distintas cada limitador
	// mantém em memória; RateLimitSweepInterval é o intervalo da varredura
	// de fundo que libera chaves ociosas. Zero/negativo em MaxKeys desativa
	// o teto; zero/negativo em SweepInterval desativa a varredura de fundo
	// (a poda por revisita em Allow continua valendo nos dois casos).
	RateLimitMaxKeys       int
	RateLimitSweepInterval time.Duration
}

// Load lê a configuração do ambiente do processo.
func Load() (Config, error) {
	return LoadFrom(os.LookupEnv)
}

// LookupFunc abstrai a leitura de variáveis de ambiente para testes.
type LookupFunc func(key string) (string, bool)

// LoadFrom lê a configuração a partir da função de lookup informada.
func LoadFrom(lookup LookupFunc) (Config, error) {
	if lookup == nil {
		return Config{}, fmt.Errorf("%w: função de lookup nula", ErrInvalidConfig)
	}

	shutdownTimeout, err := duration(lookup, "HTTP_SHUTDOWN_TIMEOUT", defaultShutdownTimeout)
	if err != nil {
		return Config{}, err
	}
	readinessTimeout, err := duration(lookup, "READINESS_TIMEOUT", defaultReadinessTimeout)
	if err != nil {
		return Config{}, err
	}

	usePathStyle, err := boolean(lookup, "OBJECT_STORAGE_USE_PATH_STYLE", false)
	if err != nil {
		return Config{}, err
	}

	enableDevOnboarding, err := boolean(lookup, "ENABLE_DEV_ONBOARDING", false)
	if err != nil {
		return Config{}, err
	}

	rateLimitEnabled, err := boolean(lookup, "RATE_LIMIT_ENABLED", defaultRateLimitEnabled)
	if err != nil {
		return Config{}, err
	}
	rateLimitWindow, err := duration(lookup, "RATE_LIMIT_WINDOW", defaultRateLimitWindow)
	if err != nil {
		return Config{}, err
	}
	rateLimitReadPerIP, err := integer(lookup, "RATE_LIMIT_READ_PER_IP", defaultRateLimitReadPerIP)
	if err != nil {
		return Config{}, err
	}
	rateLimitWritePerIP, err := integer(lookup, "RATE_LIMIT_WRITE_PER_IP", defaultRateLimitWritePerIP)
	if err != nil {
		return Config{}, err
	}
	rateLimitReadPerTenantUser, err := integer(lookup, "RATE_LIMIT_READ_PER_TENANT_USER", defaultRateLimitReadPerTenantUser)
	if err != nil {
		return Config{}, err
	}
	rateLimitWritePerTenantUser, err := integer(lookup, "RATE_LIMIT_WRITE_PER_TENANT_USER", defaultRateLimitWritePerTenantUser)
	if err != nil {
		return Config{}, err
	}
	rateLimitReadPerPlatformUser, err := integer(lookup, "RATE_LIMIT_READ_PER_PLATFORM_USER", defaultRateLimitReadPerPlatformUser)
	if err != nil {
		return Config{}, err
	}
	rateLimitWritePerPlatformUser, err := integer(lookup, "RATE_LIMIT_WRITE_PER_PLATFORM_USER", defaultRateLimitWritePerPlatformUser)
	if err != nil {
		return Config{}, err
	}
	rateLimitMaxKeys, err := integer(lookup, "RATE_LIMIT_MAX_KEYS", defaultRateLimitMaxKeys)
	if err != nil {
		return Config{}, err
	}
	rateLimitSweepInterval, err := duration(lookup, "RATE_LIMIT_SWEEP_INTERVAL", defaultRateLimitSweepInterval)
	if err != nil {
		return Config{}, err
	}

	cfg := Config{
		Env:                 text(lookup, "APP_ENV", defaultEnv),
		HTTPPort:            text(lookup, "HTTP_PORT", defaultHTTPPort),
		APIMetricsPort:      text(lookup, "API_METRICS_PORT", ""),
		LogLevel:            text(lookup, "LOG_LEVEL", defaultLogLevel),
		ShutdownTimeout:     shutdownTimeout,
		ReadinessTimeout:    readinessTimeout,
		EnableDevOnboarding: enableDevOnboarding,

		PostgresDSN:     text(lookup, "POSTGRES_DSN", defaultPostgresDSN),
		ControlPlaneDSN: text(lookup, "AMPA_CONTROL_POSTGRES_DSN", ""),
		RedisAddr:       text(lookup, "REDIS_ADDR", defaultRedisAddr),
		RabbitMQURL:     text(lookup, "RABBITMQ_URL", defaultRabbitMQURL),

		ObjectStorageEndpoint:     text(lookup, "OBJECT_STORAGE_ENDPOINT", ""),
		ObjectStorageRegion:       text(lookup, "OBJECT_STORAGE_REGION", defaultObjectStorageRegion),
		ObjectStorageBucket:       text(lookup, "OBJECT_STORAGE_BUCKET", ""),
		ObjectStorageAccessKey:    text(lookup, "OBJECT_STORAGE_ACCESS_KEY", ""),
		ObjectStorageSecretKey:    text(lookup, "OBJECT_STORAGE_SECRET_KEY", ""),
		ObjectStorageUsePathStyle: usePathStyle,

		AuthSigningKeySeed:         text(lookup, "AUTH_SIGNING_KEY_SEED", ""),
		AuthSigningKeyID:           text(lookup, "AUTH_SIGNING_KEY_ID", ""),
		AuthPreviousSigningKeySeed: text(lookup, "AUTH_PREVIOUS_SIGNING_KEY_SEED", ""),
		AuthPreviousSigningKeyID:   text(lookup, "AUTH_PREVIOUS_SIGNING_KEY_ID", ""),
		AuthTrustedProxyCIDRs:      list(lookup, "AUTH_TRUSTED_PROXY_CIDRS"),

		HelpCatalogDir: text(lookup, "HELP_CATALOG_DIR", defaultHelpCatalogDir),

		RateLimitEnabled:              rateLimitEnabled,
		RateLimitWindow:               rateLimitWindow,
		RateLimitReadPerIP:            rateLimitReadPerIP,
		RateLimitWritePerIP:           rateLimitWritePerIP,
		RateLimitReadPerTenantUser:    rateLimitReadPerTenantUser,
		RateLimitWritePerTenantUser:   rateLimitWritePerTenantUser,
		RateLimitReadPerPlatformUser:  rateLimitReadPerPlatformUser,
		RateLimitWritePerPlatformUser: rateLimitWritePerPlatformUser,
		RateLimitMaxKeys:              rateLimitMaxKeys,
		RateLimitSweepInterval:        rateLimitSweepInterval,
	}

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

// HTTPAddr devolve o endereço de escuta do servidor HTTP.
func (c Config) HTTPAddr() string {
	return net.JoinHostPort("", c.HTTPPort)
}

func (c Config) validate() error {
	port, err := strconv.Atoi(c.HTTPPort)
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("%w: HTTP_PORT deve ser uma porta entre 1 e 65535, recebido %q", ErrInvalidConfig, c.HTTPPort)
	}
	if c.APIMetricsPort != "" {
		port, err := strconv.Atoi(c.APIMetricsPort)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("%w: API_METRICS_PORT deve ser uma porta entre 1 e 65535", ErrInvalidConfig)
		}
	}
	if c.PostgresDSN == "" {
		return fmt.Errorf("%w: POSTGRES_DSN não pode ser vazio", ErrInvalidConfig)
	}
	if c.RedisAddr == "" {
		return fmt.Errorf("%w: REDIS_ADDR não pode ser vazio", ErrInvalidConfig)
	}
	if c.RabbitMQURL == "" {
		return fmt.Errorf("%w: RABBITMQ_URL não pode ser vazio", ErrInvalidConfig)
	}
	for _, cidr := range c.AuthTrustedProxyCIDRs {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return fmt.Errorf("%w: AUTH_TRUSTED_PROXY_CIDRS contém CIDR inválido %q: %v", ErrInvalidConfig, cidr, err)
		}
	}
	return nil
}

func text(lookup LookupFunc, key, fallback string) string {
	if value, ok := lookup(key); ok && value != "" {
		return value
	}
	return fallback
}

func duration(lookup LookupFunc, key string, fallback time.Duration) (time.Duration, error) {
	value, ok := lookup(key)
	if !ok || value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%w: %s inválido (%q): %v", ErrInvalidConfig, key, value, err)
	}
	if parsed <= 0 {
		return 0, fmt.Errorf("%w: %s deve ser positivo, recebido %q", ErrInvalidConfig, key, value)
	}
	return parsed, nil
}

// list lê uma variável separada por vírgulas (ex.: AUTH_TRUSTED_PROXY_CIDRS),
// descartando entradas vazias. Ausente ou vazia devolve nil.
func list(lookup LookupFunc, key string) []string {
	value, ok := lookup(key)
	if !ok || strings.TrimSpace(value) == "" {
		return nil
	}
	var result []string
	for _, part := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

// integer lê uma variável numérica. Zero ou negativo é um valor válido (usado
// pelo rate-limit para desativar um limite específico), só o parse inválido
// é erro.
func integer(lookup LookupFunc, key string, fallback int) (int, error) {
	value, ok := lookup(key)
	if !ok || value == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("%w: %s inválido (%q): %v", ErrInvalidConfig, key, value, err)
	}
	return parsed, nil
}

func boolean(lookup LookupFunc, key string, fallback bool) (bool, error) {
	value, ok := lookup(key)
	if !ok || value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%w: %s inválido (%q): %v", ErrInvalidConfig, key, value, err)
	}
	return parsed, nil
}
