# Parecer QA — hml web `cc9ca0d` (PR #246: `REFRESH_INVALID` na troca encerra a sessão)

- **Ambiente:** https://hml.amparius.com, somente UI e leitura do repositório.
- **Build web:** `cc9ca0d` (PR #246, cartão **hPHaplP7**); entry
  `app-V7AMC2JW.js`; API informada `c92bf2d` (sem mudança).
- **Data:** 10/12/2026. Nenhum arquivo do repositório foi alterado; o parecer é
  o único artefato (não versionado).
- **Método:** navegador real. Para forçar os casos, o `fetch` da própria página
  foi instrumentado (token inválido, atraso de resposta, 5xx e offline
  sintéticos); cada injeção está declarada no cenário. Nenhum dado de negócio
  foi criado. A preferência do owner foi devolvida a pt-BR e a sessão B foi
  encerrada com "Sair" ao final.

## Veredito: **APROVADO COM RESSALVAS**

O cartão hPHaplP7 está **corrigido e provado**: `REFRESH_INVALID` na troca de
empresa agora encerra a sessão pelo mesmo `expire()` da renovação preventiva,
volta ao login com a faixa, limpa os tokens e **não pinta toast de erro da
troca**; a resposta tardia de A **não derruba B**. `COMPANY_NOT_ALLOWED`,
offline e 5xx continuam sem deslogar. As ressalvas são de cobertura e de
documentação — nenhuma bloqueia este PR (itens 6 e 7).

---

## 1. Build conferido

| Item | Resultado |
|---|---|
| `index.html` | entry `dist/app-V7AMC2JW.js` |
| `/auth-session.js` | 15.377 B, sha256 `19e85e38…9ddedefdc` — **igual** ao blob de `cc9ca0d` no repo e ao esperado no lote |
| `/client-api.js` | 31.461 B, sha256 `41b635d0…1397d194` (inalterado) |
| `/company-switch.js` | 5.492 B, sha256 `315531ea…9bb7f33df` (inalterado) |
| `/config.js` | `{ apiBase: "", environment: "hml" }` |

Diff do commit: 3 arquivos, +113/−3, só `web/staging/auth-session.js` e testes
(`auth-session.test.mjs`, `clientapi-expiry.test.jsx`). Sem API, migração, RLS,
Caddy ou CSP. O hash servido da `auth-session.js` mudou de `c0fcd102…` para
`19e85e38…`, coerente com a correção. O commit da API (`c92bf2d`) não é exposto
por endpoint/header; é o valor informado no lote.

## 2. Cenários

| # | Cenário | Resultado |
|---|---|---|
| 1 | Token inválido + troca (pt-BR e es-419) | **APROVADO** |
| 2 | Refresh atrasado de A + Sair + login B | **APROVADO** |
| 3 | `COMPANY_NOT_ALLOWED` | **APROVADO** |
| 4 | Offline e 5xx na troca | **APROVADO** (sintéticos) |
| 5 | Senha errada | **APROVADO** |
| 6 | Renovação e Sair normais; troca permitida | **APROVADO** |
| 7 | Página clássica de troca (2h8TaqrC) | **NÃO REPRODUZIDO** (página não alcançável) |

### 2.1 Cenário 1 — token inválido na troca (hPHaplP7) — APROVADO

Owner autenticado em pt-BR, empresa Matriz, `sessionStorage` com o refresh
token; o valor foi trocado por um token inválido e a troca para a Filial foi
disparada pela UI.

Observado:

- `POST /v1/auth/refresh` → **401 `REFRESH_INVALID`**; em seguida
  `POST /v1/auth/logout` → 204.
- URL foi para `https://hml.amparius.com/#/`; faixa **"Sessão expirada. Entre
  novamente."**; e-mail pré-preenchido.
- `sessionStorage` **vazio**; formulário de login sem painel.
- `role=alert` da troca: **nenhum** ("Sua sessão expirou…" não apareceu); nenhum
  código cru (`REFRESH_INVALID`, `REFRESH_REUSE_DETECTED`, `SESSION_CLOSED`,
  `UNAUTHENTICATED`) visível.
- CSP: 0 violações; erros JS/rejeições: 0.

Repetido com a UI em **es-419** (mesma injeção): faixa **"La sesión expiró.
Ingrese nuevamente."**, `lang=es-419`, URL `#/`, tokens limpos, nenhum toast,
nenhum código cru; depois a preferência foi devolvida a pt-BR.

### 2.2 Cenário 2 — resposta tardia de A não derruba B — APROVADO

Com A autenticado, o refresh token foi invalidado e a troca para a Filial foi
disparada com a resposta de `/v1/auth/refresh` **atrasada em 25 s**. Durante a
espera: "Sair" e login do administrador do tenant B pela UI (empresa única,
entrou direto). Quando a resposta de A chegou:

- Resposta de A: **401 `REFRESH_INVALID`** (registrada após o atraso).
- B continuou autenticado em `#/home`, empresa **"Empresa Tenant B Teste"**,
  token presente, **sem** faixa de sessão expirada, **sem** código cru e
  **sem** toast.
- Depois da resposta de A, B abriu o **Financeiro** normalmente (lista e abas
  carregadas), provando que a sessão de B segue utilizável.
- CSP 0; nenhum erro JS/rejeição.

Sem a guarda de epoch, o `expire()` da recusa de A teria encerrado B; B
permaneceu, então a guarda foi exercitada de fato. O atraso é sintético
(declarado); o token inválido é real e o 401 veio do backend.

### 2.3 Cenário 3 — `COMPANY_NOT_ALLOWED` — APROVADO

Owner em duas empresas; o `companyId` do refresh da troca foi reescrito em voo
para um UUID fora do escopo, e a recusa veio do backend real:

- **403 `COMPANY_NOT_ALLOWED`**.
- Mensagem: **"Você não tem acesso à empresa escolhida. A empresa anterior
  continua ativa."**; seletor voltou à Matriz; URL e painel intactos.
- Sessão **mantida**: token presente, autenticado, sem faixa de expiração,
  nenhum código cru.

### 2.4 Cenário 4 — offline e 5xx na troca não deslogam — APROVADO (sintéticos)

- **Offline:** a requisição de refresh da troca foi abortada com `TypeError`
  de rede. UI: **"Não foi possível trocar de empresa. Tente novamente."**;
  empresa anterior, token presente, sem faixa, sem código cru.
- **5xx:** resposta **500** sintética (`INTERNAL_ERROR`) na troca. Mesmo
  resultado: mensagem genérica, sessão e empresa intactas, sem logout.

Nenhum dos dois é tratado como expiração, como pedido.

### 2.5 Cenário 5 — senha errada — APROVADO

No login (sem faixa de expiração), senha errada: **somente "E-mail ou senha
incorretos."**, sem faixa de sessão expirada e sem código cru; `POST
/v1/auth/login` → 401 (esperado).

### 2.6 Cenário 6 — renovação, Sair e troca permitida — APROVADO

- **Troca simples:** Matriz → Filial e Filial → Matriz pela UI, com reload da
  janela; empresa ativa e token corretos nos dois sentidos, sem faixa.
- **Renovação:** `session.refreshNow()` (mesmo `doRefresh` da renovação
  preventiva) → **200**, token rotacionado, sessão e empresa mantidas, sem
  faixa. O timer agendado de 8 min não foi esperado (ver item 8).
- **Sair:** volta a `#/` com formulário de login, **sem** faixa de expiração e
  `sessionStorage` vazio.

### 2.7 Cenário 7 — página clássica de troca (2h8TaqrC) — NÃO REPRODUZIDO

A página clássica que monta o controle de troca **não está alcançável** em hml:

- `/index.html` é o SPA (`app-V7AMC2JW.js`) e **não** referencia
  `company-switch-ui.js`;
- `/login.html` (login legado) carrega `client-api.js`, `auth-catalog.js`,
  `auth-session.js`, `route-guard.js` e `login.js` — **sem** o controle de
  troca;
- `/preview/` e `/staging/` → 404; `/company-switch-ui.js` responde 200, mas
  nenhum HTML o monta (a home antiga foi aposentada no Caddy).

Portanto o débito P3 (chave crua `errors.AUTH.SESSION_CLOSED` na página
clássica) **não pôde ser observado** neste ambiente. Não é falha deste PR.

## 3. Saúde

- **CSP:** 0 violações nas cargas instrumentadas (cenários 1 e 2, incluindo o
  2.1 em es-419).
- **Console/JS:** 0 erros e 0 rejeições não tratadas nas mesmas cargas; nenhuma
  mensagem de erro crua na tela.
- **HTTP:** sem 5xx real. Falhas observadas e esperadas: 401 (refresh inválido,
  login errado), 403 (`COMPANY_NOT_ALLOWED`), 204 (logout) e 404 dos probes
  `/preview/` e `/staging/` (rotas não publicadas). O 500 do cenário 4 é
  injetado, não do servidor.
- **429:** nenhum.

## 4. Correlação entre módulos e multi-tenant

- A troca recarrega a janela e o Financeiro da empresa nova abre normalmente;
  não foi observado dado da empresa anterior após a troca.
- O login do tenant B só mostrou a empresa do tenant B; o Financeiro de B
  abriu após a resposta tardia de A, sem vazamento ou queda.
- Nenhum dado foi criado; nada a limpar.

## 5. Performance

- Troca simples entre empresas: concluída dentro dos 2,6 s de espera usados no
  teste, incluindo o reload da página, com **1** `POST /v1/auth/refresh` por
  troca — sem requisições repetidas.
- Renovação: 1 requisição, 200, rotação de token.
- O atraso de 25 s do cenário 2 é artificial, só para provar a corrida.
- Nenhum spinner longo, travamento ou 429 percebido.

## 6. O que falta para o módulo ficar pronto

1. **Sessão não é restaurada em reload (F5)** — **MÉDIO**, pré-existente e fora
   deste cartão. Com `refreshToken` válido no `sessionStorage`, recarregar
   `#/m/configuracoes` caiu no login **sem nenhuma chamada a
   `/v1/auth/refresh`** (nenhuma entrada em `performance.getEntriesByType`).
   O desenho e o `route-guard.js` preveem renovação silenciosa ao abrir; o
   bundle novo (`app.js`) só lê `session.isAuthenticated()` e não usa o guard.
   Impacto: o atendente perde a sessão ao atualizar a página. Não é bloqueante
   para hPHaplP7, mas é candidato a cartão próprio (restaurar ou documentar a
   decisão).
2. **Página clássica de troca inalcançável / ativo morto** — **BAIXO**.
   `company-switch-ui.js` continua publicado e o P3 da chave crua não pode ser
   verificado; decidir entre remover o ativo e o runbook ou republicar a página.
3. **Documentação conflitante sobre a home clássica** — **BAIXO** (item 7).

## 7. Gaps e atualizações de documentação

1. **DOC DESATUALIZADA — `docs/operations/hml-shadcn-publicacao.md`:** lista
   `/login.html`, `/login.js`, `/company-switch*.js` como "caminho de rollback
   do login legado", mas não registra que a **home antiga que montava o
   controle de troca foi aposentada**; hoje não há página que use
   `company-switch-ui.js`. Ação: Documentação/Userguide registrar a
   aposentadoria (ou o motivo de manter o JS) e ajustar o runbook.
2. **DOC DESATUALIZADA — `docs/operations/hml-app-publicacao.md`:** a tabela
   da §1 ainda diz "Home antiga: continua na raiz" e a §2 lista `/` como home
   antiga; há nota de atualização acima, mas o corpo contradiz o estado atual
   (raiz = client web). Ação: reconciliar as seções com a nota de 30/11.
3. **GAP DE COMPORTAMENTO x DESENHO — reload sem renovação silenciosa:**
   `docs/design/auth-01d-telas-login.md` §3.2 diz que o access token em memória
   "morre ao fechar/recarregar a aba" e "exige silent refresh ao abrir"; o
   cabeçalho de `web/staging/route-guard.js` descreve a renovação silenciosa no
   reload. No SPA isso não acontece (ver item 6.1). Ação: decidir (produto) se
   restaura ou se o desenho/guia muda; depois corrigir código ou documento.
4. **DOC AUSENTE (pequena):** o guia do usuário de navegação
   (`docs/userguide/client-web-navegacao-modulos.md`) descreve a troca e o
   recarregamento, mas não menciona que um F5 hoje volta ao login. Se a
   decisão for manter, o guia precisa dizer.

## 8. Não testado ou não provado

- **`REFRESH_REUSE_DETECTED`**: não reproduzido; exigiria dois refreshes
  paralelos com o mesmo token. O código usa o mesmo ramo de
  `REFRESH_INVALID`, mas o comportamento específico não foi observado.
- **`TENANT_MISMATCH`**: pós-condição de cliente; não reproduzido em hml (não
  faz parte do novo `catch`, que só trata `REFRESH_INVALID`/`REUSE`).
- **Timer preventivo de 8 min:** não esperado; usei `refreshNow()` (mesmo
  `doRefresh`) para provar a renovação.
- **Página clássica de troca (2h8TaqrC):** inalcançável (item 2.7); o débito
  P3 não foi verificado.
- **API `c92bf2d`:** não há endpoint/header que exponha o commit; valor do lote.
- **Console:** capturado nas páginas com listener (1 e 2, incluindo o 2.1); nos cenários 3
  e 4 não havia listener, então "sem erro JS" ali é ausência de report da
  página, não prova.

## 9. NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS INPUT (Líder):** a página clássica de troca (2h8TaqrC) foi
  aposentada? `Default:` considerar **não aplicável** neste build e registrar
  a remoção/limpeza do `company-switch-ui.js` no runbook.
- **NEEDS INPUT (Líder):** o reload deve restaurar a sessão (silent refresh) ou
  a volta ao login é intencional? `Default:` tratar como **gap de UX/doc**
  (item 6.1), sem bloquear o merge deste PR.
- **NEEDS EVIDENCE (Líder/Engenharia):** se `REFRESH_REUSE_DETECTED` precisa de
  prova em hml, indicar como provocar dois refreshes concorrentes com o mesmo
  token; hoje só há cobertura unitária.

**Conclusão:** hPHaplP7 aprovado em hml com as ressalvas acima; nada foi
mesclado, publicado ou alterado no repositório.
