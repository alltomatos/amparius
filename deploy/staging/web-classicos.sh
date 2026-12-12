#!/usr/bin/env bash
# Publica, confere e reverte os scripts classicos do client web em hml.
# Complementa o web-cutover.sh (que troca so dist/ e index.html). Cartao YwMCNynd.
#
# Uso:
#   web-classicos.sh pack     <commit> <repo> <dest>
#   web-classicos.sh publish  <commit> <fonte> <preview> <backup_root> [base_url]
#   web-classicos.sh verify   <fonte> <preview> [base_url]
#   web-classicos.sh rollback <commit> <preview> <backup_root>
#
#   commit       sha hexadecimal (7 a 40 caracteres); nunca contem / ou ..
#   repo         checkout/worktree git que contem web/staging/<arquivo>.js
#   dest         diretorio novo (vazio) que recebe a fonte do commit
#   fonte        diretorio com os .js do commit; TEM de ter COMMIT e SHA256SUMS
#                gerados pelo `pack` (guarda contra publicar raiz de outro commit)
#   preview      raiz do preview na VPS (contem app/)
#   backup_root  onde ficam classicos.pre-<commit>/ e classicos.<commit>/
#   base_url     opcional (ex.: https://hml.amparius.com); confere o hash SERVIDO
#                dos 7 arquivos (4 de app/ e 3 da raiz do preview; ver abaixo).
#
# pack: extrai os 7 .js de web/staging no commit e grava COMMIT (sha completo) e
#   SHA256SUMS no destino. publish/verify recusam fonte sem manifesto, fonte de
#   outro commit ou arquivo que nao confira com o SHA256SUMS. Incidente de
#   12/12/2026 (pK2PIlMh): a raiz foi publicada a partir de fonte velha (3d8535f)
#   enquanto o dist era do 803b805; ver runbook 7.14.
#
# publish: recusa se classicos.pre-<commit>/ ja existe (nao sobrescreve o backup
#   original; para republicar, remova ou renomeie o backup conscientemente).
#   Faz backup (com lista dos arquivos que existiam), instala e confere. Se a
#   instalacao ou a conferencia falhar, restaura o backup e sai com erro.
# rollback <commit>: restaura classicos.pre-<commit>/ e REMOVE os arquivos que nao
#   existiam antes da publicacao. Use junto com `web-cutover.sh rollback`.
#
# Hash servido (base_url): alem dos 4 de app/, confere login.js, route-guard.js e
#   company-switch-ui.js em <base_url>/<arquivo>.js (o Caddy os serve da raiz do
#   preview pelo matcher @preview). Codigos de saida do verify/publish:
#     0 tudo confere; 1 divergencia (disco ou servido) -> publish restaura o backup;
#     4 nao foi possivel conferir o servido (rede/DNS/TLS fora do ar) com o disco
#       correto -> publish MANTEM a publicacao, avisa e sai 4 (repita o verify).
# Nunca toca em API, Caddy ou CSP. Sem segredos.
set -Eeuo pipefail

ROOT_FILES=(client-api login auth-catalog auth-session route-guard company-switch company-switch-ui)
APP_FILES=(client-api auth-catalog auth-session company-switch)
ROOT_ONLY=(login route-guard company-switch-ui)

die() { echo "ERRO: $1" >&2; exit "${2:-2}"; }
sha() { sha256sum "$1" 2>/dev/null | cut -d' ' -f1; }
need_commit() { [[ "${1:-}" =~ ^[0-9a-f]{7,40}$ ]] || die "commit invalido (esperado hex de 7 a 40): '${1:-}'"; }
need_dir() { [ -n "${2:-}" ] && [ -d "$2" ] || die "$1 nao e um diretorio: '${2:-}'"; }
# <fonte> [commit esperado] -> imprime o COMMIT; 3 se a fonte nao e confiavel
need_manifest() {
  local src=$1 want=${2:-} have
  [ -f "$src/COMMIT" ] || die "fonte sem COMMIT; gere com: web-classicos.sh pack <commit> <repo> <dest>" 3
  [ -f "$src/SHA256SUMS" ] || die "fonte sem SHA256SUMS; gere com: web-classicos.sh pack <commit> <repo> <dest>" 3
  have=$(tr -d '[:space:]' < "$src/COMMIT")
  [ -n "$have" ] || die "COMMIT vazio em $src" 3
  if [ -n "$want" ]; then
    case "$have" in
      "$want"*) ;;
      *) die "fonte e do commit $have, nao do commit $want (republique a partir do commit certo)" 3 ;;
    esac
  fi
  ( cd "$src" && sha256sum --quiet -c SHA256SUMS >/dev/null 2>&1 ) \
    || die "fonte nao confere com SHA256SUMS em $src (arquivo velho, adulterado ou ausente)" 3
  printf '%s\n' "$have"
}
all_rel() { local f; for f in "${ROOT_FILES[@]}"; do echo "$f.js"; done; for f in "${APP_FILES[@]}"; do echo "app/$f.js"; done; }

served_sha() { # <url>  -> imprime o sha; 0 ok, 1 http != 200 (divergencia), 4 sem conferir
  local tmp code; tmp=$(mktemp)
  code=$(curl -sS --max-time 20 -H 'Cache-Control: no-cache' -o "$tmp" -w '%{http_code}' "$1" 2>/dev/null) || { rm -f "$tmp"; return 4; }
  if [ "$code" != 200 ]; then rm -f "$tmp"; return 1; fi
  sha256sum "$tmp" | cut -d' ' -f1; rm -f "$tmp"
}

verify() { # <fonte> <preview> [base]   (0 ok; 1 divergiu; 4 so nao conferiu o servido)
  local src=$1 pv=$2 base=${3:-} bad=0 net=0 r l d s f rc full
  full=$(need_manifest "$src")
  echo "fonte commit $full"
  while read -r r; do
    l=$(sha "$src/${r##*/}") || true; [ -n "$l" ] || { echo "$r fonte ausente"; bad=1; continue; }
    d=$(sha "$pv/$r") || true; [ -n "$d" ] || d=ausente
    if [ "$l" = "$d" ]; then echo "$r disco OK ${l:0:12}"; else echo "$r disco DIFF"; bad=1; fi
  done < <(all_rel)
  if [ -n "$base" ]; then
    for f in "${APP_FILES[@]}" "${ROOT_ONLY[@]}"; do
      l=$(sha "$src/$f.js") || true; [ -n "$l" ] || continue
      rc=0; s=$(served_sha "$base/$f.js") || rc=$?
      if [ $rc = 4 ]; then echo "$f.js servido NAO CONFERIDO (sem resposta de $base)"; net=1
      elif [ $rc = 0 ] && [ "$l" = "$s" ]; then echo "$f.js servido OK ${l:0:12}"
      else echo "$f.js servido DIFF"; bad=1; fi
    done
  fi
  [ $bad = 0 ] || return 1
  [ $net = 0 ] || return 4
  return 0
}

restore() { # <backup_pre> <preview>  (restaura e remove o que nao existia)
  local bk=$1 pv=$2 r rc=0
  while read -r r; do
    if grep -qxF "$r" "$bk/PRESENTES"; then install -m644 "$bk/$r" "$pv/$r" || { echo "ERRO: nao restaurou $r" >&2; rc=1; }
    else rm -f "$pv/$r" || { echo "ERRO: nao removeu $r" >&2; rc=1; }; fi
  done < <(all_rel)
  return $rc
}

cmd=${1:-}; shift || true
case "$cmd" in
  pack)
    [ $# -eq 3 ] || die "uso: pack <commit> <repo> <dest>" 64
    commit=$1 repo=$2 dest=$3
    need_commit "$commit"; need_dir repo "$repo"
    command -v git >/dev/null 2>&1 || die "git ausente no PATH" 2
    full=$(git -C "$repo" rev-parse --verify --quiet "$commit^{commit}") || die "commit $commit nao existe em $repo" 3
    mkdir -p "$dest" || die "nao foi possivel criar $dest"
    [ -z "$(ls -A "$dest")" ] || die "$dest nao esta vazio; use um diretorio novo" 3
    for f in "${ROOT_FILES[@]}"; do
      git -C "$repo" cat-file blob "$full:web/staging/$f.js" > "$dest/$f.js" || die "sem web/staging/$f.js em $full"
    done
    ( cd "$dest" && sha256sum "${ROOT_FILES[@]/%/.js}" > SHA256SUMS ) || die "nao gerou SHA256SUMS em $dest"
    printf '%s\n' "$full" > "$dest/COMMIT"
    echo "PACK $full $dest"
    ;;
  publish)
    [ $# -ge 4 ] || die "uso: publish <commit> <fonte> <preview> <backup_root> [base_url]" 64
    commit=$1 src=$2 pv=$3 bk=$4 base=${5:-}
    need_commit "$commit"; need_dir fonte "$src"; need_dir preview "$pv"; need_dir backup_root "$bk"
    full=$(need_manifest "$src" "$commit")
    while read -r r; do [ -f "$src/${r##*/}" ] || die "fonte sem ${r##*/}"; done < <(all_rel)
    mkdir -p "$pv/app" || die "nao foi possivel criar $pv/app (nada foi alterado)"
    pre="$bk/classicos.pre-$commit"
    [ ! -e "$pre" ] || die "$pre ja existe; recusando sobrescrever o backup original" 3
    mkdir -p "$pre/app"; : > "$pre/PRESENTES"
    while read -r r; do
      if [ -f "$pv/$r" ]; then cp -a "$pv/$r" "$pre/$r"; echo "$r" >> "$pre/PRESENTES"; fi
    done < <(all_rel)
    mkdir -p "$bk/classicos.$commit/app"
    while read -r r; do cp -a "$src/${r##*/}" "$bk/classicos.$commit/$r"; done < <(all_rel)
    cp -a "$src/COMMIT" "$src/SHA256SUMS" "$bk/classicos.$commit/"
    fail() { echo "ERRO: falha na publicacao; restaurando $pre" >&2; restore "$pre" "$pv" || echo "ERRO: restauracao falhou; use rollback $commit" >&2; exit 1; }
    while read -r r; do install -m644 "$src/${r##*/}" "$pv/$r" || fail; done < <(all_rel)
    vrc=0; verify "$src" "$pv" "$base" || vrc=$?
    if [ $vrc = 4 ]; then
      echo "AVISO: disco conferido, mas o hash SERVIDO nao pode ser conferido; publicacao mantida. Repita: verify $src $pv $base" >&2
      echo "PUBLICADO_SEM_CONFERIR_SERVIDO $commit"; exit 4
    fi
    [ $vrc = 0 ] || fail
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
  *) sed -n '2,/^set -E/p' "$0" | sed '$d'; exit 64 ;;
esac
