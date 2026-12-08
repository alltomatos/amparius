# Parecer QA — campo "Confirmar nova senha" na redefinição pelo administrador

- **Repo:** `D:\dev\amparius`. Branch `origin/feat/web-reset-password-confirm`,
  commit `b49c1764a2ae44c5e950cab6d574a52522ca560a`, sobre `main` (`054062c`).
  Testado com checkout temporário do próprio commit (restaurado ao final;
  nenhuma alteração permanece no checkout principal). Sem merge, sem deploy,
  sem commit meu.
- **Escopo:** `web/staging/app/src/modules/configuracoes/AccessAdmin.jsx`,
  `access-lifecycle.pt-BR.json`, `access-lifecycle.es-419.json`,
  `tests/access-admin.test.jsx` (+113/-7, só esses 4 arquivos — confirmado por
  `git diff --stat`).

## Veredito: APROVADO

## 1. Bloqueio de senhas diferentes

`validate` em `ResetPassword` (`AccessAdmin.jsx:515-521`) roda **antes** do
`payload()` ser montado e antes de qualquer `fetch`: primeiro checa
`passwordPolicyViolated(password)` (D-PWD1), só depois compara
`password !== password_confirmation`. Em caso de violação,
`WriteForm.submit` (`AccessAdmin.jsx:86-90`) retorna imediatamente —
`form.elements.namedItem(invalid.field)?.focus()` leva o foco ao campo certo
(`password` para D-PWD1, `password_confirmation` para divergência) sem
chamar `body = payload(data)` nem iniciar a requisição. Mensagem usa a chave
localizada (`access.error.PASSWORD_MISMATCH` / `PASSWORD_POLICY`), igual ao
padrão já usado para erros vindos da API.

## 2. D-PWD1 no cliente

`passwordPolicyViolated` (linha 512-514) replica a regra do servidor: mínimo
6 caracteres, `\p{L}` (letra, Unicode) e `\d` (dígito) — mesma mensagem
oficial (`access.error.PASSWORD_POLICY`) usada em `Activation.jsx` e no
contrato. Reaproveita a chave já existente nos dois arquivos de locale, não
duplica string nova.

## 3. Contrato intacto

`payload={data => ({ password: data.get("password"), version: user.version })}`
— **não lê nem envia `password_confirmation`** para a API; o corpo
continua exatamente `{password, version}`, igual antes desta mudança. A
chave de idempotência (`Idempotency-Key`) e a lógica de fingerprint/retry em
`WriteForm.submit` não foram tocadas pelo diff — só o `onInput` novo do
`<form>`, que limpa o estado de validação ao digitar de novo, sem interferir
no fluxo de envio. Confirmado pelo teste "envia uma única vez no duplo
clique": 1 único POST mesmo com 2 cliques, `Salvando…` visível entre eles.

## 4. Confirmação não vaza

- Nunca entra no corpo HTTP (seção 3).
- Campo tem `autocomplete="new-password"`, igual ao campo de senha — Padrão
  do navegador para não sugerir reuso.
- `WriteForm` não persiste estado em `localStorage`/`sessionStorage`; o
  teste "limpa as senhas" confirma que, após salvar, tanto `Nova senha`
  quanto `Confirmar nova senha` voltam a `""` — não ficam retidos em memória
  do componente após o sucesso.
- Nenhum `console.log`/log de depuração introduzido no diff (confirmado por
  leitura completa do diff).

## 5. Testes e build reexecutados localmente (evidência própria)

Fiz checkout temporário do commit `b49c176` no próprio checkout principal
(que já tinha `node_modules` instalado — o worktree novo não tinha e exigiria
`npm ci`), reexecutei tudo, e devolvi o repositório ao `main` ao final
(`git stash` do parecer anterior ainda não commitado, `git stash pop` depois).

```
npx vitest run tests/access-admin.test.jsx
 -> Test Files 1 passed (1) / Tests 31 passed (31)

npx vitest run (suíte completa)
 -> Test Files 18 passed (18) / Tests 198 passed (198)

node --test (web/staging/app)
 -> tests 51, pass 51, fail 0

node --test (web/staging)
 -> tests 159, pass 153, fail 6

npm run build (web/staging/app)
 -> Gate de bundle: OK
    app 29.4/30.0 | home-app 39.7/40.0 | ativacao 31.5/33.0 | ajuda 3.8/6.0 |
    financeiro 87.0/90.0 | CSS 8.9/11.0

npm run help:check
 -> HELP_OK: 31 páginas, índice 3915 bytes gzip, desktop validado pelo manifesto.
```

## 6. Contagem 111 vs 159 — resolvida

**159 é a contagem correta**, não 111. Reexecutei `node --test` em
`web/staging` e obtive os mesmos 159 testes / 153 PASS / 6 FAIL que já tinha
observado na revisão anterior (`docs/qa/rbac03b-fatia3-web-5069e91-parecer.md`,
commit `5069e91`, antes desta branch). As 6 falhas são **idênticas** nas duas
revisões, por nome:

```
@/tenant/query resolve para src/tenant/query.js
esbuild compila um import @/ usando o plugin do build
components.json, jsconfig.json e o plugin concordam no alias de utils
app\tests\css-classes.test.mjs
app\tests\entry-frozen.test.mjs
todo componente copiado em src/components/ui encaminha ref
```

Isso confirma que são ambientais/pré-existentes (alias `@/`, duplicação de
módulo entre Vitest e `node --test` no Windows) — não têm relação com esta
entrega nem com a fatia 3. **A origem do "111" relatado pelo Frontend em
ambas as revisões permanece sem explicação** — não é uma contagem que eu
consiga reproduzir com o comando documentado (`node --test` na raiz de
`web/staging`), nem em `5069e91` nem em `b49c176`. Como a diferença é a
mesma magnitude e direção nas duas revisões (159 real vs 111 relatado), é
mais provável que seja um comando diferente do que eu executo (ex.: um
subconjunto de arquivos, um filtro, ou contagem de arquivos em vez de
testes) do que uma regressão — mas fica como lacuna de instrução/ferramenta,
não de código.

## Evidência não verificada por mim

- Renderização em navegador real e em hml (fica para o Testador, conforme o
  próprio relato do Frontend já assume).
- A origem exata do comando que produz "111" no fluxo do Frontend (seção 6).
