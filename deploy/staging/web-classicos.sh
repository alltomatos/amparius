#!/usr/bin/env bash
# Publica, confere e reverte os scripts classicos do client web em hml.
# Complementa o web-cutover.sh (que troca so dist/ e index.html). Cartao YwMCNynd.
#
# Uso:
#   web-classicos.sh publish  <commit> <fonte> <preview> <backup_root> [base_url]
#   web-classicos.sh verify   <fonte> <preview> [base_url]
#   web-classicos.sh rollback <commit_publicado> <preview> <backup_root>
#
#   fonte        diretorio com os .js do commit (web/staging do worktree)
#   preview      raiz do preview na VPS (contem app/)
#   backup_root  onde ficam classicos.pre-<commit>/ e classicos.<commit>/
#   base_url     opcional (ex.: https://hml.amparius.com); se dado, confere o
#                hash SERVIDO contra o repo. Sem ele, so confere o disco.
#
# publish: backup do estado atual em classicos.pre-<commit>/, instala, confere.
# rollback <commit>: restaura classicos.pre-<commit>/ (estado anterior a publicacao
#   de <commit>) e confere. Use junto com `web-cutover.sh rollback`.
# Nunca toca em API, Caddy ou CSP. Sem segredos.
set -Eeuo pipefail

ROOT_FILES=(client-api login auth-catalog auth-session route-guard company-switch company-switch-ui)
APP_FILES=(client-api auth-catalog auth-session company-switch)

sha() { sha256sum "$1" | cut -d' ' -f1; }

verify() {
  local src=$1 pv=$2 base=${3:-} bad=0 f l d s
  for f in "${ROOT_FILES[@]}"; do
    l=$(sha "$src/$f.js"); d=$(sha "$pv/$f.js" 2>/dev/null || echo ausente)
    [ "$l" = "$d" ] && echo "raiz/$f.js disco OK ${l:0:12}" || { echo "raiz/$f.js disco DIFF"; bad=1; }
  done
  for f in "${APP_FILES[@]}"; do
    l=$(sha "$src/$f.js"); d=$(sha "$pv/app/$f.js" 2>/dev/null || echo ausente)
    [ "$l" = "$d" ] && echo "app/$f.js disco OK ${l:0:12}" || { echo "app/$f.js disco DIFF"; bad=1; }
    if [ -n "$base" ]; then
      # o index carrega ./<arquivo>.js a partir de /, nao de /app/
      s=$(curl -fsS -H 'Cache-Control: no-cache' "$base/$f.js" | sha256sum | cut -d' ' -f1 || echo erro)
      [ "$l" = "$s" ] && echo "app/$f.js servido OK ${l:0:12}" || { echo "app/$f.js servido DIFF"; bad=1; }
    fi
  done
  return $bad
}

backup() { # <dir_destino> <preview>
  local dst=$1 pv=$2 f
  rm -rf "$dst"; mkdir -p "$dst/app"
  for f in "${ROOT_FILES[@]}"; do [ -f "$pv/$f.js" ] && cp -a "$pv/$f.js" "$dst/"; done
  for f in "${APP_FILES[@]}"; do [ -f "$pv/app/$f.js" ] && cp -a "$pv/app/$f.js" "$dst/app/"; done
}

install_set() { # <fonte> <preview>
  local src=$1 pv=$2 f
  for f in "${ROOT_FILES[@]}"; do install -m644 "$src/$f.js" "$pv/$f.js"; done
  mkdir -p "$pv/app"
  for f in "${APP_FILES[@]}"; do install -m644 "$src/$f.js" "$pv/app/$f.js"; done
}

cmd=${1:-}; shift || true
case "$cmd" in
  publish)
    commit=$1 src=$2 pv=$3 bk=$4 base=${5:-}
    for f in "${ROOT_FILES[@]}"; do test -f "$src/$f.js" || { echo "fonte sem $f.js"; exit 2; }; done
    backup "$bk/classicos.pre-$commit" "$pv"
    mkdir -p "$bk/classicos.$commit/app"
    for f in "${ROOT_FILES[@]}"; do cp -a "$src/$f.js" "$bk/classicos.$commit/"; done
    for f in "${APP_FILES[@]}"; do cp -a "$src/$f.js" "$bk/classicos.$commit/app/"; done
    trap 'echo "falhou na publicacao; restaurando classicos.pre-'"$commit"'"; install_set "$bk/classicos.pre-'"$commit"'" "$pv" || true' ERR
    install_set "$src" "$pv"
    trap - ERR
    verify "$src" "$pv" "$base"
    ;;
  verify) verify "$1" "$2" "${3:-}" ;;
  rollback)
    commit=$1 pv=$2 bk=$3
    test -d "$bk/classicos.pre-$commit" || { echo "backup ausente: classicos.pre-$commit"; exit 2; }
    for f in "${ROOT_FILES[@]}"; do [ -f "$bk/classicos.pre-$commit/$f.js" ] && install -m644 "$bk/classicos.pre-$commit/$f.js" "$pv/$f.js"; done
    for f in "${APP_FILES[@]}"; do [ -f "$bk/classicos.pre-$commit/app/$f.js" ] && install -m644 "$bk/classicos.pre-$commit/app/$f.js" "$pv/app/$f.js"; done
    verify "$bk/classicos.pre-$commit" "$pv" || { echo "rollback nao confere"; exit 1; }
    ;;
  *) sed -n 2,20p "$0"; exit 64 ;;
esac
