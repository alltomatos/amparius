# Parecer de homologação — #274 Contas bancárias (FIN-UI-15) — hml, HEAD f9f4a4f

Data: 17/12/2026 (São Paulo). Ambiente: https://hml.amparius.com. Web `app-RAUTJTP6.js` (conforme a tela carregada). Testador de Homologação. Sem commit.

> Sanitização: nos prints, o e-mail real do cabeçalho e o nome real do ator foram substituídos no DOM por `[e-mail mascarado]` / `[ator mascarado]` antes da captura (p08, p10). Os demais prints não mostram e-mail real nem nome do ator. Contas `@example.com` são fictícias. Nenhuma senha/token foi gravada aqui.

## 1. Veredito: APROVADO COM RESSALVAS

Aba, cadastro, validações, duplicidade, idempotência, escopo multiempresa, seletor na baixa, aprovação com conta persistida, retomada com pré-seleção e histórico com nome da conta funcionam. Há uma divergência relevante: **o seletor da baixa abre em "Sem conta" e a baixa sem conta é enviada sem confirmação explícita** (achado 1), contrariando o desenho e o guia. Não bloqueia o módulo, mas deve ser decidido/corrigido.

## 2. Achados de teste

1. **ALTO (decidir/corrigir código) — Baixa "Sem conta" sem confirmação explícita.** Passos: Contas a pagar → título → Baixar parcela → Forma "Transferência bancária" (ou Pix). Esperado (desenho §5.2 l.598 e guia: "havendo contas e nenhuma escolha, aparece 'Selecione uma conta bancária ou escolha baixar sem conta.'"; "Baixar sem conta" explícito): sem escolha o envio é bloqueado. Obtido: o select "Conta bancária" já vem selecionado em "Sem conta" (último item da lista) e "Confirmar baixa" envia POST `/v1/finance/payments` sem `bank_account_id`, sem confirmação (título R$ 350,00, via Pix; reproduzido com cliques reais em outro título). Efeito: baixas sem conta por descuido. Rótulo também diverge: "Sem conta" na baixa nova vs "Baixar sem conta" na retomada. Evidência: p06 (select já em "Sem conta" após escolher Pix) e p07.
2. **MÉDIO — Duplicidade não normaliza pontuação.** `27401-1` (existente) bloqueia como duplicata; `274011` (mesmo número sem hífen) na mesma empresa foi aceito (201, via API autenticada, conta "Conta 274 dup"). O brief pede identificador "normalizado". Hipótese: a normalização só compara texto exato/trim. Verificar regra/contrato.
3. **MÉDIO — Detalhe do pedido de aprovação não mostra a conta escolhida.** O pedido persiste `bank_account_id` (confirmado via GET na API), mas a tela do pedido (Tipo, Valor, Empresa, Referência, Solicitado por/em) não exibe a conta; o aprovador decide sem ver. Evidência: p08.
4. **BAIXO — Texto de orientação não associado ao botão desabilitado.** Com empresa selecionada ≠ ativa, "Nova conta bancária" fica `disabled` (nativo), com a orientação em texto ao lado, mas sem `aria-describedby`. Leitor de tela pode não ler o motivo (hipótese; não testado com leitor). Evidência: p02.
5. **BAIXO — UUID cru no filtro Empresa para usuário sem `context:read`.** `qa.escopo261.b`-like (`teste.filial0712`) vê a opção da Matriz como UUID; aprovador também vê o UUID da Filial. Comportamento já aceito na #272/#295 (fallback), registrado só como lembrete. Evidência: p14.
6. **BAIXO — 400 sem detalhes.** Validações do servidor devolvem `VALIDATION_ERROR` com `details:{}`; a UI mostra uma mensagem única ("Confira os dados informados e o limite do saldo inicial."), sem apontar o campo (ex.: nome com 300 caracteres e data inválida dão a mesma mensagem). Evidência: p03.
7. **BAIXO — Sem edição/inativação (escopo declarado).** Contas de teste erradas não podem ser corrigidas pela UI (o guia diz isso). Registrado como impacto operacional, não defeito.

## 3. Provado em hml (com evidência)

- **Aba Contas bancárias:** presente no Financeiro; empresa A lista "Conta 274 Matriz" (Conta corrente, Banco 001 · Ag. 0274 · Conta 27401-1, R$ 5.000,00, 01/12/2026, Ativa) — p01; empresa B lista "Conta 274 Filial" (27402-2, R$ 2.500,00) com "Nova conta bancária" desabilitado e orientação "Troque a empresa ativa para cadastrar contas nesta empresa." — p02. Filtro mostra "Nome · CNPJ mascarado".
- **Cadastro:** campos obrigatórios (nome, saldo, data) por validação nativa; saldo `-10` → 400 e mensagem "Confira os dados informados e o limite do saldo inicial." (p03); duplicata exata → "Já existe conta bancária com o mesmo banco, agência e número nesta empresa." (p04); conta "Conta 274 QA" (R$ 1.234,56, data futura 15/01/2027) criada, "Conta bancária criada.", lista atualizada (p05).
- **Duplo clique no Salvar:** 1 POST, com `Idempotency-Key`. API: mesma chave+corpo → 200 com mesmo recurso; mesma chave com corpo diferente → 409 `IDEMPOTENCY_CONFLICT`.
- **API (sessão autenticada):** empresa B com B não ativa → 409 `FINANCE_COMPANY_MISMATCH` ("troque para a empresa ativa da sessão"); nome vazio, nome de 300 caracteres, saldo enorme, data 30/02 e tipo inválido → 400; conta sem banco/agência/número e saldo 0 → 201.
- **Seletor na baixa (AP, Pix/Transferência):** lista só contas ativas da Matriz (sem "Conta 274 Filial"); POST inclui `bank_account_id`; baixa gera pedido de aprovação acima do teto (409 → pedido), com `bank_account_id` persistido (GET do pedido) — p07/p08.
- **Aprovação (segundo usuário):** aprovador aprovou; owner foi bloqueado de decidir o próprio pedido ("Você solicitou este pedido e não pode decidi-lo.").
- **Retomada:** "Retomar baixa" com a forma escolhida pré-seleciona "Conta 274 Matriz" (p10); POST com `approval_id` + `bank_account_id`; título Pago; **Histórico de baixas** mostra "Conta 274 Matriz · Banco 001 · Ag. 0274 · Conta 27401-1", sem UUID (p11).
- **Ajuda:** "?" da aba abre guia "Contas bancárias" Versão 1 · 2026-12-17 (p12); "?" do modal abre "Nova conta bancária" Versão 1 · 2026-12-17, foco vai ao botão Fechar, Esc fecha ajuda e depois o modal (p13).
- **Permissões/escopo:** aprovador (sem `finance:write`) vê as contas da Matriz com "Você tem acesso somente para consulta." e sem botão de cadastro (p09); `teste.filial0712` vê só "Conta 274 Filial" e, ao escolher a Matriz, "Seu escopo financeiro não permite consultar as contas desta empresa." + "Tentar novamente", sem dados da Matriz (p14).
- **Regressões mínimas:** Caixa, Pagamentos, Parcelas, Contas a pagar e Contas a receber carregam; Nova conta AP funciona (títulos de R$ 350,00 e R$ 420,00 criados). Único 4xx/5xx visto foram os provocados nos testes (400/409). Nenhum erro JS/CSP/429 reportado pela ferramenta.

## 4. Correlação entre módulos
Funciona: conta → baixa AP → pedido de aprovação → retomada → pagamento → histórico do título com nome da conta. Pendente/inexistente: reflexo em Caixa/Pagamentos (coluna de conta) e na projeção de fluxo não foi conferido.

## 5. Performance
Listas de contas e telas carregaram em ~1–3 s no navegador (medição aproximada por tempo de espera, sem trace de rede). Lista paginada com `limit=50`. Sem lentidão ou 429 observados.

## 6. O que falta para o módulo ficar pronto
- Editar/inativar conta (declarado follow-up): **bloqueante** para operação real (erros de digitação não corrigíveis; sem inativação, o seletor da baixa cresce).
- Mostrar a conta no detalhe do pedido de aprovação (achado 3).
- Confirmar o comportamento de "Sem conta" (achado 1).
- Saldo atual/extrato por conta, conciliação: fora do escopo (guia diz que não há).

## 7. Gaps e atualizações de documentação
- `docs/design/financeiro-274-contas-bancarias.md` l.598 e `docs/userguide/erp-financeiro-contas-bancarias.md` l.57: dizem que sem escolha aparece "Selecione uma conta bancária ou escolha baixar sem conta."; a tela abre em "Sem conta" e não mostra essa mensagem (corrigir código ou documento — decidir).
- Guia usa "Baixar sem conta"; a tela da baixa nova usa "Sem conta".
- Guia `erp-financeiro-contas-bancarias-nova.md` l.53 fala em "mesmo banco, agência e número" sem explicar a normalização (relacionado ao achado 2).

## 8. Não testado ou não provado
- Rejeição de conta inativa/legada (não há como inativar nesta versão).
- 503 simulado/falha de lista, reenvio preservando corpo/chave e escolha; retomada com conta indisponível.
- "Baixar sem conta" explícito em retomada (pedido de R$ 350,00 ficou pendente/sem conta; não repeti a aprovação).
- Baixa em dinheiro, AR com conta, Caixa e Pagamentos exibindo conta.
- Índice de ajuda 55 / 40 páginas e versão da API `f9f4a4f` (só vi as versões dos guias).
- Foco/Tab completo no seletor, 320–375 px, leitor de tela.
- Duas abas simultâneas, sessão expirada, offline.

## 9. Dados criados em hml (mantidos)
Contas na Matriz: "Conta 274 QA", "Conta 274 dup", "Conta 274 Dinheiro QA", "Conta 274 Idem". Títulos AP: "Urna modelo simples 274 - Funerária Aurora" (R$ 350,00, pedido pendente) e "Coroa de flores 274 - Floricultura Girassol" (R$ 420,00, paga). Pedido de R$ 25.000 não criado.

## 10. NEEDS ACTION / NEEDS INPUT
- **Engenheiro Frontend / Líder:** decidir e corrigir o padrão "Sem conta" (achado 1); exibir conta no pedido de aprovação (3).
- **Analista/Backend:** confirmar regra de normalização da duplicidade (2).
- **Documentação e Userguide:** alinhar desenho/guia com a decisão do achado 1.
- **NEEDS EVIDENCE:** versão da API e índice de ajuda em hml (não consegui ler fora do que a tela mostra).

Prints: `docs/qa/evidencias/274-f9f4a4f/` (p01–p14).
