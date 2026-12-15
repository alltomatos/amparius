# Evidências técnicas — catálogo de ajuda 48 / Pagamentos v6 (API 723a501, web C2ECCMOK)

Data: 15/12/2026 · https://hml.amparius.com · tenant FICTICIO `01a2782f-17cf-7bb5-99db-783849f8d76c` · owner `testador.ficticio335@example.com` · navegador real do bot. Sem segredos neste arquivo.

## Assets, CSP e catálogo

- Scripts da página: `./config.js`, `./client-api.js`, `./auth-catalog.js`, `./auth-session.js`, `./company-switch.js`, `./bfcache-reload.js`, **`./dist/app-C2ECCMOK.js`**; CSS **`./dist/app-7592d58e95d5.css`**.
- `GET /dist/app-C2ECCMOK.js`: 200, 16.033 B, sha256 `2f20cb80980b8b5d0c417b6ae4d6f45879c0d31e29d310ea21ba9601531f3e60` (igual ao §7.25).
- `GET /dist/app-7592d58e95d5.css`: 200, 45.366 B, sha256 `7592d58e95d5d7e758128d96fa282d17c76fbeb92e3960a0fc4d9a6a3e62991f` (igual ao §7.25).
- CSP de `GET /`: `default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk='; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`.
- Guia aberto pelo "?" em Financeiro > Pagamentos: `GET /v1/help/erp-financeiro-pagamentos?locale=pt-BR` **200**, 156 ms, header **`x-help-index-version: 48`**, `application/json; charset=utf-8`; corpo JSON com `indexVersion:48`, `helpId:erp-financeiro-pagamentos`, keywords incluindo `exportar`, `csv`.
- Catálogo: `GET /v1/help/index` (sessão autenticada capturada internamente; token não exposto) **200**, 136 ms, header **`x-help-index-version: 48`**, `indexVersion: 48`, **37 páginas**.

## Conteúdo do guia v6 (lido no painel)

- Cabeçalho do painel: **"Consultar pagamentos"**, **"Versão 6 · 2026-12-15"**; print `01-ajuda-pagamentos-v6-topo.png`.
- **Propósito**: "...Usuários autorizados podem registrar o estorno integral no detalhe e **exportar a lista filtrada em CSV**." (menção à exportação presente).
- **Ações → Exportar CSV** (print `02-ajuda-pagamentos-v6-exportar-csv.png`):
  "com a conexão ativa, aplique os filtros desejados e selecione Exportar CSV. O arquivo inclui todas as baixas elegíveis no seu escopo financeiro. A exportação usa os filtros aplicados na lista e abrange todas as páginas. Confira o escopo exibido antes de exportar. **A tela mostra apenas "Baixando CSV…" enquanto o arquivo é gerado, sem barra de progresso.** Exportações grandes podem levar até **5 minutos**: o servidor renova o prazo de escrita a cada lote (**até 15 segundos por escrita**) e encerra a exportação em **5 minutos** no total, contados após a validação dos filtros. Se a tentativa for interrompida (pelo prazo, pelo teto ou pela rede), **nenhum arquivo é baixado e o aplicativo não oferece o CSV daquela tentativa**; a mensagem pode dizer "Download interrompido. Se houver um arquivo, ele pode estar incompleto.", mas a tela não dispara download nesse caso. **Use Exportar CSV novamente**; para bases muito grandes, prefira filtrar por período. Depois de receber o CSV, confira o escopo solicitado e a data-base em São Paulo."
- Termos verificados por regex no texto do painel: propósito com exportação/CSV=true; 5 minutos=true; 15 segundos=true; barra de progresso=true; interrompida=true; não gera download=true; repetir com Exportar CSV novamente=true.

## Teclado e fechamento

- Foco programático no botão "?" (`aria-label="Abrir ajuda desta tela"`), **Enter** abriu o painel em `#/ajuda/erp-financeiro-pagamentos`; print mostra "Fechar" com anel de foco.
- **Esc** fechou o painel; `href` voltou a `#/m/financeiro/pagamentos`; `document.activeElement` voltou a ser o botão "?" (`aria-label="Abrir ajuda desta tela"`).
- Erro/CSP/console após a sequência: `errors=[]`, `csp=[]`, `console=[]`.

## Rede/console observados

- Janela instrumentada desde o login: 8 chamadas `/v1/` — **8×200** (login, companies, ui-preference, visible-modules, payments, help guide, help index, cash-sessions); 0 4xx/5xx/429.
- Console/CSP: 0 erros JS, 0 violações CSP, 0 `console.error/warn` na janela.
- Performance: guia 156 ms; índice 136 ms; lista Pagamentos `GET /v1/finance/payments` 200 em 474 ms (payload ~98 KB, 100 linhas) — sem lentidão perceptível nesta rodada.

## Prints

- `01-ajuda-pagamentos-v6-topo.png` — painel com "Versão 6 · 2026-12-15" e propósito mencionando exportação CSV.
- `02-ajuda-pagamentos-v6-exportar-csv.png` — seção Exportar CSV com 5 minutos, 15 s por escrita, sem barra de progresso, interrupção sem download e repetição.
