#!/usr/bin/env bash
# Teste local do web-classicos.sh contra diretorios temporarios (sem rede, sem VPS).
set -Eeuo pipefail
here=$(cd "$(dirname "$0")" && pwd); s="$here/web-classicos.sh"
t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
F="client-api login auth-catalog auth-session route-guard company-switch company-switch-ui"; A="client-api auth-catalog auth-session company-switch"
setup() { rm -rf "$t"/*; mkdir -p "$t/old" "$t/new" "$t/pv/app" "$t/bk"
  for f in $F; do echo "old $f" > "$t/old/$f.js"; echo "new $f" > "$t/new/$f.js"; cp "$t/old/$f.js" "$t/pv/$f.js"; done
  for f in $A; do cp "$t/old/$f.js" "$t/pv/app/$f.js"; done; }
fails() { if "$@" >/dev/null 2>&1; then echo "DEVIA FALHAR: $*"; exit 1; fi; }
setup
echo "# verify antes (deve falhar)"; fails bash "$s" verify "$t/new" "$t/pv"
echo "# publish"; bash "$s" publish c0ffee1 "$t/new" "$t/pv" "$t/bk" | tail -2
cmp "$t/new/auth-session.js" "$t/pv/app/auth-session.js"; cmp "$t/old/login.js" "$t/bk/classicos.pre-c0ffee1/login.js"
echo "# R1 republicar o mesmo commit e recusado e preserva o backup original"
fails bash "$s" publish c0ffee1 "$t/new" "$t/pv" "$t/bk"; cmp "$t/old/login.js" "$t/bk/classicos.pre-c0ffee1/login.js"
echo "# rollback"; bash "$s" rollback c0ffee1 "$t/pv" "$t/bk"
cmp "$t/old/auth-session.js" "$t/pv/app/auth-session.js"; cmp "$t/old/route-guard.js" "$t/pv/route-guard.js"
echo "# R2 arquivo ausente no preview: publish funciona com mensagem, R4 rollback remove o novo"
setup; rm "$t/pv/login.js" "$t/pv/app/company-switch.js"
bash "$s" publish abc1234 "$t/new" "$t/pv" "$t/bk" | tail -1; test -f "$t/pv/login.js"
bash "$s" rollback abc1234 "$t/pv" "$t/bk"; test ! -e "$t/pv/login.js"; test ! -e "$t/pv/app/company-switch.js"; cmp "$t/old/client-api.js" "$t/pv/client-api.js"
echo "# fonte incompleta aborta sem tocar"; setup; rm "$t/new/app-x" 2>/dev/null || true; rm "$t/new/login.js"
fails bash "$s" publish c0ffee2 "$t/new" "$t/pv" "$t/bk"; cmp "$t/old/client-api.js" "$t/pv/client-api.js"; test ! -e "$t/bk/classicos.pre-c0ffee2"
echo "# R3 falha no meio restaura o conjunto antigo (preview app/ nao gravavel simulado por arquivo diretorio)"
setup; rm "$t/pv/app/auth-session.js"; mkdir "$t/pv/app/auth-session.js"
fails bash "$s" publish dead123 "$t/new" "$t/pv" "$t/bk"; cmp "$t/old/client-api.js" "$t/pv/client-api.js"; cmp "$t/old/login.js" "$t/pv/login.js"
echo "# R5 argumentos invalidos"; setup
for c in "../x" "a/b" "ZZZZZZZ" "abc" "" "abc1234/.."; do fails bash "$s" publish "$c" "$t/new" "$t/pv" "$t/bk"; fails bash "$s" rollback "$c" "$t/pv" "$t/bk"; done
fails bash "$s" publish abc1234 "$t/nada" "$t/pv" "$t/bk"; fails bash "$s" publish abc1234 "$t/new" "$t/nada" "$t/bk"; fails bash "$s" publish abc1234 "$t/new"
fails bash "$s" rollback abc1234 "$t/pv" "$t/bk"; fails bash "$s" verify; fails bash "$s" nada
cmp "$t/old/client-api.js" "$t/pv/client-api.js"
echo TESTE_OK
