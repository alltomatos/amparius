# Parecer QA — hml web `2924d53` (PR #249: restauração de sessão no F5)

- **Ambiente:** https://hml.amparius.com, somente UI e leitura do repositório.
- **Build web:** `2924d53` (PR #249, cartão **Qr8O3EIX**); entry servido
  **`app-K7QVIXGU.js`**; API informada `c92bf2d` (sem mudança).
- **Data:** 10/12/2026. Nada foi alterado no repositório; este parecer é o
  único artefato (não versionado).
- **Método:** navegador real. Onde houve arranjo de cliente (token inválido no
  `sessionStorage`, resposta retida, token copiado para outra aba), está
  declarado no cenário. Nenhum dado de negócio foi criado; a preferência do
  owner foi devolvida a pt-BR.

## Veredito: **APROVADO COM RESSALVAS**

O F5 com `refreshToken` válido **restaura a sessão**: volta ao módulo, faz
**1** `POST /v1/auth/refresh` com rotação do par, sem faixa e sem cair no login.
Token inválido no F5 cai no login com a faixa, remove o token e vai para `#/`;
a rota de ativação não dispara refresh; Sair + F5 imediato não entra em laço; e
a corrida de F5 durante refresh/duas abas reproduz o `REFRESH_REUSE_DETECTED`
como **ressalva conhecida**, não como reprovação. As ressalvas são: idioma da
faixa no boot (usa o navegador, não a preferência salva), prova de "sem piscar o
login" limitada pela ausência de throttle, e o cenário offline não reproduzido
nesta ferramenta.

---

## 1. Build conferido

| Item | Resultado |
|---|---|
| `index.html` | entry `dist/app-K7QVIXGU.js` |
| `/auth-session.js` | 15.377 B, sha256 `19e85e38…9ddedefdc` (inalterado) |
| `/client-api.js` | `41b635d0…1397d194` |
| `/company-switch.js` | `315531ea…9bb7f33df` |
| CSP de `/index.html` | `default-src 'none'; script-src 'self'; …; frame-ancestors 'none'`; **0 scripts inline** |

Diff do commit: 4 arquivos, +353/−3, só `web/staging/app/src` (`app.js`,
`session-restore.js` novo) e testes. `auth-session.js` não muda. Sem API,
migração, Caddy ou CSP.

## 2. Cenários

| # | Cenário | Resultado |
|---|---|---|
| 1 | F5 válido em `#/m/configuracoes` | **APROVADO** (com limite de prova do “sem piscar”) |
| 2 | `refreshToken` inválido + F5 (pt e es) | **APROVADO** (achado de idioma no es) |
| 3 | Offline + F5 | **NÃO REPRODUZIDO** |
| 4 | `#/ativar-conta` com token | **APROVADO** |
| 5 | Sair + F5 imediato | **APROVADO** |
| 6 | F5 durante refresh / duas abas | **RESSALVA CONHECIDA reproduzida** |
| 7 | Idioma da faixa no boot | **OBSERVADO** (faixa em pt com preferência es) |
| 8 | Regressão: troca, senha errada e Sair | **APROVADO** |

### 2.1 Cenário 1 — F5 válido — APROVADO

Owner em pt-BR, `#/m/configuracoes`, token T0 guardado só para comparar.
Após o F5:

- **1** `POST /v1/auth/refresh`, **200**, ~284 ms; **par rotacionado**
  (T1 ≠ T0).
- Continuou autenticado na **mesma rota** (`#/m/configuracoes`), empresa
  Matriz; **sem** faixa de sessão expirada.
- Amostragem de 25 ms por 2 s: nenhum estado de login (`input[type=email]`),
  nenhuma faixa; o primeiro instante observável já era o shell autenticado.
- **Limite:** não há controle de throttle nesta ferramenta e o reload só
  retorna depois do `load`; a janela de restauração (skeleton “Carregando”)
  terminou antes da primeira amostra. Não foi possível provar de forma contínua
  que o login **nunca** apareceu antes do load; o que se observa é o resultado
  correto + 1 refresh, e o código mantém o estado `restoring`.

No início da sessão, um F5 do tenant B também restaurou com 1 refresh 200 —
mesmo comportamento.

### 2.2 Cenário 2 — token inválido + F5 — APROVADO (pt) / achado no es

**pt-BR:** token substituído por valor inválido e F5 em
`#/m/configuracoes`:

- 1 refresh → **401**; URL `#/`; faixa **“Sessão expirada. Entre novamente.”**;
  e-mail preenchido; `refreshToken` **removido**; **sem** código cru.
- Login depois voltou a **`#/m/configuracoes`** (destino guardado).

**es-419:** com a preferência em es-419 e navegador em pt-BR, o F5 com token
inválido mostrou a faixa e a página em **pt-BR** (`lang=pt-BR`), não em
espanhol — ver cenário 7. Fora o idioma, o comportamento foi o mesmo: 401,
token removido, `#/`, sem código cru; o login depois voltou a
`#/m/configuracoes`.

### 2.3 Cenário 3 — offline + F5 — NÃO REPRODUZIDO

Não há controle de rede/offline nem throttle nesta ferramenta. Tentei:

1. injeção de falha no `fetch` antes do F5 — **não sobrevive ao reload** (o
   documento novo recria o `window.fetch`), então não é teste válido;
2. abrir a aplicação em uma janela auxiliar e abortar o carregamento com
   `window.stop()` — **não aborta o `fetch`** do refresh (o popup restaurou
   com 200);
3. substituir `clientAPI.refresh` na janela auxiliar — a janela restaurou com
   200, indicando que a substituição não pegou antes da chamada.

Não alterei DNS/hosts, servidor ou proxy. Portanto o caminho **“offline → login
sem faixa, token preservado → reconectar e F5 → entra”** **não foi provado em
hml**; só existe cobertura unitária. Fica como não testado (item 7).

### 2.4 Cenário 4 — `#/ativar-conta` com token — APROVADO

Com `refreshToken` válido no `sessionStorage`, naveguei para
`#/ativar-conta` e recarreguei:

- **0** `POST /v1/auth/refresh` e **0** chamadas `/v1/*` no documento novo;
- tela de ativação (“Link incompleto — peça um novo convite…”), sem shell e sem
  login;
- token preservado (64 caracteres).

### 2.5 Cenário 5 — Sair + F5 imediato — APROVADO

Clique em “Sair” e reload 60 ms depois:

- `refreshToken` **nulo**; URL `#/`; formulário de login **sem** faixa;
- **0** `POST /v1/auth/refresh` e **0** `/v1/*` no documento novo — nenhum laço
  de refresh.

### 2.6 Cenário 6 — F5 durante refresh / duas abas — RESSALVA CONHECIDA

**F5 durante refresh (resposta retida):** um `refreshNow()` real respondeu
**200** e rotacionou o token no servidor, mas a resposta ficou retida 20 s no
cliente (o atraso é sintético; a rotação é real). Fiz F5 com o token antigo
ainda no `sessionStorage`:

- o boot enviou o token antigo e recebeu **401**; sessão encerrada com faixa,
  `#/` e token removido; sem código cru.

**Duas abas com o mesmo token:** a aba B restaurou (200, token novo T1) e a aba
A, ainda com o token antigo, foi recarregada:

- A: **401**, faixa, token removido, `#/`;
- B ainda mostrava o app com T1, mas o reuso de A **revogou a família**; ao
  recarregar B, **401** e faixa — as duas sessões caíram.

O código `REFRESH_REUSE_DETECTED` **não é exibido na UI** (como esperado); o
resultado é o 401 + revogação da família. Registro como **ressalva conhecida**
do desenho de família de tokens, não como reprovação deste PR. O throttle não
estava disponível; usei retenção de resposta e recargas sequenciais, não
simultâneas.

### 2.7 Cenário 7 — idioma da faixa no boot — OBSERVADO

Preferência salva **es-419**, navegador **pt-BR**; token inválido e F5:

- faixa e página em **pt-BR** (`lang=pt-BR`), não em espanhol.

O boot não tem a preferência da sessão (a preferência é carregada após
autenticar) e usa `navigator.language`. É uma inconsistência de idioma para
quem usa es-419: no F5 com sessão expirada, a faixa sai no idioma do navegador.
Registro como **ressalva baixa**.

### 2.8 Cenário 8 — regressões — APROVADO

- **Troca de empresa:** Matriz → Filial e Filial → Matriz pela UI; empresa e
  token corretos, sem faixa.
- **Senha errada:** somente “E-mail ou senha incorretos.”, sem faixa e sem
  código cru.
- **Sair:** volta a `#/` sem faixa e com storage limpo.

## 3. Saúde

- **HTTP:** nenhum 5xx. Refresh 200 (restauração/troca) e 401 (token inválido/
  reuso); sem 429.
- **CSP:** header inalterado e **0 scripts inline**; não houve listener
  contínuo de `securitypolicyviolation`, então violações de runtime no boot não
  foram medidas.
- **Console/JS:** nenhum erro JS reportado pelas páginas nas cargas feitas;
  não houve listener permanente no boot.

## 4. Correlação e multi-tenant

- A restauração preserva empresa e rota; o tenant B também restaurou no F5.
- Na corrida de duas abas, a revogação da família derrubou as duas sessões do
  mesmo usuário; não houve vazamento entre tenants.
- Nenhum dado de negócio foi criado; nada a limpar.

## 5. Performance

- Restauração: **1** refresh, ~133–284 ms observados, com rotação; sem
  requisições repetidas.
- Troca simples: 1 refresh por troca; sem lentidão perceptível, spinner longo
  ou 429.

## 6. O que falta para o módulo ficar pronto

1. **Idioma da faixa no boot** — **BAIXO**. Com preferência es-419 e navegador
   pt-BR, o F5 expirado mostra a faixa em pt. Se o produto quiser manter o
   idioma da sessão, é preciso persistir/recuperar o último idioma sem
   autenticar; hoje o boot usa `navigator.language`.
2. **Offline no F5 sem prova em hml** — **BAIXO/MÉDIO** para confiança. O
   código prevê “offline” sem limpar o token, mas não há como provocar rede
   offline/throttle nesta ferramenta. Sugiro um teste com controle de rede ou
   aceitar a cobertura unitária.
3. **Duas abas com o mesmo token** — **BAIXO**, ressalva conhecida: o reuso
   revoga a família e derruba as duas abas. Decidir se é aceitável (poderia ser
   mitigado com coordenação entre abas; é decisão de produto).

## 7. Gaps e atualizações de documentação

1. **DOC OK — restauração:** o desenho (`auth-01d` §3.2/§3.3) já previa
   renovação silenciosa ao abrir; agora o SPA cumpre. Nada a corrigir.
2. **DOC AUSENTE (pequena):** o comportamento de idioma da faixa no **boot**
   (usa navegador, não a preferência) não está descrito; se for mantido, o guia
   do usuário/design deve dizer. Ação: Documentação/Userguide avaliar.
3. **DOC AUSENTE (operacional):** o runbook/teste de hml não tem suporte a
   offline/throttle para provar o caminho “offline”; registrar a limitação ou
   prover ferramenta.
4. **Herdado:** a página clássica de troca continua inalcançável e o P3 da
   chave crua segue sem observação em hml (já apontado no parecer do #246).

## 8. Não testado ou não provado

- **Offline real + F5 e reconexão:** não reproduzido (sem controle de rede;
  as tentativas de injetar falha não sobreviveram ao boot ou não abortaram o
  `fetch`).
- **“Sem piscar o login” de forma contínua:** a janela de restauração terminou
  antes da primeira amostra; não houve login nas amostras, mas não é prova
  contínua desde o primeiro paint.
- **Throttle e abas estritamente simultâneas:** não disponíveis; usei retenção
  de resposta e recargas sequenciais.
- **CSP durante o boot:** header conferido e sem inline; violações de boot não
  foram medidas continuamente.
- **Console permanente:** não há listener contínuo; “sem erro JS” é ausência de
  report das páginas observadas.

## 9. NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS EVIDENCE (Líder/Engenharia):** para provar o cenário 3 em hml, é
  preciso um controle de rede/offline (ou ambiente com proxy) na ferramenta de
  teste; `Default:` aceitar a cobertura unitária e registrar “offline não
  provado em hml”.
- **NEEDS INPUT (Líder):** manter a faixa no idioma do navegador no boot ou
  persistir o último idioma? `Default:` registrar como ressalva baixa e decidir
  fora deste PR.
- **NEEDS INPUT (Líder):** a queda das duas abas por revogação de família é
  aceitável? `Default:` sim, ressalva conhecida; não bloqueia.

**Conclusão:** Qr8O3EIX aprovado em hml com as ressalvas acima; o F5 válido
restaura, o inválido expira corretamente, ativação não restaura, Sair não entra
em laço e a corrida de abas reproduz o reuso conhecido. Nada foi mesclado,
publicado ou alterado no repositório.
