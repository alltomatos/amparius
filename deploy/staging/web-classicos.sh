#!/usr/bin/env bash
# Publica, confere e reverte os scripts classicos do client web em hml.
# Complementa o web-cutover.sh (que troca so dist/ e index.html). Cartao YwMCNynd.
#
# Uso:
#   web-classicos.sh publish  <commit> <fonte> <preview> <backup_root> [base_url]
#   web-classicos.sh verify   <fonte> <preview> [base_url]
#   web-classicos.sh rollback <commit> <preview> <backup_root>
#
#   commit       sha hexadecimal (7 a 40 caracteres); nunca contem / ou ..
#   fonte        diretorio com os .js do commit (web/staging do worktree)
#   preview      raiz do preview na VPS (contem app/)
#   backup_root  onde ficam classicos.pre-<commit>/ e classicos.<commit>/
#   base_url     opcional (ex.: https://hml.amparius.com); confere o hash SERVIDO
#                dos 4 arquivos de app/ (os unicos que o index carrega).
#
# publish: recusa se classicos.pre-<commit>/ ja existe (nao sobrescreve o backup
#   original; para republicar, remova ou renomeie o backup conscientemente).
#   Faz backup (com lista dos arquivos que existiam), instala e confere. Se a
#   instalacao ou a conferencia falhar, restaura o backup e sai com erro.
# rollback <commit>: restaura classicos.pre-<commit>/ e REMOVE os arquivos que nao
#   existiam antes da publicacao. Use junto com `web-cutover.sh rollback`.
#
# Limitacao (R6): login.js, route-guard.js e company-switch-ui.js ficam na raiz do
# preview, que nao e servida; so o hash em disco e conferido. Nunca toca em API,
# Caddy ou CSP. Sem segredos.
set -Eeuo pipefail

ROOT_FILES=(client-api login auth-catalog auth-session route-guard company-switch company-switch-ui)
APP_FILES=(client-api auth-catalog auth-session company-switch)

die() { echo "ERRO: $*" >&2; exit "${2:-2}"; }
sha() { sha256sum "$1" | cut -d' ' -f1; }
need_commit() { [[ "${1:-}" =~ ^[0-9a-f]{7,40}$ ]] || die "commit invalido (esperado hex de 7 a 40): '${1:-}'"; }
need_dir() { [ -n "${2:-}" ] && [ -d "$2" ] || die "$1 nao e um diretorio: '${2:-}'"; }
all_rel() { local f; for f in "${ROOT_FILES[@]}"; do echo "$f.js"; done; for f in "${APP_FILES[@]}"; do echo "app/$f.js"; done; }

verify() { # <fonte> <preview> [base]
  local src=$1 pv=$2 base=${3:-} bad=0 r l d s f
  while read -r r; do
    l=$(sha "$src/${r##*/}") || { echo "$r fonte ausente"; bad=1; continue; }
    d=$(sha "$pv/$r" 2>/dev/null) || d=ausente
    if [ "$l" = "$d" ]; then echo "$r disco OK ${l:0:12}"; else echo "$r disco DIFF"; bad=1; fi
  done < <(all_rel)
  if [ -n "$base" ]; then
    for f in "${APP_FILES[@]}"; do
      l=$(sha "$src/$f.js")
      s=$(curl -fsS -H 'Cache-Control: no-cache' "$base/$f.js" | sha256sum | cut -d' ' -f1) || s=erro
      if [ "$l" = "$s" ]; then echo "app/$f.js servido OK ${l:0:12}"; else echo "app/$f.js servido DIFF"; bad=1; fi
    done
  fi
  return $bad
}

restore() { # <backup_pre> <preview>  (restaura e remove o que nao existia)
  local bk=$1 pv=$2 r
  while read -r r; do
    if grep -qxF "$r" "$bk/PRESENTES"; then install -m644 "$bk/$r" "$pv/$r"; else rm -f "$pv/$r"; fi
  done < <(all_rel)
}

cmd=${1:-}; shift || true
case "$cmd" in
  publish)
    [ $# -ge 4 ] || die "uso: publish <commit> <fonte> <preview> <backup_root> [base_url]" 64
    commit=$1 src=$2 pv=$3 bk=$4 base=${5:-}
    need_commit "$commit"; need_dir fonte "$src"; need_dir preview "$pv"; need_dir backup_root "$bk"
    while read -r r; do [ -f "$src/${r##*/}" ] || die "fonte sem ${r##*/}"; done < <(all_rel)
    pre="$bk/classicos.pre-$commit"
    [ ! -e "$pre" ] || die "$pre ja existe; recusando sobrescrever o backup original" 3
    mkdir -p "$pre/app"; : > "$pre/PRESENTES"
    while read -r r; do
      if [ -f "$pv/$r" ]; then cp -a "$pv/$r" "$pre/$r"; echo "$r" >> "$pre/PRESENTES"; fi
    done < <(all_rel)
    mkdir -p "$bk/classicos.$commit/app"
    while read -r r; do cp -a "$src/${r##*/}" "$bk/classicos.$commit/$r"; done < <(all_rel)
    mkdir -p "$pv/app"
    fail() { echo "ERRO: falha na publicacao; restaurando $pre" >&2; restore "$pre" "$pv" || echo "ERRO: restauracao falhou; use rollback $commit" >&2; exit 1; }
    while read -r r; do install -m644 "$src/${r##*/}" "$pv/$r" || fail; done < <(all_rel)
    verify "$src" "$pv" "$base" || fail
    echo "PUBLICADO $commit"
    ;;
  verify)
    [ $# -ge 2 ] || die "uso: verify <fonte> <preview> [base_url]" 64
    need_dir fonte "$1"; need_dir preview "$2"; verify "$1" "$2" "${3:-}" ;;
  rollback)
    [ $# -eq 3 ] || die "uso: rollback <commit> <preview> <backup_root>" 64
    commit=$1 pv=$2 bk=$3; need_commit "$commit"; need_dir preview "$pv"; need_dir backup_root "$bk"
    pre="$bk/classicos.pre-$commit"; [ -f "$pre/PRESENTES" ] || die "backup ausente ou sem PRESENTES: $pre"
    restore "$pre" "$pv"
    bad=0
    while read -r r; do
      if grep -qxF "$r" "$pre/PRESENTES"; then
        [ "$(sha "$pre/$r")" = "$(sha "$pv/$r")" ] || { echo "$r DIFF"; bad=1; }
      else [ ! -e "$pv/$r" ] || { echo "$r deveria ter sido removido"; bad=1; }; fi
    done < <(all_rel)
    [ $bad = 0 ] || die "rollback nao confere" 1
    echo "ROLLBACK $commit OK"
    ;;
  *) sed -n 2,31p "$0"; exit 64 ;;
esac
