# Publicação em hml — detalhe de usuário (web `3525462`, API `c92bf2d`)

Data: 08/12/2026 · Ambiente: https://hml.amparius.com · Sem migração nova
(Goose 68).

## O que foi publicado

- **Web `3525462`** — bundle servido `app-VZKYIBZQ.js` (o anterior era
  `app-FJC4TBYV.js`), com o botão **Ver detalhes** no diretório de usuários.
- **API `c92bf2d`** — rota `GET /v1/identity/users/{userId}` e o teste de
  `groups: []` incorporado sobre `1598634`.
- Publicação pelo corte de borda (Caddy) descrito em
  [hml-caddy-cutover-plano-2026-12-08](hml-caddy-cutover-plano-2026-12-08.md),
  com o `cutover.sh` corrigido (aceita a 18083 ocupada apenas quando ela
  responde o contrato `/healthz` + `/readyz` da API).

## Caddy — arquivos e hashes

| Arquivo | SHA-256 | Uso |
|---|---|---|
| `Caddyfile` ativo após o corte | `15488042b2f5838e4be764aa6a745cef1ee8e1f37db4384ac50d3be52f56df59` | upstream `127.0.0.1:18083` (API nova) |
| `Caddyfile.previous` (estado do 4a) | `dae2a93f199dcbe915df50763f0fe997f4365e5dca0f9f5cfc6103f4274f63c0` | upstream `18082` (API anterior) |
| `Caddyfile.original` (pré-corte) | `f22367842e7d79da4d07a97cbe6f01b96e9085c2a515f5993cf4aba23b6a7ee4` | estado anterior à janela |

O hash renderizado do corte é `15488042…df59`, calculado sobre o blob
`dae2a93f…63c0` com as 16 ocorrências de `127.0.0.1:18082` trocadas por
`127.0.0.1:18083`. O arquivo versionado no repositório **continua em 18082** —
divergência registrada como dívida (C8, ADR 0061): qualquer passo manual que
recopie o arquivo do repositório para o ativo reverte o upstream e derruba a
API nova.

## Sondas e verificação

- A guarda do corte só aplica depois de `/healthz` responder 200 e `/readyz`
  responder 200 com `status: ready` e os quatro componentes
  (`postgres`, `redis`, `rabbitmq`, `object_storage`).
- Pós-corte, o reteste em hml (`docs/qa/hml-reteste-ver-detalhes-2026-12-08.md`)
  comprovou a borda servindo `app-VZKYIBZQ.js`, `GET /v1/identity/users/{id}`
  **200** em 143 ms, lista com 30 usuários, login e detalhe funcionando, e
  **0** violações de CSP.
- Durante as aberturas do detalhe, **zero** requisições ao seletor de empresa.

## Rollback

O rollback é em dois níveis, usando os arquivos preservados. Em `rollback`,
`EXPECTED_ACTIVE_SHA` é o hash do **previous**, não do ativo.

```sh
# 1) Volta ao estado do 4a (rota aberta, API antiga na 18082)
EXPECTED_ACTIVE_SHA=dae2a93f.63c0 \
PREVIOUS=<release>/Caddyfile.previous \
  cutover.sh rollback

# 2) Volta ao estado pré-corte (f2236784…7ee4)
EXPECTED_ACTIVE_SHA=f2236784.7ee4 \
PREVIOUS=<release>/Caddyfile.original \
  cutover.sh rollback
```

O web volta pelo próprio cutover de web:

```sh
web-cutover.sh rollback
```

Depois de qualquer rollback, confirmar `/healthz` e `/readyz` 200, a página de
hml e o hash do ativo igual ao esperado.

## Riscos e não provado

- Repositório em `18082` e ativo em `18083` até a decisão de porta estável do
  ADR 0061 (C8).
- `403` do detalhe sem `identity.user:read`, fallbacks "Empresa ativa"/"Outra
  empresa" e `404` de usuário realmente removido não foram provados no reteste.
- Reabrir o detalhe sem mutação local usa cache (0 GET); a invalidação só foi
  provada para mutação na mesma sessão.
- O cache de empresas em `__cwCtx.switcher` sobrevive a logout→login sem
  recarregar a página; é dívida pré-existente, exposta por esta fatia. (corrigido em 1b426dc)
