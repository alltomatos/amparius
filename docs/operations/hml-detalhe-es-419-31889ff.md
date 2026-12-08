# Publicação em hml — es-419 do detalhe de usuário (web `31889ff`)

Data: 08/12/2026 · Ambiente: https://hml.amparius.com · Sem migração.

## O que foi publicado

- **Web `31889ff`** — bundles `app-NKI35Y3E.js` e `AccessAdmin-GCG6GGYL.js`,
  com status e botão de fechar do detalhe do usuário traduzidos no es-419.
- **API `c92bf2d`** — inalterada nesta publicação.
- Publicação pelo `web-cutover` (sem corte de Caddy nem troca de API).

## Artefatos

| Artefato | SHA-256 registrado |
|---|---|
| `web.tar` | `1f61c05a…26a4` |
| `AccessAdmin` | `b7ea6c3f…1a1c` |

## Sondas e verificação

- Reteste em hml (`docs/qa/hml-reteste-detalhe-es-419-2026-12-08.md`):
  **96** requisições registradas, **0** respostas 4xx/5xx e **0** violações de
  CSP.
- 5 aberturas do detalhe: **200**, entre **141 ms e 252 ms**.
- Troca de idioma em runtime sem reload; pt-BR permanece "Ativo"/"Fechar".
- Financeiro > Caixa/sessões: diálogos abrem e fecham (regressão do Dialog
  compartilhado).

## Rollback

```sh
web-cutover.sh rollback
```

Depois do rollback, confirmar a página de hml, o bundle servido e o detalhe
abrindo no idioma esperado.

## Não provado

- pt-PT; status `Inactivo`/`Suspendido`; leitor de tela real; "Fechar caixa";
  429/5xx induzidos; responsividade.
- O restante da tela Cadastros/Acessos segue em pt-BR fixo (cartão
  `g6EWmiHx`).
