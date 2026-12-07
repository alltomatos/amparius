# Homologação da ativação de usuários

API `95579c0` e web `eb5b3b8` publicados em hml.amparius.com. Goose confirmou 66 antes da publicação. A fatia não inclui migrações.

- `go test ./... -count=1 -p 1` passou. `docker build --check --platform linux/amd64 .` passou sem avisos. Build amd64 com 9.705.163 bytes.
- `npm ci`, `npm test` (51 Node e 191 Vitest) e `npm run build` passaram.
- API ativa `amparius-api:staging-95579c0`, ID `sha256:9f2ef01e710fd0f2e66c167ac492f01151a5d66f716cafdc9c3a5bef4768c1f1`. Smoke isolado e público com readiness OK. `/healthz` e `/readyz` retornaram 200.
- Bundles públicos conferidos por SHA-256 contra o pacote, `app-O5JHSX2G.js` e `Activation-KY6H7XKX.js`. A rota `/#/ativar-conta` renderizou o formulário com token sintético sob a CSP publicada. O Caddy manteve a configuração existente.
- `POST /v1/auth/bootstrap/complete` com corpo vazio retornou 400. `POST /v1/auth/recovery/complete` retornou 404 na borda. A allowlist atual inclui bootstrap e não inclui recovery.
- Ativação com token válido pendente de homologação funcional. Branches locais `feat/auth-activation-company-optional` e `feat/web-user-activation`.

## Rollback na VPS

O contêiner anterior está parado e a pasta anterior está preservada. Comandos registrados, sem execução.

```sh
set -eu
p=/opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview
r=/opt/amparius-staging-releases/web-eb5b3b8.QKXRgG
test -f "$r/web.previous/index.html"
test ! -e "$r/web.reverted"
mv "$p/app" "$r/web.reverted"
if ! mv "$r/web.previous" "$p/app"; then
  mv "$r/web.reverted" "$p/app"
  exit 1
fi
docker stop amparius-staging-api-live-95579c0
docker start amparius-staging-api-live-e50bc68
curl -fsS --retry 4 --retry-all-errors https://hml.amparius.com/readyz
curl -fsS https://hml.amparius.com/ -o /dev/null
```

## Republicação dos arquivos públicos do web

O Caddy ativo servia os scripts compartilhados a partir da raiz de `preview/`, enquanto a publicação anterior havia atualizado `preview/app/`. A correção comparou as duas pastas com os arquivos extraídos por `git archive eb5b3b8` e substituiu sete arquivos divergentes por renomeação atômica individual. O manifesto de mudanças e as cópias originais ficaram em `/opt/amparius-staging-releases/web-root-eb5b3b8.jb9060`. API e configuração do Caddy preservadas.

- `npm ci --no-audit --no-fund` e `npm run build` passaram em checkout isolado. Os 66 arquivos de `dist/` e o HTML reproduzido coincidiram com o manifesto público.
- Os 81 arquivos públicos abaixo retornaram com SHA-256 e tamanho correspondentes ao pacote. A linha de `/index.html` representa a resposta de `GET /`. `/client-api.js` público contém `completeActivation` e referencia `/v1/auth/bootstrap/complete`. `/healthz` e `/readyz` responderam com sucesso.
- A conclusão da ativação com token válido na interface depende do reteste funcional.

### Checklist para publicações web

1. Gere o manifesto SHA-256 e tamanho do pacote completo, incluindo HTML, configuração de ambiente, scripts de nome fixo, CSS, recursos estáticos e todo `dist/`.
2. Confira no Caddy ativo qual diretório entrega cada URL. Inclua os scripts compartilhados servidos pela raiz de `preview/` e verifique as cópias em `preview/app/`.
3. Preserve todos os arquivos a substituir antes da publicação. Busque cada URL pública sem reutilizar cache local e confira código HTTP, hash e tamanho. Verifique `/healthz` e `/readyz` e registre as divergências.

### Rollback apenas da republicação

As cópias anteriores foram preservadas. Rollback registrado, sem execução.

```sh
set -eu
p=/opt/amparius-staging-releases/prep-6e0cad3.ONAIoB/preview
r=/opt/amparius-staging-releases/web-root-eb5b3b8.jb9060
while IFS= read -r f; do
  test -f "$r/previous/$f"
done < "$r/changes.txt"
while IFS= read -r f; do
  tmp=$(mktemp "$(dirname "$p/$f")/.rollback-web.XXXXXX")
  cp -p "$r/previous/$f" "$tmp"
  mv -f "$tmp" "$p/$f"
done < "$r/changes.txt"
curl -fsS https://hml.amparius.com/readyz
curl -fsS https://hml.amparius.com/client-api.js | sha256sum
sha256sum "$r/previous/client-api.js"
```

### Manifesto público verificado

Formato `SHA-256 bytes URL`.

```text
e2c1e0e43f3e3cf97bdebad8d6e12475e021efe7ba97fcb018b988e4dcb63c9c 2486 /assets/brand/amparius-logo.svg
aae45f29535fde44f15a8c7f75596636d59b24ea631753560a5b1830c21b4808 4686 /auth-catalog.js
3129338f4ef3ae141e9b845b69f56990c03e0098e45dc355987a67471d57feb3 10644 /auth-session.js
07d7ed83510cb164f25b29c9a36084a660b643156e77f3ace38f7ba6b3f25a88 2705 /auth.css
8b66bdbd14e5313b6f076fb49bc049b04f167dc7bce5e7e29e5875596c1f020f 377 /bfcache-reload.js
2a0f4f5ef7bb3feb89c228e9178e77754d598e29f88ebba4b52f6cd9add78768 30912 /client-api.js
06bd0b7bec028015e9302d11accda32c88f405d2043128f813916063a4ae8a1b 6496 /company-switch-ui.js
1b5d575cec764811d834189c8146bf0806c6aae37ec11b89901d5590022978b2 4591 /company-switch.js
94689bcd81b3467084603e0951e043649b57d343de489d5c8b5b188c0dfef5ed 62 /config.js
d629a5d1708a0a4a4d71b67f69f77eb0849a21d8d336f72149a30101382c6bf8 24440 /dist/AccessAdmin-7ZPODZB3.js
827f906eacd87ae5c5da8b190c5079b178a6ef1ca49bc79555f2b54b0b2b0f51 4522 /dist/Activation-KY6H7XKX.js
0d21fcc2af433951e959ad9d1489a679f2812ee6444061b958ce42ef18fdb2e2 13871 /dist/AuthenticatedApp-RGJAJALH.js
4df91f3d753203212518ed66c72bc94252778051a6add21c96137a7b8ce3c9a1 12289 /dist/app-O5JHSX2G.js
b551cf870edadb6a9bab5de7c86b025b6fcf690cfc53cee28ce74329b4d48314 44258 /dist/app-b551cf870eda.css
ccda12100ae87c3b479e5d81487a78275aa0b6de7794a4efb91444f6c7bf573a 1271 /dist/bundle-report.json
e9127ffe1c7f15520c0662b948ac2e3c7a0c6ce31ab35d4d15a6c3630c573ede 325 /dist/cadastros-6CG6ZRFJ.js
6980e2461bf5ebd62e489920642a7360d5ef52aaf19d9e49eb41b625f219ada1 15123 /dist/chunk-5VOVUZHG.js
f91371cc495dbad8bf54ae4bd9b96a703a4bed09b612967120b960c43c9acaca 45085 /dist/chunk-7DXIECY4.js
86ec18042725744f53d2fe31283a7d7cc9d9273eef17461d67834103a0a643dc 738 /dist/chunk-BE73SZAH.js
a13f2cb7c0d9b679bcce4175a2f3f3a6b11e2d4172fa575c43ea12e4a13f057f 1137 /dist/chunk-IAUYXUW7.js
19b629e55725ee701e7193a19419cedb51af499ac7d06d57ce761bb53805b65f 392 /dist/chunk-M2IKQLEZ.js
582091d1160d5334808c99ecd54863f545adc45c2de35a172781a9386da08a3d 1289 /dist/chunk-MBV6THDT.js
969fd32aa33d57ab67db9113c96dea8e8f1e8072eebf2735d2c2c2a09216635b 38436 /dist/chunk-PHYWZ3CB.js
f40e0f87deaea462254da3440ff0177cce71f0845c2776624f8d0fbb353850aa 39278 /dist/chunk-PZD3A6L2.js
b7af61a84898df8203a0ec0cd7213a6a58e1f544ce11d42d62d1c0e10ce0e5fe 683 /dist/chunk-PZF76DIL.js
802e31118a8f47400d7690a88c6611591052b10c295f63c705e01d8de5cb3fc0 407 /dist/chunk-R3MJ2VPR.js
bb59f4fb3b90001bdb5c742a3bf34adc17ac1d3389d8612b5dc4bb5bab1238ff 240 /dist/chunk-RHN4ZRM5.js
8f3800a3f38404c118d69f5f64c802a302671a4814d46c15d7d0765dd287a422 8286 /dist/chunk-S3IOIGUS.js
05aa5728dbbb7e40d59cdff51d404f5c3775714a293edce430aec13bfaa10cf8 409 /dist/chunk-SJMDESTZ.js
092ee00ee6f94592e4eb1e2fcd9935a8248d9b2930fb8f18a9c3f5e8547fd6ab 854 /dist/chunk-SX7D7YTU.js
0bb0d3c4b0acfd444233d3dbbe592fda685ba77e88b643ead303a79685b29c6d 606 /dist/chunk-VYJYFN3L.js
ff9e0dca4365b7b1581e7275f3c6dbcf1474ffb874d81a3375ecf7a835dbaa6f 106 /dist/chunk-WOT6VMZA.js
a9ed5fa66af9768247358dff0f8f942b6447ef63192dcff948a0138760b8e8cd 909 /dist/chunk-XSS5LRAK.js
3e5a3ad9f3a873ce937a7002a1cf216d8a42dcd95039cb2a962633942a561a06 145 /dist/chunk-YXNNSDBB.js
39d43ea632cdff40e612cdc127eb44517aa071774e8548400ecbde1fc97b076f 2713 /dist/chunk-ZRJHIKUB.js
6002e1677c77b646b549269d4045ce056fdd59291a3ef01532b789f9dcae8275 4339 /dist/configuracoes-QORJZKMI.js
2273c29fbf338fb9819fa45a76ac70786e6131106566919484f22dfa97d37026 4207 /dist/es-419-ZNFD4ZWC.js
6576e211c516fb9b9409296b23ac5430c4ed47053e54503849147ae7e35e5698 323 /dist/estoque-GTLM37F3.js
371271e82505b7e8bf6d768cfdf59d4ba7165ec63d5d96095bfde90d0911f95e 14092 /dist/finance.es-419-FURCWQZG.js
c2f71f9315d6c6345b8cee386d8ef5f12323b8c3ff2f5916ba1684dd13a6d38c 107894 /dist/financeiro-AJPFRFHI.js
ec5a9b2f0808391debf6575d374a1f1fa6fe327a9845362e979349cb28a1d1ed 325 /dist/funerario-5KMSCJ6A.js
0c91ae1eeea491f2816ba5a0fa06b70833550c20601500973f83895d2117fa30 8593 /dist/help-57e6ecd74cfd/administracao-acessos-rbac.pt-BR.json
97d546a40dfc4e25296d3963ceb31fa655f52e5629bd2fb6122c24a3fdc52a4d 7361 /dist/help-57e6ecd74cfd/caixa-sessoes-e-conciliacao.pt-BR.json
a4d1924c6f1900f03f4b9287b3f84b79a1fc95494e4ed710ad8b735558a1f3cc 5300 /dist/help-57e6ecd74cfd/client-web-navegacao-modulos.pt-BR.json
ebdbe49eb0a4d20601abbd85bda78644ded149341ff89d1a8c9a2f0cf896ad5c 7225 /dist/help-57e6ecd74cfd/cliente-atendimento-funeral.pt-BR.json
23e318f92a55f858683bd15e7c1a4748b01ca1f02bcc9157c2d3a6622e3cf8b0 5656 /dist/help-57e6ecd74cfd/cliente-ordens-servico.pt-BR.json
f540670d018eb17cfaea7537ed03abfaf8ec351583d292aa91680b5e1f37c35e 7170 /dist/help-57e6ecd74cfd/cliente-painel-dia.pt-BR.json
f0c21b4dae89c2cd7d891a650baf6adcb7be5a5a515f1ec930bfa0db3803d9a6 4183 /dist/help-57e6ecd74cfd/cliente-revisao-conflito.pt-BR.json
00b574c8aee635ba25507515c9b193d8d4d32a2e45dee0ffb84de836288ccad1 5899 /dist/help-57e6ecd74cfd/cliente-sincronizacao.pt-BR.json
65bec06e3c5153310af9c6664bff7fdab0b007e29d5444318970693b853c9d4d 4156 /dist/help-57e6ecd74cfd/control-plane-auditoria.pt-BR.json
87ec4794b068b7552fe055dc88fed44404edd49c5dfab75f36a4792cb9e6dac5 4699 /dist/help-57e6ecd74cfd/control-plane-contexto-ativo.pt-BR.json
42bead4524e72c2386cede97804fdec4f3805f1d43554de27ae70c55f5a118bb 7629 /dist/help-57e6ecd74cfd/control-plane-detalhe-licenca.pt-BR.json
7e4292362a14a9d14f9258ac326356bc8e9fcd4369165efbbf479970352286cd 4498 /dist/help-57e6ecd74cfd/control-plane-empresas.pt-BR.json
92db2fddf5063772b8652409aeeb93aa62f2bf8a49a7c818f871d2cf0a5734f5 5099 /dist/help-57e6ecd74cfd/control-plane-licencas.pt-BR.json
2ce9fa77e26df25174e6b18656027d8020adecfbd4778fbd5c4076d2c17fbde4 4301 /dist/help-57e6ecd74cfd/entitlement-modulo-bloqueado.pt-BR.json
de8f23353042be42783015f059081d1a80e4220776ad79bd4172e3020d2fea9b 4417 /dist/help-57e6ecd74cfd/erp-acessos-grupo-criar.pt-BR.json
ebd1d231da370ccfab5ac2f4f0740e81c9ec9c8678a31993a33ec38d7081cf8a 6925 /dist/help-57e6ecd74cfd/erp-acessos-grupo-editar.pt-BR.json
4dd670378d973b74cdb0042561f8bca2146df567b28f01f3e91c9e58c9c4d766 6684 /dist/help-57e6ecd74cfd/erp-acessos-usuario-convidar.pt-BR.json
9aa8d4ab890e6fd9fe2ebae409ae6f02469110e61cd19f4838918cc62e649a5d 5894 /dist/help-57e6ecd74cfd/erp-acessos-usuario-vinculos.pt-BR.json
7428ff18aa652c38ffe0f1642cdc2eabd322a1220dd3af048a0aebb877bbcba1 6298 /dist/help-57e6ecd74cfd/erp-acessos-usuarios.pt-BR.json
4c26b783fd5b59c52a05142045bbeb64eeb542e37af6d9622aa46abb3927e260 2743 /dist/help-57e6ecd74cfd/erp-catalogo.pt-BR.json
5d7983f81fe2bf61aea719d19df431ab50ea8dbf2904bee56cda3bde28b7e21a 4827 /dist/help-57e6ecd74cfd/erp-configuracoes.pt-BR.json
b904b9654c031a465f4542a6f0169f848c5da819aa95980131f17fe8b0060181 3052 /dist/help-57e6ecd74cfd/erp-estoque.pt-BR.json
cf1a3be5c7ae77920b3eabbc12e154f52a4da56063d39a6756c2077fe2657867 5575 /dist/help-57e6ecd74cfd/erp-financeiro-caixa-abrir.pt-BR.json
f3832f9a2207c658069aaae2e4b9ae39d97bf5f95b8c9bad08165bec5d791bc7 5575 /dist/help-57e6ecd74cfd/erp-financeiro-caixa-fechar.pt-BR.json
467a226410416ecdcdcea4d404182381fa66ec8bb84dc6bbed41cdcc7bc403c0 4957 /dist/help-57e6ecd74cfd/erp-financeiro-caixa-movimento.pt-BR.json
46b8cbc496901c072d7156cd7c12fae562f8e2cfd4b5ffe59e9b6a8c2a86244f 8091 /dist/help-57e6ecd74cfd/erp-financeiro-parcelas.pt-BR.json
2c246af2f033d80a72361ed6eab90bb9e73bfb83d7a89ba971edb002135d9ff4 4254 /dist/help-57e6ecd74cfd/erp-financeiro.pt-BR.json
11b830327e8d6c2dd319739cbf7275d5bd0daa62f63957c38906c70c43a05691 3261 /dist/help-57e6ecd74cfd/erp-funerario.pt-BR.json
bf45c84d1a87d8079c4a7862759a7a916676220b0f6936a6c79937b6b2cf91d2 6267 /dist/help-57e6ecd74cfd/erp-login.pt-BR.json
36d15339c142aacc62521684f2f44a2bad5afe7f86497d36cbc1f17edf58d3af 5687 /dist/help-57e6ecd74cfd/reclassificacao-centro-custo-titulo.pt-BR.json
ee73a98c1e7013e7e86f11c7a28519071fe04bb5b606d27ebd31263116e9562e 7371 /dist/help-panel-RRS7KMZD.js
e0b9c83c17e74176b06a14ca541b4e5d3244a4581b950fc91ba30a37d08f0852 185 /dist/load-login-BVQVGVOK.js
b0f769b08981f598cce209e33710b848f894e093c9ee79d506fbd7f47e54f0ed 3298 /dist/login.es-419-P6IIREZ3.js
215ba2cde54ef68497f06d7e6fa251e88eaa158cf35bf6fcf1103449b482bb53 470 /dist/query-RNASF435.js
6a545ff82beb086899e646b409bfc04e9f8f2af55c74ab0eaa3a11d3f7f71a36 965 /index.html
4242e75ff5c35aa95b1d6cf5d0e9f5c34800250ea243e1a5a7541e194188e963 3447 /login.html
15a745324de99becc5de844c5fa88188c5ef2978374087003879c1d415b299d9 12216 /login.js
7d15f6c535e9da8e6f7a21896fb1e9097b9eb2cd9579709adfbd2a53204e56ab 2131 /route-guard.js
9d75dffbee6c6ff42ecf8ff30b7da13baf626d090448cf0c1dac9d755b95bf40 3248 /staging.css
0bb331fd2ec4112c67e423ba339fb9cc04c22fdafbf9e92ce24b39408389c558 6825 /styles.css
```
