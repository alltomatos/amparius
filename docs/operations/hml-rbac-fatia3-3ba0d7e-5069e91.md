# RBAC fatia 3 em homologação

Pré-publicação em 07/12/2026. API 3ba0d7e08ad790659218397bc98e74e8138c3cbc e web 5069e9105a14c234cc656408fae0ebf69c77fa5f chegaram a main por fast-forward de db747e7, preservando a ordem original.

## Evidência local

- go vet ./internal/... passou.
- Goose aplicou até 0067 em PostgreSQL 16 descartável. O papel amparius_app foi criado com NOSUPERUSER e NOBYPASSRLS.
- go test ./internal/modules/identity -count=1 retornou ok em 38.542s.
- npm test em web/staging/app passou com 51 testes Node e 193 Vitest. npm run build passou, incluindo os tetos gzip.
- A execução direta de node --test para os arquivos versionados em web/staging, a partir da raiz do repositório, retornou 159 testes, 153 aprovados e 6 falhas de resolução de caminhos e aliases. O parecer web registra as mesmas falhas no commit-base.
- docker build --check --platform linux/amd64 . passou sem avisos. A imagem local amparius-api:staging-3ba0d7e tem digest sha256:6142c14e112b93934ddf4ebf3213377325fa226eb4a3358af82002d3b60eca71, arquitetura linux/amd64 e 9.707.917 bytes.

## Pré-publicação e bloqueios resolvidos

O build local gerou os arquivos abaixo. Os hashes se referem ao candidato local.

| Arquivo | Bytes | SHA-256 |
| --- | ---: | --- |
| app/index.html | 965 | 43fcfc22f8a22809e1795f03701d6eb2a953c8cfdaac5ec79152ce886ac14b8b |
| app/dist/app-XBNVO5Q7.js | 12289 | c9243d926a88c1bd97e98a3f2d8f070b843627d792a2e9897d32deb86e0c03fd |
| app/dist/app-b551cf870eda.css | 44258 | b551cf870edadb6a9bab5de7c86b025b6fcf690cfc53cee28ce74329b4d48314 |
| app/dist/Activation-F6YAM4ZW.js | 4553 | f24a251d63aafe683408fe292f4080b2dcf63b2659ced4cc5c0ab52be3cfa602 |
| app/dist/AccessAdmin-Y4GSCXUG.js | 24760 | 74542a3312b328378dde0de56aab9e207bbb1e6a1a963036f317ef68a8f8e860 |
| client-api.js | 30912 | 2a0f4f5ef7bb3feb89c228e9178e77754d598e29f88ebba4b52f6cd9add78768 |
| auth-session.js | 10644 | 3129338f4ef3ae141e9b845b69f56990c03e0098e45dc355987a67471d57feb3 |

A allowlist do Caddy ativo para POST em /v1/identity/users/<uuid>/… não contempla reset-password. A sonda sem autenticação retornou 404. O pacote também inclui um JSON de ajuda derivado de docs/userguide/erp-acessos-usuario-convidar.md que ainda referencia POST /v1/auth/invite. Os bundles JS estão livres dessa referência.

## Estado antes da troca

A API anterior 95579c0 continuava ativa e o Goose estava em 66. /healthz e /readyz responderam HTTP 200 na pré-checagem. A publicação, o backup pré-migração e a validação pública dos hashes estão pendentes.

Antes do corte, guardar e verificar o dump, ensaiar 0067 numa restauração isolada e preservar o contêiner 95579c0, a pasta app do web eb5b3b8, os arquivos compartilhados da raiz e a configuração do Caddy. Em caso de falha, reverter API, web e borda na mesma janela de manutenção, manter a migração forward-only e repetir as sondas. O rollback é um plano para o próximo corte e ainda precisa de ensaio.


## Publicação em 07/12/2026

Backend 3ba0d7e, web 5069e91 e correções da borda e do guia em 3c377be, branch fix/rbac-fatia3-borda-guia. A imagem ativa amparius-api:staging-3ba0d7e-guide tem ID sha256:2fa0507eba79060a3e50ae96205cf4ba644a26426bc8148c69fe8e169b510cdc, linux/amd64, 9.707.388 bytes e inclui o catálogo corrigido. HELP_OK com 31 páginas e índice de 3.902 bytes gzip. Entrypoint app-L3LWDLDT.js, CSS app-b551cf870eda.css e bundles Activation-F6YAM4ZW.js e AccessAdmin-Y4GSCXUG.js.

- O Caddyfile ativo já tinha diferenças operacionais em relação ao versionado. A mesma mudança pontual no matcher de POST foi aplicada ao arquivo ativo, preservando as demais regras. SHA-256 anterior 239b535a730de4881b0cfc01db1c39cf1d1e075c3e7742891e130c32a4731bdc e novo f22367842e7d79da4d07a97cbe6f01b96e9085c2a515f5993cf4aba23b6a7ee4.
- Dumps de amparius e amparius_control em /opt/amparius-staging-backups/rbac3-3c377be. sha256sum -c SHA256SUMS passou. O primeiro restore isolado apontou ausência do papel amparius_control_app. A segunda tentativa restaurou ambas as bases e aplicou a 0067. Em hml, Goose avançou de 66 para 67.
- Os arquivos Caddy anterior, candidato e de manutenção passaram no caddy validate. Como admin off impediu a recarga, o corte reiniciou o contêiner de borda compartilhado com o manager. Depois, o manager respondeu HTTP 200.
- /healthz e /readyz retornaram 200. POST reset-password sem autenticação retornou 401. GET no mesmo caminho, POST no convite antigo e GET /_dev/ retornaram 404. Os 82 arquivos públicos foram comparados byte a byte e estavam livres da referência à rota de convite removida.
- O reset autenticado pela interface depende da homologação funcional.

## Rollback exercitado

~~~sh
bash /opt/amparius-staging-releases/rbac3-3c377be/cutover.sh rollback
~~~

O comando coloca hml em manutenção, restaura app.previous e root.previous, para a API candidata, inicia a API 95579c0, restaura Caddyfile.previous e verifica readiness. A migração aditiva permanece em 67.

Na primeira troca com reinício da borda, a sonda pública chegou antes de o Caddy voltar a aceitar HTTPS. O rollback automático restaurou API, web e borda e confirmou readiness com a API anterior sobre Goose 67. O segundo corte confirmou todas as sondas com tolerância à inicialização da borda. A restauração sobre o banco ativo não foi exercitada.

## Manifesto público

Formato SHA-256, bytes e URL.

~~~text
37f8316e524eafc51d33cba408fe8d8d7f9f90b4f57449d510191eeeb8413a77 965 /
94689bcd81b3467084603e0951e043649b57d343de489d5c8b5b188c0dfef5ed 62 /config.js
8b66bdbd14e5313b6f076fb49bc049b04f167dc7bce5e7e29e5875596c1f020f 377 /bfcache-reload.js
74542a3312b328378dde0de56aab9e207bbb1e6a1a963036f317ef68a8f8e860 24760 /dist/AccessAdmin-Y4GSCXUG.js
f24a251d63aafe683408fe292f4080b2dcf63b2659ced4cc5c0ab52be3cfa602 4553 /dist/Activation-F6YAM4ZW.js
7c0c352277811c43b69c79ffbe645418494c87d905d167b8ba385ae6ec3c05cd 13871 /dist/AuthenticatedApp-2R3GWNZL.js
3cefe6f84b9d3719540ce9b627b25f88969dc164570dd9ea2af50e045103395f 12289 /dist/app-L3LWDLDT.js
b551cf870edadb6a9bab5de7c86b025b6fcf690cfc53cee28ce74329b4d48314 44258 /dist/app-b551cf870eda.css
ca9c25843502becc0621dc265299214546fb078050741121f1b6bf47d4cc5ab5 1271 /dist/bundle-report.json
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
c6855c1defe2adcade1c6922e6fcf0a1256e0d68ab90775ba412a6399b53f025 7371 /dist/help-panel-PIVVRFPN.js
e0b9c83c17e74176b06a14ca541b4e5d3244a4581b950fc91ba30a37d08f0852 185 /dist/load-login-BVQVGVOK.js
b0f769b08981f598cce209e33710b848f894e093c9ee79d506fbd7f47e54f0ed 3298 /dist/login.es-419-P6IIREZ3.js
215ba2cde54ef68497f06d7e6fa251e88eaa158cf35bf6fcf1103449b482bb53 470 /dist/query-RNASF435.js
a63fb69953774ce728eabca70864ce0378c5b5c445ade26a3c0b879f0f72ca99 2446 /assets/brand/amparius-logo.svg
ec9963b0737003c0e208f5db4bf6bfc2bcff34c45e5828cbfd27eb6fde8b4017 4779 /auth-catalog.js
2ffabcc6d8731e127fa348b6b770652bb606bfae66cdb0876b538834544fd9c3 10920 /auth-session.js
07d7ed83510cb164f25b29c9a36084a660b643156e77f3ace38f7ba6b3f25a88 2705 /auth.css
4387cfe23d3c717e3faa776bca72afb2cd1bbc2eed960f84968fb32d66c6b104 31664 /client-api.js
da92c77acb41bc5460ba8bac8cc89188733ce78a4506d5e4021087b9a39aebf6 6655 /company-switch-ui.js
1b5d575cec764811d834189c8146bf0806c6aae37ec11b89901d5590022978b2 4591 /company-switch.js
4242e75ff5c35aa95b1d6cf5d0e9f5c34800250ea243e1a5a7541e194188e963 3447 /login.html
4c59737c428010f4066b6250d2422996305a112789db5e63d9d5c29381db099e 12509 /login.js
24db41fb31f062d44c3874c7ad10f7d65ac9c1a868113e3335672eba04a2bdd9 2190 /route-guard.js
9d75dffbee6c6ff42ecf8ff30b7da13baf626d090448cf0c1dac9d755b95bf40 3248 /staging.css
0bb331fd2ec4112c67e423ba339fb9cc04c22fdafbf9e92ce24b39408389c558 6825 /styles.css
~~~

## Correção RBAC03C em homologação

Main avançou por fast-forward de 5069e91 para b73b3ac4ba9422eba2ab58b07058d33cd9682ba7. O build da API usou o código desse commit e o guia corrigido em 3c377be. HELP_OK gerou 31 páginas.

- Imagem ativa amparius-api:staging-b73b3ac, ID sha256:8644dac23ea044dc668289e122f22c5b0b5a6422a7f40deb561c22e4a71e7e11, linux/amd64, 9707235 bytes.
- Dumps das duas bases em /opt/amparius-staging-backups/rbac3-b73b3ac. A conferência SHA-256 e a restauração isolada passaram. A 0068 foi aplicada primeiro na cópia restaurada e depois em homologação, com Goose 67 → 68.
- Após a troca exclusiva da API, /healthz e /readyz responderam 200 por HTTPS. Os 82 arquivos públicos do manifesto anterior coincidiram em tamanho e SHA-256.
- go vet ./internal/... passou. go test ./internal/modules/identity -count=1 retornou ok em 0.310s, sem DSN de integração configurado para a execução local. O ensaio de migração usou PostgreSQL 16.
- O smoke autenticado de GET /v1/identity/users retornou 403 com as sessões de teste disponíveis. A prova pública de version >= 1 está pendente.

Rollback da API:

~~~sh
bash /opt/amparius-staging-releases/rbac3-b73b3ac/cutover.sh rollback
~~~

O script para o contêiner candidato, inicia amparius-staging-api-live-3ba0d7e-guide e verifica healthz/readyz por HTTPS. A troca aciona o mesmo procedimento automaticamente em caso de falha após a migração. Goose permanece em 68. O rollback não precisou ser acionado neste corte.

Para a prova de expiração, foi gerado localmente um valor hexadecimal aleatório de 32 bytes, com apenas o SHA-256 persistido via psql -v ON_ERROR_STOP=1. Forma parametrizada do comando:

~~~sql
INSERT INTO identity.credential_token (tenant_id,user_id,token_hash,purpose,expires_at)
SELECT tenant_id,id,:'token_hash','bootstrap',now()-interval '1 day'
FROM identity.app_user
WHERE tenant_id=:'tenant_id' AND id=:'user_id' AND status='pending_auth'
  AND (name ILIKE '%ficticio%' OR name ILIKE 'teste%')
RETURNING expires_at < now();
~~~

A inserção retornou true. O valor de teste foi registrado no arquivo privado combinado.
