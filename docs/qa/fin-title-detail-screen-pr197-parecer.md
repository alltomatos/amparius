# Parecer — PR #197 (tela de detalhe e baixa do título AR/AP, client web)

- **PR:** https://github.com/alltomatos/amparius/pull/197
- **Branch revisada:** `feat/fin-title-detail-web`, commit `73ab050`
- **Base:** `main` `09ce841` (PR #196 mergeado)
- **Desenho de referência:** `docs/design/fin-title-detail-settlement-screen.md` (`docs/design-ar-ap-title-detail-screen`, `5fd93c6`), parecer anterior do Analista em `63dc442`
- **Worktree de código:** `D:\dev\amparius-qa-pr197` (branch local `docs/qa-pr197-fin-title-detail`, descartável, sem commits de código)
- **Worktree deste parecer:** `D:\dev\amparius-qa-pr197-doc`, branch `docs/qa-pr197-fin-title-detail-parecer`, base `origin/main` `09ce841`
- **Gate:** testes locais, sem CI do GitHub.

## Veredito: **COM RESSALVAS**

A implementação é fiel ao desenho aprovado e aos contratos; os testes locais exigidos passam. Há uma ressalva que bloqueia uso real em hml (rota de borda) e pontos menores sem prova (regressão e2e real, ajuda contextual da tela nova).

## 1. Caddy — GET `/v1/finance/titles/{id}/settlements` está fora da allowlist

Conferido em `deploy/staging/Caddyfile:156-164` (bloco `@finance_detail`):

```
path_regexp ^/v1/finance/(titles/{uuid}(/installments)?|cash-batches/{uuid})$
```

O regex só libera `titles/{id}` e `titles/{id}/installments`; **não há alternativa para `/settlements`**. Não existe nenhum outro bloco no arquivo que cubra essa rota (confirmado com `grep` em todo o Caddyfile); o `respond 404` genérico (linhas 46, 300, 323) é o que sobra para qualquer caminho não casado. Logo, hoje, uma requisição real pela borda de hml para `GET /v1/finance/titles/{id}/settlements` recebe 404 do Caddy, não da API.

O Frontend está correto ao pedir a liberação. **Não presumi** a afirmação de que "a API já serviu essa rota pela borda no smoke do CI/CD e do Testador" — pelo arquivo que será de fato implantado, isso não é possível hoje; se esse smoke ocorreu, foi contra a API direta (porta 18080) ou contra uma versão do Caddyfile diferente da que está neste commit. Isso é uma divergência a esclarecer com CI/CD, não uma suposição minha.

**Mudança de Caddy necessária:** estender o regex de `@finance_detail` para aceitar o sufixo `/settlements`, por exemplo:
```
path_regexp ^/v1/finance/(titles/{uuid}(/installments|/settlements)?|cash-batches/{uuid})$
```
Isso é GET somente leitura, mesma permissão (`finance:read`) e mesmo formato de resposta já testado nos PRs #186/#190/#196 — risco baixo, mas é uma mudança de infraestrutura e não deve ser feita por mim. Fica como pendência para o Especialista CI/CD e Deploy, com teste de aceite: `curl` GET na rota pela borda de hml deve devolver 200 (ou 404 de referência, nunca 404 de rota).

## 2. Verificação de código (li os 4 arquivos principais)

- **`TitleDetail.jsx`**: carrega título, parcelas e histórico em três queries independentes (`ReadState`/`ReadError` por bloco) — condiz com §6.9 (falha parcial, não falha da página inteira). 401 em qualquer uma das três dispara `expire()` (limpa cache do tenant, logout, reload) — condiz com §6.7. `status === 403 || 404` mostra página dedicada (§6.5/§6.6), nunca renderiza tabela parcial. Offline desabilita a ação de baixa e mostra banner (§6.8, sem fila de sincronização, como decidido). Histórico paginado com "Carregar mais" (sem scroll infinito, §7).
- **`SettlementDialog.jsx`**: chave de idempotência gerada na abertura do formulário (`useState(() => crypto.randomUUID())`); no `submit`, um "fingerprint" do corpo decide se reenvia a MESMA chave (resposta ambígua: rede/5xx, linha 74) ou troca de chave (resposta conclusiva: sucesso, 409 de negócio, 403) — isso é mais cuidadoso que o desenho original (que só previa "gerar no open, nunca mudar") e evita o risco real de reenviar um corpo diferente com a chave antiga. `sending.current` bloqueia duplo clique de forma síncrona antes do primeiro `setBusy` ser aplicado. Tratamento de `FINANCE_CONFLICT` busca o saldo atual (`onConflict`/`refreshConflict` em `TitleDetail.jsx:110-117`) antes de mostrar a mensagem, como exigido no desenho (refetch antes de exibir). `APPROVAL_REQUIRED` fecha o formulário e guarda `approval_id` + corpo original para retomada manual (botão "Repetir baixa" reusa o mesmo corpo e, pela lógica do fingerprint, a mesma chave) — condiz com Q5 (retomada manual, default aceito).
- **`title-settlement.js`**: `parseSettlementAmount`/`settlementAmountInput` usam `BigInt`, sem ponto flutuante, coerente com centavos inteiros do contrato. `findOpenSession` filtra `page.items` pelo `userId` no cliente — resolve exatamente a ressalva que registrei no parecer do desenho (`63dc442`) sobre não haver filtro de usuário no servidor. `paymentDateUTC` resolve o deslocamento de fuso no instante escolhido (cobre horário de verão histórico de São Paulo) e só aceita o valor se o round-trip bater, devolvendo `null` em caso de ambiguidade — tratamento mais rigoroso do que o mínimo pedido.
- **`title-detail.pt-BR.json`**: 42 chaves, todas em pt-BR (confirmei "Pix", "Boleto", nenhuma grafia pt-PT); nenhuma string solta encontrada nos componentes (toda label passa por `t()`).

## 3. Testes locais executados por mim (não por relato)

Ambiente: `D:\dev\amparius-qa-pr197` (worktree isolada), `npm ci` necessário (node_modules não existe por worktree).

- `npm --prefix web/staging/app test -- --maxWorkers=3`: **49/49 testes `node:test` + 169/169 testes Vitest, 0 falhas** (após `npm ci`; antes dele, 3 falhas eram só dependências ausentes no worktree novo — `esbuild`, `@radix-ui/react-select` —, não código; confirmadas como ambiente, reproduzidas e corrigidas por mim).
- `node --test web/staging/client-api.test.mjs`: **55/55 passam**, incluindo "detalhe, parcelas e histórico usam leitura autenticada e centavos inteiros" e "baixa envia Idempotency-Key e preserva approval_id do conflito".
- `npm --prefix web/staging/app run build`: build OK. Gate de bundle: **financeiro 82,4 KB / teto 90 KB (folga 7,6 KB)** — confere exatamente o número citado no briefing; CSS compartilhado 8,8/11,0 KB. `Gate de bundle: OK`.
- `npm --prefix web/staging/app run help:check`: `HELP_OK: 30 páginas, índice 3744 bytes gzip, desktop validado pelo manifesto` — passou sem exigir subir `index-version.txt` (ADR 0057), porque a tela nova não registra `screenId`/`helpId` próprio no manifesto de ajuda; reaproveita a ajuda existente do módulo Financeiro.

## 4. O que não foi provado

- **Regressão real das telas existentes (Caixa, Parcelas, Aprovação) em navegador**: a evidência é a suíte de testes (169 casos Vitest cobrindo os três fluxos) e a leitura do diff (`CaixaPanel.jsx` só ganhou 8 linhas; `TitlesTable.jsx` só ganhou um link de detalhe condicionado a `finance:read`), não um clique real em hml. Não há tela de "Aprovação" implementada ainda (Q4 do desenho, gap conhecido) para testar nada ali.
- **A rota de settlements pela borda de hml**: não testei a API real; a conclusão vem da leitura literal do `Caddyfile` deste commit. Se o CI/CD mantiver que já funciona em hml, a divergência precisa ser explicada (versão de Caddy diferente da implantada vs. a deste repositório) antes de aceitar a tela em produção de fato.
- **Ajuda contextual dedicada à tela de detalhe/baixa**: não é exigida pelo gate `help:check`, mas não existe ainda; fica registrado como gap de produto (ADR de ajuda contextual), não como bloqueio deste PR.
- Concorrência real (duplo clique disparado por dois processos/abas distintos) e cenário de rede instável que troca de estado "ambíguo" para "conclusivo" fora de ordem não foram exercitados — ficam para teste exploratório em hml.

## 5. Conclusão

Código aprovado tecnicamente (COM RESSALVAS): fiel ao desenho, aos contratos e ao contrato de centavos/fuso; testes locais todos verdes, rodados por mim. A ressalva que importa para "pronto para hml" é a rota de Caddy (item 1) — sem ela, a aba de histórico de baixas na tela real vai falhar com 404 na borda, mesmo com o backend funcionando. Recomendo: Especialista CI/CD e Deploy libera `/settlements` no Caddyfile de staging antes (ou junto com) a publicação desta fatia; sem isso, não dar a tela como pronta para uso em hml.

Sem merge, sem deploy, sem alteração de código nesta revisão.
