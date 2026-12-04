# Pendências documentais — fatia 1 (04/12/2026)

Auditoria factual de consistência entre ADRs, AGENTS.md, migrations e código.
Nenhum código nem migration foi alterado.

## Corrigido nesta fatia

| Arquivo | O que estava desatualizado | Evidência |
| --- | --- | --- |
| `AGENTS.md` §1 | Lista de módulos sem `inventory` | `ls internal/modules` lista `inventory` |
| `docs/adr/0007-entitlement-licenca.md` | Status "proposto" | Seções "Implementação (ENT-01B/ENT-01C)" e `internal/modules/entitlement` |
| `docs/adr/0009-outbox-dispatch.md` | Status "proposto" | `internal/modules/outbox` (dispatcher, worker, testes de atomicidade) e critério OUT-01B |
| `docs/adr/0055-estoque-operacional-v1.md` | Comentário dizia que a constraint `cost_center_tenant_company_id_uq` entra na migration 0047 | A constraint está em `migrations/0048_inventory_schema.sql` (linhas 15 e 366), não na 0047 |

## Pendente de decisão futura (bloqueado, não editado)

Decisão de Ronaldo: NFS-e e OIDC/MFA ficam para depois.

- ADR 0010 (NFS-e nacional, status "proposto"), ADR 0002, ARCHITECTURE §7.3 e
  PRD J2/RF-032 podem divergir entre si e do que foi implementado (ADR 0024
  consta "aceito e implementado"; ADRs 0011, 0015, 0031 tratam o leiaute).
  A regra fiscal não foi decidida nem estimada aqui.
- Reavaliar quando a decisão sobre NFS-e/OIDC/MFA for tomada.

## Não confirmados (status mantido)

- ADR 0008 (IA/quota): sem código correspondente; segue "proposto".
- ADR 0046 (relay HTTP rustls): "proposto"; não verificado no workspace Rust.
- ADR 0049 (i18n): "proposto", mas existe `migrations/0046_identity_app_user_locale.sql`; implementação parcial não confirmada.
- ADR 0044: "implementado no worktree da issue #78"; falta confirmar merge.
- ADR 0054/0056: "aceito"; implementação existe (migrations 0047/0054, 0049–0056) mas o status "implementado" exige confirmação do dono.
