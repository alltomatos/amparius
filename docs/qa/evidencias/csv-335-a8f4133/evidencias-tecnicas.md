# Evidências técnicas — #335 export CSV acima de 15 s (API a8f4133, web IWSRT2II, ajuda 47)

Data: 15/12/2026 · Ambiente: https://hml.amparius.com · Tenant FICTICIO `01a2782f-17cf-7bb5-99db-783849f8d76c` · Conta owner `testador.ficticio335@example.com` · Navegador real (sessão do bot). Nenhuma senha, token ou código de ativação reproduzido neste arquivo.

## 1. Assets, CSP e ajuda

- Scripts da página (DOM): `./config.js`, `./client-api.js`, `./auth-catalog.js`, `./auth-session.js`, `./company-switch.js`, `./bfcache-reload.js`, **`./dist/app-IWSRT2II.js`**.
- Recursos (PerformanceResourceTiming): `https://hml.amparius.com/dist/app-IWSRT2II.js`, `https://hml.amparius.com/client-api.js`, `https://hml.amparius.com/dist/app-bc81a9f0bb36.css`.
- Cabeçalho CSP de `GET /`:
  `default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk='; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`.
- `GET /v1/help/erp-financeiro-pagamentos?locale=pt-BR` (autenticado, observado por instrumentação de `fetch`): **200**, 214 ms, `content-type: application/json; charset=utf-8`, **`x-help-index-version: 47`**; painel "Consultar pagamentos", "Versão 5 · 2026-12-15", rodapé "Conteúdo de ajuda · versão 5" (print `02-ajuda-guia-v5.png`).
  - Tentativa de `GET /v1/help/index` sem credencial deu 401 (a página usa token em memória); o número 47 foi confirmado pelo header da resposta autenticada do guia.

## 2. Tela Pagamentos do tenant FICTICIO (100.003 pagamentos)

- Carga da aba (owner): `GET /v1/finance/payments` **200**; `PerformanceResourceTiming.duration` **768 ms**; `transferSize` **98.816 B**, `decodedBodySize` **98.516 B**; primeira página com 100 linhas (101 `tr` no DOM), botão **"Carregar mais"** presente; sem spinner longo, sem erro, sem 429.
- Texto exibido antes do export: "Escopo da próxima exportação: Pagamentos no escopo financeiro autorizado da sessão" e "A data-base é a data da geração em São Paulo, confirmada ao receber o CSV."; seletor Empresa traz apenas `Todos` e `01a2782f-17d1-7a2e-b32d-beba371ad176`; seletor "Trocar de empresa" traz apenas "FICTICIO Empresa Smoke 270B".
- Clique real no botão **Exportar CSV**:
  - clique registrado em `performance.now()=160345,9`; `GET /v1/finance/payments/export.csv` **200** (cabeçalhos em 143 ms via `fetch`; corpo em streaming);
  - durante: "Baixando CSV…", "Escopo solicitado: Pagamentos no escopo financeiro autorizado da sessão", botão `aria-busy=true`;
  - Blob criado às `performance.now()=178562` → **18.216 ms** do clique ao Blob (≈18,2 s);
  - após: `aria-busy=false`, "CSV recebido. Confira o download no navegador.", "Escopo solicitado: Pagamentos no escopo financeiro autorizado da sessão", "Data-base (São Paulo): 15/12/2026" (print `01-export-35mb-sucesso.png`).
- Blob capturado: `size=35.490.753`, `type="text/csv; charset=utf-8"`, primeiros bytes `[239,187,191,105,100,59,105,110]` (BOM + `id;in`), SHA-256 **`9fe90aa119090d8830064a0579a3586e550a2e4448474556aaab1d9646d404ed`**.
- Arquivo real no diretório de downloads do navegador: `C:\Users\ronaldo\Downloads\pagamentos-2026-12-15 (3).csv` (o Chrome acrescentou `(3)` porque havia downloads anteriores de mesmo nome no diretório), **35.490.753 B**, gravado em 15/12/2026 08:59:24 (Fortaleza). O nome-base do arquivo é `pagamentos-2026-12-15.csv`.

Saída literal da verificação local (`python`):

```json
{
  "file": "C:\\Users\\ronaldo\\Downloads\\pagamentos-2026-12-15 (3).csv",
  "size": 35490753,
  "sha256": "9fe90aa119090d8830064a0579a3586e550a2e4448474556aaab1d9646d404ed",
  "bom": true,
  "crlf": 100004,
  "lf_total": 100004,
  "cr_total": 100004,
  "lone_lf": 0,
  "lone_cr": 0,
  "ends_crlf": true,
  "rows_including_header": 100004,
  "data_rows": 100003,
  "header_cols": 39,
  "rows_bad_col_count": 0,
  "null_literal_lines": 0
}
```

Cabeçalho (39 colunas, na ordem): `id;installment_id;title_id;company_id;direction;party_id;party_name;amount_cents;principal_amount_cents;paid_at;method;reference;bank_account_id;cash_session_id;settlement_id;payment_amount_cents;principal_before_cents;principal_after_cents;penalty_total_cents;interest_total_cents;discount_total_cents;penalty_paid_cents;interest_paid_cents;principal_paid_cents;principal_written_off_cents;charges_paid_cents;total_due_cents;days_late;grace_days;rule_id;rule_version;interest_from;computed_at;reversed;reversal_id;reversal_reason_code;reversed_cents;principal_restored_cents;reversed_at`.

Conteúdo agregado do arquivo:

```text
data_rows 100003
company_id [('01a2782f-17d1-7a2e-b32d-beba371ad176', 100003)]
direction [('receivable', 100003)]
method [('pix', 100001), ('cash', 1), ('boleto', 1)]
unique_ids 100003
reversed_true 0
null_literal 0
```

Primeira linha de dados (início): `01a27832-4708-7bc6-8413-26ecd9693e5f;01a2782f-30e5-7b63-a633-c375090ce9f5;01a2782f-30df-7850-a64c-d6edbedb2966;01a2782f-17d1-7a2e-b32d-beba371ad176;receivable;01a2782f-2fc8-7d10-9919-00b1962a4012;FICT270 PARTE MARCADOR ALFA 053128;12346;...`
Última linha de dados (início): `01a2782f-34ff-751b-bf63-daf3890cd77a;01a2782f-3400-79b0-b7d1-d09445338ba1;01a2782f-33fe-76e3-9188-45daecd6faab;01a2782f-17d1-7a2e-b32d-beba371ad176;receivable;01a2782f-2fc8-7d10-9919-00b1962a4012;FICT270 PARTE MARCADOR ALFA 053128;12348;...`

## 3. Erro/abort durante o export (simulados no cliente, via sobrescrita de `fetch` na página)

- **Falha antes de resposta válida** (resposta 200 sem `Content-Disposition`/stream quebrado): após ~1,5 s → `role=alert` **"Não foi possível baixar o CSV."**; botão voltou a `aria-busy=false`; nenhum Blob adicional (contagem de blobs manteve 1); 0 erros JS/CSP (print `03-erro-falha-rede-simulada.png`).
- **Abort no meio do stream** (cabeçalhos `Content-Type: text/csv; charset=utf-8` e `Content-Disposition: attachment; filename="pagamentos-2026-12-15.csv"`; ~16 blocos de 64 KiB enviados e então erro `TypeError: Failed to fetch`): estado "Baixando CSV…" e então `role=alert` **"Download interrompido. Se houver um arquivo, ele pode estar incompleto."**; nenhum Blob adicional (1 → 1); botão reabilitado; 0 erros JS/CSP (print `04-abort-interrompido.png`).
- Os dois cenários foram simulados no navegador (não são abortos reais do servidor/caddy). Os listeners de `securitypolicyviolation`, `error`, `unhandledrejection` e `console.error/warn` na janela ficaram com listas vazias.
- Requisições `/v1/` observadas na janela: `/v1/finance/payments` 200, `/v1/finance/payments/export.csv` 200, `/v1/help/erp-financeiro-pagamentos` 200; nenhum 4xx/5xx/429 real do export registrado nessa janela (as falhas acima foram marcadas como simulação na instrumentação).

## 4. Permissão e escopo

- Criado pela UI (Cadastros > Usuários) o usuário `testador.ficticio335.semfin@example.com`, tenant FICTICIO, grupo `FICT270 sem financeiro` (`fict270_semfin_053352`; permissões `context:read` e `party:read`, sem `finance:read`), ativo; credenciais registradas somente em `d:/dados_hml_amparius.txt`.
- No primeiro vínculo (grupo `fict270_semfin_053247`, sem nenhuma permissão cadastrada), o login pela UI devolveu erro 403 e a tela exibiu a chave crua **`errors.AUTH.NO_PERMISSION`** (achado baixo de UI, registrado no parecer). Depois de trocado o vínculo pela UI para o grupo com `context:read`+`party:read`, o login passou a mostrar "1 módulo liberado para o seu papel nesta empresa. Configurações".
- Com esse usuário autenticado, abrir diretamente `https://hml.amparius.com/#/m/financeiro/pagamentos` mostrou **"Este módulo não está disponível para seu acesso nesta empresa."** e "Como obter acesso"; **não existe botão "Exportar CSV"** e `performance` não listou nenhuma requisição `/v1/finance/...` (print `05-sem-financeiro-modulo-bloqueado.png`).
- Escopo de CNPJ: o tenant FICTICIO tem um único CNPJ visível na conta (combobox Trocar de empresa e filtro Empresa só listam `FICTICIO Empresa Smoke 270B` / `01a2782f-17d1-7a2e-b32d-beba371ad176`); as 100.003 linhas do CSV têm apenas esse `company_id`. Escopo restrito multi-CNPJ não é aplicável a esta conta; não foi exercitado aqui.
