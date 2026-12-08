# Reteste em hml — RBAC fatia 3: edição de usuário, reset de senha e D-PWD1 (API `b73b3ac`)

**Data:** 07/12/2026, 18:36–19:07 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**API:** `b73b3ac` (Goose 68)
**Web:** `5069e91` — `app-L3LWDLDT.js`, `Activation-F6YAM4ZW.js`, `AccessAdmin-Y4GSCXUG.js`
**Contas:** owner `ronaldo@amparius.com`; usuário `teste.fatia3.0712@example.com`; pendente `teste.pendente.f3@example.com`; tenant B do CI/CD com `tenant-b.admin@hml.amparius.com` e `tenant-b.operador@hml.amparius.com`.
**Método:** navegador real, abas simultâneas por tenant e chamadas autenticadas feitas da própria sessão; credenciais somente em `d:/dados_hml_amparius.txt`, nenhuma senha ou token reproduzido neste parecer.

> Este reteste substitui o parecer REPROVADO anterior. O defeito crítico (lista com `version: 0` e `PATCH` exigindo `status`) está **corrigido e verificado**.

---

## 1. Veredito

**APROVADO.** Os sete critérios passaram: a lista devolve `version >= 1` para todos, editar nome e redefinir senha funcionam pela UI, o conflito de versão em duas abas aparece com mensagem clara, o duplo clique gera **1** POST, o pendente continua sem reset (API 409), o token vencido mostra **410** com a tela própria, e CSP/Escape/foco estão corretos.

**Isolamento entre tenants: APROVADO (5/5).** A ressalva da rodada anterior está fechada: com um segundo tenant real (criado pelo CI/CD) e sessões simultâneas dos dois lados, lista, edição, reset, `companyId` e filas de aprovação/caixa não vazam entre A e B.

Ressalvas não bloqueantes remanescentes: o modal de reset tem um único campo de senha (sem confirmação); o teste de 429/503 reais não foi exercitado.

---

## 2. Resultado por critério

| # | Critério | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | `GET /v1/identity/users` com `identity.user:read` devolve `version >= 1` para todos | **APROVADO** | Sessão do owner: **200**, 30 usuários, **todos com `version >= 1`** (ex.: aprovador 1, usuário desativado demo 2, `teste.fatia3` 2 na 1ª carga e 5 após as edições; o pendente 1). |
| 2 | Editar só o nome pela UI dá 200, persiste, status não muda; reset pela UI dá 200, revoga sessão, senha antiga 401 e nova funciona | **APROVADO** | “Editar usuário” → nome “Teste Fatia3 Editado” → **200** (“Alteração salva.”), card atualizado e status **Ativo**. “Redefinir senha” → “NovaSenha456” → **200** (“Alteração salva.”); a aba do usuário recarregou no **login**, a senha antiga (`NovaSenha123`) deu **401** e a nova (`NovaSenha456`) deu **200**. |
| 3 | Conflito em duas abas: A salva, B com versão antiga → 409 com mensagem clara | **APROVADO** | Aba A salvou “Teste Fatia3 AbaA” → **200**; aba B (modal aberto antes) salvou “Teste Fatia3 AbaB” → **409 `VERSION_CONFLICT`** e a UI mostrou **“Os dados mudaram. Confira a versão atual e confirme novamente.”** com o botão **“Atualizar dados”**; o formulário ficou desabilitado. |
| 4 | Duplo clique no reset: no máximo 1 POST efetivo | **APROVADO** | Dois cliques síncronos em “Salvar nova senha” → **1 único POST** (`reset-password` 200) e “Alteração salva.”. |
| 5 | Pendente: botão de reset oculto; API 409 `USER_PENDING_ACTIVATION` | **APROVADO** | No card do pendente só há “Editar usuário”, “Reenviar convite”, “Revogar sessões” e “Gerenciar vínculos” — **sem “Redefinir senha”**. API com `version: 1` → **409 `USER_PENDING_ACTIVATION`** (“usuário pendente de ativação não pode ter senha redefinida pelo administrador”). |
| 6 | Token vencido → 410 e mensagem clara na tela de ativação | **APROVADO** | Token vencido do CI/CD (não reproduzido): carga nova em `#/ativar-conta`, senha válida → **410 `TOKEN_EXPIRED`** e tela **“Este link expirou / Peça a quem administra o sistema para reenviar o convite.”** |
| 7 | CSP sem violações nas ações autenticadas; Escape e foco corretos | **APROVADO** | CSP publicada (`script-src 'self'`, `connect-src 'self'`, `form-action 'none'`), nenhuma violação observada nas ações de editar/resetar; `Esc` fechou o diálogo e o foco voltou ao botão **“Editar usuário”** (0 diálogos). |

### 2.1 Isolamento entre tenants (fechamento da ressalva)

Tenant A: `Amparius Funerária Homologação` (`01a22c81…`), owner `ronaldo@amparius.com`.
Tenant B: `Empresa Tenant B Teste` (`01a25282…`), admin e operador do CI/CD, ambos `active` e `version: 1`.

| # | Critério | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Admin de B lista só os 2 usuários de B; admin de A não vê nenhum de B | **APROVADO** | Sessão do admin de B: `GET /v1/identity/users` **200**, exatamente **2** usuários (admin e operador), **1** empresa, **0** aprovações e **0** sessões de caixa; a UI mostrou “Empresa Tenant B Teste”. Sessão do owner de A: **200**, **30** usuários e **nenhum** e-mail `tenant-b`, 2 empresas (matriz e filial de A), 8 aprovações e 5 sessões de caixa, todas de A. |
| 2 | `GET`/`PATCH`/reset cross-tenant com a versão correta → 404/403 e nenhuma mutação | **APROVADO** | A→B (operador de B, `version: 1`): `PATCH` **404 `USER_NOT_FOUND`**; reset **404 `USER_NOT_FOUND`**. B→A (`teste.fatia3`, `version: 5`): `PATCH` **404 `USER_NOT_FOUND`**; reset **404 `USER_NOT_FOUND`**. Sem mutação: B continuou com os nomes “Administrador/Operador Tenant B Teste”, `version: 1`, e o login do operador com a senha original deu **200**; A continuou “Teste Fatia3 AbaA”, `version: 5`, e o login com a senha vigente deu **200**. (O `GET /v1/identity/users/{id}` dá 404 para qualquer usuário, inclusive o próprio — rota não prevista no contrato; ver achado 2.) |
| 3 | `companyId` de outro tenant → 403 `COMPANY_NOT_ALLOWED` | **APROVADO** | A→B: `PUT /v1/identity/users/{id}/groups/{groupId}` com a empresa de B → **403 `COMPANY_NOT_ALLOWED`** (“empresa não pertence ao tenant”). B→A: a mesma chamada com a empresa de A → **403 `COMPANY_NOT_ALLOWED`**. O `GET .../groups` do admin de B devolveu apenas o vínculo de B. |
| 4 | Fila de aprovações, caixa e contexto de empresa não vazam | **APROVADO** | A: 8 aprovações pendentes, **todas** com `company_id` de A; nenhuma de B. B: **0** aprovações. Caixa: A **5** sessões, B **0**. `GET /v1/identity/users` de A com `?company_id=` de B continuou devolvendo os 30 de A; `GET /v1/users/me/visible-modules` com `X-Company-Id` de B (A) e de A (B) devolveu os módulos do **próprio** tenant, sem ID/nome do outro no corpo. |
| 5 | Sessão de A não é aceita no contexto de B; o erro não vaza ID/nome | **APROVADO** | `POST /v1/auth/refresh` com o refresh de A e `companyId` de B → **403 `COMPANY_NOT_ALLOWED`** (“empresa não vinculada ao usuário”), **sem** access token e **sem** ID/nome de B no corpo. O inverso (B→A) deu o mesmo **403** e a mesma mensagem, sem vazamento. Erros de `PATCH`/reset trazem apenas `code` genérico + mensagem. Observação: reutilizar um refresh já rotacionado devolve **401 `REFRESH_REUSE_DETECTED`** e invalida a família (a aba de B caiu no login) — comportamento correto de segurança. |

---

## 3. Achados

Nenhum achado crítico, alto ou médio aberto nesta rodada.

### 1. BAIXO — modal de reset tem um único campo de senha

- **Tela:** “Redefinir senha de …” → “Nova senha” + “Salvar nova senha”.
- **Observado:** não há campo de confirmação (a ativação tem “Nova senha” e “Confirmar senha”).
- **Impacto:** um erro de digitação do administrador só é detectado ao usuário tentar entrar; não bloqueia.

### 2. BAIXO — `GET /v1/identity/users/{id}` responde 404 até para o próprio usuário

- **Observado:** a rota de detalhe não consta da tabela de endpoints do contrato (`docs/contracts/identity-rbac-admin-v1.md` lista `GET /v1/identity/users` e as rotas de grupos). Com o token do owner de A, o `GET` do próprio usuário de teste também devolveu **404**, sem corpo.
- **Impacto:** não bloqueia a UI (a tela lê da lista) e **não** é falha de isolamento; apenas impede verificar o detalhe por ID. Se a rota for desejada, precisa de contrato e teste próprios.

### 3. BAIXO — ressalva de cobertura

- `429` e `503` reais da edição/reset não foram provocados; o comportamento desses estados não foi exercitado.
- O endpoint de caixa rejeita `company_id` como parâmetro (**400**); o escopo é o do principal, como define o contrato, então o teste cross-tenant usou o próprio contexto e não a query.

---

## 4. Correlação entre módulos

**Funciona (provado):**
- Acessos → autenticação: reset pela UI revoga a sessão do usuário (reload cai no login) e a senha antiga deixa de autenticar; a nova entra.
- Acessos → versão otimista: a lista com `version >= 1` alimenta a edição; o conflito em duas abas é detectado pelo servidor e tratado na UI.
- Acessos → ativação: token vencido tem estado terminal próprio (`410`) e o pendente não aceita reset administrativo.
- Permissão: usuário sem `identity.user:write` permanece sem o módulo e recebe 403 na API (verificado na rodada anterior; o build agora não alterou esse caminho).
- Isolamento: RLS por tenant confirmado na lista, em `PATCH`/reset (**404 `USER_NOT_FOUND`**), no vínculo de empresa (**403 `COMPANY_NOT_ALLOWED`**) e no contexto de empresa (`X-Company-Id`/query não trocam o escopo nem vazam o outro tenant).

**Não provado:**
- Comportamento sob 429/503; leitor de tela e responsividade.
- Decisão cross-tenant de aprovação não foi exercitada porque o tenant B não possui aprovações.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Confirmar senha no reset administrativo (UX) | Baixo | Erro de digitação só aparece no login do usuário | Não |
| 2 | Exercitar 429/503 reais nas ações de Acessos | Baixo | Estados de erro não provados | Não |
| 3 | Guia do usuário do fluxo editar/redefinir (rótulos e mensagens) | Baixo | Suporte sem guia atualizado | Não |

---

## 6. Gaps e documentação

| Tipo | Documento/trecho | O que foi visto | Ação |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/qa/hml-reteste-fatia3-2026-12-07.md` (versão anterior) | Dizia REPROVADO por `version: 0` e `status` obrigatório | Este reteste substitui o veredito |
| DOC AUSENTE | `docs/userguide/` | Guia de usuários ainda não descreve o fluxo de editar nome/redefinir senha e as mensagens novas | Atualizar |
| DOC AUSENTE | `docs/contracts/identity-rbac-admin-v1.md` | Não prevê `GET /v1/identity/users/{userId}`, que responde 404; a UI lê o detalhe da lista | Definir se a rota existirá; se sim, contratar e testar |
| DOC DESATUALIZADA | `docs/operations/hml-rbac-fatia3-3ba0d7e-5069e91.md` | Registro anterior dizia que a homologação do reset dependia da interface; agora está provada no build `b73b3ac` | Acrescentar o reteste e o build |

---

## 7. Não testado ou não provado

- `429`/`503` reais na edição/reset; recuperação após falha de rede.
- Confirmação de senha no reset (não existe no modal; observação de UX).
- Leitor de tela, ordem de tabulação completa e responsividade estreita.
- O token vencido foi usado uma única vez; não foi reexecutado.
- Decisão cross-tenant de aprovação: o tenant B não possui aprovações para exercitar o `POST .../decision` com ID alheio.

---

## 8. Evidências e dados

- Lista: **200**, 30 usuários, todos `version >= 1` (ex.: `teste.fatia3` 5 após as edições, aprovador 1).
- Edição: “Teste Fatia3 Editado” → **200**, card atualizado, status **Ativo**.
- Conflito: aba A **200**; aba B **409 `VERSION_CONFLICT`** com “Os dados mudaram…” e “Atualizar dados”.
- Reset: **1 POST** no duplo clique, **200**; sessão revogada; antiga **401**; nova **200**.
- Pendente: botão ausente; API **409 `USER_PENDING_ACTIVATION`**.
- Vencido: **410 `TOKEN_EXPIRED`** e tela “Este link expirou…”.
- CSP: `default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441z…'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`; sem violações observadas.
- Isolamento: B **2** usuários / 1 empresa / 0 aprovações / 0 caixa; A **30** usuários (nenhum de B) / 8 aprovações só de A / 5 sessões de caixa.
- Cross-tenant: `PATCH` e reset **404 `USER_NOT_FOUND`** nos dois sentidos; vínculo com empresa alheia **403 `COMPANY_NOT_ALLOWED`**; refresh com empresa alheia **403**, sem token nem ID/nome no corpo.
- Sem mutação: nomes e versões intactos nos dois tenants; login com as senhas vigentes **200**.
- Reuso de refresh token: **401 `REFRESH_REUSE_DETECTED`** com invalidação da família.
- Credenciais dos usuários de teste e do tenant B apenas em `d:/dados_hml_amparius.txt`; token vencido não reproduzido.

**Conclusão para o Líder:** a fatia 3 está **APROVADA** neste reteste; o bloqueio anterior (versão 0/status) foi corrigido no build `b73b3ac`, o fluxo de editar/resetar/revogar está operável pela UI e o **isolamento entre tenants foi provado (5/5)** com sessões reais de A e B.
