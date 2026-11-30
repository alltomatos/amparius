#!/bin/sh
# Papel de aplicacao do control plane (amparius_control_app) em homologacao.
# Idempotente: reexecutar nao tem efeito colateral alem de manter os atributos e os GRANTs.
#
# Uso (na VPS, em /opt/amparius-staging/deploy/staging):
#   sh scripts/control-app-role.sh apply    # cria/ajusta o papel, grava o DSN, concede GRANTs (padrao)
#   sh scripts/control-app-role.sh status   # somente leitura: atributos e privilegios
#   sh scripts/control-app-role.sh revoke   # revoga os GRANTs e o CONNECT; mantem o papel
#   sh scripts/control-app-role.sh drop     # revoke + remove o papel e a linha do DSN no env file
#
# Por que existe: as migracoes control 0002, 0003 e 0004 so concedem privilegios se o papel
# amparius_control_app ja existir quando elas rodam. Em hml o papel nao existia, entao os
# GRANTs foram ignorados. Este script reaplica exatamente os mesmos GRANTs (sem GRANT ALL,
# sem superusuario) para os objetos que ja existem; os que ainda nao existem (ex.: schema
# reporting antes da 0004) sao tratados pela propria migracao, desde que o papel exista antes.
#
# Segredos: a senha e gerada aqui, passa so por stdin do psql e e gravada apenas no env file
# (0600). Nunca e impressa. O env file nunca vai para o git.
#
# Variaveis opcionais (ensaio em copia descartavel): PG_EXEC (comando que executa no
# Postgres, ex. "docker exec -i <container>"), POSTGRES_ADMIN_USER, AUTH_ENV_FILE,
# CONTROL_DSN_HOST (host:porta que a API enxerga; padrao postgres:5432).
set -eu

MODE="${1:-apply}"
ROLE="amparius_control_app"
CONTROL_DB="amparius_control"
AUTH_ENV_FILE="${AUTH_ENV_FILE:-/etc/amparius-staging/auth.env}"
DSN_HOST="${CONTROL_DSN_HOST:-postgres:5432}"

cd "$(dirname "$0")/.."

if [ -z "${PG_EXEC:-}" ]; then
  PG_EXEC="docker compose --env-file .env exec -T postgres"
fi
if [ -z "${POSTGRES_ADMIN_USER:-}" ]; then
  set -a
  . ./.env
  set +a
fi

psql_admin() {
  db="$1"
  shift
  # shellcheck disable=SC2086
  $PG_EXEC psql -X -q -v ON_ERROR_STOP=1 -U "$POSTGRES_ADMIN_USER" -d "$db" "$@"
}

role_exists() {
  [ "$(psql_admin postgres -tA -c "SELECT 1 FROM pg_roles WHERE rolname = '$ROLE'")" = "1" ]
}

env_has_dsn() {
  [ -f "$AUTH_ENV_FILE" ] && grep -q '^AMPA_CONTROL_POSTGRES_DSN=' "$AUTH_ENV_FILE"
}

write_dsn() {
  umask 077
  dir="$(dirname "$AUTH_ENV_FILE")"
  [ -d "$dir" ] || mkdir -p "$dir"
  tmp="$(mktemp "$AUTH_ENV_FILE.XXXXXX")"
  if [ -f "$AUTH_ENV_FILE" ]; then
    grep -v '^AMPA_CONTROL_POSTGRES_DSN=' "$AUTH_ENV_FILE" >"$tmp" || true
  fi
  printf 'AMPA_CONTROL_POSTGRES_DSN=postgres://%s:%s@%s/%s?sslmode=disable\n' \
    "$ROLE" "$1" "$DSN_HOST" "$CONTROL_DB" >>"$tmp"
  chmod 600 "$tmp"
  mv "$tmp" "$AUTH_ENV_FILE"
}

drop_dsn() {
  [ -f "$AUTH_ENV_FILE" ] || return 0
  umask 077
  tmp="$(mktemp "$AUTH_ENV_FILE.XXXXXX")"
  grep -v '^AMPA_CONTROL_POSTGRES_DSN=' "$AUTH_ENV_FILE" >"$tmp" || true
  chmod 600 "$tmp"
  mv "$tmp" "$AUTH_ENV_FILE"
}

random_hex() {
  head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n'
}

# privilegios: copia fiel dos blocos condicionais das migracoes control 0002, 0003 e 0004.
privileges() {
  verb="$1"
  prep="$2"
  psql_admin "$CONTROL_DB" <<SQL
DO \$do\$
DECLARE
  r constant text := '$ROLE';
  obj text;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = r) THEN
    RAISE EXCEPTION 'papel % nao existe', r;
  END IF;

  -- 0002: entitlement (schema + leitura de catalogos + escrita de licencas, pools, quotas)
  IF to_regnamespace('entitlement') IS NOT NULL THEN
    EXECUTE format('$verb USAGE ON SCHEMA entitlement $prep %I', r);
  END IF;
  FOREACH obj IN ARRAY ARRAY[
    'entitlement.module', 'entitlement.module_kind', 'entitlement.license_status',
    'entitlement.entitlement_action', 'entitlement.entitlement_origin'
  ] LOOP
    IF to_regclass(obj) IS NOT NULL THEN
      EXECUTE format('$verb SELECT ON %s $prep %I', obj, r);
    END IF;
  END LOOP;
  FOREACH obj IN ARRAY ARRAY[
    'entitlement.license_assignment', 'entitlement.license_pool', 'entitlement.user_quota',
    'entitlement.mutation_idempotency'
  ] LOOP
    IF to_regclass(obj) IS NOT NULL THEN
      EXECUTE format('$verb SELECT, INSERT, UPDATE ON %s $prep %I', obj, r);
    END IF;
  END LOOP;
  FOREACH obj IN ARRAY ARRAY['entitlement.entitlement_event', 'entitlement.quota_event'] LOOP
    IF to_regclass(obj) IS NOT NULL THEN
      EXECUTE format('$verb SELECT, INSERT ON %s $prep %I', obj, r);
    END IF;
  END LOOP;

  -- 0004: reporting (so views de leitura da plataforma)
  IF to_regnamespace('reporting') IS NOT NULL THEN
    EXECUTE format('$verb USAGE ON SCHEMA reporting $prep %I', r);
  END IF;
  FOREACH obj IN ARRAY ARRAY[
    'reporting.platform_license_pool', 'reporting.platform_license_assignment',
    'reporting.platform_entitlement_event', 'reporting.platform_tenant_summary'
  ] LOOP
    IF to_regclass(obj) IS NOT NULL THEN
      EXECUTE format('$verb SELECT ON %s $prep %I', obj, r);
    END IF;
  END LOOP;

  EXECUTE format('$verb CONNECT ON DATABASE %I $prep %I', current_database(), r);
END
\$do\$;
SQL
}

report() {
  echo "-- atributos do papel (sem senha)"
  psql_admin postgres -c "SELECT rolname, rolsuper, rolbypassrls, rolcreatedb, rolcreaterole, rolcanlogin, rolreplication, rolconnlimit FROM pg_roles WHERE rolname = '$ROLE'"
  if role_exists; then
    echo "-- privilegios em $CONTROL_DB"
    psql_admin "$CONTROL_DB" -c "SELECT table_schema, table_name, string_agg(privilege_type, ',' ORDER BY privilege_type) AS privilegios FROM information_schema.role_table_grants WHERE grantee = '$ROLE' GROUP BY 1, 2 ORDER BY 1, 2"
  fi
  if env_has_dsn; then
    echo "-- env file: AMPA_CONTROL_POSTGRES_DSN presente em $AUTH_ENV_FILE (valor nao exibido)"
  else
    echo "-- env file: AMPA_CONTROL_POSTGRES_DSN ausente em $AUTH_ENV_FILE"
  fi
}

case "$MODE" in
  apply)
    ATTRS="NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION NOINHERIT CONNECTION LIMIT 20"
    if ! role_exists || ! env_has_dsn; then
      pw="$(random_hex)"
      if role_exists; then
        psql_admin postgres <<SQL
ALTER ROLE $ROLE LOGIN PASSWORD '$pw' $ATTRS;
SQL
      else
        psql_admin postgres <<SQL
CREATE ROLE $ROLE LOGIN PASSWORD '$pw' $ATTRS;
SQL
      fi
      write_dsn "$pw"
      unset pw
    else
      psql_admin postgres <<SQL
ALTER ROLE $ROLE LOGIN $ATTRS;
SQL
    fi
    privileges GRANT TO
    report
    ;;
  status)
    report
    ;;
  revoke)
    if role_exists; then
      privileges REVOKE FROM
    fi
    report
    ;;
  drop)
    if role_exists; then
      privileges REVOKE FROM
      psql_admin "$CONTROL_DB" -c "DROP OWNED BY $ROLE"
      psql_admin postgres -c "DROP ROLE $ROLE"
    fi
    drop_dsn
    report
    ;;
  *)
    echo "uso: $0 [apply|status|revoke|drop]" >&2
    exit 2
    ;;
esac
