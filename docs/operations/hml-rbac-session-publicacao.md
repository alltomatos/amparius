# Publicação da sessão RBAC e da administração de acessos em hml.amparius.com

Estado: **publicado em 03/12/2026 em `hml.amparius.com`**. Este registro
documenta evidências e rollback. Produção (`app.amparius.com`) não foi tocada.
O rollback está **descrito, não aplicado**.

Referências: contrato [auth-login-v1](../contracts/auth-login-v1.md)
(`user.effectivePermissions`), [guia de usuário de acessos](../userguide/administracao-acessos-rbac.md) (incluído no
candidato), runbook anterior [hml-app-publicacao.md](hml-app-publicacao.md) e
[hml-shadcn-publicacao.md](hml-shadcn-publicacao.md).

## 1. O que foi publicado

| Item | Valor |
| --- | --- |
| Base (`main`) | `0653c56a0ba39ae91170f54ef7461a9a7088b606` (merge com `[skip ci]`) |
| Candidato homologado | `e20d2b5179544df863aec2a6d57a5506cfb0a167` (branch `staging/rbac-session-web`) |
| Relação main × candidato | árvore do merge idêntica à do candidato |
| Imagem da API na VPS | `sha256:6fd17331754047885f902f84e4055a8313a82b4fc83aa30a209092fbf97b6698` |
| Plataforma / usuário / tamanho | `linux/amd64` / `amparius` / 9484018 bytes |
| Frontend | `app-U2BRASS5.js` e `AccessAdmin-6MYG5IR4.js` |
| Migrações | nenhuma; bases em `55` (célula) e `4` (control plane) |
| Edge (Caddy) e `manager.amparius.com` | sem restart nem alteração |
| Actions / CI | não usadas (publicação manual) |

## 2. Evidências

1. Build com `--check`, sem avisos.
2. Imagem na VPS conferida: digest, `linux/amd64`, usuário `amparius`, tamanho
   acima; revisão conferida na imagem ativa.
3. Frontend: `app-U2BRASS5.js` e `AccessAdmin-6MYG5IR4.js` conferidos
   **byte a byte via HTTPS** contra o build do candidato.
4. Sondas HTTP: `/healthz` 200; `/readyz` 200; `GET` de grupos sem sessão 401;
   `/_dev/` 404; `/version` 404.
5. Banco: sem migração; bases em 55/4; papel da aplicação sem superuser e sem
   bypass de RLS (`f`/`f`).
6. Backup antes da troca: `/opt/amparius-staging-backups/rbac-session-e20d2b5-20261203T193741Z`
   (dois dumps + globals; `SHA256SUMS` conferido).
7. Restore isolado do backup + smoke autenticado: **30 PASS / 0 FAIL / 0 SKIP**.
   SHA-256 de baseline e after idênticos:
   `4a78df4f98d7c93200e3a350fd6c6e013a2f7938d93db7f340efc64b424c7044`.
   Recursos descartáveis removidos ao final.

## 3. O que não foi verificado

- O login no ambiente público ficou sem verificação. Os testes autenticados
  (item 7) rodaram na **cópia isolada**.
- O rollback não foi executado.

## 4. Rollback (descrito, não aplicado)

Imagem anterior: `amparius-api:staging-9fd4bed`.

1. API, no diretório Compose `/opt/amparius-staging/deploy/staging`:

   ```sh
   API_IMAGE=amparius-api:staging-9fd4bed docker compose -p staging up -d --no-deps --no-build --pull never api
   ```

   Depois, persistir esse `API_IMAGE` no `.env` **sem exibir o conteúdo** do
   arquivo.
2. Frontend: restaurar **atomicamente** (arquivo temporário + `mv`) o índice
   anterior
   `/opt/amparius-staging-releases/amparius-e20d2b5-95485453-4143-4711-8fcd-afece855c8af/previous-index.html`
   para `/etc/amparius-staging/preview-i18n-27d1c76/app/index.html`. Os bundles
   anteriores foram preservados.
3. Sem restart de Caddy e sem mudança em `manager.amparius.com`.
4. Banco: não há migração a reverter; o backup do item 6 só entra em caso de
   dano de dados, com restore em ambiente isolado primeiro.
5. Verificar: `/healthz` e `/readyz` 200, `GET` de grupos sem sessão 401 e o
   `index.html` servido referenciando o bundle anterior.

## 5. Registro

Documento criado em branch própria `docs/hml-rbac-session-publicacao`, a partir
da `main` `0653c56`. Sem alteração de produto. Sem merge e sem deploy.
