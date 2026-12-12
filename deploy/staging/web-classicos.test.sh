#!/usr/bin/env bash
# Teste local do web-classicos.sh contra diretorios temporarios (sem rede, sem VPS).
set -Eeuo pipefail
here=$(cd "$(dirname "$0")" && pwd); s="$here/web-classicos.sh"
t=$(mktemp -d); srv=""
cleanup() { [ -z "$srv" ] || kill "$srv" 2>/dev/null || true; rm -rf "$t"; }; trap cleanup EXIT
need() { local m=$1; shift; "$@" || { echo "ASSERT FALHOU: $m"; exit 1; }; }
F="client-api login auth-catalog auth-session route-guard company-switch company-switch-ui"; A="client-api auth-catalog auth-session company-switch"
FJ=""; for f in $F; do FJ="$FJ $f.js"; done
setup() { rm -rf "$t"/*; mkdir -p "$t/old" "$t/new" "$t/pv/app" "$t/bk"
  for f in $F; do echo "old $f" > "$t/old/$f.js"; echo "new $f" > "$t/new/$f.js"; cp "$t/old/$f.js" "$t/pv/$f.js"; done
  for f in $A; do cp "$t/old/$f.js" "$t/pv/app/$f.js"; done; }
stamp() { local c=$1; ( cd "$t/new" && sha256sum $FJ > SHA256SUMS ); printf '%s\n' "$c" > "$t/new/COMMIT"; }
fails() { if "$@" >/dev/null 2>&1; then echo "DEVIA FALHAR: $*"; exit 1; fi; }
setup; stamp c0ffee1
echo "# verify antes (deve falhar)"; fails bash "$s" verify "$t/new" "$t/pv"
echo "# publish"; bash "$s" publish c0ffee1 "$t/new" "$t/pv" "$t/bk" | tail -2
cmp "$t/new/auth-session.js" "$t/pv/app/auth-session.js"; cmp "$t/old/login.js" "$t/bk/classicos.pre-c0ffee1/login.js"
cmp "$t/new/COMMIT" "$t/bk/classicos.c0ffee1/COMMIT"
echo "# R1 republicar o mesmo commit e recusado e preserva o backup original"
fails bash "$s" publish c0ffee1 "$t/new" "$t/pv" "$t/bk"; cmp "$t/old/login.js" "$t/bk/classicos.pre-c0ffee1/login.js"
echo "# rollback"; bash "$s" rollback c0ffee1 "$t/pv" "$t/bk"
cmp "$t/old/auth-session.js" "$t/pv/app/auth-session.js"; cmp "$t/old/route-guard.js" "$t/pv/route-guard.js"
echo "# R2 arquivo ausente no preview: publish funciona com mensagem, R4 rollback remove o novo"
setup; rm "$t/pv/login.js" "$t/pv/app/company-switch.js"; stamp abc1234
bash "$s" publish abc1234 "$t/new" "$t/pv" "$t/bk" | tail -1; test -f "$t/pv/login.js"
bash "$s" rollback abc1234 "$t/pv" "$t/bk"; test ! -e "$t/pv/login.js"; test ! -e "$t/pv/app/company-switch.js"; cmp "$t/old/client-api.js" "$t/pv/client-api.js"
echo "# fonte incompleta aborta sem tocar"; setup; stamp c0ffee2; rm "$t/new/login.js"
fails bash "$s" publish c0ffee2 "$t/new" "$t/pv" "$t/bk"; cmp "$t/old/client-api.js" "$t/pv/client-api.js"; test ! -e "$t/bk/classicos.pre-c0ffee2"
echo "# R3 falha no meio restaura o conjunto antigo (preview app/ nao gravavel simulado por arquivo diretorio)"
setup; rm "$t/pv/app/auth-session.js"; mkdir "$t/pv/app/auth-session.js"; stamp dead123
fails bash "$s" publish dead123 "$t/new" "$t/pv" "$t/bk"; cmp "$t/old/client-api.js" "$t/pv/client-api.js"; cmp "$t/old/login.js" "$t/pv/login.js"
echo "# R5 argumentos invalidos"; setup; stamp abc1234
for c in "../x" "a/b" "ZZZZZZZ" "abc" "" "abc1234/.."; do fails bash "$s" publish "$c" "$t/new" "$t/pv" "$t/bk"; fails bash "$s" rollback "$c" "$t/pv" "$t/bk"; done
fails bash "$s" publish abc1234 "$t/nada" "$t/pv" "$t/bk"; fails bash "$s" publish abc1234 "$t/new" "$t/nada" "$t/bk"; fails bash "$s" publish abc1234 "$t/new"
fails bash "$s" rollback abc1234 "$t/pv" "$t/bk"; fails bash "$s" verify; fails bash "$s" nada
cmp "$t/old/client-api.js" "$t/pv/client-api.js"

echo "# E1 fonte de outro commit e recusada (incidente pK2PIlMh, raiz 3d8535f com dist novo)"
setup; stamp c0ffee1
rc=0; bash "$s" publish abc1234 "$t/new" "$t/pv" "$t/bk" 2>"$t/err" || rc=$?; cat "$t/err"
need "E1 exit 3" test "$rc" = 3
need "E1 mensagem commit" grep -q "nao do commit abc1234" "$t/err"
need "E1 nada publicado" test "$(sha256sum "$t/old/login.js" | cut -d' ' -f1)" = "$(sha256sum "$t/pv/login.js" | cut -d' ' -f1)"
need "E1 sem backup" test ! -e "$t/bk/classicos.pre-abcdef1"
echo "# E1b COMMIT completo aceita prefixo de 7 no argumento"
setup; stamp abc1234ff0123456789abcdef0123456789abcdef
bash "$s" publish abc1234 "$t/new" "$t/pv" "$t/bk" | tail -1
echo "# E2 fonte adulterada ou sem manifesto e recusada"
setup; stamp c0ffee3; echo "// adulterado" >> "$t/new/client-api.js"
fails bash "$s" publish c0ffee3 "$t/new" "$t/pv" "$t/bk"; cmp "$t/old/client-api.js" "$t/pv/client-api.js"
setup; rm "$t/new/COMMIT" 2>/dev/null || true; fails bash "$s" publish c0ffee4 "$t/new" "$t/pv" "$t/bk"
echo "# E3 pack extrai do git e amarra o commit (pula sem git)"
if command -v git >/dev/null 2>&1; then
  setup
  repo="$t/repo"; mkdir -p "$repo/web/staging"; ( cd "$repo" && git init -q && git config user.email t@t && git config user.name t
    for f in $F; do echo "git $f" > "web/staging/$f.js"; done
    git add -A && git commit -qm base
    echo "git2 client-api" > web/staging/client-api.js && git commit -qam muda )
  full=$(git -C "$repo" rev-parse HEAD)
  bash "$s" pack "$full" "$repo" "$t/gsrc" | tail -1
  need "E3 COMMIT" test "$(cat "$t/gsrc/COMMIT")" = "$full"
  need "E3 sha" bash -c "cd '$t/gsrc' && sha256sum --quiet -c SHA256SUMS"
  fails bash "$s" pack "$full" "$repo" "$t/gsrc"
  bash "$s" publish "${full:0:7}" "$t/gsrc" "$t/pv" "$t/bk" | tail -1
  cmp "$t/gsrc/client-api.js" "$t/pv/client-api.js"
  fails bash "$s" pack "../x" "$repo" "$t/gsrc2"; fails bash "$s" pack "$full" "$repo"
else echo "# git ausente: pack nao testado"; fi

echo "# D2 mensagem de die nao carrega o codigo de saida"
setup; stamp c0ffee1; bash "$s" publish c0ffee1 "$t/new" "$t/pv" "$t/bk" >/dev/null
msg=$(bash "$s" publish c0ffee1 "$t/new" "$t/pv" "$t/bk" 2>&1 >/dev/null || true); echo "$msg"
case "$msg" in *" 3") echo "ASSERT FALHOU: D2 mensagem termina com o codigo"; exit 1;; esac
echo "# D4 preview/app e arquivo: falha limpa, sem criar backup, nada alterado, retentativa possivel"
setup; rm -rf "$t/pv/app"; echo x > "$t/pv/app"; stamp d4d4d41
rc=0; bash "$s" publish d4d4d41 "$t/new" "$t/pv" "$t/bk" 2>"$t/err" || rc=$?; cat "$t/err"
need "D4 exit 2" test "$rc" = 2
need "D4 mensagem 'nada foi alterado'" grep -q "nada foi alterado" "$t/err"
need "D4 sem backup pre" test ! -e "$t/bk/classicos.pre-d4d4d41"
need "D4 sem diretorio do commit" test ! -e "$t/bk/classicos.d4d4d41"
echo "# D3 restore agrega falhas: falha no meio nao e engolida pelo ultimo item"
setup; rm "$t/pv/app/auth-session.js"; mkdir "$t/pv/app/auth-session.js"; stamp d3d3d31
rc=0; bash "$s" publish d3d3d31 "$t/new" "$t/pv" "$t/bk" 2>"$t/err" || rc=$?; cat "$t/err"
need "D3 exit 1" test "$rc" = 1
need "D3 mensagem nao removeu" grep -q "nao removeu app/auth-session.js" "$t/err"
need "D3 mensagem restauracao falhou" grep -q "restauracao falhou" "$t/err"
echo "# D6 fonte ausente no verify: falha no manifesto, sem ruido de sha256sum"
setup; stamp abcd123; rm "$t/new/login.js"
rc=0; bash "$s" verify "$t/new" "$t/pv" >"$t/out" 2>"$t/err" || rc=$?
need "D6 verify exit 3" test "$rc" = 3
need "D6 reporta SHA256SUMS" grep -q "nao confere com SHA256SUMS" "$t/err"
need "D6 stderr sem ruido do sha256sum" test "$(grep -c . "$t/err")" = 1
echo "# hash servido (base_url) com servidor HTTP local"
command -v node >/dev/null || { echo "node ausente: pulando base_url"; echo TESTE_OK_SEM_BASE_URL; exit 0; }
mkdir -p "$t/doc"
cat > "$t/srv.js" <<'JS'
const http=require('http'),fs=require('fs'),path=require('path');const doc=process.argv[2];
http.createServer((q,r)=>{const f=path.join(doc,path.basename(q.url));
  if(!fs.existsSync(f)){r.statusCode=404;return r.end('nao');} r.end(fs.readFileSync(f));})
 .listen(0,'127.0.0.1',function(){fs.writeFileSync(process.argv[3],String(this.address().port));});
JS
node "$t/srv.js" "$t/doc" "$t/port" & srv=$!
for i in 1 2 3 4 5 6 7 8 9 10; do [ -s "$t/port" ] && break; sleep 0.5; done
base="http://127.0.0.1:$(cat "$t/port")"
serve_new() { mkdir -p "$t/doc"; rm -f "$t"/doc/*; for f in $F; do cp "$t/new/$f.js" "$t/doc/$f.js"; done; }
echo "# base_url OK: 7 arquivos servidos conferidos (4 de app/ + 3 da raiz, D1/R6)"
setup; stamp bbbb001; serve_new
out=$(bash "$s" publish bbbb001 "$t/new" "$t/pv" "$t/bk" "$base"); echo "$out" | tail -9
need "7 servidos OK" test "$(echo "$out" | grep -c 'servido OK')" = 7
echo "# base_url divergente SO na raiz (login.js): publish falha com 1 e restaura o conjunto antigo"
setup; stamp bbbb002; serve_new; echo adulterado > "$t/doc/login.js"
rc=0; bash "$s" publish bbbb002 "$t/new" "$t/pv" "$t/bk" "$base" >"$t/out" 2>"$t/err" || rc=$?; cat "$t/out" "$t/err"
need "base_url login exit 1" test "$rc" = 1
need "base_url login DIFF" grep -q "login.js servido DIFF" "$t/out"; cmp "$t/old/login.js" "$t/pv/login.js"; cmp "$t/old/auth-session.js" "$t/pv/app/auth-session.js"
echo "# base_url divergente em app/ (client-api.js)"
setup; stamp bbbb003; serve_new; echo adulterado > "$t/doc/client-api.js"
fails bash "$s" publish bbbb003 "$t/new" "$t/pv" "$t/bk" "$base"; cmp "$t/old/client-api.js" "$t/pv/client-api.js"
echo "# base_url com 404 e divergencia (nao e rede fora)"
setup; stamp bbbb004; serve_new; rm "$t/doc/route-guard.js"
rc=0; bash "$s" publish bbbb004 "$t/new" "$t/pv" "$t/bk" "$base" >/dev/null 2>&1 || rc=$?; need "base_url 404 exit 1" test "$rc" = 1; cmp "$t/old/route-guard.js" "$t/pv/route-guard.js"
echo "# D5 servidor fora: disco correto, publicacao MANTIDA, exit 4 e aviso"
setup; stamp bbbb005; kill $srv; wait $srv 2>/dev/null || true
rc=0; bash "$s" publish bbbb005 "$t/new" "$t/pv" "$t/bk" "$base" >"$t/out" 2>"$t/err" || rc=$?; cat "$t/out" "$t/err"
need "D5 exit 4" test "$rc" = 4
need "D5 NAO CONFERIDO" grep -q "NAO CONFERIDO" "$t/out"
need "D5 marcador" grep -q "PUBLICADO_SEM_CONFERIR_SERVIDO" "$t/out"
cmp "$t/new/login.js" "$t/pv/login.js"; cmp "$t/new/auth-session.js" "$t/pv/app/auth-session.js"
rc=0; bash "$s" verify "$t/new" "$t/pv" "$base" >/dev/null 2>&1 || rc=$?; need "D5 verify exit 4" test "$rc" = 4
echo "# D5 rollback do publish mantido continua funcionando"
bash "$s" rollback bbbb005 "$t/pv" "$t/bk"; cmp "$t/old/login.js" "$t/pv/login.js"
echo TESTE_OK
