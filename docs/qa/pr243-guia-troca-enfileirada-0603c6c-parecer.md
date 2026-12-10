# Parecer QA — PR #243 (guia da troca de empresa em sequência)

- **Repo:** `D:\dev\amparius` (worktree `D:\dev\amparius-web-0603c6c`). Branch
  `docs/userguide/troca-empresa-fila`, commit
  **`0603c6c983985507e81449cfb71b856fff3ea7d2`**, base `a6cb21c`. Cartão
  **XG7aqemZ**. Data: 09/12/2026. **Não mesclei, não commitei, não alterei o
  repo principal.**
- **Escopo (`git diff --stat a6cb21c..0603c6c`):** 2 arquivos, **+23/−2** —
  `docs/userguide/client-web-navegacao-modulos.md` (v3 → v4) e
  `docs/userguide/index-version.txt` (16 → 17). Só documentação.

## Veredito: **APROVADO COM RESSALVAS — merge liberado**

As cinco afirmações novas conferem com o reteste em hml, com o parecer do #229
e com o código. A única ressalva relevante (P2) é a lacuna que a própria
Documentação apontou: o guia diz que "qual empresa vale" no caso da troca em
andamento **não está provado**, mas o código e o teste permanente provam a
regra; só a **reprodução na UI** das duas requisições em voo não foi observada.
O guia não afirma nada falso (manda conferir no seletor); pode completar.

---

## 1. `help:check` (colado)

```
$ cd web/staging/app && npm run help:check
HELP_OK: 31 páginas, índice 3925 bytes gzip, desktop validado pelo manifesto.
```

O índice caiu de 3935 para 3925 bytes gzip (o texto novo comprime assim); 31
páginas (nenhuma nova). O `version: 4` e o `index-version.txt` 17 estão
consistentes; `git diff --check` limpo.

## 2. Conferência afirmação por afirmação

### (1) Troca anterior concluída — **confere**
"cada troca é aplicada em ordem e o seletor termina na última empresa escolhida
(observado em hml: duas trocas seguidas, dois pedidos de renovação concluídos,
sem erro)".
- **Fonte:** hml reteste §1 cenário 3 ("duas trocas seguidas… refresh 200 nas
  duas, seletor terminou em Amparius Funerária Homologação (a última pedida),
  sem alertas") e §2; parecer #229 ("fila normal… 2 refreshes, o segundo com o
  token rotacionado, termina na empresa pedida").
- **Código:** `auth-session.doRefresh` enfileira o segundo alvo e aplica o
  último; teste 25 (`auth-session.test.mjs`) assere 2 refreshes, o segundo com
  `ra2` e `companyId "c2"`. ✅

### (2) Troca anterior em andamento — **confere a observação; a resposta falta ao guia**
"a segunda escolha pode não gerar um segundo pedido (observado em hml: só um
pedido de renovação partiu e a sessão ficou íntegra). Qual empresa vale nesse
caso não está provado…".
- **Fonte:** hml reteste §2.1 ("duas seleções (Filial→matriz) com 6 s de
  latência: só **1** refresh partiu; a segunda seleção foi coalescida/ignorada")
  e §7.
- **Código (o porquê):** no app, `TenantSwitcher` chama `onBeforeSwitch` →
  `status: "loading"` **antes** de `switchTo`, e o `<select>` fica
  `disabled={state.status === "loading"}`; a segunda seleção não dispara
  `onChange`. `onSwitched(id)` grava `active: id`.
- **Resposta à lacuna:** ver seção 3. O guia deveria dizer a regra; "não está
  provado" é **amplo demais** (P2).

### (3) Sair/entrar com outro usuário no meio — **confere**
"a troca pendente da sessão anterior não age na sessão seguinte… a empresa e a
sessão do novo usuário ficam como estavam e a tela não mostra código técnico".
- **Fonte:** parecer #229 (§2: base dava `user b/company c2`; no `4d52ffa`,
  `SESSION_CLOSED`, B intacto; §3: `switchCompanyTenant` não chama `onRejected`
  para `SESSION_CLOSED` e o `TenantSwitcher` não pinta o código); hml reteste §1
  cenários 1 e 2 ("B manteve a empresa e a sessão, sem códigos crus").
- **Código:** `doRefresh` guarda `epoch` e lança `SESSION_CLOSED` após a espera;
  `company-switch.js` devolve `{ok:false}` sem `onBlocked`; no app,
  `switchErrorMessage` devolve `""` para `SESSION_CLOSED`. ✅
- **P3 (escopo):** o clássico `company-switch-ui.js` (página legada, não a do
  guia) **não** silencia: `switchTo` devolve `SESSION_CLOSED` sem `onBlocked`, e
  o `handleSwitch` faz `showAlert(catalog.errorMessage("SESSION_CLOSED"))`, que
  resolve para a chave `errors.AUTH.SESSION_CLOSED` (texto técnico). O guia é o
  app (`app: erp-web`, `screen_id: erp.home`), onde a afirmação vale.

### (4) "Sessão expirada" e senha errada — **confere**
"a tela volta ao login com 'Sessão expirada. Entre novamente.', e-mail
preenchido e sessão local limpa. Senha errada… só 'E-mail ou senha
incorretos.' e não conta como expiração."
- **Fonte:** hml reteste §1 cenário 4 ("expiração por 401 em Acessos e
  Aprovações → login com 'Sessão expirada. Entre novamente.', e-mail preenchido,
  token limpo; senha errada em login limpo só 'E-mail ou senha incorretos.'").
- **Código:** `expire` → `logout` (epoch/storage antes da rede) → notifica; o
  login usa o fluxo `authRequest`, fora do hook de 401 de módulo (testes do
  #241: login 401 não chama `onSessionExpired`). ✅

### (5) Variante de duas trocas em voo — **confere como não provada**
"não provado — a variante com duas trocas realmente em andamento ao mesmo
tempo. Em hml a segunda escolha foi coalescida (um só pedido), então essa
corrida não foi reproduzida na interface."
- **Fonte:** hml reteste §2.1 e §7 ("a corrida com duas requisições em voo não
  foi reproduzida"). ✅

## 3. A lacuna: qual empresa fica ativa no caso (2)?

Resposta pela leitura do código, com o teste permanente:

| Situação | Empresa ativa | Prova |
|---|---|---|
| **Segunda escolha coalescida** (a barra esmaecida / seleção ignorada; o caso observado em hml, 1 pedido) | a **primeira** (a que gerou o pedido) | `TenantSwitcher`: `onBeforeSwitch` põe `loading` antes de `switchTo`, o `<select>` fica `disabled`; `onSwitched(id)` grava `active: id` da primeira. O hml viu **1** refresh; **não** registrou o seletor final de A (fez Sair antes). |
| **Segunda escolha gera pedido** (fila real, 2 pedidos) | a **segunda/última** | `auth-session.test.mjs` teste 25: `switchCompany("c1")` + `switchCompany("c2")` → 2 refreshes, o segundo com o token rotacionado `ra2` e `companyId "c2"`; `currentUser().companyId === "c2"`. |
| **Duas requisições em voo na UI** | regra acima (a última que conclui), **não reproduzido na interface** | hml §2.1: a segunda seleção foi coalescida; só 1 pedido. |

Portanto o guia pode afirmar: **se a segunda escolha não gerar pedido, vale a
primeira; se gerar, vale a segunda (a fila aplica a última)** — e manter como
não provada apenas a **reprodução na UI** das duas requisições em voo (que já
está no bloco de atenção). O "não está provado" atual é **incompleto**, não
falso; é o P2.

## 4. Fontes das afirmações

O guia usa "observado em hml" (genérico) para (1)/(2)/(5); não nomeia o
`docs/qa/hml-reteste-queued-switch-3b7c345-2026-12-09.md` nem o
`docs/qa/pr229-queued-switch-4d52ffa-parecer.md`. As afirmações **(3)** e **(4)**
não têm fonte inline no guia, embora sejam suportadas pelo hml (§1 cenários 1/2
e 4) e pelo parecer #229 (§3). Para um guia de usuário, citar QA interno pode
não ser o padrão; se a Documentação quiser rastreabilidade, vale uma nota
"Fontes" no parecer/commit ou no `related`. **P3.**

## 5. Achados

- **P1:** nenhum. Nenhuma afirmação do guia é falsa.
- **P2:** caso (2), "qual empresa vale não está provado" — a regra é provada
  pelo código/teste (primeira se coalescida; última se a fila rodar); só a
  reprodução na UI das duas em voo não foi observada. Completar o guia.
- **P3:** o clássico `company-switch-ui.js` (legado) difere: não coalesce (só
  desabilita o botão clicado) e mostra a chave `errors.AUTH.SESSION_CLOSED`; o
  guia é o app. Uma nota de escopo evitaria confusão se a página legada ainda
  for usada no rollback.
- **P3:** "a sessão ficou íntegra" em (2) é ambíguo: o hml registra a sessão de
  **B** íntegra depois do Sair/login; a sessão de A após o único pedido também
  fica íntegra (primeira troca aplicada). Precisar o sujeito.
- **P3:** fontes não nomeadas (seção 4).
- **INFO:** `version: 4` / `index-version.txt` 17 consistentes; help:check OK;
  índice 3925 bytes gzip (era 3935).

## 6. O que não foi provado

- A reprodução **na UI** de duas requisições de refresh em voo ao mesmo tempo
  (o hml coalesceu a segunda seleção).
- O seletor final de A no cenário 2 do hml (o teste fez Sair antes de registrar).
- O comportamento da **página legada** `company-switch-ui.js` (fora do guia).
- Nada em navegador/hml foi executado por mim nesta revisão; usei o reteste
  registrado e o código/teste local.

## 7. Liberação

- **Merge:** **liberado** (só documentação; nenhuma afirmação falsa).
- **Recomendação antes da próxima revisão do guia:** fechar o P2 (a regra da
  empresa ativa) e, se a Documentação quiser, o P3 de fontes/escopo do legado.
- Não mesclei, não commitei; worktree e temporários removidos.
