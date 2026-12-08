# Web da confirmação de nova senha em hml (b49c176)

Publicado em 08/12/2026. Somente o cliente web (`/app/dist` e `/app/index.html`); sem mudança de API, banco ou Caddy.

- Código: `feat/web-reset-password-confirm` b49c176 (base 054062c), mergeado em `main` por fast-forward. Parecer: `docs/qa/web-reset-password-confirm-b49c176-parecer.md`.
- Teste local: `npm test` em `web/staging/app` com 198 testes Vitest aprovados; `npm run build` com "Gate de bundle: OK"; `node scripts/help/build.mjs --check` com `HELP_OK` (31 páginas).
- Entry nova: `app-FJC4TBYV.js`; `AccessAdmin-TCA62PYX.js` contém o campo de confirmação (strings `confirm`, `confirma`, `confirmation` no bundle servido).
- Pacote: `web.tar` SHA-256 `92b897ffa97902f9d9996f467b4c0353eeebfcff32aa3b8d8d168d0563bfe271`, em `/opt/amparius-staging-releases/web-b49c176/`.
- Método: cópia da pasta `app` ativa, `dist` novo mesclado sobre o antigo (chunks antigos mantidos para abas abertas), `index.html` novo, `config.js` preservado; troca por `mv`. Caddy e API não foram tocados (Caddyfile ativo continua `f2236784…7ee4`; contêineres `amparius-staging-https` e `api-live-b73b3ac` sem reinício).

## Sondas pós-publicação

| Sonda | Resultado |
|---|---|
| `/healthz`, `/readyz` | 200 / 200 |
| 105 arquivos de `app` servidos vs disco | idênticos (`cmp`) |
| `POST /v1/auth/login` sem corpo | 400 |
| `GET /v1/identity/users` sem sessão | 401 |
| `GET /_dev/` | 404 |
| `GET /login.html`, `manager.amparius.com/` | 200 / 200 |

## Rollback

```sh
bash /opt/amparius-staging-releases/web-b49c176/cutover.sh rollback
```

Restaura `app.previous` (web 5069e91 da fatia 3) em `preview/app` e confere `readyz`. Não reiniciar API nem Caddy. Rollback não foi executado (não houve falha); o comando é o mesmo usado no gatilho automático do script.

## Porta do upstream (achado)

O Caddyfile ativo (`prep-9ecde70…/Caddyfile`) já usa `reverse_proxy 127.0.0.1:18082` e a API vigente `api-live-b73b3ac` escuta em 18082; 18080 e 18081 são APIs antigas. O Caddyfile versionado em `ops/caddy-align-hml` ainda aponta 18080: **não aplicar sem trocar o upstream para 18082**. O checkout `/opt/amparius-staging` está em `9c2b0a5` e não é a origem do arquivo ativo.

## Não provado

Redefinição de senha pela interface autenticada com o campo de confirmação (NEEDS EVIDENCE para o Testador).

## Manifesto (SHA-256, bytes, URL)

```text
1e077d43d86e07c2f71e7796753d83c8787ec01be0416944331b28470670b7bc 965 /
94689bcd81b3467084603e0951e043649b57d343de489d5c8b5b188c0dfef5ed 62 /config.js
8b66bdbd14e5313b6f076fb49bc049b04f167dc7bce5e7e29e5875596c1f020f 377 /bfcache-reload.js
0f42a96a3739c077fe978c8ba62a09ff4c38d0e295d742446f1603b19308da25 25719 /dist/AccessAdmin-TCA62PYX.js
74542a3312b328378dde0de56aab9e207bbb1e6a1a963036f317ef68a8f8e860 24760 /dist/AccessAdmin-Y4GSCXUG.js
f24a251d63aafe683408fe292f4080b2dcf63b2659ced4cc5c0ab52be3cfa602 4553 /dist/Activation-F6YAM4ZW.js
7c0c352277811c43b69c79ffbe645418494c87d905d167b8ba385ae6ec3c05cd 13871 /dist/AuthenticatedApp-2R3GWNZL.js
a49270afb9811c16ae5fe8e57d6e858ecc94235b754ef09550289632e46bcd06 13871 /dist/AuthenticatedApp-JSNSYJ2U.js
67c8a9f59208d79e3742cd5dfa222cb20b349c0a16d0f702665fb0ad9fd6a7b6 12289 /dist/app-FJC4TBYV.js
3cefe6f84b9d3719540ce9b627b25f88969dc164570dd9ea2af50e045103395f 12289 /dist/app-L3LWDLDT.js
b551cf870edadb6a9bab5de7c86b025b6fcf690cfc53cee28ce74329b4d48314 44258 /dist/app-b551cf870eda.css
df81c5b391db2760d242a4118e5b15e535459fbc944edbec8f1fdbfaf7ed7ffb 1271 /dist/bundle-report.json
e9127ffe1c7f15520c0662b948ac2e3c7a0c6ce31ab35d4d15a6c3630c573ede 325 /dist/cadastros-6CG6ZRFJ.js
6980e2461bf5ebd62e489920642a7360d5ef52aaf19d9e49eb41b625f219ada1 15123 /dist/chunk-5VOVUZHG.js
f91371cc495dbad8bf54ae4bd9b96a703a4bed09b612967120b960c43c9acaca 45085 /dist/chunk-7DXIECY4.js
86ec18042725744f53d2fe31283a7d7cc9d9273eef17461d67834103a0a643dc 738 /dist/chunk-BE73SZAH.js
a13f2cb7c0d9b679bcce4175a2f3f3a6b11e2d4172fa575c43ea12e4a13f057f 1137 /dist/chunk-IAUYXUW7.js
c67bef7e611a5906a7f1e5288646513dde37bbe32263094b9ed82d1724897693 38394 /dist/chunk-LF2NMIC4.js
19b629e55725ee701e7193a19419cedb51af499ac7d06d57ce761bb53805b65f 392 /dist/chunk-M2IKQLEZ.js
582091d1160d5334808c99ecd54863f545adc45c2de35a172781a9386da08a3d 1289 /dist/chunk-MBV6THDT.js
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
3a1595cb77048b58ae2e044b414b6db8af7af2007ae7d164e26d51961da7ceb0 107894 /dist/financeiro-KZLGISJP.js
ec5a9b2f0808391debf6575d374a1f1fa6fe327a9845362e979349cb28a1d1ed 325 /dist/funerario-5KMSCJ6A.js
90ff70e016c137e1a78ac0321b05ca849c55bd10885da37dc78bfb589be47ac4 9108 /dist/help-61ce4e40ba54/administracao-acessos-rbac.pt-BR.json
c2d3f294b80cf10bd38463c2f9bece1642f6ae3acb8726171515d991ae172758 7362 /dist/help-61ce4e40ba54/caixa-sessoes-e-conciliacao.pt-BR.json
f017814bd8eadc0803ee6753bf09b518d516216284d374f527c94ad7f4e05750 5301 /dist/help-61ce4e40ba54/client-web-navegacao-modulos.pt-BR.json
5d5c43331833ba529a79a7a744a9fd3dfd7f04fdb2af15c5af06d0958580d251 7226 /dist/help-61ce4e40ba54/cliente-atendimento-funeral.pt-BR.json
83a387641d0137be0661de66330f069eb2b89b258b63e169c02eb52949b3d6bd 5657 /dist/help-61ce4e40ba54/cliente-ordens-servico.pt-BR.json
43e109a4b33d9c2d4c82fc434895cb1b0e8f14a383431b1de4b091abf29f375d 7171 /dist/help-61ce4e40ba54/cliente-painel-dia.pt-BR.json
ae9bcc2e71c991fb86be8ccf90fdcb186cc8b9ad8164b58f3aef0965a4c43c87 4184 /dist/help-61ce4e40ba54/cliente-revisao-conflito.pt-BR.json
4285f591f937b18b15eb52e78710d0fb5552ca4bb18f36c8b481eca0b1f9f8bd 5900 /dist/help-61ce4e40ba54/cliente-sincronizacao.pt-BR.json
80d22f60a92d3039398621b4307093e10f37ee1472816423f72a71d2fbd8364d 4157 /dist/help-61ce4e40ba54/control-plane-auditoria.pt-BR.json
7328af411c82c949eb64a3cfe47dedce0f8e87d00a34576210ac3a59e701ce40 4700 /dist/help-61ce4e40ba54/control-plane-contexto-ativo.pt-BR.json
22d46fdaf39223d375f74b8448f8c87667cccbe36db54dd15d3a5104f48bf1c0 7630 /dist/help-61ce4e40ba54/control-plane-detalhe-licenca.pt-BR.json
4db0581892e3bae75bcb3780a7747b5df2f2058324351d2d2bbe77c071f13000 4499 /dist/help-61ce4e40ba54/control-plane-empresas.pt-BR.json
c4e740eba2bfc380bec855ea9181c4b1caaa7fed90167c73a3c394d8d1f1f103 5100 /dist/help-61ce4e40ba54/control-plane-licencas.pt-BR.json
3a729e4f3e0c33efc64a8c1e277b6a1986a0d945ece04b45ad3e58d01a8e7581 4302 /dist/help-61ce4e40ba54/entitlement-modulo-bloqueado.pt-BR.json
d6d831191c0b04fe2842799d54d29d49c1819daee9a132a98c1929f05d828fda 8185 /dist/help-61ce4e40ba54/erp-acessos-ativacao-conta.pt-BR.json
b16339da44c46258d0faedd3d96da3a95372b774ac70a12b40e4b8bc63c8e4ef 4418 /dist/help-61ce4e40ba54/erp-acessos-grupo-criar.pt-BR.json
5fcdd8ac52b5f547a3f5c2cac151424801718a97133cf773279b8e63f772b061 6926 /dist/help-61ce4e40ba54/erp-acessos-grupo-editar.pt-BR.json
43f152958505c0e23df812da1e5e241fd9c34ad71d02b12d80ecf598d49f2081 3802 /dist/help-61ce4e40ba54/erp-acessos-usuario-convidar.pt-BR.json
885e80501da94c498b4005de43196b19099f79f45b9c867dfa8c3054057de484 7717 /dist/help-61ce4e40ba54/erp-acessos-usuario-vinculos.pt-BR.json
04d32b906bdb84b7b302796c92339284c4eb7ff73f5a35972312bc4fc025fc4c 6299 /dist/help-61ce4e40ba54/erp-acessos-usuarios.pt-BR.json
7af16b25dca69cedcfbd25f7800e322d0f5197099703bcb90f53303e8008721b 2744 /dist/help-61ce4e40ba54/erp-catalogo.pt-BR.json
933ad9cda794dd444ad8dd164289289334ac55904a4a06857547f00735b2a726 4828 /dist/help-61ce4e40ba54/erp-configuracoes.pt-BR.json
d4baa36b2487d5ffd19db08d51fb941af0c05a6b7e345d61cea192bc52f0730c 3053 /dist/help-61ce4e40ba54/erp-estoque.pt-BR.json
f8ed538862c6d978189bd572ad939bfbc203c813961dec8210119f1419cbc12f 5576 /dist/help-61ce4e40ba54/erp-financeiro-caixa-abrir.pt-BR.json
8887860572448d6d5c2527a21e8aac42e9512e4611f651add2261e995de904ca 5576 /dist/help-61ce4e40ba54/erp-financeiro-caixa-fechar.pt-BR.json
d442435c4e4cf4fdbe1b8b7173598f69836c8f77b158bc0972002a830ebccd06 4958 /dist/help-61ce4e40ba54/erp-financeiro-caixa-movimento.pt-BR.json
4b32a77628ae3dbd43a32ec8e68cbc5fbd1301d1c4cde66fa7dd338bf2e02327 8092 /dist/help-61ce4e40ba54/erp-financeiro-parcelas.pt-BR.json
1b58373735c2c7901ad1242888b78c52edcc6900fc8a7482024cbf7da1c5a26b 4255 /dist/help-61ce4e40ba54/erp-financeiro.pt-BR.json
73a1133b96bbd58218d891acfa8bb1258d2b934a2527f4e5faf7dded56d20236 3262 /dist/help-61ce4e40ba54/erp-funerario.pt-BR.json
a7496f97a812177d486af0f0d161df5721ab73e06578633c0b81304913e9e537 6268 /dist/help-61ce4e40ba54/erp-login.pt-BR.json
02e555296df7cb768c3098ffc56bb7b031882f7724e6333a247a971f1fbc4a74 5688 /dist/help-61ce4e40ba54/reclassificacao-centro-custo-titulo.pt-BR.json
e13644055b80d444f2b388fa316dbae4319c40668965469733905ebdbad333c6 8972 /dist/help-72ceeb14fd88/administracao-acessos-rbac.pt-BR.json
e0cde918f67669ffdc5140b798c199c633979db87ff52ee0dfa747adf32407c4 7362 /dist/help-72ceeb14fd88/caixa-sessoes-e-conciliacao.pt-BR.json
39dcd2f85f4062c602a0599865b471743c2784a3f41f7460f592e7114e1f1059 5301 /dist/help-72ceeb14fd88/client-web-navegacao-modulos.pt-BR.json
94e8ba34e32749d4293b36a0ee4f653fe354231a5c71febf392a4ef090ebcbbc 7226 /dist/help-72ceeb14fd88/cliente-atendimento-funeral.pt-BR.json
dc9f72b3154ea2e99d2ba4772afbc11538aa9769551840c1343c0503aa770014 5657 /dist/help-72ceeb14fd88/cliente-ordens-servico.pt-BR.json
1f455a7b49de9f4fcaae5ea1f10534976f50bfce5fe338ccdffb62665ae2c918 7171 /dist/help-72ceeb14fd88/cliente-painel-dia.pt-BR.json
2238b7d519bbcade19cacc45956613e52b35512a3887427806902d973ef20fb7 4184 /dist/help-72ceeb14fd88/cliente-revisao-conflito.pt-BR.json
ec6ffc6c0e730cf6eb223daa216312ceccfa3e329dde61ffc49ef9265ce0fde4 5900 /dist/help-72ceeb14fd88/cliente-sincronizacao.pt-BR.json
57163afa76708883ecb8989adbd8a18cfcc11aa926bb9323ba941b7eccc33f0b 4157 /dist/help-72ceeb14fd88/control-plane-auditoria.pt-BR.json
e5589bf52c4b471918a9514526eda9419279700c6a93983902e414bf9be7dfd7 4700 /dist/help-72ceeb14fd88/control-plane-contexto-ativo.pt-BR.json
da4c57457ad24179bfc7bf8f593939438f00a7e21ddeca968ef3969284a41da9 7630 /dist/help-72ceeb14fd88/control-plane-detalhe-licenca.pt-BR.json
ff3447c449db16c3e6666a661199ed0b1c17204643787a7e4a4cca3838cf870b 4499 /dist/help-72ceeb14fd88/control-plane-empresas.pt-BR.json
f1ab5f1b2b3bcaab79c1357d4e861b8e0a0553b7f0fb57eaa991c72524db3eba 5100 /dist/help-72ceeb14fd88/control-plane-licencas.pt-BR.json
50b1b3c7725f7c89dfd33eeea1c6dad7de7d056c9ce1d80afc724d8d65976bd3 4302 /dist/help-72ceeb14fd88/entitlement-modulo-bloqueado.pt-BR.json
48f89800013240e2a1d9aca084b6accf0f8aa69619456f874de99280ab08ff84 7775 /dist/help-72ceeb14fd88/erp-acessos-ativacao-conta.pt-BR.json
dba1b4f6f99ed41cd6e72ba628ab16aaf1582f8ee3521568cdd409e9181fe46c 4418 /dist/help-72ceeb14fd88/erp-acessos-grupo-criar.pt-BR.json
e50f8d91605b2b61335ea6d41f7de2e4c4c16ad975977452bc65cbc66060d103 6926 /dist/help-72ceeb14fd88/erp-acessos-grupo-editar.pt-BR.json
948f749cee71b8de710e6b2b114df0af1b969a788a8306f188a4edf6c78f6bca 6923 /dist/help-72ceeb14fd88/erp-acessos-usuario-convidar.pt-BR.json
403a1bc04d84fec1c46d7e14fe3e1bbf1fe34021474cee01bb237aa30544856c 7717 /dist/help-72ceeb14fd88/erp-acessos-usuario-vinculos.pt-BR.json
058b83c4c6fe3f5d26cd5cfa30adaf9de3dd05c6006a0f28e6b52b6c688ec802 9340 /dist/help-72ceeb14fd88/erp-acessos-usuarios.pt-BR.json
d3f9f62760b336f525b0b9586d83e2ce18b99a6fb68de3de7bde77f4a60a2d64 2744 /dist/help-72ceeb14fd88/erp-catalogo.pt-BR.json
ab64d9bf627c79750b90f84d4a49922af5e28d1249fcf28ce143d166cf55a3c1 4828 /dist/help-72ceeb14fd88/erp-configuracoes.pt-BR.json
8343543870e321b2dcf78b7006f22bbd2a6ba9f081f3c605eb5c2a25ec8c5110 3053 /dist/help-72ceeb14fd88/erp-estoque.pt-BR.json
e6f159ca78d53a7e62eb1699b96983351eeb3b66cfc63d33d384f237d7e20a89 5576 /dist/help-72ceeb14fd88/erp-financeiro-caixa-abrir.pt-BR.json
6ea0d9477b8f6b611505b5eba3f4e776621abb8e9eb5715687d214a969f8d817 5576 /dist/help-72ceeb14fd88/erp-financeiro-caixa-fechar.pt-BR.json
95e9eca50458fb3a50252221e37d22de08d1ec80334a9a7b183c2be83a23ee4d 4958 /dist/help-72ceeb14fd88/erp-financeiro-caixa-movimento.pt-BR.json
d5df0e99bc6a2ed1f33d88134d21b3383ac6bb3966e604ac1a05698303a82c9c 8092 /dist/help-72ceeb14fd88/erp-financeiro-parcelas.pt-BR.json
dd60bcab9c24ad5511f3ee0a8b511e868eb8856459276e61fe48536d95a7d908 4255 /dist/help-72ceeb14fd88/erp-financeiro.pt-BR.json
0d273c87f15b92d79d2369464981721b4451d4efcb60b2f63da1c5b7e3f5556a 3262 /dist/help-72ceeb14fd88/erp-funerario.pt-BR.json
deb65cbe513940463d8af151b1864998eec729285c5f27d7daeb355015efa761 6268 /dist/help-72ceeb14fd88/erp-login.pt-BR.json
0cd034f781d8feeab5abb8d164b1ac4714be522e87ab88d5cf87d6356e202228 5688 /dist/help-72ceeb14fd88/reclassificacao-centro-custo-titulo.pt-BR.json
d2f9ede1f8172e6ddcba32cef64c04046daab33662ce05cf926692b8106861c3 7371 /dist/help-panel-4MESWAQ3.js
c6855c1defe2adcade1c6922e6fcf0a1256e0d68ab90775ba412a6399b53f025 7371 /dist/help-panel-PIVVRFPN.js
e0b9c83c17e74176b06a14ca541b4e5d3244a4581b950fc91ba30a37d08f0852 185 /dist/load-login-BVQVGVOK.js
b0f769b08981f598cce209e33710b848f894e093c9ee79d506fbd7f47e54f0ed 3298 /dist/login.es-419-P6IIREZ3.js
215ba2cde54ef68497f06d7e6fa251e88eaa158cf35bf6fcf1103449b482bb53 470 /dist/query-RNASF435.js
```
