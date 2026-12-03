# Publicação do rebuild shadcn do client web em hml (01/12/2026)

Estado: **publicado em `https://hml.amparius.com/` e verificado por HTTPS**.
Este runbook cobre as fatias 1–4 do rebuild (ADR 0052), os tetos de bundle, a
tabela de títulos do Financeiro, o `party_name` aditivo, a CSP com hash do
Radix Select e o rollback da publicação. **Não houve teste com login real
nesta rodada** — ver §9.

Referências: branch de deploy `ops/hml-shadcn-party-name`, commit `01ce119`
(client web `71c37e6`, backend `7aa0e3e`, hash de CSP); ADR 0052 (na branch de
deploy, ainda não na `main`); [ADR 0051](../adr/0051-raiz-do-subdominio-serve-client-web.md)
(raiz do subdomínio serve o client web); runbook anterior:
[hml-app-publicacao.md](hml-app-publicacao.md).

## 1. O que está no ar

| Item | Valor |
| --- | --- |
| Client web | `https://hml.amparius.com/` (raiz, sem `/app` na URL) |
| Caminho antigo | `/app` e `/app/*` → `308` para `/` |
| Login | tela nova em shadcn: marca à esquerda, cartão à direita |
| Login legado | `https://hml.amparius.com/login.html` segue publicado (rollback) |
| Commit publicado | `01ce119` (branch `ops/hml-shadcn-party-name`) |
| API | imagem construída para o commit `01ce119` (nome no registro do deploy); rollback para `amparius-api:staging-previous-e4d13cf` |
| Migrações | **nenhuma** nesta publicação (schema inalterado desde a 0045) |
| Edge | `amparius-staging-https`; contêiner anterior guardado como `amparius-staging-https-pre-01ce119` |
| Control plane | `manager.amparius.com` intocado (mesma CSP, sem `/app`) |

### Fatias entregues

| Fatia | Conteúdo |
| --- | --- |
| 1 | Fundação shadcn/Tailwind v4/preact/compat e login (CW-01) |
| 2 | Home e menu de ícones com `lucide-preact` (CW-02/CW-05/CW-06) |
| 3 | Shell autenticado (`AppShell`), empresa ativa, preferência de navegação |
| 4 | Tabela de títulos do Financeiro (TanStack Table + Query) e `party_name` na API |

Regras de navegação que **não** mudaram: visibilidade decidida pelo servidor
(`GET /v1/users/me/visible-modules`, licença × papel), módulo sem acesso
ausente (nunca cinza), abas sem contrato em "em breve" sem chamada de rede e
preferência topo × sidebar gravada no servidor.

## 2. Rotas e borda

O `Caddyfile` da publicação está no commit `01ce119`
([`deploy/staging/Caddyfile`](../../deploy/staging/Caddyfile)).

| Caminho | Método | Comportamento |
| --- | --- | --- |
| `/`, `/index.html`, `/config.js`, `/bfcache-reload.js` | GET/HEAD | client web; `Cache-Control: no-store`; CSP com hash do Select |
| `/dist/*` | GET/HEAD | assets com hash de conteúdo; `Cache-Control: public, max-age=31536000, immutable`; mesma CSP |
| `/app`, `/app/*` | qualquer | `308` para `/` |
| `/login.html`, `/login.js`, `/auth*.js`, `/company-switch*.js`, `/client-api.js`, `/styles.css`, `/staging.css`, `/assets/brand/amparius-logo.svg` | GET/HEAD | caminho de rollback do login legado; CSP com `'unsafe-inline'` em `style-src` |
| `POST /v1/auth/{login,refresh,logout}`, `GET /v1/companies`, `GET /v1/users/me/visible-modules`, `GET/PUT /v1/users/me/ui-preference` | conforme | proxy para `127.0.0.1:18080` |
| `GET /v1/finance/cash-sessions`, `GET /v1/finance/titles` | GET | proxy, `Cache-Control: no-store` |
| `GET /v1/finance/titles/{id}` e qualquer `POST` de finance | qualquer | **404** (detalhe/escrita fora desta fatia) |
| `/_dev/*`, `/v1/context`, `/painel/` | qualquer | 404 |
| `manager.amparius.com` | — | inalterado; `/app/` 404 |

`index.html` não é versionado: o build gera a partir de
`index.html.template` e injeta os nomes com hash de `app-<hash>.js` e
`app-<hash>.css`. `bfcache-reload.js` recarrega a página quando o navegador
reexibe uma versão em bfcache depois de um deploy novo.

## 3. Build, empacotamento e tetos

```sh
cd web/staging/app
npm ci
npm test        # node --test + vitest (componentes)
npm run build   # Tailwind + esbuild + gate de bundle + checagem do CSP do Select
cd ../../..
sh deploy/staging/prepare-preview.sh /caminho/absoluto/vazio
```

O build:

1. compila `src/styles.css` com o Tailwind v4 CLI para um intermediário fora de
   `dist/`;
2. gera o bundle esbuild com o bloco de alias de `preact/compat` e o plugin
   `@/*`;
3. grava `dist/app-<hash>.js` / `dist/app-<hash>.css` e os chunks com hash no
   nome; **sem sourcemap** e sem `//# sourceMappingURL`;
4. mede os fluxos contra `web/staging/app/budgets.json` (na branch de deploy; ainda
   não na `main`) e **falha o build** acima do teto;
5. confere que o hash do style do `@radix-ui/react-select` instalado é o mesmo
   declarado no `Caddyfile` (§6).

Tetos e medidos nesta publicação (gzip, KB decimal = 1000 bytes):

| Fluxo | Medido | Teto | Folga |
| --- | --- | --- | --- |
| `app` (login, com CSS) | **34,2 KB** | 36 KB | 1,8 KB |
| `home-app` (pós-login, só JS) | **34,5 KB** | 40 KB | 5,5 KB |
| `financeiro` (pior caso de módulo) | **58,9 KB** | 120 KB | 61,1 KB |
| CSS compartilhado | **7,4 KB** | 11 KB | 3,6 KB |

`home-app` não soma o CSS porque o arquivo é o mesmo já baixado no login e tem
teto próprio.

`prepare-preview.sh` passou a aceitar os nomes com hash: procura
`dist/app-*.js` e `dist/app-*.css` por glob, exige que o `index.html` gerado
referencie os dois, copia `bfcache-reload.js` e mantém os quatro scripts
clássicos reaproveitados. Nenhum `.env` vai para a prévia.

Evidência local (01/12/2026, Node 22.22.3, no commit `01ce119`):

```text
npm test  -> 37 testes node + 57 testes vitest, todos pass
npm run build -> Gate de bundle: OK
  app 34.2/36.0 | home-app 34.5/40.0 | financeiro 58.9/120.0 | CSS 7.4/11.0
  entry: app-ZJTIGQP7.js / app-21a29eec2aca.css
  CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
prepare-preview.sh -> exit 0; app/ com index.html, config.js, bfcache-reload.js, 4 scripts, 18 arquivos em dist/
  0 arquivos .map | 0 sourceMappingURL
```

## 4. Financeiro: tabela de títulos (fatia 4)

A aba **Parcelas** deixou de ser lista simples e passou a ser tabela com
TanStack Table + Query, **somente leitura**:

- colunas: **Vencimento**, **Descrição**, **Contraparte**, **Situação**,
  **Valor** (BRL, a partir de `amount_cents`);
- situação traduzida: `open` → Em aberto; `partially_paid` → Parcial; `paid` →
  Baixado; `cancelled` → Cancelado;
- 10 linhas por página, paginação por **cursor do servidor**: **Anterior** e
  **Próxima**; a próxima só habilita se veio `next_cursor`;
- `limit` enviado é o `pageSize` real da tabela (10), não mais 50 fixo;
- a `queryKey` inclui **tenant e usuário**, e a troca de empresa cancela e
  limpa o cache antes de mostrar a nova empresa;
- estados: esqueleto enquanto carrega, "Não foi possível carregar os títulos."
  com **Tentar novamente**, e "Nenhum título para os filtros escolhidos.".

A rota exposta na borda é só `GET /v1/finance/titles`; o detalhe
(`GET /v1/finance/titles/{id}`) continua 404 no edge, então não há ação de
abrir linha. A aba **Caixa/sessões** continua como lista de sessões; abrir e
fechar caixa (`POST /v1/finance/cash-sessions`) seguem fora do client web.

## 5. `party_name` aditivo e nullable

`GET /v1/finance/titles` (lista) e `GET /v1/finance/titles/{id}` (detalhe)
passam a devolver `party_name`:

- resolvido por `LEFT JOIN party.party` com
  `p.tenant_id = t.tenant_id AND p.id = t.party_id` — nome de parte do **mesmo
  tenant**, sob RLS;
- `null` quando `party_id` é nulo ou a parte não resolve;
- campo **aditivo**: clientes que ignoram campos desconhecidos continuam
  funcionando; nenhum campo existente mudou.

O contrato foi atualizado em
[`docs/contracts/finance-titles-payments-v1.md`](../contracts/finance-titles-payments-v1.md).
A tabela mostra o nome; quando a API devolve `null`, a coluna Contraparte
exibe **"Contraparte não resolvida"** em vez de inventar um nome ou mostrar
apenas `-`.

Cobertura no código: teste de integração do detalhe com nome resolvido, parte
ausente e isolamento entre tenants, além de listagem e detalhe concordarem
para o mesmo título. **Não houve prova ao vivo do campo** (§9).

## 6. CSP do Radix Select

O `@radix-ui/react-select@2.4.1` injeta uma `<style>` em runtime com o CSS do
viewport. Para manter `style-src` sem `'unsafe-inline'`, o edge libera apenas o
hash dessa string. **Nesta fatia nenhuma tela renderiza o Select do Radix** (o
seletor de empresa é um `<select>` nativo); o hash fica preparado para o
componente e o build valida o pacote instalado.

```text
default-src 'none'; script-src 'self'; img-src 'self';
style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=';
connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'
```

- O hash vale para as duas superfícies do client web: `/` e `/dist/*`.
- `manager.amparius.com` **não** mudou: continua
  `style-src 'self' 'unsafe-inline'` (o painel desenha o medidor com
  `style="width:N%"`) e `connect-src 'none'`.
- `npm run build` lê o pacote instalado, extrai a string
  `[data-radix-select-viewport]`, calcula o SHA-256 e **falha** se divergir do
  hash do `Caddyfile`; o Caddyfile nunca é reescrito pelo build.

Validar:

```sh
curl -sSI https://hml.amparius.com/ | grep -i content-security-policy
curl -sSI https://manager.amparius.com/ | grep -i content-security-policy
```

## 7. Verificação pós-deploy

Checagem por HTTPS em 01/12/2026, 10:25 (America/Fortaleza, 13:25 UTC).
Coluna "observado" é o resultado real desta auditoria.

| Verificação | Comando | Esperado | Observado |
| --- | --- | --- | --- |
| Raiz serve o client web | `curl -o /dev/null -w '%{http_code}' https://hml.amparius.com/` | 200 | 200 |
| `/app` redireciona | `curl -o /dev/null -w '%{http_code} %{redirect_url}' https://hml.amparius.com/app` | 308 + `/` | 308 + `https://hml.amparius.com/` |
| `/app/` redireciona | idem para `/app/` | 308 + `/` | 308 + `https://hml.amparius.com/` |
| `index.html` | `.../index.html` | 200, `no-store` | 200 |
| Bundle publicado | `.../dist/app-ZJTIGQP7.js` | 200, `immutable` | 200, `public, max-age=31536000, immutable` |
| CSS publicado | `.../dist/app-21a29eec2aca.css` | 200, `immutable` | 200, idem |
| Sourcemap | `.../dist/app-ZJTIGQP7.js.map` e `grep sourceMappingURL` | 404 e 0 | 404 e 0 |
| bfcache | `.../bfcache-reload.js` | 200 | 200 |
| CSP da raiz | cabeçalho de `/` | hash do Select, sem `unsafe-inline` | igual |
| CSP do manager | cabeçalho de `manager.amparius.com/` | `unsafe-inline`, `connect-src 'none'` | igual |
| Títulos sem token | `.../v1/finance/titles` | 401, `no-store` | 401, `AUTHENTICATION_REQUIRED` |
| Detalhe de título | `.../v1/finance/titles/<uuid>` | 404 | 404 |
| Módulos visíveis sem token | `.../v1/users/me/visible-modules` | 401 | 401 |
| Preferência sem token | `.../v1/users/me/ui-preference` | 401 | 401 |
| Dev fechado | `.../_dev/` | 404 | 404 |
| Contexto fechado | `.../v1/context` | 404 | 404 |
| Login legado | `.../login.html` | 200 | 200 |
| Manager sem `/app` | `https://manager.amparius.com/app/` | 404 | 404 |

O bundle publicado tem 6 chunks referenciados pelo `app.js`; todos são servidos
da mesma origem e obedecem à CSP acima.

## 8. Rollback

Sem migração nova: o rollback é de aplicação, não de schema.

### 8.1 API

```sh
# no /opt/amparius-staging; cópia do .env antes da publicação:
# /root/amparius-staging.env.bak-01ce119
API_IMAGE=amparius-api:staging-previous-e4d13cf \
  docker compose --env-file .env up -d --no-deps api
```

Imagem mais antiga disponível: `amparius-api:staging-4192442`. Confirme
`/readyz` 200 depois da troca.

### 8.2 Edge

```sh
docker stop amparius-staging-https
docker rm amparius-staging-https
docker rename amparius-staging-https-pre-01ce119 amparius-staging-https
docker start amparius-staging-https
```

O contêiner anterior mantém `Caddyfile` e prévia da revisão anterior. Depois de
subir, repita a verificação de §7 (raiz, `/app`, CSP, manager).

## 9. Pendências (P2) e o que não foi verificado

**Não houve teste com login real na rodada do commit `01ce119`.**
As lacunas abaixo descrevem a evidência daquela publicação. A rotação da
senha do owner foi adiada por decisão de Ronaldo. Para a validação posterior
da I18N-01C, consulte o [runbook dessa publicação](hml-i18n-01c.md).

1. **`party_name` ao vivo** — o campo está coberto por teste de integração,
   mas não foi visto em uma resposta real autenticada de hml.
2. **Console do navegador** — não foi inspecionado após o login; não há prova
   de zero erro de console na tela autenticada.
3. **Abertura do Select (Radix)** — o pacote e o hash de CSP existem, mas
   nenhuma tela publicada renderiza um Select nesta fatia (o seletor de empresa
   é `<select>` nativo). A abertura em navegador real não foi testada; quando o
   componente entrar em tela, o hash já está validado pelo build.

Higiene encontrada na auditoria (corrigir em fatia de código/deploy, não neste
runbook):

- **Comentário órfão no `Caddyfile` da branch de deploy:** a troca da linha de
  CSP deixou `# <style>, style= nem element.style).` solto, começando com
  `<style>`, logo abaixo do comentário novo (commit `01ce119`, bloco
  `hml.amparius.com`). O texto deve ser fundido na frase anterior; não foi
  alterado aqui para não mexer em `deploy/` depois do deploy.
- **Comentário desatualizado em `TitlesTable.jsx`:** ainda diz que o contrato
  "só devolve `party_id`, nunca `party_name`". O backend passou a devolver o
  campo nesta publicação; o comentário e o fallback "Contraparte não
  resolvida" precisam ser revistos na próxima fatia de código.
- **Texto da preferência de navegação:** a tela diz "Vale para o seu usuário
  nesta empresa", mas a tabela é `(tenant_id, user_id)` — a preferência é do
  usuário no grupo econômico. O guia do usuário registra o comportamento real;
  alinhar a cópia é ajuste de UI.

Também não verificado nesta auditoria:

- acesso à VPS (`caddy validate`, nomes de imagem, cópia do `.env`): os dados
  de rollback vêm do registro do deploy;
- comportamento em produção (`app.amparius.com`), que segue fora de escopo.

## 10. Evidências

Executado em 01/12/2026, no worktree do commit `01ce119` e por HTTPS público:

```text
git log -1 --oneline            -> 01ce119 ops(staging): hash de style-src do Radix Select...
npm ci                          -> 378 pacotes
npm test                        -> node 37 pass / vitest 57 pass
npm run build                   -> Gate de bundle: OK
  app 34.2/36.0 | home-app 34.5/40.0 | financeiro 58.9/120.0 | CSS 7.4/11.0
  entry app-ZJTIGQP7.js / app-21a29eec2aca.css
  CSP Select sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=
prepare-preview.sh              -> exit 0; 0 .map; 0 sourceMappingURL; 18 arquivos em dist/
curl: raiz 200; /app 308 -> /; /app/ 308 -> /; index 200; bundle 200 immutable;
  CSS 200 immutable; .map 404; bfcache 200; titles 401 no-store; detail 404;
  visible-modules 401; ui-preference 401; _dev/ 404; /v1/context 404;
  manager /app/ 404; CSP / com hash; CSP manager com unsafe-inline e connect-src 'none'
```

O `Caddyfile` e o backend foram lidos do commit `01ce119`; a validação na VPS e
a execução do deploy pertencem ao registro do deploy.
