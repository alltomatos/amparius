# Reteste em hml — cache do seletor de empresa descartado no logout (web `1b426dc`, API `c92bf2d`)

**Data:** 08/12/2026, 19:08–19:18 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `1b426dc` — bundles carregados **`app-EWP5JXIB.js`** e **`AuthenticatedApp-JIURNWDS.js`**
**API:** `c92bf2d` (conforme briefing)
**Cartão:** `QugfqMz2` — cache do seletor de empresa descartado no logout
**Contas:** A = owner `ronaldo@amparius.com` (2 empresas, mesmo tenant); B = `tenant-b.admin@hml.amparius.com` (outro tenant, 1 empresa)
**Método:** navegador real, mesma aba sem reload entre logout e login B; rede, CSP e mutações do DOM instrumentados; nenhuma senha ou token reproduzido.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** O cache do seletor é descartado no logout: no login de B, inclusive no primeiro render, o seletor e o detalhe de usuário não mostraram nenhuma empresa de A; a lista de B veio correta; e, com a requisição de empresas de A **em voo** no momento do Sair (latência simulada), B continuou vendo só as suas empresas. A troca de empresa com A funciona sem 4xx/5xx e sem violação de CSP.

Ressalvas: recarregar a página com sessão ativa **volta ao login** (comportamento conhecido de “reload desloga”, não introduzido por esta correção; a troca não vaza dados), e o guia não diz que o **Sair** também limpa o cache do seletor (só a troca de empresa está documentada).

### Resultado por cenário

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | A→B na mesma aba, sem reload: seletor nunca mostra empresa de A, nem no 1º render | **APROVADO** | Com A: seletor com **Amparius Funerária Homologação** e **Amparius Filial Homologação**. Após Sair (SPA, `navigation = 1`) e login B: seletor só com **Empresa Tenant B Teste**; `GET /v1/companies?limit=50` de B devolveu só a empresa de B; **MutationObserver** durante todo o login/1º render de B registrou **zero** ocorrências dos nomes de A. |
| 2 | Detalhe de usuário logo após login B | **APROVADO** | Detalhe de “Administrador Tenant B Teste”: **“Proprietario · Todas as empresas”**, sem qualquer nome de empresa de A; observer sem vazamento. |
| 3 | Troca de empresa normal (sessão e sem logout), sem 4xx/5xx | **APROVADO (A) / NÃO PROVADO (B)** | Com A: troca matriz → **Amparius Filial Homologação** refletiu no cabeçalho; `POST /v1/auth/refresh` **200**, `visible-modules` **200**, `ui-preference` **200**, **0** 4xx/5xx. B tem **uma única empresa**, então não há troca possível na sessão B — não provado nesse caso. |
| 4 | Sair com carregamento de empresas em voo (latência simulada) | **APROVADO** | Latência de 1,5 s em `/v1/companies`: o Sair foi clicado **708 ms** após entrar, a requisição de A partiu ~203 ms após entrar e **concluiu ~1,1 s depois do logout** (200); após o login B, só **Empresa Tenant B Teste**, zero nomes de A no DOM. Repetido com 800 ms de latência: mesmo resultado. |
| 5 | Voltar/avançar após logout; recarregar | **APROVADO (sem vazamento) / RESSALVA (reload desloga)** | Após o logout: Voltar levou a `#/home`, mas a tela era o **login** e sem nomes de A/B; Avançar voltou a `#/`. Recarregar no login manteve o login, sem nomes. Com sessão B ativa, recarregar caiu no login (ver achado 1), sem nenhum nome de A ou B. |
| 6 | Regressões: es-419/pt-BR, foco/Esc, filtros, editar, CSP, 4xx/5xx | **APROVADO** | es-419: **“Cambiar de empresa”**, detalhe **“Cerrar”/“Activo”**; foco entra no “Cerrar” e `Esc` devolve ao botão da linha; filtro `active` mostrou os 2 usuários de B; editar nome **PATCH 200** (229 ms) e reversão **PATCH 200** (284 ms); pt-BR restaurado; **0** violações de CSP e **0** 4xx/5xx nas 17 requisições da fase de regressão. |

---

## 2. Achados de teste

### 1. MÉDIO — recarregar a página com sessão ativa volta ao login (débito conhecido)

- **Tela/rota:** qualquer rota autenticada (testado em `#/home` com a sessão de B).
- **Passos:** login B → recarregar a página.
- **Esperado (implícito em “recarregar”):** manter a sessão ou, ao menos, não perder o contexto sem aviso.
- **Obtido:** a página fica em `#/home`, mas exibe a tela de **login** (“Gestão completa…”, campo de e-mail), sem `Sair` e sem empresa; o refresh token continua no `sessionStorage`, porém **nenhuma chamada a `/auth/refresh`** foi feita na carga (0 entradas de recurso de auth após o reload).
- **Impacto:** o usuário perde a sessão ao recarregar. É o débito **“reload desloga”** já conhecido da fila, **não introduzido** por `1b426dc`; nesta rodada ele não vaza empresas de A. Não bloqueia a correção do cache.

### 2. BAIXO — guia não diz que o Sair limpa o cache do seletor

- O guia documenta que a **troca de empresa** limpa o cache do tenant anterior, mas descreve **Sair** apenas como “encerra a sessão e volta ao login” (ver seção 6).

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Logout → login B:** o seletor e o detalhe de usuário usam apenas as empresas de B; nenhum nome de A no DOM em nenhum momento observado.
- **Troca de empresa (A):** atualiza cabeçalho e módulos via `auth/refresh` + `visible-modules`, sem erro.
- **Cache em voo:** a resposta atrasada de empresas de A, concluída depois do logout, não apareceu para B.
- **es-419/pt-BR:** rótulos do seletor e do detalhe coerentes com o idioma.

**Não provado:**
- Troca de empresa na **sessão B** (B tem uma única empresa).
- Corrida exata entre a resposta atrasada de A e o **primeiro render** de B: com o tempo de ferramenta, a resposta atrasada concluiu antes do login B; o que se prova é que, mesmo assim, B não herdou o cache.

---

## 4. Performance e otimizações

- Login/entrada e carregamento de empresas: requisições **200**; a lista de B veio em uma chamada de `/v1/companies?limit=50`.
- Troca de empresa (A): 3 requisições (refresh, módulos, preferência), todas 200, sem 5xx.
- Latência simulada de 1,5 s e 0,8 s: a interface não travou; após o logout, a resposta atrasada foi descartada para B.
- Fase de regressão: 17 requisições, **0** 4xx/5xx e **0** violações de CSP.
- Nenhuma otimização necessária para esta correção.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Resolver o “reload desloga” (restaurar sessão na carga ou avisar) | Médio | Perda de sessão ao recarregar | Não para esta correção; débito conhecido |
| 2 | Documentar que Sair limpa o cache do seletor | Baixo | Suporte sem o comportamento documentado | Não |
| 3 | Provar troca de empresa em uma sessão B com 2+ empresas | Baixo | Cobertura do cenário 3 em B | Não |
| 4 | Corrida exata resposta-atrasada × 1º render de B | Baixo | Cobertura do pior instante | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC AUSENTE | `docs/userguide/client-web-navegacao-modulos.md` (l. 46–50) | Diz que a **troca de empresa** limpa o cache do tenant anterior, mas **Sair** só “encerra a sessão e volta ao login”; não menciona o descarte do cache do seletor. | Acrescentar que Sair também limpa a lista/cache de empresas. |
| DOC OK | `docs/contracts/control-plane-context-v1.md` (l. 93–95) | A troca de empresa exige o fluxo autenticado; nada contradiz o observado. | Nenhuma ação. |
| DOC OK | `docs/qa/web-switcher-cache-logout-1b426dc-parecer.md` | Ressalvas do Analista (reset antes do clear; sem teste de load em voo na UI) — esta rodada cobre o load em voo pela UI. | Nenhuma ação. |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 7. Não testado ou não provado

- **Troca de empresa na sessão B** (B tem só uma empresa).
- **Corrida exata** entre a resposta atrasada de A e o primeiro render de B (a resposta concluiu antes do login B por latência da ferramenta; não houve vazamento).
- **Reload mantendo sessão** — o comportamento atual é voltar ao login (débito conhecido).
- **Leitor de tela real** e responsividade estreita do seletor/detalhe.
- **429/503** reais e queda de rede no meio do logout.

**Dados de teste:** nenhum usuário novo; A = owner, B = admin do tenant B existente. Nenhum dado de outro tenant foi exibido no contexto de B.
