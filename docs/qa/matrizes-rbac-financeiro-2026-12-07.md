# Matrizes RBAC e Financeiro vs. hml — o que falta para 100% (07/12/2026)

**Escopo:** levantamento somente leitura em https://hml.amparius.com e conferência com `docs/` (ADR 0056, `contracts/identity-rbac-admin-v1.md`, ADR 0058 §12/§13, designs e pareceres em `docs/qa`).
**Ambiente observado:** web `61ce8f7` (bundles `app-7WM2E5XN.js` e `financeiro-A2GXGJHC.js`); API `staging-63d4d92` (main `63d4d92`, com PR #203 e #206).
**Contas:** `ronaldo@amparius.com` (`owner`) e `aprovador.homolog0612@example.com` (grupos `DEMO Aprovador 455811c` + `DEMO Aprovador Fila 0712`).
**Legenda:** **[O]** observado na tela/rede nesta rodada ou em parecer datado; **[I]** inferido de contrato/código, sem prova em hml. Estados: **L** carregando, **V** vazio, **E** erro de rede/5xx, **403**, **429**, **S** sucesso. “—” = não testado.

> **Correção de premissa importante:** o brief fala em “403 em `GET /v1/companies`, seletor sem empresa” como bloqueio atual. Isso foi **superado** em 07/12 pela correção do `visible-modules` (PR #206). Hoje o aprovador loga, vê a empresa no seletor e abre o Financeiro/Aprovações. O bloqueio atual da fila não é mais de acesso; é de conteúdo (título/nota) e de cobertura (403 entre empresas, tipos de aprovação).

---

## 1. Matriz RBAC — Cadastros > Acessos

| Tela/aba | Existe em hml? | Estados testados | Ações que funcionam | O que falta para 100% | Bloqueio? | Evidência |
| --- | --- | --- | --- | --- | --- | --- |
| **Usuários (lista)** | **Parcial** | L parcial, V **[O]**, E —, 403 **[O]**, 429 —, S **[O]** | Listar, buscar por texto, filtrar Status e “Departamento nesta página”, paginar (12/página), abrir ações por usuário | Filtros não cobrem empresa nem papel; “departamento” = grupo, sem filtro por empresa; sem coluna de último acesso; sem ordenação; sem estado de erro provado | Não (para uso single-company) | `#/cadastros/usuarios`, `GET /v1/identity/users` 200, busca “zzzz” → “Nenhum usuário corresponde aos filtros.” **[O]** |
| **Criar usuário (modal RBAC)** | **Parcial** | L —, V —, E —, 403 **[O]**, 429 —, S (06/12) **[O]** | Nome, e-mail, grupos iniciais, emitir código de bootstrap; idempotência por chave | **Só “Empresa ativa”/“Todo o tenant” por grupo** — não escolhe outra empresa do tenant; sem campo de departamento próprio; entrega do código é manual; sem validação visível de e-mail duplicado antes do envio | **Sim** para tenant com mais de uma empresa | Modal em `#/cadastros/usuarios`; `POST /v1/identity/users`; opções observadas **[O]** |
| **Convidar usuário (modal legado)** | **Parcial** | L —, V —, E —, 403 —, 429 —, S (06/12) **[O]** | Nome, e-mail, “Código do papel” (owner etc.), gerar convite | Fluxo **duplicado** com “Criar usuário”; o contrato diz que o convite legado **não aplica a regra de subconjunto** (risco de escalada), decisão pendente; papel como texto livre/código é frágil | **Sim** (segurança) até decidir | Modal “Novo usuário” → “Convidar usuário”; `docs/contracts/identity-rbac-admin-v1.md` §Ciclo de vida **[O]/[I]** |
| **Gerenciar vínculos** | **Parcial** | L —, V —, E —, 403 —, 429 —, S **[O]** | Ver grupos do usuário, remover vínculo, adicionar grupo + “Departamento do vínculo” | Sem seletor de empresa no vínculo (só a ativa/tenant); sem histórico de vínculos; sem confirmação do efeito imediato (`pver`) | **Sim** para multiempresa | Modal em `#/cadastros/usuarios` **[O]** |
| **Grupos (lista)** | **Parcial** | L —, V —, E —, 403 **[O]**, 429 —, S **[O]** | Listar, buscar, criar, editar, arquivar, excluir; mostra código/versão | Sem “desarquivar” (contrato diz fora de escopo); sem filtro por empresa; “total de usuários vinculados” sempre “indisponível”; sem estado vazio/erro provado | Não | `#/cadastros/grupos` **[O]** |
| **Criar/editar grupo (permissões)** | **Completa (funcional)** | L —, V —, E —, 403 —, 429 —, S **[O]** | Nome, permissões por módulo/ação, escopo “Empresa ativa”/“Todo o tenant”, alcance “Todos os registros”, salvar com versão | `record_scope: own` não é oferecido (contrato: não concedível); sem seleção de outra empresa; conflito `409 VERSION_CONFLICT` não provado; sem prévia do que a permissão libera | Não (single-company) | `DEMO Aprovador Fila 0712` v1→v2, permissões lidas **[O]** |
| **Ativação de conta / definir senha** | **Ausente** | — | Só via `POST /v1/auth/bootstrap/complete` (fora da UI) | Tela de ativação, política de senha, expiração e reenvio com feedback; hoje o funcionário depende de entrega manual do código | **Sim** para onboarding | Não há rota/tela; ata de 06/12 **[O]** |
| **Editar usuário (nome) / redefinir senha** | **Ausente** | — | Desativar, reativar, revogar sessões, reenviar convite | `PATCH /v1/identity/users/{id}` existe (nome/status) mas a UI não expõe edição de nome; não há redefinição de senha nem “esqueci minha senha” | Não (workaround: recriar/desativar) | Contrato §Ciclo de vida; UI só com ações de status **[O]/[I]** |
| **Permissão negativa (sem Cadastros)** | **Completa** | 403 **[O]** | Usuário sem `identity:*` não vê o módulo; rota direta mostra “Este módulo não está disponível…” + “Como obter acesso” | Mensagem não diz qual permissão falta (genérica); sem link direto para pedir acesso | Não | Aprovador em `#/cadastros/usuarios` **[O]** |
| **Ajuda contextual (Acessos)** | **Parcial** | S **[O]** | Botão de ajuda; páginas de usuários, convite, vínculos, grupos | Páginas não cobrem ativação (não existe) nem o fluxo legado; revisar após as mudanças | Não | `docs/userguide/erp-acessos-*.md` **[O]** |

**Leitura da matriz:** o RBAC cobre o “criar/atribuir/desativar” de uma empresa, mas **não cobre multiempresa** (vínculo), **não tem ativação** e **tem dois fluxos de criação** — um deles sem a regra anti-escalada. Para 100%, os três primeiros itens são a base.

---

## 2. Matriz Financeiro

| Tela/aba | Existe em hml? | Estados testados | Ações que funcionam | O que falta para 100% | Bloqueio? | Evidência |
| --- | --- | --- | --- | --- | --- | --- |
| **Caixa/sessões (lista)** | **Parcial** | L **[O]**, V **[O]**, E —, 403 **[O]**, 429 —, S **[O]** | Listar com filtros Todas/Abertas/Fechadas, paginar, abrir detalhe | Ordenação “mais recente primeiro”; filtro por ponto; total/indicadores do dia; estado de erro | Não | `#/m/financeiro/caixa`; `GET /v1/finance/cash-sessions` 200 **[O]** |
| **Abrir caixa (modal)** | **Completa** | L **[O]**, V —, E —, 403 **[O]**, 429 —, S **[O]** | Escolher ponto, valor, zero aceito, negativo recusado, duplo clique 1 POST, ponto ocupado desabilitado | Aviso de auto-fecho ao trocar de ponto; estado vazio “empresa sem ponto ativo” não provado; botão desabilitado por permissão sem explicação | Não | Reteste 06/12 **[O]** |
| **Detalhe da sessão** | **Parcial** | L —, V —, E —, 403 —, 429 —, S **[O]** | Movimentos, esperado/contado/diferença, observação, fechar | Mostrar o ponto; contagem por forma de pagamento; comprovante/exportação; trilha de quem alterou | Não | `#/m/financeiro/caixa` detalhe **[O]** |
| **Pontos de caixa (CRUD)** | **Ausente** | — | Só API (`/v1/finance/cash-points`) | Tela em Cadastros para criar/ativar/inativar ponto por empresa; hoje depende de migração/API | **Sim** para multiempresa | Nenhuma tela; contrato v2 **[O]/[I]** |
| **Contagem por forma / fechamento com tolerância** | **Parcial (inferido)** | — | Fechamento simples com contado/diferença | Contagem por método, justificativa, `CASH_TOLERANCE_EXCEEDED` com aprovação pendente | **Sim** para operação de caixa real | ADR 0058 §6; não há tela de contagem por forma **[I]** |
| **Lote de conferência** | **Ausente** | — | — | Rascunho, contagem cega, diferenças por sessão/método, fechar, importar; permissão `finance:approve_cash_batch` | **Sim** (fatia FE-FIN-03D) | ADR 0058 §6/§12.1 **[I]** |
| **Aprovações (fila)** | **Completa** | L **[O]**, V **[O]**, E —, 403 **[O]**, 429 —, S **[O]** | Filtrar status/tipo, filtrar empresa ativa, listar, ver detalhe, aprovar/rejeitar com confirmação, 409 de decisão dupla, autoaprovação bloqueada | Contexto do título/contraparte (#124), nome do solicitante/decisor, nota relida (#123), paginação >20, estado de erro/429 da fila | Não (fila funcional) | Reteste 07/12 (web 61ce8f7, API 63d4d92) **[O]** |
| **Detalhe/decisão da aprovação** | **Completa (funcional)** | L **[O]**, V **[O]**, E —, 403 **[O]**, 429 —, S **[O]** | Aprovar/rejeitar, motivo opcional, Escape/foco, 409 com mensagem específica | Nota de volta na leitura; link para a parcela certa; `title_id`/resumo | Não | Pedidos `01a250d3…` (aprovado) e `01a250d4…` (rejeitado) **[O]** |
| **Parcelas (lista)** | **Parcial** | L **[O]**, V —, E —, 403 **[O]**, 429 —, S **[O]** | Listar títulos, paginar, abrir detalhe pela descrição | **Filtros exigidos pelo ADR §12.1** (status, vencimento, cliente, origem); direção (AR/AP), pago/saldo; busca; ordenação | **Sim** para 100% | `#/m/financeiro/parcelas`; só 5 colunas **[O]** |
| **Detalhe do título + baixa** | **Parcial** | L **[O]**, V **[O]**, E —, 403 **[O]**, 429 —, S **[O]** | Cabeçalho, parcelas, histórico, baixa parcial/total, vínculo com caixa, 409 de sobrepagamento, paginação do histórico | **Criar/editar/cancelar título**; encargos (juros/multa/desconto) por linha (Q7); `approval_id` persistente; tooltip visível; 403 específico do título | **Sim** para jornada AR/AP completa | Reteste 06/12 (web 3b87ee7/a175eba) **[O]** |
| **Pagamentos (aba)** | **Coming soon** | — | Mostra “Esta função ainda não está disponível.” | Tela de listagem/consulta de pagamentos (`GET /payments` não existe) | **Sim** para 100% | `#/m/financeiro/pagamentos` **[O]** |
| **Contas a pagar (aba)** | **Coming soon** | — | Idem | Lista/filtros/detalhe próprios de AP, fila integrada, indicador “aguardando aprovação” | **Sim** (fatia FE-FIN-03A) | `#/m/financeiro/contas-a-pagar` **[O]** |
| **Contas a receber (aba)** | **Coming soon** | — | Idem | Lista/filtros/detalhe próprios de AR, criação/parcelamento, baixa com encargos | **Sim** (fatia FE-FIN-03A) | `#/m/financeiro/contas-a-receber` **[O]** |
| **Fluxo projetado** | **Ausente** | — | — | Saldo inicial, lançamentos por dia, saldo acumulado, horizonte 90, aviso de projeção | **Sim** (FE-FIN-03E) | ADR 0058 §7/§12.1 **[I]** |
| **Plano funerário** | **Ausente** | — | — | Modalidade venda única/assinatura, pacote, prévia de parcelas/ciclos, contratos e status | **Sim** (FE-FIN-03F) | ADR 0058 §5/§12.1 **[I]** |
| **Relatórios/auditoria financeira** | **Ausente** | — | — | Consulta de trilha (quem baixou/aprovou/fechou) e relatórios operacionais | Não (fatia futura) | Não há tela; eventos existem no servidor **[I]** |
| **Ajuda contextual (Financeiro)** | **Parcial** | S **[O]** | Caixa, abrir/fechar/movimento, parcelas | Páginas de aprovações, pontos de caixa, lote, fluxo, planos, AR/AP | Não | `docs/userguide/` **[O]** |

**Leitura da matriz:** o Financeiro tem **uma** jornada ponta a ponta (título → parcela → baixa → caixa) e a fila de aprovações; **não tem** as telas de AR/AP, pagamentos, pontos, contagem, lote, fluxo e planos. Mesmo a jornada existente é parcial: falta criar/cancelar título, filtros e encargos.

---

## 3. Estado atual do aprovador e da fila (o que mudou desde o brief)

| Item do brief | Estado em 07/12 14:37 | Evidência |
| --- | --- | --- |
| `403` em `GET /v1/companies` | **Resolvido** — 200 com 1 empresa | Login do aprovador; `GET /v1/companies?limit=50` 200 (189–373 ms) **[O]** |
| Seletor de empresa vazio | **Resolvido** — “Amparius Funerária Homologação” selecionada | Home e cabeçalho **[O]** |
| Financeiro oculto (`visible-modules: []`) | **Resolvido** — 2 módulos (Financeiro, Configurações) | Home do aprovador; reteste 07/12 **[O]** |
| Fila de aprovações | **Abre e opera** — aprovar/rejeitar/409/autoaprovação provados | Reteste 07/12 (itens 1–7) **[O]** |
| 8 pendências do smoke | **8 pendências** hoje: todas `Baixa a pagar`, de 05–06/12, incluindo uma de R$ 0,01; nenhuma de fechamento/lote de caixa | `GET /v1/finance/approvals?status=pending` 200 **[O]** |

**O que faltou para o aceite funcional da fila:** antes, o `visible-modules` vazio (corrigido); depois, restam **nota relida**, **contexto do pedido** (título/contraparte/parcela), **nome do solicitante/decisor**, **403 `COMPANY_NOT_ALLOWED` com segunda empresa**, **usuário sem `approve`**, **pedidos `cash_close`/`cash_batch`**, **concorrência** e **guia da tela**. A fila em si está aceitável para uso assistido.

---

## 4. (a) Ordem sugerida de fatias para chegar a 100%

**Base RBAC (primeiro, porque tudo depende de vínculo e ativação):**
1. **Vínculo de empresa no cadastro/vínculo** (seletor de empresa no “Criar usuário” e em “Gerenciar vínculos” + backfill) — destrava multiempresa e o 403 entre empresas.
2. **Ativação de conta e definição de senha** pela UI (bootstrap), com reenvio e expiração.
3. **Editar usuário (nome) e redefinir senha**; decidir o destino do **convite legado** (aplicar anti-escalada ou aposentar).
4. **Matriz de estados e acessibilidade** de Acessos (erro, 409 de versão, 429, teclado, foco).

**Financeiro (na ordem das dependências):**
5. **Parcelas: filtros e colunas** (status, vencimento, cliente, origem, direção, pago/saldo) — barato e destrava a leitura.
6. **Criar/editar/cancelar título** (AR/AP) com parcelamento — base para as abas próprias.
7. **Encargos na baixa** (juros/multa/desconto por linha, Q7) e `approval_id` persistente.
8. **Pontos de caixa (CRUD)** e **contagem por forma** no fechamento.
9. **Fechamento com tolerância + aprovação** (`CASH_TOLERANCE_EXCEEDED`).
10. **Lote de conferência** (contagem cega, diferenças, importar).
11. **Fluxo projetado**.
12. **Plano funerário**.
13. **Fila de aprovações: contexto/nome/nota** (#123/#124) + **403** com segunda empresa + guia.
14. **Relatórios/auditoria financeira**.

**Critério de “100%” por tela:** ADR 0058 §12.2 (L/V/E/401/403/409/409 específicos/503/sucesso), §12.3 (ações com confirmação e permissão efetiva), §12.4 (teclado, foco, i18n nos 3 locales, sem tooltip), §12.5 (bundle ≤90 KB) e §12.6 (screenId/helpId).

---

## 5. (b) O que preciso de cada bot para rodar o loop teste→correção→reteste

| Bot | O que preciso | Para quê |
| --- | --- | --- |
| **CI/CD e Deploy** | Publicar e informar **commit da API e do web** por fatia; criar **segunda empresa no mesmo tenant** e **segundo tenant**; semear **teto vigente**, **pontos de caixa** e **títulos** com parcelas; manter rollback | Provar 403 entre empresas, isolamento, fail-closed do teto, estados de caixa |
| **Segurança Go** | Corrigir/entregar: leitura da **nota** da decisão, **companyId** no vínculo/ativação, anti-escalada no convite legado, contrato do `visible-modules`; informar o commit e o contrato congelado | Fechar os gaps de RBAC e da fila |
| **Engenheiro Frontend** | Telas de **pontos de caixa**, **filtros de Parcelas**, **criar/editar título**, **lote**, **fluxo**, **planos**, **ativação**; matriz de estados; `screenId`/`helpId`; bundle medido | Entregar as superfícies que faltam |
| **Designer de Produto** | Matriz de estados e wireframes/textos das telas ausentes; decisão de onde fica “Planos” (Financeiro × Catálogo) | Evitar UI inventando estado e lugar |
| **Documentação e Userguide** | Páginas de aprovações, pontos, lote, fluxo, planos, ativação; atualizar `control-plane-visible-modules-v1` (permissões efetivas), `finance-approvals-v1` (note/title) e status dos desenhos | Alinhar guia e contrato ao que existe |
| **Analista de Sistemas** | Congelar contrato HTTP e `screenId` antes de cada fatia FE; atualizar DER/PRD | Destravar frontend sem retrabalho |
| **QA de Contrato** | Revisão de contrato e testes de componente por fatia | Evitar regressão entre fatias |
| **Líder/Ronaldo** | Decidir: fluxo de ativação (UI × manual), destino do convite legado, prioridade das fatias, se “Planos” é Financeiro ou Catálogo | Desbloquear decisões de produto |
| **Dados de teste (quem criar)** | Segunda empresa/tenant, teto, pontos, títulos com 31+ baixas, pedido `cash_close`, lote | Rodar o loop sem parar |

**Dados que eu mesmo consigo criar em hml pela UI:** usuários (com ativação manual), grupos, títulos? **Não** — título não tem tela; só por API na sessão, como já registrado nos pareceres. Por isso “criar título pela UI” também é lacuna de aceite, não só de conveniência.

---

## 6. Observado × inferido (resumo)

**Observado [O]:** menus e abas; lista/detalhe/baixa; fila e decisão; caixa abrir/fechar; estados vazio de busca de usuários; 403 do aprovador em Cadastros; `GET /v1/companies` 200; `GET /v1/finance/approvals` 200 com 8 pendências; “em breve” de Pagamentos/AR/AP; ausência de telas de pontos/lote/fluxo/planos; duplicidade “Criar usuário” × “Convidar usuário”; empresa limitada a “Empresa ativa”/“Todo o tenant”.

**Inferido [I]:** contagem por forma no fechamento; tolerância e aprovação de caixa; `409 VERSION_CONFLICT` na UI; comportamento multiempresa; isolamento entre tenants; performance sob volume; acessibilidade completa e responsividade.

---

## 7. Evidências principais

- Reteste da fila (07/12, pós-fix): `docs/qa/hml-reteste-fila-aprovacoes-2026-12-07-pos-fix.md` — itens 1–7, capturas e IDs.
- Reteste anterior (07/12, pré-fix): `docs/qa/hml-reteste-fila-aprovacoes-2026-12-07.md`.
- Auditoria de 06/12: `docs/qa/hml-auditoria-2026-12-06.md` (caixa, baixa, aprovação, 429, pt-PT).
- Detalhe/baixa: `docs/qa/hml-fin-title-detail-settlement-2026-12-06.md`.
- ADR 0058 §12/§13: superfícies, estados, ações, acessibilidade, bundle e fatias FE.
- `docs/contracts/identity-rbac-admin-v1.md`: ciclo de vida, `record_scope`, convite legado, efeito imediato.
- Capturas da fila: `screenshot-1796654927124.png` (home com Financeiro), `screenshot-1796654944250.png` (fila), `screenshot-1796655037648.png` (aprovado), `screenshot-1796655068128.png` (409), `screenshot-1796655113330.png` (rejeitado), `screenshot-1796655148067.png` (autoaprovação).
