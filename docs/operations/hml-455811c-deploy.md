# Publicação em hml — `455811c` (FIN-03F, #177)

Estado: **publicado em `hml.amparius.com` em 05/12/2026**. Produção
(`app.amparius.com`) não foi tocada. O rollback está **descrito e preparado, não
aplicado**. Este registro reproduz apenas o que o Especialista CI/CD e Deploy
informou; nada foi inferido.

Referências: pareceres `docs/qa/fin-03f-parecer.md` (FIN-03F) e
`docs/qa/pr-177-caddy-parecer.md` (borda do PR #177), além da
[política de dados simulados em hml](hml-dados-simulados.md) e do
[runbook de publicação](hml-app-publicacao.md).

## 1. O que foi publicado

| Item | Valor |
| --- | --- |
| Commit publicado | `455811c396b8626f7016ae53b169bbe1b4a31c80` (`fix/staging`: libera rotas de teto de aprovação na borda de hml, #177) |
| Base do commit | `1bfeba5` (FIN-03F, #175) |
| Commit anterior na API | `15e4dd8c1b7cae099a58414d9730e0126f0c11b4` (#173) |
| Imagem da API | `sha256:d9cf5654b113369c8be48e4d7c34d59d75eedf97aa150c0cf090e41c6382` |
| Migrações (Goose) | `63` → `64`; entra `0064_finance_approval_permissions_seed.sql` |
| Backup pré-publicação | `/opt/amparius-staging-backups/pre-455811c.qDrtos` (SHA verificado) |
| Restore isolado do backup | OK |
| Borda (Caddy) | `Caddyfile` validado e recarregado via `SIGUSR1` |
| API | nova instância em `18081`; anterior (`15e4dd8`) pronta em loopback `18080` |
| Rollback | `/opt/amparius-staging-backups/pre-455811c.qDrtos/rollback.sh` (sintaxe validada; sem `goose down`) |
| Segredos | nenhum exposto no registro |

## 2. Evidências informadas

1. **Backup**: dump em `pre-455811c.qDrtos`, com SHA-256 conferido.
2. **Restore isolado**: executado com sucesso a partir do backup, antes de
   considerar a publicação concluída.
3. **Sondas de infraestrutura**: `/healthz` 200 e `/readyz` 200; `/_dev/` 404;
   `POST` e `PATCH` de `/v1/finance/payment-thresholds` **sem token** 401 (rota
   montada na API e encaminhada pela borda).
4. **Sessão**: login 200.
5. **Escrita financeira** (dados sintéticos `DEMO-455811c`):

   | Operação | Resultado |
   | --- | --- |
   | Criar teto de aprovação de R$ 500,00 | 201 — ID `01a24783-d0dc-7318-aede-4d141a7f7e44` |
   | Criar títulos | 201 — IDs `01a24783-d2dc-757d-95e0-8f4191e8f6c7` e `01a24783-d67c-73ac-880b-d935b228cefe` |
   | Listar títulos/parcelas | 200 — parcelas `01a24783-d2e4-7311-ae9a-525de5d5900d` e `01a24783-d67e-7f88-aee3-de93bc101ada` |
   | Baixa de R$ 100,00 | 201 — pagamento `01a24783-da7a-74db-a24a-733ff467cf05`, saldo zero |
   | Baixa de R$ 5.000,00 (acima do teto) | 409 `APPROVAL_REQUIRED` — ID `01a24783-dca2-7671-ae06-873d3470f80d`, saldo integral e pago zero |
   | `PATCH` do teto com versão correta | 200 |
   | `PATCH` com versão antiga | 409 `VERSION_CONFLICT` |

## 3. Dados simulados criados

Os registros do item 5 são **exclusivamente sintéticos**, prefixados
`DEMO-455811c`, e **podem permanecer em hml** conforme a
[política de dados simulados](hml-dados-simulados.md): não há obrigação de
limpeza, desde que continuem identificados como sintéticos e sem dado real.

## 4. O que não foi verificado

- **Decisão e rebaixa da aprovação** não foram testadas. A consulta somente
  leitura encontrou **zero outros usuários ativos com `finance:approve_payment`**
  na empresa; sem um segundo usuário com a permissão, o fluxo de aprovar e
  rebaixar a baixa acima do teto ficou sem cenário.
- **Rollback** não foi executado; apenas a sintaxe do script foi validada e a
  API anterior foi deixada pronta em loopback.
- **Rotas de escrita não cobertas por este smoke** (`/v1/parties`, pontos de
  caixa e lotes de conferência) não foram revalidadas nesta publicação. O smoke
  anterior (`37aa5a7`) as havia recebido com 404 na borda; a correção de borda
  do `455811c` tratou das rotas de financeiro, não há evidência nova sobre
  essas três.
- **Correção do `valid_to` inclusivo** no gate de aprovação
  (`approval_repository.go`) continua pendente, conforme o parecer da FIN-03F;
  não foi alterada por esta publicação.

## 5. Rollback (preparado, não aplicado)

1. Executar `/opt/amparius-staging-backups/pre-455811c.qDrtos/rollback.sh`
   (sintaxe já validada; **sem** `goose down`).
2. A API anterior `15e4dd8` está pronta em loopback `18080` para o retorno; o
   rollback não executa `goose down`.
3. Recarregar o Caddy e confirmar: `/healthz` e `/readyz` 200, `/_dev/` 404 e
   `POST`/`PATCH` de `payment-thresholds` voltando ao comportamento anterior.
4. O rollback de banco, se necessário, usa o backup do item 1 em ambiente
   isolado primeiro; não se executa `goose down`.

## 6. Registro

Documento criado na branch própria `docs/hml-455811c-deploy`, empilhada sobre
`origin/docs/hml-dados-simulados` (política de dados simulados ainda pendente de
merge), com base de produto `455811c`. Apenas documentação; sem alteração de
produto, sem merge e sem deploy. A fonte é o relato do Especialista CI/CD e
Deploy de 05/12/2026.
