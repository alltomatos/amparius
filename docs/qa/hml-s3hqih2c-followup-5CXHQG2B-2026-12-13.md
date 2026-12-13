# Parecer de homologação — follow-up da sessão entre abas: aba digitada e aviso de saída (S3hQIh2c, web `5CXHQG2B`)

- **Data:** 2026-12-13
- **Ambiente:** https://hml.amparius.com (único ambiente acessado; nenhuma VPS, banco ou outro domínio)
- **No ar, conferido na página:** web entry `app-5CXHQG2B.js` (`app.previous` = `6DLAOP4R`); clássico `/auth-session.js` **22.589 B**, SHA-256 `d103ed1101e8…969d51`; `index.html` **1.531 B**, SHA-256 `aa16a6b1…1ef3bc61`; `login.js` 12.216 B `15a74532…`; `auth-catalog.js` 4.686 B `aae45f29…`; catálogo de ajuda **indexVersion 36, 34 páginas**; CSP `default-src 'none'` com `style-src` `sha256-441z…`.
- **Usuário:** `ronaldo@amparius.com` (owner do tenant Amparius Funerária Homologação), empresas Matriz `01a22c81…124c` e Filial `01a251b9…8226`.
- **Método:** navegador real do agente (Chrome), 4 abas simultâneas; abas "digitadas" abertas com `window.open(..., 'noopener')` — contexto novo sem `opener` e sem herdar `sessionStorage` (comprovado: a aba `/login.html` aberta assim ficou com `sessionStorage` vazio enquanto as demais estavam logadas). Rede e console instrumentados por aba após a carga; erros de boot não instrumentados (ver "Não testado ou não provado").
- **Dados de teste:** nenhum dado de negócio criado nesta rodada. Só login/logout e troca de empresa; nenhuma sessão de caixa, título ou aprovação foi alterada.
- **Evidências:** 19 prints em `docs/qa/evidencias/s3hqih2c-followup-5CXHQG2B/`.

## Veredito

**APROVADO COM RESSALVAS.** Os sete itens do briefing foram executados em hml e o comportamento central está **provado**: aba nova digitada entra sem senha e já na empresa ativa (com 1, 2 e 3 abas logadas), duas abas digitadas ao mesmo tempo entram as duas, o Sair encerra as outras abas com o aviso "Sessão encerrada em outra aba" em pt-BR — inclusive quando quem sai está em outra empresa —, F5 mantém a sessão com o entry e o clássico novos (inclusive indo pelo refresh quando o token venceu), a aba em background por 11 min continua logada, e a ajuda segue em 36.

Nenhuma ressalva é bloqueante. As duas ressalvas são: (1) o `/login.html` legado funciona e não fica branco, mas aparece com o CSS institucional e um título com caixa de foco de ~207×212 px — **pré-existente, não é regressão desta fatia**; (2) o guia de navegação no ar ainda é a versão 6 (índice 36), sem a linha do aviso, porque o catálogo vive na imagem da API e o build dela não saiu — exatamente como o briefing previu.

## Achados de teste

### 1) Aba nova digitada com 1, 2 e 3 abas logadas — **provado**

- **Com 1 aba logada:** aba nova digitada (`https://hml.amparius.com/` colada, sem `sessionStorage`) abriu a home **sem pedir senha** e com a empresa da sessão (`01a22c81…124c`, Matriz). `sessionStorage` da aba nova passou a ter `amparius.auth.refreshToken` (adotado do par). Print **02** (comparar com **01**, a aba de origem).
- **Com 2 abas:** nova aba digitada entrou direto na home, sem senha, Matriz. Print **03**.
- **Com 3 abas:** nova aba digitada entrou direto na home, sem senha, Matriz. Print **04**.
- **Empresa ativa, não a padrão:** a sessão foi trocada para a **Filial** e só então uma aba nova foi digitada; ela abriu na **Filial** (`01a251b9…8226`, "Amparius Filial Homologação"), sem senha. Print **17**. Isso prova que a aba adota a empresa vigente, não a primeira da lista.
- **Sem nenhuma aba logada:** depois de sair em todas as abas, uma aba digitada mostrou o **login normal**, com e-mail lembrado e **sem** aviso de "outra aba". Print **05**. (O estado foi obtido saindo da única aba restante — não consegui fechar a última aba do navegador para recriá-la vazia; ver "Não testado".)
- **Mesma sessão nas quatro abas:** as abas t1, t9, t10 e t13 exibem o **mesmo** refresh token (comparado por igualdade; o valor não foi registrado). "Uma origem, uma sessão" vale de fato, inclusive entre abas digitadas.

### 2) Duas abas novas digitadas ao mesmo tempo — **provado**

- Duas abas `noopener` abertas no mesmo instante a partir da aba ativa; **as duas** carregaram a home autenticadas, sem pedir senha, na Matriz, com `amparius.auth.refreshToken` próprio. Prints **06** (t9) e **07** (t10).
- Não houve laço: nenhuma recarga repetida, nenhum retorno ao login, nenhuma "Sessão expirada", e as duas seguiram estáveis por mais de 15 minutos, incluindo troca de empresa e o Sair. Nenhuma requisição 4xx/5xx originada pelo app nas duas abas (só as minhas sondas sem token; ver item 5).
- Sem colisão de refresh observável nesta janela (a coordenação evitou a corrida, que é o desfecho desejado).

### 3) Saída com aviso nas outras abas, inclusive saindo de aba em outra empresa — **provado**

- **Sair na aba da Matriz:** as outras abas voltaram ao login mostrando **"Sessão encerrada em outra aba"** em faixa âmbar (`role="status"`, então é anunciada por leitor de tela), em pt-BR, **sem código técnico** e sem "Sessão expirada". Prints **11** e **12** (duas abas diferentes). A aba que clicou em Sair mostra o login **sem** a faixa — comportamento correto, ela mesma encerrou. Print **13**.
- **Sair de uma aba na Filial:** a aba ativa foi trocada para a Filial e o Sair foi dado **nela**; a outra aba (que estava na Matriz e passou para a Filial junto) voltou ao login com o mesmo aviso. Print **14** (antes, na Filial) e **15** (depois, com o aviso).
- Rede do Sair: `POST /v1/auth/logout → 204` em ~2,0 s na aba que saiu; nenhuma chamada de logout nas demais (elas apenas recebem o evento). Nenhum erro de console nas três abas.

### 4) F5 em aba logada e F5 com `/login.html` legado — **provado, com ressalva visual**

- **F5 em aba logada:** recarregou e continuou logada na Matriz, com o entry **`app-5CXHQG2B.js`** e o clássico **`/auth-session.js` 22.589 B `d103ed11…`** servidos; `sessionStorage` manteve o refresh token. Print **08**.
- **F5 depois de o access token expirar** (aba que ficou 11 min em background e foi recarregada às 16:31): a página foi **pelo refresh**, não pelo handshake nem pelo login — `POST /v1/auth/refresh` iniciado a **817 ms** da navegação, **246 ms** de duração, DCL em **807 ms**, e a aba voltou logada na Matriz. Print **19**.
- **`/login.html` legado aberto:** a página renderiza o formulário (68 caracteres de texto, `readyState=complete`), **sem tela branca**, e o F5 nela também renderiza de novo. Prints **09** e **10**.
- **Ressalva (baixa, pré-existente):** o `/login.html` legado aparece **sem o layout do login novo** — título "Entrar" dentro de uma caixa de foco de ~207×212 px, formulário com aparência padrão. Causa provável: a página referencia `/styles.css`, que não existe em `web/staging` e no hml vem do CSS institucional; `auth.css` aplica só nos campos (44 px, borda arredondada). `login.html` e `login.js` são os mesmos de `61d3e96` (hash do runbook §7.18), então **não é regressão desta fatia**. Fica registrado porque a tela é feia e pode confundir se alguém cair nela.

### 5) Rede, hashes e ausência de erro — **provado**

| Recurso | Status | Bytes | SHA-256 |
|---|---|---|---|
| `/dist/app-5CXHQG2B.js` | 200 | 16.033 | `53a307d14607…f0250c48` |
| `/auth-session.js` | 200 | 22.589 | `d103ed1101e8…969d51` |
| `/index.html` | 200 | 1.531 | `aa16a6b1…1ef3bc61` |
| `/login.js` | 200 | 12.216 | `15a74532…` |
| `/auth-catalog.js` | 200 | 4.686 | `aae45f29…` |

- Todos batem com o runbook §7.18 e com o briefing. `app.previous` = `6DLAOP4R`.
- **Consoles:** 0 mensagens de erro, 0 `unhandledrejection` e **0 violações de CSP** nas abas instrumentadas, durante ~25 min de uso (login, troca de empresa, Sair, F5, ajuda).
- **Requisições:** 11 (t1), 10 (t9) e 42 (t10, incluindo as três rotações de token: `POST /v1/auth/refresh` 200 em 541, 805 e 1.092 ms), **todas 2xx/204**; nenhum 5xx e nenhum 429. Os únicos 4xx foram **minhas sondas**: `GET /v1/help/index` sem `Authorization` (401) e `GET /v1/help/pages/erp-login` (404, rota errada — o caminho correto é `/v1/help/{helpId}`).
- CSP presente e restritiva (`default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441z…'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`), `cache-control: no-store` no HTML e no clássico.

### 6) Aba em background por vários minutos — **provado**

- A aba t9 ficou **em background das 16:20:05 às 16:31:42** (11 min 37 s), enquanto a aba ativa renovava a sessão. Com o TTL de 600 s do contrato, o access token emitido às 16:20:05 valia até ~**16:30:05**.
- Ao voltar às **16:31:42** (mais de 1,5 min depois da validade), a aba **continuou logada** na Matriz, na home, sem tela de login e sem pedir senha. Print **18**.
- O log da própria aba não mostra **nenhum** `POST /v1/auth/refresh` — ela adotou pelo canal a renovação feita pela aba ativa (no log da ativa, três `POST /v1/auth/refresh` 200: 541, 805 e 1.092 ms; as rotações também cobrem as duas trocas de empresa). As chamadas que ela fez depois de acordar (`companies`, `ui-preference`, `visible-modules`, 282–1.178 ms) foram todas **200** com o token adotado.
- Em seguida, o F5 nela (16:31) completou a outra metade da prova: refresh único de 246 ms e sessão mantida (ver item 4).

### 7) Ajuda segue 36 — **provado**

- Índice autenticado pelo próprio app: **`indexVersion` 36, 34 páginas**.
- A página `client-web-navegacao-modulos` servida é **versão 6** (updatedAt 2026-12-13) e **não** contém a frase do aviso; a página `caixa-sessoes-e-conciliacao` abriu no painel de ajuda em **versão 1 · 2026-12-04**. Print **16**.
- O repositório já está em **37 / guia v7**; a diferença é a publicação pendente da API, como o briefing registrou — não é falha desta rodada.

## Correlação entre módulos

- **Sessão → Home/empresa:** a empresa ativa da sessão (Matriz ↔ Filial) reflete em todas as abas, inclusive nas digitadas; o seletor mostrou apenas as duas empresas do tenant. **Provado.**
- **Sessão → Financeiro:** a aba logada abriu o módulo Financeiro (aba Caixa/sessões), com 10 linhas por página e paginação "Anterior/Próxima", sem rolagem horizontal em 1265 px de largura. **Provado** (carregamento, não regra de negócio).
- **Sessão → Ajuda:** o "?" da tela do Caixa abriu o painel com o conteúdo autenticado (`/v1/help/{id}` 200) e o índice respondeu 36. **Provado.**
- **Sair → todas as abas:** o encerramento em uma aba alcançou as demais, com aviso, em Matriz e em Filial. **Provado.**
- **Multi-tenant:** não vi dado de outro tenant; o seletor só listou empresas do próprio grupo. **Provado no que a tela expõe** (não inspecionei banco).
- **Sessão → RBAC/quatro olhos, fiscal, cemitério, floricultura:** fora do escopo desta fatia; **não testado**.

## Performance e otimizações

- **Handshake da aba digitada:** com o navegador já carregado, a aba digitada ficou pronta em **~0,8 s** depois de ativada (DCL a 15.925 ms contra início dos recursos a 15.157 ms), incluindo o pedido ao par e as chamadas `companies`, `ui-preference` e `visible-modules`.
- **F5 com token vencido:** DCL em **807 ms**, `POST /v1/auth/refresh` de **246 ms** a partir de 817 ms; a home apareceu já autenticada.
- **Aba aberta em background:** o Chrome **adia** a rede/script da aba oculta; no relógio da própria aba, o carregamento só começou **15 s** depois de criada e terminou quando a aba foi ativada. Não é defeito do app — é throttling do navegador. Vale saber para não interpretar como lentidão.
- **Latências por chamada (navegador):** `GET /v1/companies?limit=50` 391–438 ms; `GET /v1/users/me/visible-modules` 726–1.104 ms; `GET /v1/users/me/ui-preference` 421–637 ms; `POST /v1/auth/logout` ~2,0 s; `POST /v1/auth/login` 607–760 ms. Nada acima de 1,2 s no fluxo desta fatia.
- **Sugestões (não implementadas):** nenhuma nova para esta fatia. A lista do Caixa já tem paginação; o guia não precisa de mudança por desempenho. Reavaliar o `POST /v1/auth/logout` de ~2 s apenas se o usuário perceber atraso ao sair.

## O que falta para o módulo ficar pronto

| # | Item | Severidade | Impacto | Bloqueante? |
|---|---|---|---|---|
| 1 | `/login.html` legado sem o layout do login novo (CSS institucional + caixa de foco gigante no título) | baixa | Tela feia se alguém cair nela; funcional e legível. Pré-existente | não |
| 2 | Guia de navegação no ar (v6/índice 36) sem a linha "as outras abas mostram o aviso" | baixa | Usuário não descobre o motivo do aviso até o próximo build da API | não |
| 3 | Seletor de empresa trunca o nome em 1280 px ("Amparius Funerária Homol…") | baixa | Legibilidade; já registrado em rodadas anteriores | não |
| 4 | Erros de console **de boot** não instrumentados (só pós-carga) | baixa (teste) | Cobertura; o comportamento funcional está provado | não |
| 5 | Sem prova do ramo "uma aba entra e a outra espera" (as duas entraram) | baixa (teste) | Só o desfecho feliz do cenário simultâneo | não |

Reprodução dos achados (passos → esperado × obtido):

1. **`/login.html` sem layout** — abrir `https://hml.amparius.com/login.html` logado ou não → esperado: mesma aparência do login do SPA; obtido: formulário com CSS institucional, título "Entrar" em caixa de foco de ~207×212 px. Print **09**; após F5, print **10**. Tela: `/login.html`.
2. **Guia do aviso ausente** — logado, abrir o "?" de uma tela e consultar `client-web-navegacao-modulos` → esperado (repo v7): frase do aviso "Sessão encerrada em outra aba"; obtido: versão 6, sem a frase. Tela: painel de ajuda da rota atual.
3. **Seletor truncado** — em 1280 px, olhar o seletor "Trocar de empresa" → esperado: nome completo; obtido: "Amparius Funerária Homol…". Tela: home/qualquer módulo (prints 01–08).

Inferências (sem prova): o visual do `/login.html` vem de `/styles.css` do site institucional — não abri o CSS da raiz para confirmar a origem além da ausência do arquivo em `web/staging`; o `POST /v1/auth/logout` de ~2 s pode ser latência do host único de hml.

## Gaps e atualizações de documentação

- **DOC DESATUALIZADA no ambiente (pendente de publicação, não desta fatia).** `docs/userguide/client-web-navegacao-modulos.md` (v7) diz: *"as outras abas também voltam ao login e mostram o aviso 'Sessão encerrada em outra aba'"*. A API no ar serve a **v6**, sem essa linha. Ação: **nenhuma agora** — sai com o próximo build da API (índice 37), como definido no briefing e no runbook §7.18.
- **DOC OK.** `docs/contracts/auth-login-v1.md` (emenda de 13/12) descreve "uma origem, uma sessão", `BroadcastChannel`, `sessionStorage` por aba só como transporte, login/saída propagados e o `409 REFRESH_RACE` — confere com o observado. `docs/userguide/erp-login.md` v3 confere com a tela de login, incluindo o e-mail lembrado e o "?".
- **DOC OK.** O runbook §7.18 de `docs/operations/hml-caixa-publicacao.md` registra entry `5CXHQG2B` 16.033 B `53a307d1…` e `/auth-session.js` 22.589 B `d103ed11…` — os hashes servidos batem.
- **GAP de guia (baixa).** O guia v7 diz "O navegador tem uma sessão só" e "entrar, trocar de empresa ou sair em uma aba vale para todas", mas **não** afirma que **uma aba nova digitada** (endereço colado) entra sem senha. Sugestão para o próximo build: uma linha em `erp-login` ou no guia de navegação ("uma aba nova, mesmo digitando o endereço, entra na sessão do navegador"). Ação: decidir/corrigir documento (bot Documentação).

## NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS INPUT (Líder):** abrir cartão baixo para o `/login.html` legado voltar a usar o CSS do login (ou aposentá-lo), já que hoje ele renderiza com o CSS institucional? **Default:** sim, cartão baixo, sem travar S3hQIh2c.
- **NEEDS INPUT (Líder):** incluir a frase "aba nova digitada entra sem senha" no guia do próximo build da API (junto da v7/índice 37)? **Default:** sim, uma linha, no mesmo build.
- **NEEDS EVIDENCE (Frontend):** confirmar se o `/login.html` legado deve existir como fallback sem estilo; se for intencional, basta documentar.
- Sem bloqueio para esta fatia.

## Não testado ou não provado

- **Erros de console no boot** de cada aba (antes da instrumentação): não capturados. O que está provado é ausência de erro **pós-carga**, de comportamento quebrado e de 4xx/5xx do app. A ferramenta não reportou erro de página em nenhuma ação.
- **Fechar a última aba** do navegador e reabrir: a ferramenta recusa fechar a última aba; o cenário "sem par" foi provado saindo da aba única, não fechando o navegador.
- **Navegador sem `BroadcastChannel`** (Safari < 15.4 / fallback por storage): não exercitado.
- **Aba em background por horas / suspensão do sistema**, e retomada com a máquina hibernada: não provado.
- **es-419** do aviso ("Sesión cerrada en otra pestaña"): não exercitado nesta rodada (só pt-BR, como o briefing pediu).
- **Duas abas novas com um único par e uma delas falhando no meio**: não provocado.
- **Permissões de segundo usuário, fiscal, cemitério, floricultura, relatórios**: fora do escopo desta fatia.
