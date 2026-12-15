# Parecer r2 da #270 — frontend da exportação CSV

**Aprovado para integração e publicação em HML, com ressalvas P3.** Os dois bloqueantes de CSV-03 foram encerrados no working tree sobre `d92824a`. A publicação em HML ainda precisa do smoke no ambiente. [Parecer anterior](f2-csv-270-frontend-parecer-2026-12-15.md)

## Fechamento dos bloqueantes

- **Escopo e data-base.** Antes da exportação, o painel mostra os filtros aplicados e informa que o servidor usa o escopo financeiro autorizado da sessão. A sonda usou o painel, o cliente HTTP da aplicação e um servidor local. Depois de iniciar a transferência para a empresa A com data inicial de 10/12, apliquei empresa B e data inicial de 12/12. O recorte da próxima exportação mudou e o da transferência em curso permaneceu em A e 10/12 até o sucesso. A tentativa seguinte enviou B e 12/12. Sem filtros, a URL saiu sem consulta e o texto não presumiu escopo global. `2026-12-15T00:00:01Z` e `2026-12-15T02:59:59Z` foram exibidos como 14/12/2026 em São Paulo. A partir de `03:00:00Z`, a tela mostrou 15/12/2026. Os nomes dos arquivos acompanharam a data civil. [Painel de exportação](../../web/staging/app/src/modules/financeiro/PaymentExport.jsx#L7)
- **Guia e ajuda.** A comparação automatizada confirmou as 39 colunas na mesma ordem do contrato. O guia descreve nome datado, UTF-8 com BOM, separador, CRLF, neutralização e campos opcionais, centavos inteiros, instantes UTC e a data civil de início dos juros. Distingue listagem e detalhe da exportação concluída, que registra `finance.payments.exported` sem nomes, referências ou notas. Orienta conferir o escopo antes da ação, conferir o recorte solicitado e a data-base após receber o CSV e repetir a ação em caso de falha. Guia v5, índice 47. [Guia](../userguide/erp-financeiro-pagamentos.md#ações) · [Contrato](../contracts/finance-titles-payments-v1.md#get-v1financepaymentsexportcsv)

## Ressalvas e homologação

- **P3 · Volume e Blob.** A sonda entregou 16.842.769 bytes sintéticos. O botão só ofereceu o arquivo após a transferência completa. Quando o socket foi interrompido em outra tentativa, não houve novo download e a mensagem de sucesso anterior foi removida. O código ainda usa `response.blob()` para o corpo inteiro, sem teto, prévia de volume ou aviso de tamanho. O teste comprova a ordem dos eventos, não o pico de memória ou o limite operacional em um navegador. **Aceite:** medir memória e duração com volume representativo em HML, inclusive próximo ao prazo de escrita do servidor, e decidir com esse dado se precisa de aviso ou limite de volume. [Cliente HTTP](../../web/staging/client-api.js#L508)
- **P3 · Feedback.** A faixa global ainda comunica 429 e a ação **Exportar CSV** permite nova tentativa. O alerta local continua genérico para esse status. O recorte usa o separador literal ` ? ` entre filtros, que aparece como interrogação na interface. **Aceite:** deixar a tentativa seguinte explícita no estado de erro e usar um separador legível entre filtros, mantendo o texto do escopo autorizado. [Componente](../../web/staging/app/src/modules/financeiro/PaymentExport.jsx#L5) · [Faixa de limite](../../web/staging/app/src/app.js#L44)

**NEEDS EVIDENCE · Líder Amparius.** Executar o smoke com navegador real e Caddy publicado, conferindo foco, CSP, arquivos recebidos e casos de falha. A sonda local usou jsdom, HTTP em loopback e clique de download interceptado.

## Comandos e saídas literais

Comparação PowerShell entre o cabeçalho do contrato e as colunas do guia, com leitura do índice e do separador da interface.

```text
contract_columns=39 guide_columns=39 same_order=true
guide_version=5
help_index=47
scope_separator=  ].join(" ? ");
```

`npx --no-install vitest run tests/zz-csv270-frontend-r2-probe.test.jsx --maxWorkers=1 --reporter=verbose --disableConsoleIntercept` em `web/staging/app`. A sonda temporária foi removida.

```text
during=pending requested_company=A next_company=B requested_date=2026-12-10 next_date=2026-12-12 download=0
generated_at=2026-12-15T00:00:01Z rendered=Data-base (São Paulo): 14/12/2026 filename=pagamentos-2026-12-14.csv
after=success requested_company=A next_company=B blob_bytes=16842769
generated_at=2026-12-15T02:59:59Z rendered=Data-base (São Paulo): 14/12/2026 filename=pagamentos-2026-12-14.csv
generated_at=2026-12-15T03:00:00Z rendered=Data-base (São Paulo): 15/12/2026 filename=pagamentos-2026-12-15.csv
without_filters=query_vazia scope=autorizado_da_sessao sem_inferir_global=true
truncado=sem_novo_download sucesso_anterior_oculto=true inline_style=0
 ✓ tests/zz-csv270-frontend-r2-probe.test.jsx > independent HTTP probe of requested scope and Sao Paulo civil date 717ms

 Test Files  1 passed (1)
      Tests  1 passed (1)
```

`npm test -- --maxWorkers=2`, `npm run build`, `npm run help:check` e `npm ls react react-dom` em `web/staging/app` (trechos). A consulta às dependências retornou árvore vazia para React e React DOM.

```text
# tests 70
# pass 70
# fail 0
# skipped 0
 Test Files  36 passed (36)
      Tests  421 passed (421)
   Duration  145.78s (tests 34%, environment 33%, import 17%, setup 8%, transform 8%)
app test exit=0

=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===
fluxo              JS     teto    folga
app              19.4     30.0     10.6
home-app         40.8     41.0      0.2
ativacao         32.2     33.0      0.8
ajuda             4.2      6.0      1.8
financeiro       76.8     90.0     13.2
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
entry: app-IWSRT2II.js / app-bc81a9f0bb36.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK
build exit=0
HELP_OK: 37 páginas, índice 4794 bytes gzip, desktop validado pelo manifesto.
help exit=0
└── (empty)
runtime tree exit=1
```

`node --test web/staging/client-api.test.mjs`, `node --test web/control-plane/tests/caddy-finance-allowlist.test.mjs` e `git diff --check` (trechos).

```text
# tests 68
# suites 0
# pass 68
# fail 0
# cancelled 0
# skipped 0
# todo 0
# duration_ms 583.5236
client-api exit=0
# tests 50
# suites 0
# pass 50
# fail 0
# cancelled 0
# skipped 0
# todo 0
# duration_ms 249.9259
allowlist exit=0
diff exit=0
```
