# Parecer de re-homologação — #274 Contas bancárias (d758bfa) — 17/12/2026

Ambiente: https://hml.amparius.com · web `app-FRE7OL7Z.js` / `app-7592d58e95d5.css` (confirmado no DOM) · ajuda dos guias "Versão 2 · 2026-12-17" (confirmado em tela).
Tenant Amparius Homologação. Empresas: Matriz (A) e Filial (B). Usuários: administrador, aprovador (segundo usuário) e usuário restrito à Filial. PII mascarada nos prints (e-mail do cabeçalho e nome do ator). Sem commit.
Evidências: `docs/qa/evidencias/274-d758bfa/` (p01–p06).

## 1. Veredito: APROVADO COM RESSALVAS

Os três achados da rodada anterior (alto, médio e baixo de acessibilidade) foram corrigidos e provados pela UI. Não há achado novo de severidade média ou alta. Restam ressalvas baixas e itens não provados (seção 6).

## 2. Confirmação dos achados anteriores

| # | Achado anterior (f9f4a4f) | Resultado em d758bfa | Evidência |
|---|---|---|---|
| 1 | ALTO: baixa abria em "Sem conta" e enviava sem escolha | **CORRIGIDO.** Ao abrir a baixa, "Forma de pagamento" vem em "Selecione". Com Pix, "Conta bancária" vem em "Selecione uma conta" e "Baixar sem conta" vem desmarcado. "Confirmar baixa" fica desabilitado. Ao escolher a conta Matriz o botão habilita, e o POST leva `bank_account_id`. Com Dinheiro não há lista de contas, o botão segue desabilitado até marcar "Baixar sem conta" (marcado, habilita; o POST de dinheiro não leva `bank_account_id`). A mensagem "Selecione uma conta bancária ou escolha baixar sem conta." aparece em `role=alert` ao tentar enviar por Enter (o botão desabilitado não dispara). | p03 |
| 2 | MÉDIO: detalhe do pedido não mostrava a conta | **CORRIGIDO.** O detalhe mostra "Conta bancária: Conta 274 Matriz · Banco 001 · Ag. 0274 · Conta 27401-1", sem UUID da conta. O aprovador vê o mesmo. | p04 |
| 3 | BAIXO a11y: orientação não associada ao botão desabilitado | **CORRIGIDO.** Com empresa filtrada diferente da ativa, "Nova conta bancária" fica desabilitado com `aria-describedby="P0-1"`, que aponta para "Troque a empresa ativa para cadastrar contas nesta empresa." | p01 |
| 4 | BAIXO: duplicidade sem normalização de pontuação | **Decisão do Líder aceita** (trim, sem remover pontuação). O guia do modal agora explica isso e o exemplo "27401-1" x "274011" (ver seção 5). Não testei de novo o cadastro duplicado nesta rodada: a duplicata exata e a variante `274011` já existiam como dados da rodada anterior (as duas contas aparecem na lista). | p02 |

## 3. Fluxo ponta a ponta provado nesta rodada

1. Criei o título "Urna modelo luxo 274R - Funerária Aurora" (R$ 480,00, vencimento 20/12/2026) pela UI.
2. Baixa Pix com a conta Matriz: POST `/v1/finance/payments` com `bank_account_id`. Resposta 409 (acima do teto) e pedido de aprovação criado.
3. Aprovações: o solicitante vê "Você solicitou este pedido e não pode decidi-lo." (quatro olhos).
4. O aprovador entrou, abriu o pedido (a conta aparece) e aprovou. Aparecem "Decidido por" e a data.
5. Retomar baixa como solicitante: o pedido e o valor (R$ 480,00) vêm fixados. A forma de pagamento volta em "Selecione". Ao escolher Pix, a **conta Matriz vem pré-selecionada** (p05).
6. O POST de retomada leva `approval_id` e `bank_account_id` e responde 201.
7. O histórico de baixas mostra "Conta 274 Matriz · Banco 001 · Ag. 0274 · Conta 27401-1", sem UUID, e o título passa a baixado.

Dinheiro com título de R$ 85,50 ("Taxa de sepultamento 274R - Cemitério Paz Eterna"): "Baixar sem conta" marcado habilita o botão. O servidor respondeu 409 e criou pedido de aprovação, então dinheiro exige aprovação mesmo em valor baixo. O detalhe desse pedido não mostra o campo Conta bancária (sem conta escolhida). O pedido ficou pendente em hml.

## 4. Achados novos (todos baixos)

1. **BAIXO — Pedido sem conta não indica isso.** No detalhe do pedido de dinheiro ("Baixar sem conta") o campo Conta bancária some. Esperado: "Sem conta" explícito, para o aprovador saber que foi decisão consciente. Tela: Aprovações > Ver detalhe.
2. **BAIXO — Referência mostra UUID da parcela cru** no detalhe do pedido e a retomada mostra o UUID do pedido. É identificador técnico, mas sem tradução em texto (ex.: "Parcela 1 do título #01a28261"). Hipótese de melhoria, não defeito de contrato.
3. **BAIXO — Painel de ajuda com tabelas cortadas.** A tabela de erros do guia "Nova conta bancária" tem rolagem horizontal (`overflow-x: auto`, 384 px de conteúdo para 353 px visíveis) e o texto aparece cortado na borda direita (p02), sem indício de rolagem. Medido em 1265 px de largura.
4. **BAIXO (já conhecido) — UUID cru no filtro Empresa** para usuário sem `context:read` (p06). Comportamento já aceito (CNPJ mascarado/follow-up P2 0vjyQwd8).
5. **BAIXO (já conhecido) — Erro 400 sem detalhe de campo** (da rodada anterior; não reexecutado).

## 5. Ajuda v2 (conferida em tela)

- **Aba Contas bancárias** (Versão 2 · 2026-12-17): descreve baixa com escolha explícita ("Nada vem marcado por padrão", botão desabilitado até a escolha, vale para baixa nova, retomada e dinheiro), lista indisponível exigindo nova escolha, conta guardada no pedido de aprovação, "Conta indisponível" no detalhe e no histórico, e a retomada com a conta pré-selecionada só se ainda ativa. Bate com o comportamento provado, exceto "Conta indisponível" e o aviso "A conta escolhida na solicitação não está mais disponível" (não provados).
- **Modal Nova conta bancária** (Versão 2): inclui a nota de duplicidade com "27401-1" e "274011" tratadas como diferentes. Bate com a decisão do Líder.
- Esc fecha a ajuda e devolve o foco ao botão "Abrir ajuda desta tela". Esc também fecha o painel de ajuda que fica sobre o modal.
- O índice 56 / "40 páginas" não é visível na UI: não provado.

## 6. Não testado ou não provado

- Conta inativa ou legada na baixa e na retomada ("A conta escolhida … não está mais disponível"): a versão não permite inativar.
- Falha de lista/503 e reenvio preservando a escolha.
- "Baixar sem conta" na **retomada** de uma aprovação (o pedido de dinheiro de R$ 85,50 ficou pendente: não decidi nem retomei).
- "Conta indisponível" (usuário sem acesso à conta) no detalhe do pedido e no histórico.
- Contas a receber (AR) com conta; reflexo em Caixa e Pagamentos.
- Versão da API (`/version` d758bfa) e índice 56 da ajuda: não consigo ler pela UI.
- Largura 320–375 px, leitor de tela, duas abas, offline.
- Reteste de cadastro duplicado, saldo negativo, data futura e idempotência: dependo da rodada f9f4a4f, não reexecutei.

## 7. O que falta para o módulo ficar pronto (observado × inferido)

Observado:
- Não há editar nem inativar conta (declarado no guia). Impacto: conta digitada errada não se corrige. Não bloqueia a #274; é lacuna do módulo.
- Aprovações demora a carregar (cerca de 3 s na primeira abertura) e Parcelas também (3,0 s; follow-up já aberto bDGDAYES). As demais abas ficaram em cerca de 0,8–1,0 s.
- Dinheiro exige sempre aprovação, mesmo para R$ 85,50. Pode ser política, mas o guia da baixa não explica o motivo.

Inferido (hipótese): conciliação, extrato e transferência entre contas dependem de OFX/CNAB, adiados pelo Ronaldo.

## 8. Correlação entre módulos

Funcionam: conta bancária → baixa AP → aprovação → retomada → histórico do título (nome da conta). A conta persistida no pedido volta pré-selecionada. Escopo por empresa e filtro Empresa respeitados (usuário da Filial recebe 403 e a mensagem "Seu escopo financeiro não permite consultar as contas desta empresa.", p06). Não provado: reflexo em Caixa, Pagamentos e relatórios.

## 9. Performance e regressões

Tempos medidos no navegador (cliques nas abas, `Carregando…` até sumir): Caixa 0,78 s; Pagamentos 1,02 s; Parcelas 3,06 s; Contas a receber 0,77 s; Contas a pagar 0,78 s; Contas bancárias 0,77 s. 10 requisições na sequência, todas 200/201. Sem erro JS nem violação de CSP capturados. O único 4xx foi o 403 esperado do usuário da Filial. Hipótese para Parcelas e Aprovações: consulta sem índice ou carregamento sequencial de empresas (`/v1/companies`) antes da lista.

## 10. Documentação

- Guias v2 batem com a tela nos pontos provados (seção 5).
- DOC desatualizada: nenhuma encontrada nesta rodada. Os trechos de `docs/design/financeiro-274-contas-bancarias.md` e do guia sobre "Sem conta" explícito agora coincidem com a tela.
- DOC AUSENTE (baixo): o guia não diz que dinheiro sempre gera pedido de aprovação, nem que o detalhe do pedido omite a conta quando foi "sem conta".

## 11. Dados criados em hml (mantidos)

- Título "Urna modelo luxo 274R - Funerária Aurora" (R$ 480,00, baixado com Pix na conta Matriz, aprovado pelo aprovador de teste).
- Título "Taxa de sepultamento 274R - Cemitério Paz Eterna" (R$ 85,50) com pedido de aprovação pendente (dinheiro, sem conta).
- Nenhum usuário novo foi criado. Dados anteriores intactos.

## 12. NEEDS

- NEEDS EVIDENCE (Líder / Especialista CI/CD): `/version` da API e índice 56 da ajuda em hml, que não aparecem na UI.
- NEEDS INPUT (Líder): dinheiro sempre exigir aprovação é regra de negócio? Se for, a ajuda deveria dizer.
