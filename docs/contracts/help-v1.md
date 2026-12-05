# Contrato HTTP de ajuda contextual v1

Status: implementado em 04/12/2026 (HELP-01B, backend Go da ajuda
contextual, ADR 0057 §6).

Base: `/v1`. As três rotas exigem `Authorization: Bearer <token>` e são
montadas como rotas de autosserviço (`http.AuthenticatedRoute` na lista
`SelfServiceRoutes`, `RequireAuthenticated`), **sem** `Permission` de
negócio: conteúdo de ajuda é global do produto, igual para todo tenant, sem
`tenant_id`, sem tabela e sem migration. Autenticação aqui é uniformidade de
contrato `/v1`, auditoria de acesso e rate limit — **não** é controle de
confidencialidade: o mesmo texto é publicado nos artefatos estáticos do
client web e do control plane. `Allows`/`EffectivePermission` não são
exercitados pelo gate nestas rotas (ADR 0057 §6.5).

O tenant/empresa da requisição autenticada continua composto pelo middleware
no contexto (AGENTS.md §2), mesmo que nenhum handler de ajuda os leia.

Implementação: `internal/modules/help` (`catalog.go` carrega e verifica o
artefato; `http.go` expõe as rotas). Catálogo lido de `HELP_CATALOG_DIR`
(padrão `dist/help`, gerado por `node scripts/help/build.mjs` a partir de
`docs/userguide/`) uma única vez no boot do processo (`cmd/api/main.go`); sem
hot-reload nesta fatia — uma nova versão do artefato exige novo boot.

## Cabeçalhos comuns

Toda resposta `200`/`304` das três rotas traz:

- `ETag` — ver fórmula por rota abaixo.
- `Cache-Control: private, max-age=300`.
- `X-Help-Index-Version: <indexVersion corrente>`.

`If-None-Match` com o `ETag` corrente devolve `304 Not Modified` sem corpo e
sem `Content-Type`.

## `GET /v1/help/index`

Metadados do corpus inteiro (sem corpo de página), para cache do relay e
futura triagem da IA (HELP-01D).

```http
GET /v1/help/index HTTP/1.1
Authorization: Bearer <token>
If-None-Match: "help-index-v11"
```

`200 OK`, `ETag: "help-index-v<indexVersion>"`. Corpo: o JSON de
`dist/help/index.json` tal como gerado (`schemaVersion`, `indexVersion`,
`defaultLocale`, `locales`, `screens`, `pages[]` — ver shape completo em
`docs/adr/0057-ajuda-contextual.md` §3). `index` é caminho reservado e nunca é
um `help_id` válido.

`503 HELP_UNAVAILABLE` quando o artefato não carregou no boot (ver §Erros).

## `GET /v1/help/{help_id}`

```http
GET /v1/help/erp-financeiro-caixa-abrir?locale=es-419 HTTP/1.1
Authorization: Bearer <token>
```

`200 OK`, `ETag: "help-v<indexVersion>-<help_id>-<locale>"`, corpo com o
shape de página do ADR 0057 §3 (`helpId`, `title`, `version`, `locale`,
`app`, `module`, `screenId`, `kind`, `indexVersion`, `updatedAt`, `retired`,
`sections[]`, `related[]`), lido byte a byte de
`dist/help/pages/<help_id>.<locale>.json`.

Regras:

- `help_id` casa com `^[a-z0-9-]{3,80}$`; fora disso → `400 HELP_INVALID_ID`
  (`details.reason = "malformed_help_id"`).
- `locale` é opcional; ausente usa `pt-BR` (esta fatia não resolve locale do
  usuário/empresa — ADR 0049 fica para HELP-01C/D). Valor fora de
  `pt-BR|pt-PT|es-419` → `400 HELP_INVALID_LOCALE`
  (`details.reason = "unsupported_locale"`).
- Locale publicado sem aquela página específica (corpus incompleto,
  defensivo): responde `200` com o corpo em `pt-BR`, acrescido de
  `"locale": "pt-BR"`, `"localeRequested": "<pedido>"` e
  `"localeFallback": true`. Nunca `404` por falta de tradução.
- `help_id` inexistente (sintaticamente válido, sem página) →
  `404 HELP_NOT_FOUND` (`details.reason = "unknown_help_id"`).
- `status: retired` no frontmatter da página não é tratado nesta fatia (o
  campo `retired` do shape de página reflete o que o gerador grava; nenhuma
  página publicada hoje está `retired`).

## `GET /v1/help?screen_id={screen_id}`

Resolve tela/modal → página usando o mapa `screens` do índice (globalmente
único entre os três apps, ADR 0057 §4). Mesmo shape, cabeçalhos e regras de
locale do `GET /v1/help/{help_id}`, acrescido de `screenId` no corpo (já
presente no shape de página).

```http
GET /v1/help?screen_id=erp.access.user.links HTTP/1.1
Authorization: Bearer <token>
```

- `screen_id` ausente ou vazio → `400 HELP_INVALID_ID`
  (`details.reason = "malformed_screen_id"`).
- `screen_id` sem página mapeada → `404 HELP_NOT_FOUND`
  (`details.reason = "unknown_screen_id"`).
- O `screenId` do modal é próprio e distinto do da tela que o abre (ex.:
  `erp.access.user.links` ≠ `erp.access.users`): o botão de ajuda do modal
  nunca resolve para a página da tela de fundo.

## Erros

Corpo padrão do `/v1` — `code`, `message` (localizada; a lógica do chamador
usa sempre `code`), `details`, `traceId`:

| HTTP | `code` | Quando | `details.reason` |
| --- | --- | --- | --- |
| 400 | `HELP_INVALID_ID` | `help_id` malformado ou `screen_id` ausente/malformado | `malformed_help_id` \| `malformed_screen_id` |
| 400 | `HELP_INVALID_LOCALE` | `locale` fora de `pt-BR\|pt-PT\|es-419` | `unsupported_locale` |
| 401 | `UNAUTHENTICATED` (contrato comum de `/v1`, via `RequireAuthenticated`) | sem token válido | — |
| 404 | `HELP_NOT_FOUND` | `help_id`/`screen_id` válido sintaticamente, sem página | `unknown_help_id` \| `unknown_screen_id` |
| 503 | `HELP_UNAVAILABLE` | artefato ausente/corrompido no processo (verificação de `sha256` falhou no boot) | `catalog_missing` \| `catalog_invalid` |

Nenhum corpo de erro contém stack trace, caminho de arquivo em disco ou
conteúdo de página. `HELP_NOT_FOUND` nunca revela se o id existe "em outro
tenant" — não há tenant neste domínio.

`HELP_UNAVAILABLE` nunca derruba o processo: `GET /healthz` e `GET /readyz`
continuam respondendo normalmente mesmo com `HELP_CATALOG_DIR` ausente ou
inválido (prova de integração: `internal/modules/help`,
`TestHelpHTTP_Unavailable`).

## Verificação de integridade do catálogo

No boot, `help.Load(dir)`:

1. lê `manifest.sha256` (formato `sha256sum`: `"<hex>  <path>"`);
2. confere o `sha256` de `index.json` e de cada `pages/<help_id>.<locale>.json`
   referenciado pelo índice contra o manifesto;
3. confere também o campo `sha256` de cada entrada de `index.json["pages"]`
   contra o conteúdo real do arquivo de página.

Qualquer divergência, arquivo ausente ou JSON malformado faz o boot reter o
erro (sem `panic`) e todas as três rotas responderem `503 HELP_UNAVAILABLE`
pelo resto do processo — não há novo carregamento em runtime nesta fatia.

## Comando de verificação

```
node scripts/help/build.mjs --check   # gera/valida dist/help
go test ./internal/modules/help/...   # contrato, erros, 304, 503, 401
```
