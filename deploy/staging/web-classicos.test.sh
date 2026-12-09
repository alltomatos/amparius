#!/usr/bin/env bash
# Teste local do web-classicos.sh contra diretorios temporarios (nada de rede).
set -Eeuo pipefail
here=$(cd "$(dirname "$0")" && pwd); s="$here/web-classicos.sh"
t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
mkdir -p "$t/old" "$t/new" "$t/pv/app" "$t/bk"
for f in client-api login auth-catalog auth-session route-guard company-switch company-switch-ui; do
  echo "old $f" > "$t/old/$f.js"; echo "new $f" > "$t/new/$f.js"; cp "$t/old/$f.js" "$t/pv/$f.js"; done
for f in client-api auth-catalog auth-session company-switch; do cp "$t/old/$f.js" "$t/pv/app/$f.js"; done
echo "# verify antes (deve falhar)"; ! bash "$s" verify "$t/new" "$t/pv" >/dev/null
echo "# publish"; bash "$s" publish c0ffee1 "$t/new" "$t/pv" "$t/bk"
cmp "$t/new/auth-session.js" "$t/pv/app/auth-session.js"
cmp "$t/old/login.js" "$t/bk/classicos.pre-c0ffee1/login.js"
echo "# rollback"; bash "$s" rollback c0ffee1 "$t/pv" "$t/bk"
cmp "$t/old/auth-session.js" "$t/pv/app/auth-session.js"; cmp "$t/old/route-guard.js" "$t/pv/route-guard.js"
echo "# fonte incompleta aborta sem tocar"; rm "$t/new/login.js"; ! bash "$s" publish c0ffee2 "$t/new" "$t/pv" "$t/bk" >/dev/null
cmp "$t/old/client-api.js" "$t/pv/client-api.js"
echo TESTE_OK
