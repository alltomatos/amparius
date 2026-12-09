# Reteste em hml — sessão expirada, P1 e P2 (web `527483d`, API `c92bf2d`)

**Data:** 09/12/2026, 12:43–12:51 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `527483d` — `index.html` serve **`./dist/app-IAPGDFCZ.js`** e os clássicos da raiz
**API:** `c92bf2d` (inalterada)
**Contas:** owner `ronaldo@amparius.com`; `tenant-b.admin@hml.amparius.com` (B); a conta de teste sem senha não foi usada
**Método:** navegador real; 401 e latências instrumentados no `fetch`; rede, CSP e erros de JS monitorados. Nenhuma senha ou token reproduzido.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** A expiração funciona pelo caminho de Acessos: um 401 na lista/detalhe de usuário leva ao login com **“Sessão expirada. Entre novamente.”**, e-mail preenchido, tokens/cache limpos, sem código cru, e recarregar não autentica. O P1 passou (um 401 tardio de A, depois do login B, **não derrubou B**), o P2 foi exercitado de forma adjacente (refresh de A falhando após B também não derrubou B), a senha errada mantém “E-mail ou senha incorretos.”, o Sair e a troca normal seguem funcionando, e não houve 5xx, CSP ou erro de JS.

Ressalvas: um **401 no carregamento de Aprovações não expira a sessão** — mostra “Não foi possível carregar os pedidos de aprovação…” e mantém o usuário logado (só o caminho de Acessos expirou); a tela de login de sessão expirada ficou **em pt-BR mesmo com o locale es-419**; e a URL permaneceu na rota anterior após a expiração. O caminho **preventivo** do P2 não foi forçado diretamente (só o refresh de troca de empresa).

---

## 2. Achados de teste

### 1. MÉDIO — 401 no Financeiro/Aprovações não expira a sessão

- **Tela/rota:** Financeiro → Aprovações.
- **Passos:** logado, um 401 instrumentado em `GET /v1/finance/approvals?status=pending`; abrir a aba Aprovações.
- **Esperado (documentado em `client-web-navegacao-modulos.md`, l. 73):** `AUTHENTICATION_REQUIRED`/sessão expirada → volta ao login.
- **Obtido:** **não** volta ao login; a tela mostra **“Não foi possível carregar os pedidos de aprovação. Tente novamente.”** e o usuário continua autenticado (refresh token presente). O 401 de `/v1/identity/users` (lista/detalhe) expira corretamente.
- **Impacto:** com token vencido no Financeiro, o usuário fica preso em erro de carregamento em vez de ser levado ao login; o tratamento de 401 não é uniforme entre os clientes de módulo.

### 2. BAIXO — mensagem de sessão expirada só em pt-BR

- Com o app em es-419, a expiração pelo detalhe de usuário levou ao login com **“Sessão expirada. Entre novamente.”** em português; não há variante es-419 na tela de login. O e-mail foi preenchido; tokens limpos; sem código cru.

### 3. BAIXO — URL permanece na rota anterior após expirar

- Após o 401, a tela de login aparece, mas a URL continua em `#/cadastros/usuarios`; recarregar permanece no login e não autentica. É cosmético/navegação.

### 4. BAIXO — P1 gera um aviso transitório de carregamento do Aprovações

- Na corrida P1 (401 tardio de A depois do login B), apareceu transitoriamente **“Não foi possível carregar os pedidos de aprovação. Tente novamente.”**; não é aviso de sessão expirada e **B permaneceu autenticado**. O aviso sumiu depois.

### 5. P2 preventivo não provado diretamente

- Foi forçado um **refresh de troca de empresa** de A falhando (401) depois do login B; B permaneceu autenticado, sem aviso. O caminho **preventivo** específico (refresh automático de A) não foi reproduzido com as ferramentas; ver “Não testado”.

---

## 3. Cenários

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Sessão expirada | **APROVADO (Acessos) / ressalva no Financeiro** | 401 na lista de usuários: login com **“Sessão expirada. Entre novamente.”**, e-mail `ronaldo@amparius.com`, refresh token removido, sem “SESSION_CLOSED”/“REFRESH_INVALID” na tela, CSP/erros 0; reload não autentica. 401 em Aprovações **não** expirou (achado 1). |
| 2 | P1 — 401 tardio de A após login B | **APROVADO** | 401 em `GET /v1/finance/approvals?status=pending` atrasado 5 s; Sair e login B antes da resposta; B continuou em `#/home` com token, sem aviso de sessão expirada e sem códigos crus; `lateDone` após o login B. |
| 3 | P2 — refresh de A falhando após B | **APROVADO (adjacente) / preventivo não provado** | Refresh de troca de empresa de A com 401 atrasado 6 s; Sair e login B antes; B permaneceu autenticado, sem aviso, CSP/erros 0. Não foi o refresh preventivo automático. |
| 4 | Senha errada | **APROVADO** | Login com senha errada: `POST /auth/login` 401 e alerta **“E-mail ou senha incorretos.”**; nenhuma mensagem de sessão expirada. |
| 5 | Sair e troca normal | **APROVADO** | Sair volta ao login e limpa o token; troca matriz→filial com `auth/refresh` **200**, seletor na Filial, sem alerta; **0** 5xx, **0** CSP, **0** erro JS observados nos fluxos. |
| 6 | Scripts da borda | **APROVADO** | `index.html` carrega **7 clássicos** (`config.js`, `client-api.js`, `auth-catalog.js`, `auth-session.js`, `company-switch.js`, `bfcache-reload.js`) + SPA `./dist/app-IAPGDFCZ.js`. `/auth-session.js` (13.656 bytes) tem SHA-256 **`f79db91fcb88b46a16e6f3f3bcb55f0fc2f996d5440006735c2ce54f15fbcc71`**, batendo com `f79db91f…cc71`. A página de login usa o clássico **e** o SPA; a lógica de refresh/expiração está no `auth-session.js` e a mensagem no entry do SPA — a validação cobre os dois. |

---

## 4. Correlação entre módulos

**Funciona (provado):**
- **Acessos → autenticação:** 401 na lista/detalhe expira a sessão, limpa tokens/cache e leva ao login com a mensagem nova.
- **Sessão A × login B:** 401 tardio de A (P1) e refresh de A falhando após B (P2 adjacente) não derrubam B.
- **Login:** senha errada não é confundida com sessão expirada.
- **Troca de empresa:** continua funcionando sem reload.

**Quebrado (observado):**
- **Financeiro → autenticação:** 401 no carregamento de Aprovações não leva ao login; fica como erro de carregamento.

**Não provado:**
- Caminho preventivo do P2.

---

## 5. Performance e otimizações

- Expiração: redirecionamento imediato ao login após o 401; sem spinner longo.
- P1: 401 atrasado 5 s, sem travar B; P2 adjacente: 6 s, sem travar B.
- Sem 5xx, sem violação de CSP e sem erro de JS nos fluxos instrumentados.
- Nenhuma otimização necessária.

---

## 6. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Tratar 401 de todos os clientes de módulo (Financeiro/Aprovações) como sessão expirada, ou documentar a exceção | Médio | Usuário com token vencido fica preso em erro no Financeiro | Não para o núcleo; sim para a cobertura completa |
| 2 | Mensagem de sessão expirada em es-419 na tela de login | Baixo | Texto pt-BR em locale espanhol | Não |
| 3 | Resetar a URL para o login na expiração (se desejado) | Baixo | URL antiga após expirar | Não |
| 4 | Provar o refresh preventivo do P2 | Baixo | Cobertura do P2 | Não |

---

## 7. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC DESATUALIZADA / GAP | `docs/userguide/client-web-navegacao-modulos.md` (l. 73) | Diz `AUTHENTICATION_REQUIRED` → “volta ao login”; em hml, 401 de Aprovações **não** volta ao login. | Corrigir o código (preferível) ou documentar a exceção. |
| DOC AUSENTE | `docs/userguide/erp-login.md` | Não descreve o estado **“Sessão expirada. Entre novamente.”** com e-mail preenchido e limpeza de cache. | Acrescentar o estado e o texto. |
| DOC OK | `docs/qa/pr224-p1-p2-75ffc2b-parecer.md` e `docs/qa/pr224-session-exit-dfca55f-parecer.md` | O comportamento de P1/P2 observado confere com o fix descrito. | Nenhuma ação. |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 8. Não testado ou não provado

- **Refresh preventivo automático do P2** (só o refresh de troca de empresa foi forçado).
- **401 nos demais endpoints do Financeiro** (só Aprovações foi exercitado; o comportamento pode variar).
- **Token realmente curto/expirado** — o 401 e as latências foram instrumentados no `fetch`, não por expiração real do token.
- **es-419 na tela de login** (a tela permaneceu pt-BR).
- **429/503**, leitor de tela e responsividade estreita.

**Dados de teste:** nenhuma conta nova; foram usadas contas existentes. Nenhuma senha foi alterada nesta rodada.
