# Reteste em hml — ativação de usuário com tela (API `95579c0`, web `eb5b3b8`)

**Data:** 07/12/2026, 16:35–17:25 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**API:** `staging-95579c0` (main `95579c0`) — `bootstrap/complete` com `companyId` opcional
**Web:** `eb5b3b8` — bundles `app-O5JHSX2G.js` e `Activation-KY6H7XKX.js`; scripts raiz republicados pelo CI/CD
**Contas:** owner `ronaldo@amparius.com`; usuários de teste `teste.uiativ0712@example.com` (empresa única) e `teste.uimulti0712@example.com` (Original + Filial); aprovador `homolog0612`.
**Método:** navegador real; criação pela UI; ativação pela UI com carga nova do link. Nenhuma senha reproduzida.

---

## 1. Veredito final

**APROVADO COM RESSALVAS.** Depois da republicação dos scripts raiz, a tela de ativação funciona de ponta a ponta: token sai do endereço, senha definida, login automático e empresa ativa; multiempresa mostra os cards, a segunda chamada leva o `companyId` escolhido e o token **não** é consumido na seleção; link usado e token inválido têm estados próprios.

Ressalvas: token **expirado** não foi obtido (não provado); senha vazia mostra a mensagem técnica **“corpo inválido”** em vez de uma orientação; foco inicial no título com anel visível; colar o link em aba já aberta não monta a tela; contrato e guia do usuário desatualizados/ausentes.

---

## 2. Confirmação do que está servido (pré-condição)

| Arquivo | Servido | `completeActivation` | `bootstrap/complete` |
| --- | --- | --- | --- |
| `/client-api.js` | **200**, 30.823 caracteres (`cache: reload`) | **sim** | **sim** |
| `/auth-session.js` | **200**, 10.550 caracteres | **sim** | — |
| `app-O5JHSX2G.js` / `Activation-KY6H7XKX.js` | 200 | — | — |

Os tamanhos em caracteres ficam abaixo dos bytes do manifesto (30.912/10.644) por causa dos acentos em UTF-8; o conteúdo tem as funções e a UI passou a chamar a API. **O bloqueio anterior (scripts raiz antigos) está resolvido.**

---

## 3. Resultado por critério

| # | Critério | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Criar pela UI usuário pendente de UMA empresa e obter o token | **APROVADO** | “Criar usuário” com `DEMO Aprovador Fila 0712` na Original gerou usuário + código de 64 caracteres; o usuário multiempresa também foi criado pela UI (grupo na Original + `DEMO Filial 0712` na Filial). |
| 2 | Link, token sair do endereço, senha, login automático e empresa ativa | **APROVADO** | Carga nova em `#/ativar-conta?token=…` renderizou o formulário e o endereço passou a **`#/ativar-conta`** (token removido) **[O]**. Senha válida → `POST /v1/auth/bootstrap/complete` **200** e login automático na **Amparius Funerária Homologação** (home com 2 módulos) **[O]**. |
| 3 | Link usado; token inválido; expirado | **APROVADO (usado/inválido); EXPIRADO NÃO PROVADO** | Reabrir o link consumido, preencher a senha e enviar → **409 `TOKEN_ALREADY_USED`** e tela “Esta conta já foi ativada / Este link de ativação já foi usado… / Ir para o login” **[O]**. Token aleatório → **400** e tela “Link inválido / Peça a quem administra o sistema para reenviar o convite.” **[O]**. Token expirado não foi obtido (sem meio de gerar) — **não provado**. |
| 4 | Multiempresa: cards, 2ª chamada com `companyId`, token não consumido na seleção | **APROVADO** | Usuário com 2 vínculos. Senha → primeiro `POST` **200** e tela “Sua conta tem acesso a mais de uma empresa. Escolha uma:” com **Amparius Funerária Homologação** e **Amparius Filial Homologação** (CNPJ mascarado) **[O]**. Escolher a Original → segundo `POST` com **`companyId = 01a22c81-126f…`** (corpo observado) **200**, login automático e seletor com as duas empresas **[O]**. O sucesso da 2ª chamada prova que a seleção **não consumiu** o token **[O]**. |
| 5 | `companyId` inválido → 403 sem consumir o token | **APROVADO** | Na rodada anterior (API): `companyId` inexistente → **403 `COMPANY_NOT_ALLOWED`**; a chamada válida seguinte deu 200, sem consumo. A UI só oferece empresas válidas. |
| 6 | CSP sem violações; senha vazia com mensagem; tela não promete regra de senha | **PARCIAL** | CSP publicada (`script-src 'self'`, `connect-src 'self'`, `form-action 'none'`) e nenhuma violação observada; `Activation-KY6H7XKX.js` 200 **[O]**. Senha vazia → `POST` **400** e mensagem inline **“⚠ corpo inválido”** (técnica, não “informe uma senha”) **[O]**. A tela **não** exibe texto de regra de senha **[O]**. |

---

## 4. Achados

### 1. CRÍTICO — resolvido: scripts raiz antigos impediam qualquer ativação

- **Antes:** `/client-api.js` (30.572 B) e `/auth-session.js` (10.161 B) sem `completeActivation`; “Ativar conta” caía em “Ativação indisponível” com **0 POST**.
- **Depois da republicação:** ambos com `completeActivation`; a UI chama a API e ativa (itens 2–4). **Fechado**, com a recomendação de incluir esses arquivos no checklist/SHA de deploy (o registro operacional só conferia os bundles com hash).

### 2. MÉDIO — senha vazia mostra “corpo inválido”

- **Tela:** ativação, campos vazios → “Ativar conta”.
- **Obtido:** `POST` 400 e inline “⚠ corpo inválido”.
- **Esperado:** “Informe uma senha” / “A senha não atende à política”.
- **Impacto:** mensagem técnica não orienta o convidado.

### 3. BAIXO — foco inicial no título, com anel de foco visível

- **Observado:** o `<h1>` recebe o foco e mostra contorno azul; o primeiro campo (nova senha) não é focado. Leitor de tela ouve o título (bom), mas o anel parece um campo selecionado.

### 4. BAIXO — link colado em aba já aberta não monta a tela

- **Passos:** com o app carregado, alterar só o hash para `#/ativar-conta?token=…`.
- **Obtido:** a tela anterior permanece e o token fica no endereço; só **carga nova** renderiza a ativação e limpa a URL. O convite costuma abrir em aba nova, mas colar o link na aba atual é um caso real.

### 5. BAIXO — expirado não testável sem meio de gerar token vencido

- **Obtido:** não há como produzir um token expirado pela UI; o estado `410 TOKEN_EXPIRED` não foi exercitado. Pedir ao CI/CD via banco.

### 6. DOC — contrato de `bootstrap/complete` ainda diz `companyId` obrigatório

- `docs/contracts/auth-login-v1.md` §`bootstrap/complete` descreve `companyId` como obrigatório; a API aceita ausência (provado: 200 sem `companyId`) e devolve `company_selection_required` quando há mais de uma empresa.

---

## 5. Correlação entre módulos

**Funciona (provado):**
- Acessos → convite → ativação: usuário criado pela UI, token de 64 caracteres, ativação pela tela, login automático e empresa ativa.
- Ativação → RBAC/empresa: empresa única resolve sozinha; multiempresa devolve as duas e o `companyId` escolhido entra no token; o seletor mostra as empresas do usuário.
- Aprovações: o usuário ativado entra no Financeiro (2 módulos no caso do grupo de filial).

**Quebrado/ressalva:**
- Mensagem de senha vazia é técnica (“corpo inválido”).
- Estado expirado não exercitado; link em aba já aberta não monta.

**Não provado:**
- Token expirado; `429`/`503` reais; leitor de tela/responsividade; isolamento entre tenants.

---

## 6. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Incluir `/client-api.js` e `/auth-session.js` no checklist/SHA de deploy | Crítico (processo) | Republicar o app sem eles quebra a ativação | Sim (processo) |
| 2 | Mensagem de senha vazia/fraca orientativa | Médio | Convidado não entende o erro | Não |
| 3 | Gerar token expirado e testar `410` | Baixo | Estado não provado | Não |
| 4 | Foco inicial no primeiro campo; remover anel do título | Baixo | Acessibilidade/estética | Não |
| 5 | Suportar link em aba já aberta (ou documentar “abrir em nova aba”) | Baixo | Link não funciona na aba atual | Não |
| 6 | Guia do usuário da ativação | Baixo | Sem documentação para o convidado | Não |
| 7 | Seletor de empresa explícita no “Criar usuário” (fatia 1) | Médio | Criar usuário multiempresa exige trocar a empresa ativa | Não para ativação |

---

## 7. Gaps e documentação

| Tipo | Documento/trecho | O que foi visto | Ação |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/contracts/auth-login-v1.md` §`bootstrap/complete` | Diz `companyId` obrigatório; a API aceita ausência e devolve `company_selection_required` | Atualizar o contrato |
| DOC DESATUALIZADA | `docs/operations/hml-ativacao-95579c0-eb5b3b8.md` | Confere SHA só dos bundles; os scripts raiz ficaram antigos e quebraram a ativação | Incluir os arquivos não versionados e registrar a republicação |
| DOC AUSENTE | `docs/userguide/` | Sem página da ativação de conta (o guia de convite cobre só o convite) | Criar com link, estados e pós-ativação |
| GAP | `docs/design/rbac-03-ativacao-usuario-tela.md` §4 | Prevê 400 inline para senha; a API devolve “corpo inválido”/“dados inválidos” | Alinhar contrato/código ou o texto do desenho |

---

## 8. Não testado ou não provado

- Token **expirado** (`410`) — sem meio de gerar; pedir ao CI/CD via banco.
- `429` e `503` reais da ativação; recuperação após falha de rede.
- Leitor de tela, ordem de tabulação completa e responsividade estreita.
- Isolamento entre tenants (só um tenant).
- Ativação com usuário cujo grupo não tem `context:read` (o grupo de teste tem).

---

## 9. Dados e evidências

- Servidos: `/client-api.js` 30.823 caracteres com `completeActivation` + `bootstrap/complete`; `/auth-session.js` 10.550 caracteres com `completeActivation`.
- Empresa única: link → formulário (URL limpa) → `POST` 400 (vazio, “corpo inválido”) → `POST` **200** com senha → login automático na Original.
- Multiempresa: 1º `POST` **200 `company_selection_required`** (cards Original/Filial); 2º `POST` com `companyId` da Original **200** → login.
- Usado: **409 `TOKEN_ALREADY_USED`** → tela “Esta conta já foi ativada”.
- Inválido: **400** → tela “Link inválido”.
- CSP: `default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-441z…'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`; sem violações.
- Capturas: home do usuário ativado (`screenshot-1796673270353.png`), cards multiempresa (`screenshot-1796673469650.png`) e formulário (`screenshot-1796672831021.png`).
- Credenciais dos usuários de teste apenas em `d:/dados_hml_amparius.txt`.

**Conclusão para o Líder:** a ativação pela UI está **funcional** (empresa única e multiempresa), com ressalvas de mensagem de senha, estado expirado não provado e documentação. O defeito crítico anterior era de deploy e foi corrigido pela republicação dos scripts raiz.
