# Reteste em hml — 401 do client-api em módulos (web `1700381`, API `c92bf2d`)

**Data:** 09/12/2026, 13:20–13:30 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `1700381` (PR #227, cartão `20FbV5N8`) — `index.html` serve **`./dist/app-MMWPD34H.js`** + clássicos da raiz
**API:** `c92bf2d`
**Referência:** `docs/qa/pr227-clientapi-401-dc4b08d-parecer.md`
**Método:** navegador real; 401 e latências instrumentados no `fetch`; rede, CSP e erros de JS monitorados. Nenhuma senha ou token reproduzido.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** O 401 do client-api agora expira a sessão nos caminhos de módulo testados: **lista de Aprovações**, **POST de decisão**, **Títulos** e **Caixa** levam ao login com **“Sessão expirada. Entre novamente.”**, e-mail preenchido, tokens limpos e sem código cru. Senha errada em login limpo mostra apenas “E-mail ou senha incorretos.”; o P1 (401 tardio de A após login B) não derruba B; Sair e troca normal seguem intactos; ativação funciona; e não houve 5xx, CSP ou erro de JS.

Ressalvas: após uma expiração, **a faixa “Sessão expirada” não é limpa quando o próximo login falha** — o usuário vê “Sessão expirada” e “E-mail ou senha incorretos.” juntos até recarregar; os requests que provocam a expiração deixam um **aviso transitório de carregamento** antes do login; e a **recuperação de senha não é testável em hml** (rotas `recovery/*` fechadas na borda, sem link de autoatendimento).

### Resultado por cenário

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | 401 na lista de Aprovações | **APROVADO** | `GET /v1/finance/approvals?status=pending` **401** instrumentado → login com **“Sessão expirada. Entre novamente.”**, e-mail `ronaldo@amparius.com`, `refreshToken` removido, **sem** “SESSION_CLOSED”/“REFRESH_INVALID” crus; CSP/erros 0. |
| 2 | 401 no POST de decisão | **APROVADO** | Com `teste.fatia3` (aprovador): `POST /v1/finance/approvals/{id}/decision` **401** → login com a mensagem, e-mail do usuário, token removido, sem código cru; CSP/erros 0. |
| 3 | 401 em Títulos e Caixa | **APROVADO** | `GET /v1/finance/cash-sessions?limit=10` e `GET /v1/finance/titles?limit=10` **401** → login com a mensagem, e-mail preenchido, token removido, sem código cru; CSP/erros 0. |
| 4 | Senha errada | **APROVADO no login limpo / ressalva após expiração** | Em login limpo: alerta **“E-mail ou senha incorretos.”**, sem “Sessão expirada”. Logo após uma expiração, a faixa anterior permanece e aparece junto do aviso de credenciais até recarregar (achado 1). |
| 5 | P1 e Sair/troca normal | **APROVADO** | 401 de A atrasado **12 s** em `cash-sessions`; Sair e login B antes; B permaneceu em `#/home` com token, sem aviso de sessão expirada e sem códigos crus. Troca normal matriz→filial: `auth/refresh` **200**, seletor na Filial, sem alerta; Sair volta ao login. |
| 6 | Ativação / recuperação | **ATIVAÇÃO APROVADA / RECUPERAÇÃO NÃO PROVADA** | Usuário com **DEMO Filial 0712** na Filial: `POST /v1/auth/bootstrap/complete` **200** (417 ms) e login automático. Outro com DEMO Aprovador Fila 0712 na Filial deu **403 NO_PERMISSION** (esperado, grupo sem permissão na empresa). Recuperação: não há link “Esqueci minha senha” e `recovery/*` está fechado na borda (404) — ver “Não provado”. |
| 7 | Console | **APROVADO** | **0** 5xx, **0** violações de CSP, **0** erros de `window.error`/`unhandledrejection`; só os 401 instrumentados. |
| — | Hash do client-api | **APROVADO** | `/client-api.js` (31.372 bytes) SHA-256 **`41b635d08a533cff614d7350d1ab29173b484f2df89e068eaa4702019397d194`** (prefixo `41b635d0`), como informado; entry `app-MMWPD34H.js` e clássicos da raiz carregados. |

---

## 2. Achados de teste

### 1. BAIXO — faixa “Sessão expirada” não some quando o login seguinte falha

- **Tela/rota:** login após expiração.
- **Passos:** deixar a sessão expirar; na tela de login, digitar senha errada e enviar.
- **Esperado:** apenas “E-mail ou senha incorretos.”.
- **Obtido:** a faixa **“Sessão expirada. Entre novamente.”** continua visível junto do alerta de credenciais; recarregar limpa a faixa e então só aparece “E-mail ou senha incorretos.”.
- **Impacto:** mensagens conflitantes no mesmo estado; não é falha de segurança nem dispara expiração pelo login.

### 2. BAIXO — aviso transitório do request que provocou a expiração

- Antes de ir ao login, a tela mostra por instantes “Não foi possível carregar as sessões de caixa.” / “Não foi possível carregar os títulos.” / “Não foi possível carregar os pedidos de aprovação.”; o login com a mensagem vem em seguida e o aviso não persiste. Não é aviso de sessão expirada.

### 3. Observação — recuperação de senha indisponível em hml

- A tela de login não oferece “Esqueci minha senha” e as rotas `recovery/*` estão fechadas na borda (404), conforme `docs/design/auth-01d-telas-login.md` e `docs/operations/hml-login-publicacao.md`. Não é defeito deste fix; é limitação de ambiente.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Financeiro (Aprovações, Títulos, Caixa) → sessão:** 401 agora leva ao login com a mensagem, em lista, POST e leituras.
- **Sessão A × B:** 401 tardio de A não derruba B.
- **Login:** senha errada não dispara expiração.
- **Ativação:** o fluxo de convite conclui e autentica.
- **Troca/Sair:** normais e sem erro.

**Não provado:**
- Recuperação de senha em hml (rotas fechadas).
- Expiração por token realmente vencido (401 foi sintético).

---

## 4. Performance e otimizações

- Expiração: ida ao login imediata após o 401; sem spinner longo.
- Ativação: `bootstrap/complete` **200** em 417 ms.
- P1: 401 atrasado 12 s, sem travar B.
- Sem 5xx, CSP ou erro de JS.
- Nenhuma otimização necessária.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Limpar a faixa de sessão expirada ao enviar novo login (sucesso ou falha) | Baixo | Mensagens conflitantes | Não |
| 2 | Evitar o aviso transitório de carregamento quando o 401 vai expirar | Baixo | Ruído antes do login | Não |
| 3 | Documentar o estado “Sessão expirada. Entre novamente.” no guia | Baixo | Guia incompleto | Não |
| 4 | Disponibilizar/testar recuperação de senha em hml quando as rotas abrirem | Baixo | Cobertura futura | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC OK | `docs/userguide/client-web-navegacao-modulos.md` (l. 73) | `AUTHENTICATION_REQUIRED`/sessão expirada → volta ao login; agora confere também no Financeiro. | Nenhuma ação. |
| DOC AUSENTE | `docs/userguide/erp-login.md` | Não descreve **“Sessão expirada. Entre novamente.”**, e-mail preenchido e limpeza de cache. | Acrescentar o estado. |
| DOC OK | `docs/design/auth-01d-telas-login.md` (l. 263) e `docs/operations/hml-login-publicacao.md` | Confirmam que não há autoatendimento de recuperação e que `recovery/*` está fechado na borda. | Nenhuma ação. |
| DOC OK | `docs/qa/pr227-clientapi-401-dc4b08d-parecer.md` | O comportamento observado confere com o fix do Analista. | Nenhuma ação. |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 7. Não testado ou não provado

- **Recuperação de senha** em hml (sem link; `recovery/*` 404 na borda).
- **Expiração por token realmente vencido** — o 401 e as latências foram **instrumentados no `fetch`** (simulação), não por expiração real.
- **P1 com rede real lenta** — o atraso de 12 s foi instrumentado.
- **429/503**, leitor de tela e responsividade estreita.

**Dados de teste:** criados `ativacao.clientapi.1700@example.com` (ativação 403 NO_PERMISSION por grupo sem permissão na empresa) e `ativacao.clientapi.1700b@example.com` (ativação 200, login automático); senhas apenas em `d:/dados_hml_amparius.txt`. Nenhuma senha existente foi alterada.
