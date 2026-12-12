# Parecer de Aprovações v4 e Login v2

**Merge de `35b141a` liberado. Publicação conjunta de API e web em hml liberada.**
Cartões FMqLBkXa e 93OtBVLM. O pai é `613793c`. O diff contém somente os dois guias e `docs/userguide/index-version.txt`. `git diff --check 613793c 35b141a` passou.

## Aprovações v4

O [parecer de hml do 9843811](hml-finance-help-9843811-2026-12-12.md#item-5--carga-fria-anônima) registrou o botão abaixo das abas, em 168 px contra a base das abas em 136 px. Na mesma janela, após logout, o link direto abriu o guia sobre o login. Ao autenticar, a Home apareceu por baixo e o endereço permaneceu no guia. Fechar levou a `#/` (Home). O texto v4 descreve esse fluxo. O teste existente de boot também passou no cenário distinto de refresh armazenado e rejeitado, em que o guia fecha ao expirar a sessão.

## Login v2

O botão `data-help="erp.login"` está ao lado do título no cabeçalho do cartão. O [registro de telas](../../web/staging/app/src/screens.js) e o índice v30 resolvem `erp.login` para `erp-login`. O [painel](../../web/staging/app/src/help-panel.js) resolve o registro e carrega o JSON estático quando anônimo. O [diálogo](../../web/control-plane/help.mjs) é montado fora do formulário.

Uma sonda temporária em jsdom montou o app real e serviu o JSON v2 gerado no build. Após digitar e-mail e senha sintéticos, clicar em `?` abriu o guia em `#/ajuda/erp-login`. Fechar removeu o diálogo, restaurou `#/`, manteve os mesmos campos com ambos os valores e devolveu o foco ao botão. Abrir a ajuda não disparou autenticação. F1 também abriu o guia no teste com a visibilidade simulada, porque jsdom não calcula layout. O guia pode ficar como está. O atalho e o foco nativos ficam para verificação no navegador real.

## Catálogo e build

O índice avançou de 29 para 30, com as mesmas 34 páginas e os mesmos 32 mapeamentos. A versão global é gravada em cada JSON. Ao comparar o conteúdo sem esse campo, só mudaram Aprovações v3 → v4 e Login v1 → v2.

Comandos em `web/staging/app` e saídas observadas:

```text
HELP_BASE_REF=613793c npm run help:check
HELP_OK: 34 páginas, índice 4368 bytes gzip, desktop validado pelo manifesto.

npm run build
entry: app-VCWWF32C.js / app-83a41ace6a7f.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=
Gate de bundle: OK

npm run check-ui-imports
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.

npm run test:node
# tests 70
# pass 70
# fail 0

npm run test:ui -- --maxWorkers=2 --testTimeout=30000 <sonda temporária> tests/login.test.jsx tests/app-boot-restore.test.jsx tests/app-payables-help.test.jsx
Test Files  4 passed (4)
Tests       18 passed (18)

npm run test:ui -- --maxWorkers=2 --testTimeout=30000
Test Files  31 passed (31)
Tests       328 passed (328)
```

Bytes gzip da saída do build:

| Fluxo | Medido | Teto | Folga |
| --- | ---: | ---: | ---: |
| Entrada do app | 19.449 | 30.000 | 10.551 |
| Home | 40.856 | 41.000 | 144 |
| Ativação | 32.199 | 33.000 | 801 |
| Ajuda | 4.157 | 6.000 | 1.843 |
| Financeiro | 89.798 | 90.000 | 202 |
| CSS | 9.035 | 11.000 | 1.965 |

## Publicação e aceite em hml

Publicar a API com o catálogo e o web com HTML e ativos do mesmo commit integrado. A imagem da API gera e inclui o catálogo durante a build. [Dockerfile](../../Dockerfile#L38) O delta é documental, sem migração. Confirmar o entry `app-VCWWF32C.js`, o catálogo v30 com 34 páginas e as versões Aprovações v4 e Login v2, tanto na API quanto nos ativos estáticos do web.

Em navegador real, abrir a ajuda no login após preencher os campos com dados de teste e confirmar que fechar preserva os valores, restaura a URL e devolve o foco. Verificar a entrega de F1 se o atalho for documentado. Em Aprovações, conferir a posição do botão e testar o link em uma janela sem sessão e sem refresh armazenado, até fechar o guia e ficar na Home. Conferir cache e console CSP no corte publicado. A homologação citada acima comprova o comportamento do corte anterior. O novo corte foi verificado localmente.
