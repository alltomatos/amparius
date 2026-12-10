# Parecer QA — PR #251 (Financeiro, Abrir caja e Aprovações em es-419)

- **Repo:** `D:\dev\amparius` (worktree `D:\dev\amparius-web-75e00d5`, `npm ci`
  — 378 pacotes). Branch `fix/finance-es419`, commit
  **`75e00d5fe0b53866d3de1c4beb1b3943333e82a8`**, base main `2924d53`. Cartão
  **8X6wsx36** (MÉDIO). Data: 10/12/2026. **Não mesclei, não commitei, não
  alterei o repo principal.**
- **Escopo (`git diff --name-status 2924d53..75e00d5`):** **5 arquivos** —
  `finance.pt-BR.json`, `finance.es-419.json`,
  `modules/financeiro/ApprovalQueue.jsx`, `modules/financeiro/CashDialogs.jsx`
  e `tests/finance-i18n-es419.test.jsx` (novo). Sem contrato, CSP, dependência
  ou `budgets.json`.

## Veredito: **APROVADO COM RESSALVAS — merge liberado**

A tradução está completa e consistente no essencial: 83 chaves novas nos dois
catálogos (paridade 235=235), pt-BR existente intacto, es-419 com **usted**, a
aba "Aprobaciones", e a fila/detalhe/confirmação e o "Abrir caja" sem resíduo
de pt-BR nos testes. As suítes e o gate passam; as quatro mutações caem. As
ressalvas são de **glossário** ("Valor" x "importe"; "Baja por pagar") e de
alcance (formatação numérica e as outras telas do Financeiro).

---

## 1. Suítes (saídas)

| Comando | Resultado |
|---|---|
| `node --test web/staging/*.test.mjs` | **136/136**, 0 fail |
| `npm test` (app) | **62** node (0 fail) + **257** Vitest em **26** arquivos (0 fail) |
| `npm run build` | **Gate OK**: app **29,9/30,0**; home-app **40,7/41,0**; ativação 32,2/33,0; ajuda 3,9/6,0; **financeiro 88,1/90,0**; CSS 9,0/11,0; **entry `app-35NS3Z2M.js`** |
| `npm run help:check` | **HELP_OK: 31 páginas, índice 3927 bytes gzip** |
| CSP | `Select: sha256-441zG27r…kSkUJk=` — igual |

Bate com o relato (5 arquivos; financeiro 87,2→**88,1**; app 29,9; HELP_OK 31).
O `entry` mudou de `K7QVIXGU` para `35NS3Z2M` porque o chunk do Financeiro
mudou e o grafo de imports do `AuthenticatedApp`/entry foi rehashing (o `app`
segue 29,9). `git diff --check` limpo.

## 2. As quatro mutações (baseline → mutação → restauração)

| # | Mutação | Resultado |
|---|---|---|
| **M1** remover a chave es-419 `finance.approvals.decision_approved` | 6/6 → **3 falhas**: fila, autoaprovação e confirmação (o "Aprobar" cairia no pt "Aprovar") |
| **M2** aba es-419 de volta a "Aprovações" | **1 falha**: o teste da aba |
| **M3** literal pt "Ver detalhe" no link | **1 falha**: fila com resíduo pt |
| **M4** `usted` → `tú` no `self_reason` | **1 falha**: autoaprovação |

Baseline `finance-i18n-es419.test.jsx` 6/6; restaurado a cada passo
(`git status --porcelain` vazio).

## 3. Conferências pedidas

### (a) pt-BR byte a byte inalterado — **confere**
Comparando `finance.pt-BR.json` da base e do PR: **nenhuma chave existente teve
valor alterado**; as 83 chaves novas são os textos que estavam **hardcoded** no
`ApprovalQueue`/`CashDialogs` (todos os textos antigos aparecem nos valores pt;
nenhum ausente). A aba pt segue "Aprovações". O único valor **es** existente
alterado é `finance.tabs.aprovacoes`: "Aprovações" → "Aprobaciones" (a
correção).

### (b) paridade de chaves — **confere**
`finance.pt-BR` = **235 chaves**, `finance.es-419` = **235**, conjuntos
idênticos; as **83 novas** (6 `finance.cash.point_*` + 77
`finance.approvals.*`) existem nos dois. O `i18n-catalog.test.mjs` já cobre a
paridade de chaves/parâmetros do `finance` (além de `login`/`shell`), então
uma chave faltante também falharia na suíte completa.

### (c) varredura de literais pt — **confere nos dois componentes**
`ApprovalQueue.jsx` e `CashDialogs.jsx` não têm mais texto JSX em pt (o único
match da heurística é código de `map`). Fora dos 5 arquivos, **`format.js`
continua `Intl.NumberFormat("pt-BR", {currency:"BRL"})` e
`Intl.DateTimeFormat("pt-BR")`** — os **valores** (R$/datas) saem no formato
pt-BR na UI es-419 (P3).

### (d) qualidade do espanhol — **boa, com ressalvas de termo**
- **Usted** consistente: "No tiene", "Está sin conexión", "Espere", "Inténtelo",
  "Solo puede", "No puede", "Usted presentó", "Seleccione", "Reabra" — o teste
  cobre a autoaprovação.
- **Coerente com o glossário existente:** "Caja"/"Abrir caja"/"Cierre de
  caja"/"Sesión de caja", "Cuotas", "Título", "Cuentas por pagar/cobrar",
  "Estado", "Cerrar", "Solicitud", "Diferencia".
- **P2 — "Valor" x "importe":** o catálogo existente usa **"importe"** para o
  dinheiro ("El importe de apertura", "Ingrese el importe contado"); as chaves
  novas usam **"Valor"** para o valor do pedido (`field_amount`,
  `table_amount`). Na mesma tela o usuário vê "Valor" e "importe". Padronizar
  em "importe" (ou "monto") — o teste não assere "Valor", então a troca não
  quebra.
- **P2/P3 — "Baja por pagar":** tradução literal de "Baixa a pagar"
  (`kind_payment_release` e os hints "Repita la baja…"/"intento de baja"). O
  glossário existente não usa "baja"; para uma liberação de pagamento, "Baja
  por pagar" pode confundir ("baja" = baixa/remoção). Decidir com o
  glossário/Designer ("Liberación de pago", "Baja de pago" ou manter).

### (e) contrato/CSP/dependência — **sem mudança**
Diff só nos 5 arquivos; `package.json`/`package-lock`/Caddy/CSP/`budgets`
intocados; a CSP do `Select` é a mesma. O `financeiro` foi 87,2→88,1 (folga
1,9 KB).

### (f) diff — **só os 5 arquivos** listados no escopo. ✅

## 4. P1 / P2 / P3

- **P1:** nenhum. A tradução cobre o fluxo e não regride o pt-BR.
- **P2:** "Valor" x "importe" (glossário; mesma tela com os dois termos);
  "Baja por pagar" (termo da baixa/liberação de pagamento — decisão de
  glossário, o teste encerra a string atual).
- **P3:** `format.js` em pt-BR (R$/data na UI es-419; BRL está correto para o
  Brasil, o agrupamento/data seguem pt-BR); as **outras telas** do Financeiro
  (o escopo foi Aprovações + os rótulos de ponto do "Abrir caja"; o restante do
  módulo não foi auditado nesta rodada); o **entry** mudou por causa do grafo
  de chunk (deploy precisa publicar `app-35NS3Z2M.js` e o `index.html`); a
  folga do `app` segue 0,1 KB (do #249, não deste PR); revisão nativa do
  espanhol recomendada (o teste encerra as strings).
- **INFO:** a paridade já é testada; o `finance-i18n` cobre a UI de amostra.
  O "Abrir caja" e os rótulos de ponto passam; as outras strings do cash já
  estavam no catálogo es da base.

## 5. O que não foi provado

- Navegador/hml: a tela real com a preferência es-419 (o teste usa jsdom e os
  catálogos reais).
- A revisão por falante nativo/Designer dos termos "Valor", "Baja por pagar",
  "Solicitud".
- A formatação de valores/datas na UI es (o `format.js` pt-BR).
- As outras telas do Financeiro (fechamento/movimento de caixa, títulos) em
  es-419.
- O deploy do novo entry/chunk em hml.

## 6. Cenários para o Testador em hml

1. **Preferência es-419** → Financeiro: a aba **"Aprobaciones"**; a fila com
   "Baja por pagar", "Pendiente", "Aprobar/Rechazar", "Estado/Tipo", "Ver
   detalle"; **nenhum** texto pt.
2. **Detalhe** do pedido: "Solicitud de aprobación", "Solicitado por/el",
   "Diferencia", "Ir a Cuotas", "Volver al título"; nenhum pt.
3. **Confirmação**: "Aprobar solicitud", "La baja deberá repetirse
   manualmente.", "Motivo (opcional)", "Confirmar aprobación", "Cancelar";
   enviar → "Solicitud aprobada.".
4. **Autoaprovação**: botão desabilitado com "Usted presentó esta solicitud y
   no puede decidirla.".
5. **Abrir caja**: "Punto de caja", "Seleccione un punto", ponto ocupado com
   "caja ya abierta" desabilitado; nenhum pt.
6. **Preferência pt-BR**: os mesmos textos de antes (a extração preservou:
   "Aprovações", "Baixa a pagar", "Ver detalhe" etc.).
7. **Glossário**: conferir "Valor" x "importe" e "Baja por pagar" com o
   Designer (P2); registrar a formatação R$/data (P3).
8. **Deploy**: o `index.html` deve referenciar `app-35NS3Z2M.js` e o chunk novo
   do Financeiro.

## 7. Liberação

- **Merge:** **liberado** (tradução correta; sem contrato/CSP/dependência;
  pt-BR preservado).
- **Publicação em hml:** **liberada** com os cenários acima; o entry mudou
  (`app-35NS3Z2M.js`) por causa do grafo de chunk do Financeiro.
- **Follow-up sugerido:** padronizar "Valor"/"importe" e decidir "Baja por
  pagar" (glossário/Designer); localizar `format.js` ou registrar que o
  R$/data seguem pt-BR; auditar as outras telas do Financeiro em es-419.
- Não mesclei, não commitei; worktree e temporários removidos.
