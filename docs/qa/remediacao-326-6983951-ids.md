# Remediação #326 (`6983951`) — IDs das 4 parcelas e 4 títulos recalculados

Data da execução: 15/12/2026 (UTC 16:42). Commit dos scripts: `6983951`.
Tenant principal para conferência na tela: **`01a24a90-c882-7f4c-aeaf-29d39a526603`** (DEMO Smoke 186).
Backup pré-aplicação: `/opt/amparius-staging-backups/pre-326-6983951-20261215T164120Z/finance_title_installment.dump` (34.082 B, sha256 `5ef5209771f2b58a8eddc4a4c3045b1636e8db908f230d3b9905127e9d21edb8`).

## Acesso de teste ao tenant `01a24a90` (DEMO Smoke 186)

- **E-mail:** `testador.ficticio326@example.com`
- **Usuário:** `01a27ab6-3666-7660-a602-296649a86b9c` (nome `FICTICIO Testador 326`, status `active`, `finance_scope=global`)
- **Empresa:** `01a24a90-c892-7876-9577-cb6141a1e512` (DEMO Smoke 186 Empresa)
- **Grupo:** `DEMO Smoke 186 writer` (`01a24a91-53c3-7073-8ce5-35136b7e8a0a`), permissões efetivas `finance:read` e `finance:write`
- **Credencial na VPS:** `/root/.amparius-testador326.cred` (0600; senha fora do chat). URL de acesso: `https://hml.amparius.com/app`
- **Validação pela borda:** `POST /v1/auth/login` 200 com `companyId=01a24a90-c892-7876-9577-cb6141a1e512` e permissões `finance:read`/`finance:write`; `GET /v1/finance/installments?due_from=2026-12-06&due_to=2026-12-06&limit=100` 200 com 11 itens; `GET /v1/finance/titles?limit=100` 200 com 11 itens, incluindo os 2 títulos alvo abaixo como `paid`.

## Parcelas recalculadas (4)

Fonte: log real da aplicação (`dry_run=false`, `amparius_app`) e conferência pós-commit.

| Tenant | Parcela (`resource_id`) | Título (`title_id`) | Status antes → depois | Versão antes → depois | `updated_at` antes | `updated_at` depois (persistido) | Valor (R$) |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `01a22c81-1252-7e43-bb12-d82b415917f4` | `01a24b8f-f0b7-70a1-aa40-04095d7175a0` | `01a24b8f-f0ab-7fd4-8cef-815405151913` | `open` → `partially_paid` | 1 → 2 | 2026-12-06 13:34:14.172991+00 | 2026-12-15 16:42:03.79443+00 | 2.425,00 |
| `01a22c81-1252-7e43-bb12-d82b415917f4` | `01a24b8f-f0bc-7673-911c-1a778d089743` | `01a24b8f-f0ab-7fd4-8cef-815405151913` | `open` → `partially_paid` | 1 → 2 | 2026-12-06 13:34:14.172991+00 | 2026-12-15 16:42:03.79443+00 | 2.425,00 |
| `01a24a90-c882-7f4c-aeaf-29d39a526603` | `01a24b59-53ee-7b4f-a2c9-a6a04dcd6e1c` | `01a24b59-53e4-7138-8c1e-4cd8a22e7114` | `open` → `paid` | 1 → 2 | 2026-12-06 12:34:35.102916+00 | 2026-12-15 16:42:11.397852+00 | 1,00 |
| `01a24a90-c882-7f4c-aeaf-29d39a526603` | `01a24b59-d59d-7362-807d-17113dbcbefd` | `01a24b59-d596-7d0c-bb33-0f4403ce9112` | `open` → `paid` | 1 → 2 | 2026-12-06 12:35:08.305647+00 | 2026-12-15 16:42:11.397852+00 | 1,00 |

## Títulos recalculados (4)

| Tenant | Título (`resource_id`) | Status antes → depois | Versão antes → depois | `updated_at` antes | `updated_at` depois (persistido) | Parcelas | Valor (R$) | Principal não cancelado | Principal pago líquido | Saldo principal | Ação |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `01a22c81-1252-7e43-bb12-d82b415917f4` | `01a24b8f-f0ab-7fd4-8cef-815405151913` | `open` → `partially_paid` | 1 → 2 | 2026-12-06 13:34:14.172991+00 | 2026-12-15 16:42:03.79443+00 | 2 | 4.850,00 | 4.850,00 | 360,00 | 4.490,00 | A.2 recalcular status do título |
| `01a22c81-1252-7e43-bb12-d82b415917f4` | `01a26631-14c9-7e36-aefe-ac5c37abd604` | `paid` → `open` | 1 → 2 | 2026-12-11 17:40:22.344705+00 | 2026-12-15 16:42:03.79443+00 | 1 | 320,00 | 320,00 | 0,00 | 320,00 | A.2 recalcular status do título |
| `01a24a90-c882-7f4c-aeaf-29d39a526603` | `01a24b59-53e4-7138-8c1e-4cd8a22e7114` | `open` → `paid` | 1 → 2 | 2026-12-06 12:34:35.102916+00 | 2026-12-15 16:42:11.397852+00 | 1 | 1,00 | 1,00 | 1,00 | 0,00 | A.2 recalcular status do título |
| `01a24a90-c882-7f4c-aeaf-29d39a526603` | `01a24b59-d596-7d0c-bb33-0f4403ce9112` | `open` → `paid` | 1 → 2 | 2026-12-06 12:35:08.305647+00 | 2026-12-15 16:42:11.397852+00 | 1 | 1,00 | 1,00 | 1,00 | 0,00 | A.2 recalcular status do título |

## Rastreabilidade nos logs reais

No `dry_run=true` os planos já mostravam exatamente as mesmas transições `open→partially_paid`/`paid→open` (tenant `01a22c81`) e `open→paid` (tenant `01a24a90`); os `updated_at_depois` do dry-run diferem apenas no instante da simulação. O bloco pós-commit de cada `dry_run=false` confirma `status_persistido_pos_commit = status_planejado` e `version_persistida_pos_commit = version_planejada` para as 8 linhas.

- `/opt/amparius-staging-releases/remediation-326-6983951/run/apply_01a22c81-1252-7e43-bb12-d82b415917f4.txt` — sha256 `d6d39bd516df9fc029cc079e9f26a2019c98366dcf4f7f4e67d333c7b4f73040`
- `/opt/amparius-staging-releases/remediation-326-6983951/run/apply_01a24a90-c882-7f4c-aeaf-29d39a526603.txt` — sha256 `dd372fd911c1d28b0907a35539f4187d72b573c7b6c8c86a39d74de059567ae3`
- `/opt/amparius-staging-releases/remediation-326-6983951/run/dry1_01a22c81-1252-7e43-bb12-d82b415917f4.txt` — sha256 `5be24c2d81a7162df3b3490c81b81c2c15ab242f25d1a952e000467e6fab4cbb`
- `/opt/amparius-staging-releases/remediation-326-6983951/run/dry1_01a24a90-c882-7f4c-aeaf-29d39a526603.txt` — sha256 `9d0d6f8aed2c45452e53f4cb5b95ba213f5480306a2f16b1142abf5377b1a9cb`

Observação: além dessas 4 parcelas recalculadas, o mesmo `apply` criou 17 parcelas novas (`INSERT 17`) nos 17 títulos sem parcela `open` do tenant `01a22c81` (caso B.1); nenhum título virou cancelamento por falta de lastro.
