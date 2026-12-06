# Publicação em hml do client web `3b87ee7` — detalhe e baixa de título AR/AP

Estado: **publicado em `hml.amparius.com`** com o client web `3b87ee7`
(PR #197), bundle `financeiro-F7EX4XY6.js`. A API **não mudou**: continua
`staging-78cf07d`. Produção (`app.amparius.com`) não foi tocada. Rollback
preservado em `/opt/amparius-staging-releases/web-3b87ee7.TVXkM3`; **não
executado**.

Borda: Caddyfile **ativo** com SHA-256
`239b535a730de4881b0cfc01db1c39cf1d1e075c3e7742891e130c32a4731bdc`; o
Caddyfile **versionado** (PR #198) tem SHA-256
`d5ec52efb23568d2ad8c38f101c53370cee2c7a36285ddf1f4cb870097cd7fef`.

Referências: [parecer do PR #197](../qa/fin-title-detail-screen-pr197-parecer.md),
[parecer do PR #198](../qa/caddy-settlements-edge-pr198-parecer.md),
[parecer do desenho](../qa/fin-title-detail-settlement-screen-parecer.md),
[homologação](../qa/hml-fin-title-detail-settlement-2026-12-06.md) e
[desenho](../design/fin-title-detail-settlement-screen.md).

## 1. Aceite em hml (Testador)

| Item | Resultado |
| --- | --- |
| Detalhe AR e AP com cabeçalho, parcelas e histórico | passou |
| Baixa parcial e total com forma e referência | passou; saldo e histórico atualizam |
| Sobrepagamento | 409 `FINANCE_CONFLICT` com mensagem em pt-BR e saldo atual |
| Duplo clique no confirmar | uma única baixa |
| AP acima do teto | aviso de aprovação com `approval_id`; parcela segue aberta |
| Vínculo com sessão de caixa em dinheiro | passou |
| Paginação do histórico | 20 por vez, "Carregar mais", sem duplicar |
| Foco e Escape no modal | passou |
| Título inexistente | "Título não encontrado" com voltar |
| Usuário sem `finance:write` | 403 genérico do módulo; estado read-only com botão desabilitado **não provado** |
| pt-BR no shell | **falhou**: shell e telas vizinhas ainda em pt-PT |

## 2. Divergência do Caddy (pendência)

O PR #198 foi mergeado em `9261765`, mas **não foi aplicado**. O Caddyfile
versionado diverge do ativo: usa upstream `18080` em vez de `18082` e removeria
`payment-thresholds` e `bootstrap/complete`. A reconciliação fica pendente com
o Especialista CI/CD e Deploy. Até lá, o estado da borda em hml não pode ser
deduzido do arquivo versionado.

## 3. Achados e pendências

- pt-PT residual no shell e telas vizinhas (cartão `HWKqqK7k`).
- `approval_id` do teto não persiste ao sair/recarregar.
- Tooltip visível ausente no botão desabilitado.
- 403 específico da tela não implementado (mensagem genérica do módulo).
- Fila/tela de aprovação segue ausente (`Voqt2GX7`).
- Reconciliação do Caddyfile versionado x ativo (CI/CD).
- Sem ajuda contextual dedicada à tela nova.

## 4. Rollback preservado (não executado)

O diretório `/opt/amparius-staging-releases/web-3b87ee7.TVXkM3` guarda a versão
anterior do web. O rollback não foi executado.
