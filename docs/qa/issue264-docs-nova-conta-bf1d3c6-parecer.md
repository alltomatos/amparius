# Parecer QA — #264 (FIN-UI-05), guia v3 de Contas a pagar e Nova conta

**11/12/2026 — `bf1d3c6` sobre `ff03cb3`, branch `feat/264-docs-nova-conta`,
commit local (sem push, sem merge, sem deploy).** Branch sem upstream. Parecer
novo em `docs/qa`, sem commit. Delta do guia: 4 arquivos, 132 inserções e 26
remoções (`git diff --stat ff03cb3..bf1d3c6`), todos em `docs/`:

- `docs/userguide/erp-financeiro-contas-a-pagar.md` (v2 → v3, seção Nova conta);
- `docs/userguide/erp-financeiro-parcelas.md` (v4 → v5, rótulo "Sem contraparte");
- `docs/userguide/index-version.txt` (24 → 25);
- `docs/design/help-coverage.json` (nota da tela, sem mudança de status/specRef).

Contra `4564940` (main), o conjunto `ff03cb3 + bf1d3c6` tem 13 arquivos: 4 de
documentação e 9 em `web/staging/app` (tela, testes e mensagens) — nenhum Go,
SQL, Caddy ou migração. CI do GitHub não foi usada como gate (decisão de
06/12); todos os gates são locais.

Parecer-base: `docs/qa/issue264-payables-create-ui-ff03cb3-parecer.md`.

## Veredito

**Merge liberado para o conjunto `ff03cb3 + bf1d3c6`.** Cada afirmação nova do
guia corresponde ao comportamento do código, do contrato e dos testes; o gate
de ajuda passa com 33 páginas, índice **4.201 B gzip** e `indexVersion` **25**;
o build do web passa e muda o entry por causa do catálogo (esperado). Não há
promessa de ação inexistente (cancelar/editar título) nem filtro que a tela não
tenha. Achados restantes são de redação/rotulagem (P3), nenhum bloqueia.

## O que foi verificado, afirmação por afirmação

### Soma das parcelas

- UI: `payableBody` soma em centavos com `BigInt` e recusa quando a soma difere
  do valor total (`web/staging/app/src/modules/financeiro/payable-create.js`);
  `submit` não chama `fetch` quando há erro de validação
  (`PayableCreate.jsx:78-79`).
- Servidor: `installmentsFromTitlePayload` repete a regra e devolve 400 se a
  soma divergir (`internal/modules/finance/http.go:663-665`).
- Teste: soma 0,10 + 0,19 contra 0,30 mostra "A soma…" e `posts` fica em 0; com
  0,20 o POST sai com `[10,20]` (`tests/payable-create.test.jsx:174-194`).

### Aviso de duplicata: pago entra, cancelado fica fora, contagem e no máximo 10 links

- SQL: `status <> 'cancelled'`, mesma contraparte, direção, valor em centavos e
  vencimento; `count(*) OVER ()` traz o total e `LIMIT 10` corta os ids
  (`internal/modules/finance/duplicates.go:16,47-95`).
- UI: mostra a contagem e um link por id devolvido (máximo 10)
  (`PayableCreate.jsx:128-132`); o `href` aponta para
  `#/m/financeiro/contas-a-pagar?id=<id>`.
- Teste: `Abrir título 1` com href correto e texto "(12)"
  (`tests/payable-create.test.jsx:71-74`).
- Consulta disparada 300 ms após mudar valor/vencimento/contraparte
  (`PayableCreate.jsx:51-73`) e no `onBlur` dos três campos.

### Idempotência

- A chave é gerada por corpo: se o corpo serializado muda, nova chave; repetir o
  mesmo corpo reaproveita (`PayableCreate.jsx:80-81`). Só o 201 limpa a
  tentativa (`:93-99`).
- Teste: três cliques em voo geram 1 POST; retry após 503 usa a mesma chave; o
  envio seguinte ao 201 usa chave nova (`tests/payable-create.test.jsx:137-172`
  e `:67-85`).
- Servidor: grava título e parcelas na mesma transação e compara o corpo inteiro;
  divergência devolve `ErrIdempotencyConflict`
  (`internal/modules/finance/repository.go:479-545`).

### 400, 404, 409 e 503

| Caso | Evidência no código | Efeito |
|---|---|---|
| Chave ausente/vazia/>200 | `production_http.go:120-124` | 400 `VALIDATION_ERROR` |
| Corpo inválido | `production_http.go:125-134` | 400 `VALIDATION_ERROR` |
| Contraparte inexistente/outro tenant | `repository.go:430-438`; mapa em `production_http.go:411-412` | 404 `FINANCE_REFERENCE_NOT_FOUND` |
| Mesma chave, conteúdo divergente | `repository.go:533-541`; mapa `production_http.go:413-414` | 409 `IDEMPOTENCY_CONFLICT` |
| Validação de contraparte indisponível | `repository.go:487-489`; mapa `production_http.go:446-447` | 503 `FINANCE_UNAVAILABLE` |

Nada é gravado em 404/409/503: a validação da contraparte ocorre **antes** da
transação (`repository.go:487-489`) e título + parcelas gravam dentro de
`WithTenantTx` (`:503-525`), que faz rollback em erro. A UI mapeia os cinco
status para as mensagens do guia (`PayableCreate.jsx:101-102` e
`payable-create.pt-BR.json`).

### "?" e F1 abrem a página certa

- `erp.finance.payables` → `erp-financeiro-contas-a-pagar` em
  `web/staging/app/src/screens.js:10` e no índice gerado
  (`screens["erp.finance.payables"] = ["erp-financeiro-contas-a-pagar"]`).
- O teste do app real abre o diálogo pelo botão "Nova conta", clica no "?" do
  cabeçalho e encontra o painel com o título do guia; a contagem final prova 5
  requisições, todas para `erp-financeiro-contas-a-pagar`
  (`tests/app-payables-help.test.jsx:58-69,115-116`).
- F1 **dentro do diálogo** não estava no teste existente. Rodei um teste
  temporário (removido depois) com o app real em jsdom: F1 no campo "Valor (R$)"
  abriu o painel e fez exatamente 1 requisição para o guia. O jsdom não calcula
  layout, então o retângulo do botão foi mockado; a visibilidade real fica para
  o navegador (item (c)).

### Nada prometido além do que existe

- Cancelar/editar título: o detalhe só tem baixa de parcela; não há ação de
  cancelar/substituir nem rota de edição de título na tela
  (`TitleDetail.jsx`; `PATCH .../cost-center` não é usada no client).
- Filtros: a tela tem situação e intervalo de vencimento, e mais nada
  (`TitlesTable.jsx:163-180`); o guia descreve exatamente esses.
- Rótulos: "Sem contraparte" em lista e detalhe
  (`finance.pt-BR.json:94`, `title-detail.pt-BR.json`), "Em aberto" no detalhe e
  na criação, status da lista "Em aberto/Parcial/Baixado/Cancelado"
  (`finance.pt-BR.json:105-108`), descrição no detalhe quando preenchida
  (`TitleDetail.jsx:194`).
- Permissões: `POST /v1/finance/titles` exige `finance:write`
  (`production_http.go:74`); o botão só aparece com a permissão
  (`tests/payable-create.test.jsx:220-223`).

## Gates locais (em `bf1d3c6`, árvore rastreada limpa)

Windows, Node 22.22.3. `git diff --check` = 0.

```text
node scripts/help/build.mjs --check
HELP_OK: 33 páginas, índice 4201 bytes gzip, desktop validado pelo manifesto.

HELP_BASE_REF=ff03cb3 node scripts/help/build.mjs --check
HELP_OK: 33 páginas, índice 4201 bytes gzip, desktop validado pelo manifesto.

HELP_BASE_REF=4564940 node scripts/help/build.mjs --check
HELP_OK: 33 páginas, índice 4201 bytes gzip, desktop validado pelo manifesto.
```

O `--check` padrão compara com `HEAD`; por isso rodei também contra `ff03cb3` e
`4564940`, que exercitam a regra de incremento (index 24 → 25 e páginas 3/5). Os
três passam. O índice gerado tem 33 ids únicos, 33 arquivos, 0 faltando, e a
página do guia sai com `indexVersion 25`, `version 3` e a seção "Nova conta"
presente.

```text
npm test -- 4 arquivos de risco (app-payables-help, payable-create,
title-detail, titles-table)
Test Files  4 passed (4)
     Tests  40 passed (40)
```

```text
npm run build (web/staging/app)
entry: app-4O74I3OG.js / app-4160fc3b90b4.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
app 29.9/30.0 · home-app 40.9/41.0 · ativacao 32.2/33.0 · ajuda 4.0/6.0 · financeiro 89.8/90.0
CSS 9.1/11.0 KB · Gate de bundle: OK
catálogo: dist/help-aafb2655e618 (o entry mudou de app-QMUJK732 para app-4O74I3OG por causa do hash do catálogo)
```

O `screens.js` não aparece no delta (`git diff --name-only ff03cb3..bf1d3c6 --
web/staging/app/src` vazio). Nenhum arquivo Go, SQL, Caddy ou `migrations/` foi
tocado.

## (a) Merge

**Liberado.** `ff03cb3` é ancestral de `bf1d3c6`; mergear o topo da branch leva
os dois. Não há bloqueio de produto, contrato, gate ou documentação. Os P3
abaixo são de redação e podem ir para a próxima revisão do guia.

## (b) Condições de publicação

1. **Mergear `bf1d3c6`** (leva `ff03cb3`) na main e publicar. A main local
   (`4564940`) é ancestral, então o merge pode ser fast-forward.
2. **Imagem da API a partir do topo do merge**, não de `ff03cb3`: o `Dockerfile`
   gera o catálogo no build (`Dockerfile:26-38`) e o boot lê
   `HELP_CATALOG_DIR` (`cmd/api/main.go:401-405`). Só a imagem com `bf1d3c6`
   embute o guia v3 e `indexVersion 25`.
3. **API primeiro, web depois.** O loader consulta `/v1/help/<id>` antes do
   arquivo estático (`web/control-plane/help.mjs:12-35`). Com API antiga, a
   página v3 do web novo seria sobreposta pela v2 da API; com API nova primeiro,
   o web antigo já mostra a v3.
4. **Web depois, buildado do mesmo topo:** entry medido `app-4O74I3OG.js` e
   catálogo `help-aafb2655e618` (nome por conteúdo; confirmar no build final).
5. **Sem migração nova:** a 0075 já está aplicada e este conjunto não toca
   `migrations/`.
6. **Caddy já cobre:** `GET /v1/finance/titles/duplicates` e
   `POST /v1/finance/titles` estão liberados na borda
   (`deploy/staging/Caddyfile:147-148,167-168`).
7. **Smoke mínimo:** `/v1/help/erp-financeiro-contas-a-pagar` com
   `X-Help-Index-Version: 25` e versão 3; arquivo estático
   `/dist/help-aafb2655e618/erp-financeiro-contas-a-pagar.pt-BR.json` 200; "?"
   do diálogo abrindo a seção Nova conta.

## (c) O que só o navegador pode provar

- Empilhamento real do `<dialog>` nativo da ajuda sobre o Radix (top layer) e
  foco preso com os dois modais abertos; o jsdom prova ordem de eventos e
  contenção no DOM, não o top layer.
- Layout do formulário em 720p com 2+ parcelas, descrição longa e aviso de
  duplicata com 10 links reais (o teste usa resposta simulada).
- Renderização visual do guia v3 no painel de ajuda: tabelas longas, rolagem e
  quebra de linha; o build valida estrutura, não layout.
- Retângulo/visibilidade real do "?" dentro do diálogo para o caminho do F1
  (o evento foi provado com o retângulo mockado).
- Pós-publicação: ETag/versão do catálogo no edge, conteúdo v3 servido no hml,
  entry publicado e smoke com dados reais.

## Observações (P3, não bloqueiam)

1. **"A consulta se refaz … e também ao sair do campo"** (`guia:136-138`): o
   `onBlur` dispara a verificação, mas, se o mesmo estado já foi consultado, o
   resultado é reaproveitado e **não** há nova requisição — o próprio teste
   prova isso (`tests/payable-create.test.jsx:101-120`). Sugestão: "é disparada
   ao sair do campo quando ainda não consultada".
2. **"A lista e o detalhe apenas consultam"** (`guia:29-30`): o detalhe grava
   baixa de parcela; a frase seguinte corrige, mas a primeira é absoluta.
   Sugestão: "não criam títulos; a gravação de conta acontece no diálogo".
3. **Parcelas v5, coluna da lista** (`erp-financeiro-parcelas.md:43`): diz
   "Parcialmente pago", mas o rótulo da lista é **"Parcial"**
   (`finance.pt-BR.json:107`); o detalhe usa "Parcialmente pago". É anterior a
   este commit (v4), não introduzido por `bf1d3c6`.
4. **403 de escopo na criação:** a UI decide só pelo status; um
   `FINANCE_SCOPE_DENIED` na criação mostra a mensagem de permissão "Você não
   tem permissão para criar contas nesta empresa." A tabela de erros associa a
   mensagem a `PERMISSION_DENIED` e não diz o que aparece no 403 de escopo.
   Baixo impacto; vale alinhar na próxima revisão.

## NEEDS INPUT / NEEDS EVIDENCE (para o Líder)

- **NEEDS INPUT:** autorizar o merge de `bf1d3c6` e a publicação na ordem acima.
  **Default:** merge fast-forward, imagem da API do topo do merge, API primeiro,
  web depois.
- **NEEDS EVIDENCE:** após publicar, o commit/digest da imagem da API, o
  `X-Help-Index-Version: 25`, o entry web final e a saída do smoke no edge.
- **NEEDS INPUT:** corrigir os P3 1–2 agora (nova versão do guia e novo
  `indexVersion`) ou na próxima revisão. **Default:** mergear como está e
  corrigir na próxima revisão.

## Estado do repositório ao fim

HEAD `bf1d3c6`; branch sem upstream (nada publicado); árvore rastreada limpa;
`dist` gerado (ignorado); apenas os pareceres/evidências não rastreados que já
existiam, mais este parecer. Nenhum dado real foi alterado nesta revisão.
