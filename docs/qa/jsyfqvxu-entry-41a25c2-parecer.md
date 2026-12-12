# Parecer de revisão — Jsyfqvxu · 41a25c2

**Merge liberado** para `f7ac4f9` + `41a25c2` sobre `aa21eb2`. **Publicação do web em hml liberada para smoke** com HTML e `dist/` gerados do mesmo topo. A redução verificada foi de 10.517 B gzip (35,1%) na entrada. O diff contém quatro arquivos do client web, com 48 inserções e 39 remoções. `git diff --check aa21eb2 41a25c2` passou.

## Paridade e fluxo

- Comparei os conjuntos de classes literais com a saída de `twMerge` usando as bases, variantes, tamanhos e sobrescritas do checkout `aa21eb2`. Passaram Card (11 classes), Header (9), Content (1), Footer (5), Input (34), Label normal e Lembrar-me (11 cada), Button default (31) e ghost (30). Inclui `justify-center`, `shadow-xl`, `focus-visible`, `aria-invalid`, dark, disabled, file, placeholder, seleção e variantes arbitrárias. Os elementos conservam os `data-slot`, e os botões conservam `data-variant` e `data-size`. `Login.jsx` usa o Label Radix direto, sem chamadas a `cn()`, atributo JSX `className` ou import de `components/ui`.
- Extraí classes literais e as constantes de botão, campo e rótulo e analisei os seletores do CSS emitido com os escapes decodificados. **123/123 tokens localizados** no CSS `app-83a41ace6a7f.css`.
- Os 16 testes do login e do boot passaram na rodada focada com duas sondas extras (18/18). Verificados foco, tipo e autocomplete, mensagem de erro genérica, guarda de MFA já existente, seleção de empresa, restauração, expiração e link profundo. Em jsdom, as sondas adicionais passaram para login direto, clique em Lembrar-me, abertura do guia a partir de `?`, retorno de foco ao fechar, login simulado até a Home com e-mail persistido e formulário de ativação montado na rota com token sintético.

## Preloads, tamanho e CSP

Comparei o HTML ao grafo reconstruído a partir dos imports ESM dos arquivos emitidos. A lista contém **exatamente os nove arquivos estáticos**, incluindo `app-CCMYQTW6.js`. Os nove responderam HTTP 200 com conteúdo JavaScript em servidor estático local. Ativação, ajuda, traduções adicionais do login e shell autenticado ficaram em import dinâmico e fora da lista de preloads.

| Fluxo | Base (B gzip) | Revisão (B gzip) | Delta | Teto | Folga |
| --- | ---: | ---: | ---: | ---: | ---: |
| Entrada | 29.966 | 19.449 | −10.517 | 30.000 | 10.551 |
| Home | 40.926 | 40.856 | −70 | 41.000 | 144 |
| Ativação | 32.206 | 32.199 | −7 | 33.000 | 801 |
| Ajuda | 4.156 | 4.156 | 0 | 6.000 | 1.844 |
| Financeiro | 89.798 | 89.798 | 0 | 90.000 | 202 |
| CSS compartilhado | 9.035 | 9.035 | 0 | 11.000 | 1.965 |

O metafile confirmou que `tailwind-merge` contribuía com 28.762 B minificados para um chunk estático e passou a contribuir com 28.706 B em chunk fora do grafo inicial. Home e ativação ainda baixam os componentes que usam esse código e suas medidas incluem o grafo inicial. O Financeiro é medido em entrada própria, com resultado idêntico nos dois builds. A Home continua próxima ao teto, com 144 B de folga.

O hash CSP do Select (`@radix-ui/react-select@2.4.1`) conferiu com o build e com o Caddyfile versionado. O HTML gerou URLs de preload na mesma origem.

## Gates locais e controles negativos

Execução em checkout isolado do `41a25c2`, com Node 22.22.3 e dependências do lockfile (`npm ci --offline --no-audit --no-fund`). Comandos em `web/staging/app`.

```text
npm run check-ui-imports
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.

npm run test:node  [etapa equivalente executada em npm test]
# tests 70
# pass 70
# fail 0

npm exec -- vitest run --maxWorkers=2
Test Files  31 passed (31)
Tests  328 passed (328)

npm exec -- vitest run --maxWorkers=1 tests/login.test.jsx tests/app-boot-restore.test.jsx
Test Files  2 passed (2)
Tests  18 passed (18)  [16 existentes + 2 sondas temporárias]

npm run help:check
HELP_OK: 34 páginas, índice 4358 bytes gzip, desktop validado pelo manifesto.

npm run build
entry: app-CCMYQTW6.js / app-83a41ace6a7f.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK
```

A primeira execução completa com a concorrência padrão atingiu timeouts nas suítes de detalhe e de ajuda de Contas a pagar e foi interrompida. A repetição com dois workers passou nas 31 suítes.

Quatro mutações temporárias, todas com saída 1 e confirmadas pela falha esperada:

1. Retirar `justify-center` do rodapé → falha da asserção no teste de login.
2. Retirar `shadow-xl` do card → falha da asserção no mesmo teste.
3. Omitir a primeira tag no HTML preservando o grafo esperado → build falha com `modulepreload ausente no login: ./dist/app-CCMYQTW6.js`.
4. Retirar `focus-visible:ring-[3px]` → falha na comparação de paridade das classes do campo.

As fontes foram restauradas e o build final repetido. O checkout isolado terminou sem diff de arquivos versionados.

## Manutenção e homologação

**P3 sugerido, acompanhamento de paridade.** Alterações futuras em `components/ui` podem deixar as classes literais do login defasadas. Um cartão de manutenção pode automatizar a comparação de Card, Input, Label e variantes usadas de Button, com falha demonstrada ao remover uma classe de foco. O ADR 0052 já prevê a retirada de `tailwind-merge` para recuperar orçamento. A otimização atual cabe nessa decisão.

**Publicação em hml.** Publicar o web gerado do topo que incorpora `41a25c2`, com HTML e assets da mesma geração, sem migração. Caddy só demanda ajuste se mudar a porta. Preservar o artefato web anterior para rollback.

**Evidência pendente de hml.** Confirmar HTML novo e nove preloads com HTTP 200, CSP sem violações e ausência de requisições antecipadas de ativação, ajuda e shell autenticado. Repetir login até a Home, seleção de empresa, ativação e ajuda por clique e link profundo. Comparar login anterior e novo lado a lado em desktop e mobile, incluindo layout, contraste, foco visível e estados de formulário. Medir o tempo até o formulário interativo em cargas frias repetidas com a mesma rede e o mesmo dispositivo. O teste local prova tamanho e grafo, e a latência real permanece pendente.
