---
help_id: erp-financeiro
title: Módulo Financeiro e abas
locale: pt-BR
version: 4
app: erp-web
module: finance
screen_id: erp.finance
kind: screen
status: published
updated_at: 2026-12-11
keywords: [financeiro, abas, caixa, parcelas, pagamentos, contas]
related: [caixa-sessoes-e-conciliacao, erp-financeiro-parcelas, erp-financeiro-caixa-abrir, erp-financeiro-contas-a-pagar, erp-financeiro-aprovacoes]
---

## Propósito

Apresenta o módulo Financeiro e organiza o trabalho em abas: Caixa/sessões,
Pagamentos, Aprovações, Parcelas, Contas a pagar e Contas a receber.
Caixa/sessões, Aprovações, Parcelas e Contas a pagar estão funcionais;
Pagamentos e Contas a receber são placeholders "em breve" e não fazem chamada
de rede.

## Quando usar

Sempre que o usuário abrir o módulo Financeiro no menu. A aba padrão é a
primeira funcional (Caixa/sessões). Cada aba só carrega dados quando é aberta
pela primeira vez e, com exceção de Aprovações, continua montada depois disso.
Aprovações desmonta ao sair da aba e descarta o motivo digitado; ao voltar,
carrega de novo.

Pré-requisitos: licença do módulo `finance` ativa, permissão de leitura do
financeiro (`finance:read`) e empresa ativa resolvida.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Abas | não | lista de abas com papel `tab` | Caixa/sessões |
| Indicador "em breve" | não (exibição) | nome acessível "Aba, em breve" | Pagamentos, em breve |

## Ações

- **Trocar de aba** — abre a aba escolhida. Voltar a uma aba já visitada
  preserva o estado dela (filtro, página, sessão selecionada); a exceção é
  Aprovações, que desmonta ao sair e perde o motivo digitado.
- **Abrir aba "em breve"** — mostra apenas o painel de indisponibilidade; não
  consulta a API.

## Estados

- `loading`: o painel da aba mostra o esqueleto ou "Carregando…" enquanto a
  primeira consulta acontece.
- `success`: painel da aba montado.
- `empty`: a aba funcional mostra o próprio estado vazio (por exemplo, nenhuma
  sessão de caixa).
- `em breve`: "Esta função ainda não está disponível. Avisaremos quando
  estiver."
- `sem sessão resolvida`: o painel não monta tabela nem consulta; evita cruzar
  dados de empresas.

## Erros

Os erros pertencem à aba aberta e aparecem nela, com botão de nova tentativa.
Não há código de erro próprio da casca do módulo.

## Permissões

Exige licença `finance` e `finance:read`. Escritas do caixa exigem
`finance:write` (`owner`, `admin`, `manager`). A casca do módulo não libera uma
aba por conta própria: a API decide.

## Telas relacionadas

- [caixa-sessoes-e-conciliacao](caixa-sessoes-e-conciliacao.md)
- [erp-financeiro-parcelas](erp-financeiro-parcelas.md)
- [erp-financeiro-contas-a-pagar](erp-financeiro-contas-a-pagar.md)
- [erp-financeiro-aprovacoes](erp-financeiro-aprovacoes.md)
- [erp-financeiro-caixa-abrir](erp-financeiro-caixa-abrir.md)
