# Amparius - verificacao da INV-01A (#141 / ADR 0054) em PostgreSQL DESCARTAVEL.
# Sobe um container proprio (porta 55439, sem volume), migra ate a 0045, clona
# bancos para os cenarios e prova: backfill deterministico, falha explicita sem
# empresa ativa, down/up e o contrato de RLS com amparius_app sem BYPASSRLS.
# Nunca toca no PostgreSQL compartilhado do docker-compose (porta 5432).
#
# Uso: .\scripts\verify-inv-01a.ps1 [-Keep]   (-Keep mantem o container)
param([switch]$Keep)

$ErrorActionPreference = "Continue"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$name = "amparius-inv01a-pg"
$port = 55439
$goose = "github.com/pressly/goose/v3/cmd/goose@v3.24.3"
$admin = "postgres://amparius:amparius@127.0.0.1:${port}"

function Invoke-Psql([string]$Database, [string]$Sql) {
  $Sql | docker exec -i $name psql -v ON_ERROR_STOP=1 -U amparius -d $Database
  if ($LASTEXITCODE -ne 0) { throw "psql falhou ($Database)" }
}

function Invoke-Goose([string]$Database, [string[]]$Arguments, [switch]$AllowFail, [int]$Retries = 1) {
  $code = 1
  for ($attempt = 1; $attempt -le $Retries; $attempt++) {
    $out = go run $goose -dir migrations postgres "$admin/${Database}?sslmode=disable" @Arguments 2>&1
    $code = $LASTEXITCODE
    $out | ForEach-Object { Write-Host $_ }
    if ($code -eq 0 -or $attempt -eq $Retries) { break }
    Write-Host "goose falhou (tentativa $attempt/$Retries); repetindo apos reset de conexao do Docker..."
  }
  if (-not $AllowFail -and $code -ne 0) { throw "goose $($Arguments -join ' ') falhou em $Database" }
  return $code
}

if (docker ps -aq -f "name=^${name}$") { docker rm -f $name | Out-Null }
Write-Host "==> container descartavel $name na porta $port"
docker run -d --name $name -e POSTGRES_USER=amparius -e POSTGRES_PASSWORD=amparius -e POSTGRES_DB=amparius -p "${port}:5432" postgres:16-alpine | Out-Null
for ($i = 0; $i -lt 30; $i++) {
  $null = docker exec $name pg_isready -U amparius -d postgres
  if ($LASTEXITCODE -eq 0) { break }
  Start-Sleep -Seconds 2
}

try {
  Write-Host "==> papel de aplicacao sem SUPERUSER/BYPASSRLS"
  Invoke-Psql "postgres" "CREATE ROLE amparius_app LOGIN PASSWORD 'amparius_app' NOSUPERUSER NOBYPASSRLS"

  Write-Host "==> 1) goose validate (mesma versao do CI: v3.24.3; checa ordem/duplicidade, nao sintaxe SQL)"
  go run $goose -dir migrations validate 2>&1 | ForEach-Object { Write-Host $_ }
  if ($LASTEXITCODE -ne 0) { throw "goose validate falhou" }

  Write-Host "==> 2) migra template ate a 0045"
  Invoke-Psql "postgres" "CREATE DATABASE inv01a_tpl45"
  Invoke-Goose "inv01a_tpl45" @("up-to", "45") -Retries 5 | Out-Null

  Write-Host "==> 3) cenario backfill: mesma empresa ativa mais antiga para todos os centros"
  Invoke-Psql "postgres" "CREATE DATABASE inv01a_backfill TEMPLATE inv01a_tpl45"
  Invoke-Psql "inv01a_backfill" @"
INSERT INTO identity.tenant (id, name, document, regime, status) VALUES
  ('aaaaaaaa-0000-7000-8000-000000000001', 'INV-01A backfill', 'inv01a-backfill', 'economic_group', 'active');
INSERT INTO identity.company (id, tenant_id, document, name, kind, status, created_at) VALUES
  ('aaaaaaaa-0000-7000-8000-000000000012', 'aaaaaaaa-0000-7000-8000-000000000001', 'cnpj-e2', 'Empresa 2', 'funeral', 'active', '2026-02-01T00:00:00Z'),
  ('aaaaaaaa-0000-7000-8000-000000000011', 'aaaaaaaa-0000-7000-8000-000000000001', 'cnpj-e1', 'Empresa 1', 'funeral', 'active', '2026-01-01T00:00:00Z');
INSERT INTO finance.cost_center (id, tenant_id, code, name, status) VALUES
  ('aaaaaaaa-0000-7000-8000-000000000021', 'aaaaaaaa-0000-7000-8000-000000000001', 'atendimento', 'Atendimento', 'active'),
  ('aaaaaaaa-0000-7000-8000-000000000022', 'aaaaaaaa-0000-7000-8000-000000000001', 'transporte', 'Transporte', 'active');
"@
  Invoke-Goose "inv01a_backfill" @("up") -Retries 2 | Out-Null
  Write-Host "==> 3b) goose status apos o up (mesma checagem do CI)"
  Invoke-Goose "inv01a_backfill" @("status") | Out-Null
  Invoke-Psql "inv01a_backfill" @"
DO `$`$
DECLARE v_wrong int;
BEGIN
  SELECT count(*) INTO v_wrong
  FROM finance.cost_center
  WHERE tenant_id = 'aaaaaaaa-0000-7000-8000-000000000001'
    AND company_id IS DISTINCT FROM 'aaaaaaaa-0000-7000-8000-000000000011';
  IF v_wrong > 0 THEN
    RAISE EXCEPTION 'backfill nao escolheu a empresa ativa mais antiga (% centros errados)', v_wrong;
  END IF;
END `$`$;
SELECT version_id AS versao_apos_up FROM goose_db_version ORDER BY id DESC LIMIT 1;
"@

  Write-Host "==> 4) down/up no banco do backfill (ciclo local do goose)"
  Invoke-Goose "inv01a_backfill" @("down") | Out-Null
  Invoke-Psql "inv01a_backfill" @"
SELECT count(*) AS coluna_company_id_apos_down
FROM information_schema.columns
WHERE table_schema = 'finance' AND table_name = 'cost_center' AND column_name = 'company_id';
SELECT policyname FROM pg_policies WHERE schemaname = 'finance' AND tablename = 'cost_center' ORDER BY 1;
"@
  Invoke-Goose "inv01a_backfill" @("up") -Retries 2 | Out-Null

  Write-Host "==> 5) cenario fail: tenant sem empresa ativa faz a migration FALHAR"
  Invoke-Psql "postgres" "CREATE DATABASE inv01a_fail TEMPLATE inv01a_tpl45"
  Invoke-Psql "inv01a_fail" @"
INSERT INTO identity.tenant (id, name, document, regime, status) VALUES
  ('bbbbbbbb-0000-7000-8000-000000000001', 'Sem empresa', 'inv01a-sem-empresa', 'economic_group', 'active'),
  ('bbbbbbbb-0000-7000-8000-000000000002', 'So suspensa', 'inv01a-so-suspensa', 'economic_group', 'active');
INSERT INTO identity.company (id, tenant_id, document, name, kind, status) VALUES
  ('bbbbbbbb-0000-7000-8000-000000000012', 'bbbbbbbb-0000-7000-8000-000000000002', 'cnpj-suspensa', 'Suspensa', 'funeral', 'suspended');
INSERT INTO finance.cost_center (id, tenant_id, code, name, status) VALUES
  ('bbbbbbbb-0000-7000-8000-000000000021', 'bbbbbbbb-0000-7000-8000-000000000001', 'sem-empresa', 'Sem empresa', 'active'),
  ('bbbbbbbb-0000-7000-8000-000000000022', 'bbbbbbbb-0000-7000-8000-000000000002', 'so-suspensa', 'So suspensa', 'active');
"@
  $failCode = Invoke-Goose "inv01a_fail" @("up") -AllowFail
  if ($failCode -eq 0) { throw "migration deveria falhar sem empresa ativa" }
  Write-Host "goose up falhou como esperado (exit=$failCode)"
  Invoke-Psql "inv01a_fail" @"
SELECT version_id AS versao_apos_falha FROM goose_db_version ORDER BY id DESC LIMIT 1;
SELECT count(*) AS coluna_company_id_apos_falha
FROM information_schema.columns
WHERE table_schema = 'finance' AND table_name = 'cost_center' AND column_name = 'company_id';
"@

  Write-Host "==> 6) banco da aplicacao: migration + grants de fixture + testes Go"
  Invoke-Psql "postgres" "CREATE DATABASE inv01a_app TEMPLATE inv01a_tpl45"
  Invoke-Psql "inv01a_app" "GRANT INSERT, DELETE ON identity.tenant, identity.company TO amparius_app"
  Invoke-Goose "inv01a_app" @("up") -Retries 3 | Out-Null
  $env:AMPA_TEST_POSTGRES_DSN = "postgres://amparius_app:amparius_app@127.0.0.1:${port}/inv01a_app?sslmode=disable"
  $env:AMPA_TEST_POSTGRES_ADMIN_DSN = "$admin/inv01a_app?sslmode=disable"
  go test ./internal/modules/finance -count=1 -run "TestCostCenterCompanyIsolation|TestRepositoryFinanceTenantIsolationAndPaymentBalance" -v 2>&1 | ForEach-Object { Write-Host $_ }
  $testCode = $LASTEXITCODE
  if ($testCode -ne 0) { throw "go test finance falhou" }
} finally {
  if (-not $Keep) { docker rm -f $name | Out-Null }
}
