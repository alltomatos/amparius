# Parecer QA — PR #219 (ADR 0052: `company-switch.js` e o `reset()` do logout)

- **PR:** https://github.com/alltomatos/amparius/pull/219 — branch
  `docs/adr-0052-company-switch-redacao`, commit **`d58b1da`**, base
  `origin/main` **`f2b28f0`** (branch em dia com a main, sem conflito).
  Cartão `WAQVMAwz` (Fila #167). **Só documentação** — 1 arquivo, sem código,
  sem deploy, VPS intocada.
- **Escopo do diff:** `docs/adr/0052-shadcn-tailwind-preact-compat.md`,
  **1 linha alterada** (linha 75). `git diff --name-only` = 1 arquivo;
  `git diff --numstat` = `1 1`; `git diff --check` limpo. Não houve reescrita
  do arquivo (o aviso LF→CRLF não se materializou: um arquivo reescrito
  apareceria com centenas de linhas no numstat).

## Veredito: APROVADO COM RESSALVAS

A redação nova é **fiel** ao commit `1b426dc` e **não muda a decisão** do ADR
(que continua sendo limpar o cache de queries pelo par `cancelQueries()` +
`clear()` no `app.js`). O diff é cirúrgico e o gate de ajuda passa. Duas
ressalvas não bloqueantes: (a) a própria linha editada ainda aponta o par em
`app.js:86-91/92-98`, mas os handlers vivem em `AuthenticatedApp.jsx:106-123`
(§3); (b) um doc histórico de publicação (`hml-user-detail-3525462…:77`) ainda
afirma o comportamento antigo do cache do seletor (§3). Ambas cabem no mesmo PR
e não impedem o merge. **Merge liberado.**

## 1. Fidelidade ao `1b426dc` (conferida no código do commit)

O texto novo diz, em resumo: o arquivo ganhou, de forma aditiva, `reset()` com
contador de geração, que esvazia a lista de empresas do seletor (cache em
memória, fora do TanStack) e descarta resposta de `loadCompanies` iniciada
antes do reset; `AuthenticatedApp.jsx` chama `switcher.reset()` em
`handleLogout`, para que logout A → login B na mesma aba, sem reload, não herde
empresas de A; a decisão do ADR não muda.

Conferi item a item contra `git show 1b426dc -- web/staging/company-switch.js`:

| Afirmação do ADR | Código em `1b426dc` |
|---|---|
| `reset()` com contador de geração | `let generation = 0`; `reset() { generation += 1; companies = []; }` |
| esvazia a lista de empresas | `companies = []` dentro de `reset()` |
| descarta `loadCompanies` em voo | `const current = generation; … if (current !== generation) return companies.slice();` |
| cache em memória, fora do TanStack | `let companies = []` no módulo; nenhum uso de `QueryClient`/storage |
| aditivo | `return { loadCompanies, listCompanies, switchTo, reset }` — só acrescenta `reset` (e `loadCompanies` passou a devolver cópia, sem quebra) |
| `AuthenticatedApp` chama no logout | `switcher?.reset?.()` no início de `handleLogout` (commit `1b426dc`, +4 linhas) |
| motivo (logout A → login B sem reload) | teste `tests/switcher-session.test.jsx` e reteste em hml (QugfqMz2) confirmam |

O ADR continua dizendo que a decisão de limpeza do cache de queries não muda e
que o `QueryClient` segue limpo só pelo par do `app.js` — correto: o `reset()`
trata de outro cache (lista do seletor), não do TanStack. A frase original
"`company-switch.js` não muda" foi **qualificada**, não apagada, e o parágrafo
seguinte documenta a mudança com commit e cartão. Isso preserva o registro
histórico e evita a leitura errada de que o arquivo é imutável.

## 2. Escopo do diff (linha 75 apenas, sem CRLF)

- `git diff --name-only origin/main...HEAD` → só
  `docs/adr/0052-shadcn-tailwind-preact-compat.md`.
- `git diff --numstat` → `1 1` (1 inserção, 1 remoção). Um checkout
  CRLF↔LF teria reescrito o arquivo inteiro e o numstat seria da ordem de
  centenas; não foi o caso.
- `git diff --check` → limpo (sem whitespace).
- `git log --oneline origin/main..HEAD` → **1 commit** (`d58b1da`), mensagem
  `docs(adr): 0052 registra reset() em company-switch.js (1b426dc)`.

## 3. Grep completo por `company-switch` em `docs/` (o que a Documentação não viu)

Rodei `git grep -i company-switch -- docs/` e li as ocorrências. Resultado:

- **Nenhum documento normativo** (ADR, operations, userguide, contracts) além
  da linha 75 afirma que `company-switch.js` "não muda" ou que o cache do
  seletor sobrevive ao logout. A linha 78 fala do fluxo de troca e cita o
  arquivo apenas como quem faz o refresh — compatível.
- **Uma ocorrência histórica contradiz o comportamento atual:**
  `docs/operations/hml-user-detail-3525462-c92bf2d.md:77-78` — "O cache de
  empresas em `__cwCtx.switcher` sobrevive a logout→login sem recarregar a
  página; é dívida pré-existente, exposta por esta fatia." É o registro da
  publicação do web `3525462` (anterior ao `1b426dc`), então está correto
  **para aquela data**; mas quem procurar "switcher" hoje encontra a frase e
  pode achar que o defeito existe. **Ressalva:** acrescentar uma linha
  "(corrigido em `1b426dc`; ver `hml-web-switcher-cache-logout-1b426dc.md`)"
  nesse doc, ou marcar o trecho como histórico. Não bloqueia o PR.
- **Histórico esperado, sem ação:** os docs de publicação antigos
  (`hml-ativacao-95579c0`, `hml-rbac-fatia3`) listam o SHA-256 antigo do
  `company-switch.js` (`1b5d575…`, 4.591 B); o arquivo mudou em `1b426dc`
  (+14/−2), então esses hashes são fotos da época — coerente com o formato de
  "registro de publicação".
- **Meu parecer anterior** (`docs/qa/web-switcher-cache-logout-1b426dc-parecer.md`,
  §"Observação de documentação") cita o texto antigo do ADR e recomenda o
  ajuste que este PR faz. É registro histórico de QA; não precisa mudar — e o
  próprio parecer já dizia que era ajuste de redação, não bloqueio.

Observações **pré-existentes** do mesmo ADR (não introduzidas por este PR, para
o bot de Documentação avaliar em limpeza separada):

- **Referência de arquivo desatualizada na própria linha 75:** ela diz "Em
  `app.js`: … `handleCompanyChanged` (app.js:86-91) … `handleLogout`
  (app.js:92-98)", mas os handlers hoje vivem em
  `AuthenticatedApp.jsx:106-123` (e o par de limpeza em
  `tenant/switch-company.js:19-22/69-72`); `app.js` não tem mais
  `handleCompanyChanged`/`handleLogout`. Como o PR já edita essa linha e cita
  `AuthenticatedApp.jsx` para o `reset()`, vale corrigir a referência no mesmo
  commit (trocar `app.js` por `AuthenticatedApp.jsx`/`tenant/switch-company.js`
  ou remover os números de linha, que envelhecem).
- A linha 111 ainda declara "o ADR continua **proposta**; nada é commitado
  enquanto o rebuild não fechar", mas o rebuild está em produção (hml) desde
  as fatias anteriores.
- A linha 78 ainda diz "Hoje o app **recarrega a página** no sucesso
  (`company-switch-ui.js`); o rebuild **remove o reload**" — o app novo não
  recarrega; é texto do desenho original.
- O ADR não tem índice próprio; a atualização foi inline com data/commit/cartão
  (mesmo padrão das "Correções factuais (revisão 2)" no arquivo). Aceitável,
  embora uma seção "Revisão 4" fosse mais fácil de achar.

## 4. Gates de documentação

- `node scripts/help/build.mjs --check` → **HELP_OK: 31 páginas, índice 3936
  bytes gzip, desktop validado pelo manifesto**. (O gate valida o userguide;
  o ADR não entra nele.)
- Não existe lint de Markdown nem `package.json` na raiz do repositório
  (verifiquei `scripts/` e a raiz); o único gate de docs é o `help:check`
  acima, e ele passou.
- `git diff --check` limpo; sem arquivos fora de `docs/`.

## 5. Lacunas e demandas

| # | Item | Critério de aceite | Prioridade |
|---|---|---|---|
| 1 | Referência `app.js:86-91/92-98` desatualizada na linha editada | citar `AuthenticatedApp.jsx`/`tenant/switch-company.js` (ou remover números de linha) | P2 (mesma linha do PR) |
| 2 | Cross-reference no doc histórico do `3525462` (`:77-78`) | frase indica que o comportamento foi corrigido em `1b426dc` | P3 (não bloqueia) |
| 3 | ADR 0052 ainda "proposta" e com texto do rebuild no futuro | atualizar status/nota ou registrar que o rebuild foi entregue | P3 (limpeza separada) |
| 4 | Sem índice de ADRs | avaliar `docs/adr/README.md` com status por ADR | P3 |

Nenhuma dessas lacunas é de conteúdo deste PR; a #1 é a única diretamente
relacionada ao tema e pode entrar no mesmo PR se o Líder preferir.

## 6. Não provado

Nada de runtime: é PR de documentação, sem código. A fidelidade foi conferida
contra o commit `1b426dc` e o comportamento em hml já havia sido retestado
(`docs/qa/hml-reteste-switcher-cache-logout-2026-12-08.md`, QugfqMz2). Não
executei o GitHub Actions (a CI não é gate deste repositório; decisão do
Ronaldo, 06/12/2026).

## 7. Conclusão

**APROVADO COM RESSALVAS — merge liberado.** A redação descreve o `1b426dc`
com precisão, o diff é de uma linha sem reescrita de arquivo, e a decisão do
ADR 0052 permanece intacta. As ressalvas são de redação e cabem no mesmo PR ou
depois: a referência `app.js:86-91/92-98` na linha editada (hoje os handlers
estão em `AuthenticatedApp.jsx`) e a referência histórica em
`hml-user-detail-3525462-c92bf2d.md:77`. Não mesclei (decisão do Líder).
