# Ensaio de backup, restore e migrações em cópia descartável (29/11/2026)

Escopo: nada foi alterado em hml no ar. Saídas reais, sem segredos. Executado na VPS de homologação (alias `omniroute`) por script copiado para `/tmp` e removido ao final.

## Backup (somente leitura nas bases do hml)

- Diretório: `/opt/amparius-staging-backups/before-588287f-login.fVKE16yG` (modo 0700, root); arquivos 0600.
- `pg_dump -Fc` de `amparius` e `amparius_control` e `pg_dumpall --globals-only` (papéis).
- Estado de origem: goose célula 35, control 3. Papéis: `amparius` (superusuário administrativo) e `amparius_app` (NOSUPERUSER, sem BYPASSRLS).
- `sha256sum -c`: três arquivos `OK`.

```
25da89c16dbb9448b24f5f8b2352e15f7657fa8a2088b514be115bb2c78c4668  amparius.dump          (336262 B)
d2cf8288d68bbf792774edc6ee09724caae33e32862512eeaa30d7cc51f24ed3  amparius_control.dump  (30877 B)
4593663266c00345ebcf50a05ef4878a9dd72f55192b8f6ed6efd40da1753512  globals.sql            (948 B)
```

## Restore na cópia

- Container `amparius-staging-restoretest` (`postgres:16-alpine`), rede própria `amparius-staging-restoretest-net`, **nenhuma porta publicada**, senha efêmera gerada na hora (arquivo de ambiente 0600 apagado em seguida).
- `pg_restore --exit-on-error` de ambas as bases: `ok`.
- Contagem exata por tabela (`query_to_xml`) origem × cópia: **iguais**. Célula: 65 tabelas, 191 linhas. Control: 12 tabelas, 28 linhas.
- Observação: o primeiro `CREATE DATABASE amparius` falhou porque a imagem já cria a base padrão com o nome do usuário; o restore seguiu sobre ela e as contagens bateram.

## Migrações na cópia (goose v3.24.3, `go run` em `golang:1.24-alpine`, migrations extraídas de 588287f)

- Célula: `status` antes = pendentes 0037–0043 (sem 0036); `up` aplicou 0037, 0038, 0039, 0040, 0041, 0042 e 0043 sem erro; versão 43. Tabelas 65 → 69.
- Control: `status` antes = 0004 pendente; `up` aplicou 0004; versão 4.
- `amparius_app` após migrar: `rolsuper=f`, `rolbypassrls=f`, `rolcanlogin=t`.
- Tabelas do schema `identity` com RLS habilitada (`relrowsecurity=true`): app_user, company, credential_token, establishment, login_audit, onboarding_request, refresh_token, role, tenant, user_company, user_role. `identity.domain_value` (catálogo) sem RLS. `FORCE ROW LEVEL SECURITY` não está ligado em nenhuma (o papel de aplicação não é dono das tabelas, então a RLS vale para ele).
- Saída completa do goose: `ensaio-migracoes-goose-copia.txt` (DSN ocultado).

## Remoção da cópia

`docker rm -f -v` do container, `docker network rm`, diretórios temporários e tarball de migrations removidos. Confirmado: 0 containers e 0 redes `restoretest`, 0 arquivos `/tmp/amparius-*`.

## hml no ar depois do ensaio (inalterado)

Containers `amparius-staging-https`, `staging-api-1`, `-rabbitmq-1`, `-redis-1`, `-postgres-1` com os mesmos tempos de atividade; goose célula 35 e control 3; `https://hml.amparius.com/healthz` 200; `https://hml.amparius.com/login.html` 404 (nada publicado).
