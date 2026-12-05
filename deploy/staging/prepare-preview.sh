#!/bin/sh
set -eu

destination=${1:?Informe um diretório absoluto vazio para os arquivos públicos}
case "$destination" in
  /*) ;;
  *) echo "O diretório deve ser absoluto." >&2; exit 1 ;;
esac

cd "$(dirname "$0")/../.."
mkdir "$destination"
mkdir -p "$destination/assets/brand" "$destination/manager/assets/brand"
cp assets/brand/amparius-logo.svg "$destination/assets/brand/"
# A raiz de hml.amparius.com passou a servir o client web (app/); a home antiga
# (index.html, client-demo.js, client-live.js) foi aposentada e não é mais copiada.
cp web/staging/client-api.js web/staging/staging.css "$destination/"
# AUTH-01D.1: tela de login, sessão e troca de empresa do cliente web.
cp web/staging/login.html web/staging/login.js web/staging/auth.css web/staging/auth-catalog.js \
  web/staging/auth-session.js web/staging/route-guard.js web/staging/company-switch.js \
  web/staging/company-switch-ui.js "$destination/"
cp web/control-plane/styles.css "$destination/"
cp web/staging/panel-demo.js web/staging/staging.css web/control-plane/styles.css \
  web/control-plane/helpers.js web/control-plane/screens.js web/control-plane/help.mjs web/control-plane/help.css web/control-plane/app.js "$destination/manager/"
cp assets/brand/amparius-logo.svg "$destination/manager/assets/brand/"

# Client web por módulos (CW-01..CW-06), servido na raiz de hml.amparius.com
# (Caddy: root /srv/amparius-preview/app; /app redireciona para /). `dist/` é gitignored: o deploy constrói a partir do lockfile no
# checkout da VPS antes de rodar este script. Sourcemaps não vão para a prévia.
# Os nomes em dist/ levam hash de conteudo (app-<hash>.js/.css e chunks); o
# index.html gerado pelo build referencia esses nomes, entao a checagem usa glob.
entry_js=$(ls web/staging/app/dist/app-*.js 2>/dev/null | head -n 1 || true)
entry_css=$(ls web/staging/app/dist/app-*.css 2>/dev/null | head -n 1 || true)
if [ -z "$entry_js" ] || [ -z "$entry_css" ]; then
  echo "web/staging/app/dist ausente: rode 'npm ci && npm run build' em web/staging/app" >&2
  exit 1
fi
# O index.html precisa apontar para os arquivos que existem em dist/.
for ref in "$(basename "$entry_js")" "$(basename "$entry_css")"; do
  if ! grep -q "$ref" web/staging/app/index.html; then
    echo "web/staging/app/index.html nao referencia $ref: rode 'npm run build' em web/staging/app" >&2
    exit 1
  fi
done
mkdir -p "$destination/app/dist"
cp web/staging/app/index.html "$destination/app/index.html"
cp web/staging/app/dist/*.js web/staging/app/dist/*.css "$destination/app/dist/"
cp -R web/staging/app/dist/help-* "$destination/app/dist/"
# Recarrega a pagina quando o bfcache a reexibe apos um deploy novo.
cp web/staging/app/bfcache-reload.js "$destination/app/"
# Scripts clássicos reaproveitados pelo index.html do app (mesma pasta).
cp web/staging/client-api.js web/staging/auth-catalog.js web/staging/auth-session.js \
  web/staging/company-switch.js "$destination/app/"
# Configuração do ambiente, arquivo estático (CSP script-src 'self').
# Sem segredo: apenas a base da API (mesma origem) e o nome do ambiente.
printf 'window.AMPARIUS_CONFIG = { apiBase: "", environment: "hml" };\n' > "$destination/app/config.js"

render_panel() {
  sed '
    /<link rel="stylesheet" href=".\/styles.css">/a\
      <link rel="stylesheet" href="/staging.css">
    /<\/header>/r web/staging/panel-overview.html
    /Tenant é derivado do token/c\
          <p>Contexto fixo de demonstração.</p>
    /<script src=".\/app.js"/i\
      <script src="./panel-demo.js" defer></script>
  ' web/control-plane/index.html
}

render_panel \
  | sed 's#\.\./\.\./assets/brand/amparius-logo\.svg#./assets/brand/amparius-logo.svg#g' \
  > "$destination/manager/index.html"
