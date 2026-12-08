#!/usr/bin/env bash
# Corte do Caddy em hml (ADR 0061 rascunho). Uso: caddy-cutover.sh check|apply|rollback
# check  = so as guardas (nao altera nada). apply = guardas + troca. rollback = restaura Caddyfile.previous.
# Variaveis obrigatorias: NEXT_SRC (Caddyfile do repo), ACTIVE (arquivo montado na borda), PREVIOUS (copia do ativo),
#   CUR_PORT (vigente, ex. 18082), NEW_PORT (nova, ex. 18083), EXPECTED_ACTIVE_SHA, EXPECTED_RENDERED_SHA.
# Opcionais: SS_CMD (padrao "ss -ltn"), EDGE (padrao amparius-staging-https), RESTART_CMD,
#   HEALTH_CMD (padrao "curl -fsS --max-time 5"; usado para provar a identidade da API nova).
set -Eeuo pipefail
mode="${1:-check}"
: "${NEXT_SRC:?}" "${ACTIVE:?}" "${PREVIOUS:?}" "${CUR_PORT:?}" "${NEW_PORT:?}" "${EXPECTED_ACTIVE_SHA:?}" "${EXPECTED_RENDERED_SHA:?}"
SS_CMD="${SS_CMD:-ss -ltn}"; EDGE="${EDGE:-amparius-staging-https}"
RESTART_CMD="${RESTART_CMD:-docker restart $EDGE}"
HEALTH_CMD="${HEALTH_CMD:-curl -fsS --max-time 5}"
sha() { sha256sum "$1" | cut -d' ' -f1; }
die() { echo "ABORTADO (Caddy nao tocado): $*" >&2; exit 2; }
restart_edge() { eval "$RESTART_CMD"; }
probe_why=""
# Identidade da API nova na propria porta: healthz com {"status":"ok"} e readyz
# ready com os quatro componentes. Nao usa PID nem nome de conteiner - a prova e
# o contrato HTTP que so a API do Amparius responde.
probe_new_api() {
  local port="$1" body=""
  body="$($HEALTH_CMD "http://127.0.0.1:${port}/healthz" 2>/dev/null)" || { probe_why="healthz nao respondeu 200"; return 1; }
  grep -qF '"status":"ok"' <<<"$body" || { probe_why="healthz com corpo diferente de {\"status\":\"ok\"}"; return 1; }
  body="$($HEALTH_CMD "http://127.0.0.1:${port}/readyz" 2>/dev/null)" || { probe_why="readyz nao respondeu 200 (API nova nao esta pronta)"; return 1; }
  for chave in '"status":"ready"' '"postgres"' '"redis"' '"rabbitmq"' '"object_storage"'; do
    grep -qF -- "$chave" <<<"$body" || { probe_why="readyz sem ${chave}"; return 1; }
  done
  return 0
}
if [ "$mode" = rollback ]; then
  [ -f "$PREVIOUS" ] || die "Caddyfile.previous ausente"
  [ "$(sha "$PREVIOUS")" = "$EXPECTED_ACTIVE_SHA" ] || die "Caddyfile.previous diverge do hash esperado"
  cat "$PREVIOUS" > "$ACTIVE"; restart_edge; echo "rollback aplicado"; exit 0
fi
ports="$($SS_CMD)"
# guarda 1: porta vigente deve estar escutando; porta nova livre, OU ocupada pela
# API nova (o 4b exige a API no ar na porta antes do apply). Se NEW_PORT = CUR_PORT
# e ensaio sem troca de API: so o Caddyfile muda.
grep -qE "127\.0\.0\.1:${CUR_PORT}[[:space:]]" <<<"$ports" || die "porta vigente $CUR_PORT nao esta escutando"
if [ "$NEW_PORT" != "$CUR_PORT" ] && grep -qE "[:.]${NEW_PORT}[[:space:]]" <<<"$ports"; then
  probe_new_api "$NEW_PORT" || die "porta nova $NEW_PORT ocupada por processo que nao responde como a API nova (${probe_why})"
fi
# guarda 2: hash do Caddyfile ativo deve ser o esperado
[ "$(sha "$ACTIVE")" = "$EXPECTED_ACTIVE_SHA" ] || die "hash do Caddyfile ativo diverge do esperado"
# guarda 3: hash do arquivo renderizado deve ser o esperado
rendered="$(mktemp)"; trap 'rm -f "$rendered"' EXIT
sed "s/127\.0\.0\.1:${CUR_PORT}/127.0.0.1:${NEW_PORT}/g" "$NEXT_SRC" > "$rendered"
[ "$(sha "$rendered")" = "$EXPECTED_RENDERED_SHA" ] || die "hash renderizado diverge; recalcular com a porta confirmada"
[ "$mode" = check ] && { echo "guardas OK"; exit 0; }
[ "$mode" = apply ] || die "modo invalido: $mode"
cp -p "$ACTIVE" "$PREVIOUS"
cat "$rendered" > "$ACTIVE"
restart_edge
echo "apply feito; validar sondas e, se falhar, rodar rollback"
