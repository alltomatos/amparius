# Decisões de Ronaldo — estoque e RBAC (01/12/2026)

Registro bruto das 13 respostas dadas na rodada de perguntas do Líder
Amparius, antes da virada em ADR. Serve de fonte para revisão do Analista de
Sistemas; em caso de conflito entre este arquivo e o ADR, o ADR prevalece
porque passou por decisão de modelagem.

## Estoque (7 decisões)

| # | Tema | Decisão |
|---|---|---|
| 1 | Unidade | saldo na unidade base; fator de embalagem na entrada; decimal só para peso/volume |
| 2 | Lote/validade | lote por item (flag), validade obrigatória quando ligada, saída FEFO |
| 3 | Custo | média ponderada móvel (recalculada na entrada) |
| 4 | Entrada | manual com fornecedor `party`, documento/número, data e preço; pronta para XML depois |
| 5 | Saída | manual + ajuste (perda/vencimento), com gancho de evento para consumo por serviço; kit/arranjo automático fica para fatia de floricultura |
| 6 | Depósito e centro de custo | uma loja pode ter mais de um estoque/depósito; cada movimento pode levar centro de custo. Complemento: um mesmo CNPJ pode ter vários centros de custo; centro de custo sempre amarrado ao CNPJ |
| 7 | Saldo insuficiente | online bloqueia; offline permite com marcação e reconciliação depois |

## RBAC (6 decisões)

| # | Tema | Decisão |
|---|---|---|
| 8 | Papéis × grupos | papéis viram grupos-semente; autorização pela permissão efetiva (soma dos grupos), sem migração destrutiva |
| 9 | Granularidade | módulo + ação + loja + registro (ABAC com RLS e escopo no cache do relay) |
| 10 | Administração | owner/admin + grupo "gestor de acessos" (administra usuários/grupos, sem financeiro) |
| 11 | Efeito da mudança | imediato, com sessão derrubada ao remover permissão |
| 12 | Usuário sem grupo | não acessa; login informa "Usuário sem permissão de acesso." |

## Fora de escopo desta rodada

- OIDC/MFA externo e emissão real de NFS-e: adiados até revisão final pré-produção (decisão de 27/11/2026, mantida em 01/12).
- Composição automática de kit/arranjo, conciliação OFX/CNAB, fechamento contábil/SPED, competência/reabertura e `tax_rule`: sem decisão; não implementar.
- Produtos cemitério/floricultura (jazigo, concessão, inventário completo): documentação divergente do código, tratada em auditoria separada.

## ADRs derivados

- ADR 0054 — centro de custo por CNPJ
- ADR 0055 — estoque operacional v1
- ADR 0056 — RBAC por grupos e permissão efetiva
