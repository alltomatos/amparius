# Reteste em hml — corrida troca de empresa × logout (web `419743f`, API `c92bf2d`)

**Data:** 09/12/2026, 10:46–10:52 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `419743f` (PR #221) — `index.html` serve **`./dist/app-G7OSKWUC.js`**; bundle carregado `app-G7OSKWUC.js`
**API:** `c92bf2d` (inalterada)
**Referência:** `docs/qa/web-switch-logout-race-98185c0-parecer.md`
**Contas:** owner `ronaldo@amparius.com` (2 empresas); `tenant-b.admin@hml.amparius.com` (outro tenant); `convite.empresa.fba.0912@example.com` (só matriz, para a recusa de empresa)
**Método:** navegador real, tudo pela UI; latência da renovação simulada por atraso instrumentado no `fetch`; rede, CSP, erros de JS e mutações do DOM monitorados.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** O fix funciona nos cinco cenários: a troca normal de empresa atualiza o contexto sem reload e sem erro; a corrida troca→Sair termina no login, **sem “SESSION_CLOSED” nem “REFRESH_INVALID” crus na tela ou em `role=alert`**, a renovação em voo é recusada depois do logout (401) e recarregar não autentica; o login de B logo após sair de A entra na primeira tentativa; a recusa por empresa não permitida continua **aparecendo** (o silêncio é só para `SESSION_CLOSED`); e não houve 5xx, violação de CSP nem erro de JS não tratado.

Ressalva não bloqueante: na recusa de troca, o `role=alert` mostra o **código cru “COMPANY_NOT_ALLOWED”**, sem mensagem amigável. É o mesmo tipo de resíduo que o Analista já anotou como P3 (`REFRESH_INVALID` cru).

### Resultado por cenário

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Login e troca normal de empresa | **APROVADO (contexto)** | Owner na matriz → seletor para **Amparius Filial Homologação**: `POST /v1/auth/refresh` **200**, `visible-modules` **200**, seletor com a Filial selecionada, **sem alerta** e sem reload (`navigation = 1`). As telas abertas são tenant-wide, então não há conjunto de registros exclusivo da empresa para comparar — ver “Não provado”. |
| 2 | Corrida principal: troca em voo + Sair | **APROVADO** | Latência de 1,5 s na renovação: seletor para a outra empresa, Sair durante a troca. Resultado: tela de login, **sem tokens** (`refreshToken`/`accessToken` ausentes), **`raw: []`** e **`alerts: []`** para “SESSION_CLOSED”/“REFRESH_INVALID”; a renovação atrasada concluiu **401** (1.617 ms) depois do logout; recarregar a página permaneceu no login. Repetido duas vezes com o mesmo resultado. |
| 3 | Login B logo após sair de A | **APROVADO** | Após o logout da corrida, login imediato de `tenant-b.admin`: **200** na primeira tentativa, home de B, sem alerta e sem segundo clique. |
| 4 | Troca recusada por permissão | **APROVADO (mensagem crua)** | Usuário só com a matriz; opção da Filial injetada no seletor e `change` disparado: `POST /auth/refresh` **403 COMPANY_NOT_ALLOWED**; o seletor voltou à matriz e o `role=alert` mostrou **“COMPANY_NOT_ALLOWED”** (texto cru, mas visível — não foi silenciado). |
| 5 | Console/rede | **APROVADO** | Nenhum 5xx; **0** violações de CSP; **0** erros de `window.error`/`unhandledrejection`; as únicas falhas de rede foram os **401/403 intencionais** (renovação recusada após logout e troca não permitida). |

---

## 2. Achados de teste

### 1. BAIXO — recusa de troca exibe o código cru “COMPANY_NOT_ALLOWED”

- **Tela/rota:** seletor “Trocar de empresa” (usuário sem vínculo com a empresa escolhida).
- **Passos:** com um usuário só da matriz, forçar a opção da Filial no seletor e trocar.
- **Esperado:** mensagem de recusa compreensível (como nas demais telas de permissão).
- **Obtido:** `POST /v1/auth/refresh` **403** e `role=alert` com o texto **“COMPANY_NOT_ALLOWED”**; o seletor volta à matriz. A recusa **não** é silenciada (correto para o fix), mas o texto é o código técnico.
- **Impacto:** o usuário vê um código em vez de uma explicação; não bloqueia e não afeta o silêncio de `SESSION_CLOSED`.

### 2. Observação metodológica — recusa montada por injeção

- O seletor normal só lista empresas permitidas; para exercitar a recusa foi preciso **injetar** a opção da Filial no DOM e disparar `change`. O branch de `COMPANY_NOT_ALLOWED` foi exercitado, mas não por um caminho humano normal.

### 3. Observação — “dados da empresa nova” provado no contexto

- A troca atualiza seletor, renovação e módulos; as telas abertas (Usuários, Financeiro/Caixa) são tenant-wide e não têm registros exclusivos por empresa para comparar. Não foi provado no nível de dados de uma tela company-scoped.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Troca de empresa → autenticação:** renovação com `companyId` 200 e recarga de módulos; contexto no seletor muda sem reload.
- **Logout × renovação em voo:** a resposta atrasada (401) não reautentica, não grava tokens e não vaza código cru; reload segue no login.
- **Logout → login B:** a sessão encerrada não interfere no login seguinte.
- **Permissão:** a recusa de empresa continua visível (não é engolida pelo silêncio do `SESSION_CLOSED`).

**Não provado:**
- Diferença de registros company-scoped na tela após a troca.
- Recusa por um caminho humano normal (sem injeção da opção).

---

## 4. Performance e otimizações

- Troca normal: `auth/refresh` e `visible-modules` 200, sem atraso perceptível.
- Corrida com 1,5 s de latência: a renovação atrasada concluiu **401** em 1.617 ms, após o logout, sem travar a tela.
- Nenhum 5xx, nenhuma violação de CSP, nenhum erro de JS não tratado.
- Nenhuma otimização necessária.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Traduzir “COMPANY_NOT_ALLOWED” para mensagem amigável no seletor | Baixo | Código técnico na tela | Não |
| 2 | Avaliar o mesmo tratamento para `REFRESH_INVALID` (P3 do Analista) | Baixo | Código cru possível | Não |
| 3 | Provar “dados da empresa nova” em uma tela company-scoped | Baixo | Cobertura do cenário 1 | Não |
| 4 | Exercitar a recusa por um caminho humano (permissão alterada em outra sessão) | Baixo | Cobertura do cenário 4 | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC OK | `docs/qa/web-switch-logout-race-98185c0-parecer.md` | O comportamento observado confere com o fix descrito (logout invalida renovação; troca recusada em silêncio só para `SESSION_CLOSED`). | Nenhuma ação. |
| DOC AUSENTE | `docs/userguide/client-web-navegacao-modulos.md` | O guia descreve a troca de empresa, mas não o comportamento de recusa nem a mensagem ao usuário. | Acrescentar o estado de recusa (quando a mensagem for amigável). |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 7. Não testado ou não provado

- **Dados company-scoped** após a troca (telas abertas são tenant-wide).
- **Recusa por caminho humano normal** (a opção foi injetada no DOM).
- **`REFRESH_INVALID` cru** no seletor (não reproduzido nesta rodada).
- **429/503** reais; leitor de tela; responsividade estreita.
- A latência foi **instrumentada no `fetch`**, não via throttling de DevTools/rede real.

**Dados de teste:** nenhuma conta nova; foram usadas contas existentes (owner, tenant B e `convite.empresa.fba.0912@example.com`). Nenhuma senha foi alterada nesta rodada.
