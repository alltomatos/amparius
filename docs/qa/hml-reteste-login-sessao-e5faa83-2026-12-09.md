# Parecer QA — hml web `e5faa83` (PR #233: expiração, recusa de troca e faixa do login)

- **Ambiente:** https://hml.amparius.com (somente UI, sem alterar código/repo).
- **Build web:** commit `e5faa83`, entry `app-KI3EIT5N.js`; API informada no lote:
  `c92bf2d`. Data: 09/12/2026.
- **Cartões:** D745hd8w (expiração/URL/faixa), cDFTWQLq (recusas da troca),
  gntFjdb1 (faixa some e painel não pisca).
- **Método:** navegador real; 401 e recusas forçados por instrumentação de
  `fetch` na própria página (declarado em cada cenário). Nenhum dado de teste
  foi criado; a preferência de idioma do owner foi devolvida a pt-BR.

## Veredito: **APROVADO COM RESSALVAS**

Os três cartões funcionam no build publicado. A expiração manda a URL para
`#/`, mostra a faixa no idioma da sessão, limpa os tokens e **volta à rota do
módulo** após o login; a recusa de troca mostra mensagem amigável sem código
cru; a faixa some já no envio e **não há painel nem "Carregando" depois do
401**. As ressalvas são de comportamento de borda e de cobertura, não de
regressão dos cartões (item 6).

---

## 1. Build conferido

| Item | Resultado |
|---|---|
| `index.html` | contém `dist/app-KI3EIT5N.js` |
| `/client-api.js` | 31.372 B, sha256 `41b635d0…1397d194` |
| `/auth-session.js` | 14.038 B, sha256 `c0fcd102…1649ee45` |
| `/company-switch.js` | sha256 `315531ea…b7f33df` |
| `/config.js` | 62 B, `{ apiBase: "", environment: "hml" }` |

`client-api.js` e `auth-session.js` estão **idênticos** ao build anterior
`3b7c345` — coerente com o diff do PR #233, que mexe só no app (componentes,
`app.js`, locales e testes). Não há endpoint/header que exponha o commit da API;
`c92bf2d` é o valor informado no lote e não foi verificado de forma
independente.

## 2. Cenários executados

### 2.1 Expiração em Aprovações (D745hd8w + gntFjdb1) — PASSOU

Sessão do owner em pt-BR, rota `#/m/financeiro/aprovacoes`; o GET
`/v1/finance/approvals` foi respondido com 401 sintético (instrumentação).

- Hash no instante do 401: `#/m/financeiro/aprovacoes`; `hashchange` para `#/`
  **15 ms** depois.
- URL final: `https://hml.amparius.com/#/`.
- Faixa: **"Sessão expirada. Entre novamente."**; e-mail pré-preenchido.
- `sessionStorage`: antes `["amparius.auth.refreshToken"]`, depois **vazio**.
  `localStorage` só com `remembered-email` e `locale` (sem tokens).
- Códigos crus (`UNAUTHENTICATED`, `SESSION_CLOSED`, `REFRESH_INVALID`,
  `TENANT_MISMATCH`, `COMPANY_NOT_ALLOWED`): **nenhum visível**.
- Sem flash: amostragem a cada 20 ms a partir do 401 — em **+24 ms** o login já
  estava renderizado (input de e-mail presente), **sem** painel de Aprovações e
  **sem** "Carregando" durante os 900 ms observados.
- CSP: **0** violações (`securitypolicyviolation`); **0** erros JS/rejeições.
- Após login correto: caiu em `#/m/financeiro/aprovacoes` (**não** em
  `#/home`), com o painel de Aprovações. Repetido duas vezes no mesmo build.

### 2.2 Expiração em Caixa (D745hd8w) — PASSOU

401 no GET `/v1/finance/cash-sessions` dentro de Financeiro: URL foi para `#/`,
faixa presente, e-mail preenchido, `refreshToken` removido do storage. Mesmo
comportamento do item 2.1.

### 2.3 Sair normal — PASSOU

"Sair" → `#/`, formulário de login **sem** faixa de sessão expirada,
`sessionStorage` vazio. Repetido depois do cenário 2.5, mesmo resultado.

### 2.4 Recusa de troca de empresa (cDFTWQLq) — PASSOU

Owner com acesso a duas empresas; o corpo do `POST /v1/auth/refresh` da troca
foi reescrito em voo para um `companyId` fora do escopo (UUID aleatório), de
modo que a recusa veio **do backend real** (não de resposta mockada):

- Resposta: **403 `COMPANY_NOT_ALLOWED`**.
- UI: **"Você não tem acesso à empresa escolhida. A empresa anterior continua
  ativa."**; nenhum código cru.
- Seletor voltou à empresa anterior; URL `#/m/financeiro` e painel intactos; sem
  reload e sem perda de dados.
- Sem 5xx e sem erro JS.

### 2.5 Senha errada com faixa de expiração (gntFjdb1) — PASSOU

Com a faixa visível, envio de senha errada:

- A faixa **sumiu já no clique** (texto "Sessão expirada. Entre novamente."
  desapareceu junto com o botão "Entrar" → "Entrando…").
- Após a resposta, restou apenas **"E-mail ou senha incorretos."**, sem faixa e
  sem código cru; `POST /v1/auth/login` → 401 (esperado).

### 2.6 Sem painel/Carregando antes do login — PASSOU (com limite de medição)

Reload em `#/` sem sessão: `sessionStorage` vazio, **sem** "Módulos
disponíveis", **sem** "Carregando" e **sem** navegação de módulos; só login.
Limite: o observador é instalado após o load, então erros/flashes anteriores ao
primeiro script não são capturados (o cenário 2.1 cobre o momento pós-401 com
amostragem de 20 ms).

### 2.7 es-419 (D745hd8w) — PASSOU

Preferência `es-419` aplicada em Configuración; shell e login em espanhol.
Expiração em Financeiro:

- Faixa: **"La sesión expiró. Ingrese nuevamente."**; texto pt-BR ausente.
- `document.documentElement.lang` = `es-419`; URL `#/`; e-mail preenchido.
- Preferência devolvida a pt-BR ao final.

Observação de i18n (fora do escopo do PR): no shell es-419 a aba
**"Aprovações"** do Financeiro continua em português, enquanto as demais
aparecem traduzidas ("Caja/sesiones", "Pagos", "Cuotas", "Cuentas por pagar",
"Cuentas por cobrar"). Já era conhecido.

## 3. Recusa `REFRESH_INVALID` (extra) — mensagem ok, sessão não encerra

Para exercitar o mapeamento de `REFRESH_INVALID`, o `refreshToken` do
`sessionStorage` foi substituído por um valor inválido e a troca de empresa foi
disparada pela UI:

- Backend real respondeu **401 `REFRESH_INVALID`**.
- UI mostrou **"Sua sessão expirou. Entre novamente."** (amigável, sem código
  cru) e o seletor voltou à empresa anterior.
- **Porém** a sessão **não foi encerrada**: URL permaneceu
  `#/m/configuracoes`, a tela continuou montada e o `sessionStorage` manteve o
  token inválido. Só o "Sair" (ou um 401 posterior) encerra.
- Isso difere da renovação preventiva, que em `REFRESH_INVALID` chama
  `expire()`. O caminho `switchCompany` não chama; o PR só traduz a mensagem.

Classificação: **ressalva baixa, follow-up** — a mensagem promete expiração que
não acontece imediatamente; com token realmente revogado o usuário pode
continuar até o access token expirar. O texto também difere da faixa do login
("Sua" × "Sessão expirada"). Não é regressão dos cartões, mas vale decidir se
`switchCompany` deve encerrar em `REFRESH_INVALID`/`REFRESH_REUSE_DETECTED`.

## 4. Saúde

- **CSP:** 0 violações em todas as páginas instrumentadas.
- **Erros JS / rejeições:** 0 capturados nas páginas com listener ativo.
- **5xx:** nenhum. Só falhas esperadas: 401 (login errado, refresh inválido,
  chamada sem bearer), 403 `COMPANY_NOT_ALLOWED` e 404 do probe `/v1/health`
  (endpoint inexistente, não usado pelo app).
- Nenhum código de erro interno apareceu na UI.

## 5. O que não foi provado

- **`TENANT_MISMATCH`**: é pós-condição de cliente (refresh respondido fora de
  ordem). Não reproduzido em hml sem adulterar a resposta; coberto só por teste
  unitário no PR.
- **`REFRESH_REUSE_DETECTED`**: exigiria dois refreshes paralelos com o mesmo
  token; não reproduzido.
- **Silêncio do `SESSION_CLOSED` no seletor**: exigiria logout durante uma troca
  em voo; não exercitado.
- **Destino com query/param** (ex.: `parcelas?id=…`): testado só rota com aba
  (`#/m/financeiro/aprovacoes`).
- **Reload na tela expirada:** a faixa e o destino (memória de módulo) se
  perdem; o login cai em `#/`. É o desenho do §3.3, mas o usuário vê a tela de
  login "limpa" após reload.
- **Recusa de troca na empresa B:** tenant B tem uma única empresa, então não há
  troca recusável para exercitar ali.

## 6. Ressalvas e recomendação

1. **BAIXA — `REFRESH_INVALID` na troca não desloga** (item 3): decidir se o
   caminho deve chamar `expire()` como a renovação preventiva.
2. **BAIXA — i18n parcial:** aba "Aprovações" e textos do Financeiro seguem em
   pt-BR no shell es-419 (pré-existente, fora do escopo).
3. **INFO — reload perde faixa e destino** (por desenho).
4. **INFO — cobertura hml:** `TENANT_MISMATCH` e `SESSION_CLOSED` continuam sem
   prova de UI neste ambiente.

**Conclusão:** o build `e5faa83` entrega o que os três cartões pedem e pode
seguir; as ressalvas acima não bloqueiam e viram follow-up. Nada foi alterado no
repositório; este parecer é o único artefato (não versionado).
