# Corte do bundle do login em hml (`aa53d0c`, web `app-CCMYQTW6`)

**Veredito: APROVADO COM RESSALVAS.** O login carrega só o grafo estático (entry
+ 9 `modulepreload` + CSS + config), o cartão e o rodapé estão centralizados no
desktop e no mobile, teclado e foco funcionam, o login real chega à Home e a
regressão do Financeiro e da ajuda passa. Ressalvas: um Tab cai no documento
(sem anel) antes do "?", o entry servido mede 16.132 B e não os 19.438 B gzip
citados, e o guia do login não menciona o "?".

## Ambiente

| Item | Valor |
| --- | --- |
| URL | `https://hml.amparius.com` |
| API | `9843811` (18094), goose 75 |
| Web | entry `app-CCMYQTW6.js`; CSS `app-83a41ace6a7f.css`; `app.previous = JOPHWISG` |
| Catálogo | 29/34 (guia `erp-login` responde) |
| Sessão | owner global `ronaldo@amparius.com`, empresa matriz A |

## Resultado por item

| Item | Resultado | Evidência |
| --- | --- | --- |
| 1. Carga fria do login | Passa | 9 `modulepreload` + CSS + config; nenhum chunk autenticado, de ajuda ou de ativação antes do login |
| 2. Visual desktop e mobile | Passa | Desktop 1280×720: cartão centralizado, rodapé centralizado; mobile 374×770 (janela 390×844): empilhado, sem overflow horizontal nem corte |
| 3. Teclado, foco e erro | Passa com ressalva | e-mail → senha → lembrar → Entrar → (documento) → "?"; anel azul visível; Enter envia; erro `role=alert`; seleção de empresa por teclado |
| 4. Login real e regressão curta | Passa | Home; Aprovações 13 pendentes; Contas a pagar 10 linhas; "?" abre o guia v5 |
| 5. Console, CSP e 5xx | Passa | 0 erro JS, 0 CSP, 0 5xx na sessão; entry e header CSP conferidos |
| 6. Tempo até interativo | Passa | FCP 648 ms, DCL 621 ms, TTFB 114 ms (carga fria) |
| 7. Link direto de ajuda | Passa | Sem sessão abre v3 sobre o login; com sessão abre v3 |

### Item 1 — rede da carga fria

HTML com **9** `link rel=modulepreload`: o próprio entry e 8 chunks
(`6BOXYH4Z`, `RDC2D3OZ`, `4MAK7OBD`, `5VOVUZHG`, `WOT6VMZA`, `R3MJ2VPR`,
`DVO6VY7N`, `M2IKQLEZ`), todos `200`. Também `app-83a41ace6a7f.css` (45.045 B) e
`config.js` (362 B). Scripts clássicos do login: `client-api`, `auth-catalog`,
`auth-session`, `company-switch`, `bfcache-reload`.

Antes do login **não** houve requisição de `AuthenticatedApp-*`, `help-panel-*`,
`financeiro-*` nem de chunk de ativação. Depois do login, `AuthenticatedApp-ZKHDNWWB`,
`help-panel-BS5QTS6N` e `financeiro-MYOEF4XZ` carregaram normalmente.

O entry respondeu `200` com `content-length: 16132` e sem `content-encoding`
(16.132 B na rede). O valor citado no brief, 19.438 B gzip, não é reproduzível
pelo navegador; registro a diferença como observação, não como defeito.

### Item 2 — visual

- **Desktop** (viewport 1280×720): cartão branco `764..1164` (centro 964) no
  painel direito (centro 960), rodapé dentro do cartão com texto centralizado
  (centro do texto 964 = centro do cartão). Campos, botão, checkbox e "?" sem
  sobreposição; sem overflow horizontal ou vertical.
- **Mobile** (janela aberta em 390×844, viewport real 374×770): layout empilhado
  (hero em cima, cartão embaixo), cartão de 327 px centralizado, rodapé com
  centro 179 igual ao centro do cartão, sem overflow horizontal e sem texto
  cortado; a página rola na vertical. Print 02.

### Item 3 — teclado, foco e erro

Ordem observada: e-mail → senha → Lembrar-me → Entrar → **documento (BODY)** →
"?" → e-mail. O anel de foco é visível em todos os controles (azul, 2–3 px:
`box-shadow`/`outline`). Enter no formulário envia. Credencial errada mostra
"E-mail ou senha incorretos." em `role=alert`, acima do botão. Na seleção de
empresa: `select` → Entrar na empresa → Voltar → documento → "?", e Enter na
empresa levou à Home. MFA não foi alcançado (campo desabilitado nesta versão,
conforme o guia).

### Item 4 — login real e regressão

Login com a conta de homologação → `#/home`. Financeiro → Aprovações com 13
pendentes, nomes de solicitante e botões do próprio solicitante desabilitados;
Contas a pagar com 10 linhas e total R$ 24.722,14; "?" abriu o guia v5
(`#/ajuda/erp-financeiro-contas-a-pagar`).

### Item 5 — console, CSP e 5xx

Instrumentação de `error`, `unhandledrejection`, `securitypolicyviolation` e
`fetch` na sessão autenticada: **0** erro, **0** violação, **0** 5xx. Header CSP
do documento:

```text
default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk='; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'
```

### Item 6 — tempo

Método: carga fria após logout, `PerformanceNavigationTiming` + Paint Timing,
viewport 1280×720, rede do ambiente. TTFB 114 ms, FCP 648 ms, DCL 621 ms. O
formulário apareceu e aceitou digitação na primeira interação após a carga; a
medida de parede do passo (≈959 ms) inclui a latência da ferramenta e não deve
ser lida como tempo do usuário.

### Item 7 — ajuda por link direto

Sem sessão, `#/ajuda/erp-financeiro-aprovacoes` abre "Aprovações: fila, detalhe
e decisão" v3 · 2026-12-12 sobre a tela de login (print 09). Com sessão, o mesmo
link abre o guia v3.

## Achados

1. **Baixo — Tab cai no documento antes do "?".** Passo: na tela de login, focar
   "Entrar" e pressionar Tab. Esperado: ir direto ao "?" (ou ao próximo
   controle). Obtido: um passo intermediário com `document.activeElement` =
   `BODY` e sem anel visível; o Tab seguinte chega ao "?". Repete-se na seleção
   de empresa. Hipótese: parada de foco do contêiner rolável; sem impacto de
   bloqueio, mas gera um Tab "morto".
2. **Baixo — tamanho do entry diverge do brief.** Servido 16.132 B sem
   `content-encoding`; o brief cita 19.438 B gzip. Pode ser medida de build
   (gzip) contra o arquivo publicado (identity/br sem header). Ação: alinhar a
   métrica no runbook; não afeta funcionamento.
3. **Baixo (documentação) — guia do login não menciona o "?".**
   `docs/userguide/erp-login.md` (v1, 2026-12-04) descreve campos e ações, mas
   não a ajuda contextual, que existe na tela (`erp.login`) e responde pelo
   botão e pelo link direto.

## Correlação entre módulos

- **Provado:** o login entrega a sessão e a Home; o Financeiro abre; Aprovações e
  Contas a pagar consultam; o "?" do Financeiro abre o guia da aba.
- **Não provado:** MFA real (desabilitado), troca de empresa a partir do login
  com mais de uma empresa elegível (o fluxo parou na seleção e seguiu), e
  expiração de sessão durante o login.

## Performance

- Carga do login: TTFB 114 ms, FCP 648 ms, DCL 621 ms; 9 preloads + CSS + 6
  scripts clássicos, sem chunks de shell autenticado.
- Entry 16.132 B, CSS 45.045 B; chunks de login entre 106 B e 15.123 B.
- Sugestões: nada crítico; se o objetivo é reduzir ainda mais, os maiores chunks
  do grafo (15.123 B e 13.415 B) são os candidatos naturais.

## O que falta para o módulo ficar pronto

| Item | Severidade | Impacto | Bloqueia? |
| --- | --- | --- | --- |
| Parada de foco no documento entre Entrar e "?" | Baixo | Um Tab sem feedback para quem usa teclado | Não |
| Guia do login sem o "?" documentado | Baixo | Usuário não descobre a ajuda da tela | Não |
| Métrica de tamanho do entry divergente | Baixo | Confusão de acompanhamento de performance | Não |
| MFA e recuperação de senha | Alto (produto) | Já declarados adiados | Já previsto |

## Gaps e atualizações de documentação

- **DOC DESATUALIZADA:** `docs/userguide/erp-login.md` (v1, 2026-12-04) não cita a
  ajuda contextual (`?`/F1) da tela de login. Ação: incluir em "Ações" que o "?"
  abre o guia `erp-login`.
- **DOC/operação:** o runbook cita 19.438 B gzip para o entry; o arquivo servido
  em hml mede 16.132 B sem codificação. Ação: alinhar a métrica (build ×
  arquivo publicado).
- Sem outras divergências de texto: campos, "Lembrar-me", seleção de empresa e
  mensagem de erro batem com o guia.

## Não testado ou não provado

- Viewport de 1280×800 e aparelho real 390×844: desktop medido em 1280×720 e
  mobile em janela de 374×770 (aberta em 390×844), sem emulação de toque.
- "Sem cache": o navegador foi reiniciado, mas o cache em disco permaneceu; o
  entry tem hash novo e veio da rede, os demais recursos apareceram como cache.
- Erros de JS/CSP durante a carga fria do login: a instrumentação só entra depois
  da página carregada; não houve erro reportado nas ações, mas a carga em si não
  foi instrumentada.
- MFA (campo desabilitado), recuperação de senha e rede lenta/429.

## Prints

Em `docs/qa/evidencias/login-bundle-aa53d0c/`: 01 login desktop, 02 login mobile,
03 erro de credencial, 04 foco visível, 05 seleção de empresa, 06 Home,
07 regressão de Aprovações, 08 Contas a pagar com guia v5, 09 ajuda sem sessão.

Sem commit, push ou deploy.
