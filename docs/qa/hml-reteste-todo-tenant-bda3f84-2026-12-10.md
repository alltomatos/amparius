# Parecer QA — hml web `bda3f84` (PR #257: reenvio de convite com vínculos só globais)

- **Ambiente:** https://hml.amparius.com, somente UI e leitura do repositório.
- **Build web:** `bda3f84` (PR #257, cartão **fsN4MZ3A**); entry servido
  **`app-NRQPJOTQ.js`**; API informada `c92bf2d`.
- **Data:** 10/12/2026. Nada foi alterado no repositório; este parecer é o
  único artefato (não versionado). Dados de teste no item 6.
- **Método:** navegador real, com a UI em pt-BR e es-419. Os textos foram lidos
  da tela; nenhuma conclusão veio só do código.

## Veredito: **APROVADO COM RESSALVAS**

O cartão `fsN4MZ3A` está **corrigido e observado**: um pendente com vínculos
apenas “Todo o tenant” tem o botão **Reenviar convite** focável, com
`aria-disabled`, motivo visível e clique/Enter **sem diálogo e sem POST**. A
regressão de “sem grupos” continua bloqueada; com vínculo de empresa o reenvio
abre a confirmação; após acrescentar um vínculo com empresa o botão libera; a
criação com dois grupos persiste os dois vínculos; e pt-BR/es-419 estão
corretos. As ressalvas são de **prova**, não de comportamento: o estado P3
“empresa direta + vínculos só globais” não foi localizável/criável pela UI, e o
POST real de reenvio/ativação não foi exercitado.

---

## 1. Build conferido

| Item | Resultado |
|---|---|
| `index.html` | entry `dist/app-NRQPJOTQ.js` |
| `/auth-session.js` | sha256 `19e85e38…9ddedefdc` (inalterado) |
| CSP | `script-src 'self'`, sem inline; **0 scripts inline** |
| Diff | 4 arquivos, +40/−5: `AccessAdmin.jsx`, 2 catálogos e 1 teste; sem API/contrato/CSP |

## 2. Cenários

| # | Cenário | Resultado |
|---|---|---|
| 1 | Pendente só “Todo o tenant” (pt) | **APROVADO** |
| 2 | Pendente sem grupos (regressão #255) | **APROVADO** |
| 3 | Pendente com vínculo de empresa | **APROVADO** |
| 4 | Após vincular grupo a empresa, libera | **APROVADO** |
| 5 | Empresa direta + vínculos só globais (P3) | **NÃO REPRODUZIDO / NÃO PROVADO** |
| 6 | Criação com dois grupos | **APROVADO** |
| 7 | pt-BR e es-419 (usted) | **APROVADO** |
| 8 | CSP 0, sem erro JS/5xx | **APROVADO** na passagem instrumentada |

### 2.1 Cenário 1 — vínculos só globais — APROVADO

Usuário **“Convite Tenant 0812”** (`convite.tenant.0812@example.com`), status
“Aguardando ativação”, com o grupo **“DEMO Aprovador Fila 0712 · Todo o
tenant”**:

- **Foco por Tab:** com o foco em “Editar usuário”, um **Tab** levou ao botão
  **“Reenviar convite”** (`document.activeElement`), que também aparece como
  `[disabled]` na árvore de acessibilidade.
- **`aria-disabled="true"`**, `tabIndex=0`; o motivo está em
  `aria-describedby="resend-blocked-…"` e visível:
  **“Vincule um grupo do usuário a uma empresa antes de reenviar o convite.”**
- **Clique** e **Enter**: nenhum diálogo abriu e o contador de
  `POST …/resend-invite` ficou em **0**; nenhum alerta.

### 2.2 Cenário 2 — sem grupos (regressão #255) — APROVADO

Usuário **“Detalhe Sem Grupo 0812 Editado”**, pendente, “Sem departamentos”:

- motivo **“Usuário sem grupo. Atribua um grupo antes de reenviar o convite.”**;
- botão `aria-disabled="true"`; clique sem diálogo e **0** POST.

### 2.3 Cenário 3 — vínculo de empresa — APROVADO

Usuário **“Teste Pendente F3”**, pendente, grupo
“DEMO Aprovador Fila 0712” com empresa:

- o botão **não** tem `aria-disabled` nem motivo; o clique abriu o diálogo
  **“Reenviar convite”** (“O novo código invalida o convite anterior.”) com
  “Confirmar / Cancelar / Fechar”.
- Cancelei: **0** POST e nenhum envio. O POST real não foi confirmado para não
  disparar convite/e-mail; a autorização do endpoint é coberta por teste do PR.

### 2.4 Cenário 4 — vínculo com empresa libera — APROVADO

No **Convite Tenant 0812** (bloqueado), abri “Gerenciar vínculos”, escolhi
“DEMO Aprovador Caixa 1012” + **“Empresa ativa”** e salvei:

- o diálogo passou a listar
  “DEMO Aprovador Caixa 1012 · Empresa ativa” e
  “DEMO Aprovador Fila 0712 · Todo o tenant”;
- ao fechar, o motivo sumiu e **“Reenviar convite” ficou sem
  `aria-disabled`**, liberado.
- Depois removi o vínculo acrescentado (confirmação “Confirme a remoção deste
  vínculo de grupo.”) e o botão voltou a bloquear — o teste não deixou o
  usuário liberado.

### 2.5 Cenário 5 — empresa direta + vínculos só globais — NÃO PROVADO

Tentei alcançar o estado P3 de três formas, sem manipular banco/servidor:

1. **Busca na lista:** não encontrei usuário pendente com esse estado; os
   pendentes visíveis têm ou grupo sem vínculo, ou vínculo com empresa, ou só
   “Todo o tenant” (sem indicação de empresa direta).
2. **Criação pela UI:** o formulário “Criar usuário” só oferece vínculos por
   grupo (checkbox + “Empresa do vínculo”); **não há campo de empresa direta**.
3. **Detalhe/API:** “Ver detalhes” mostra apenas grupos; a API de detalhe
   (`GET /v1/identity/users/{id}`) devolve `email`, `groups`, `id`, `name`,
   `permissionVersion`, `status`, `version` — **sem** campo de empresa direta.

Portanto **não observei** o estado “empresa direta + vínculos só globais” em
hml. Pela regra do PR (todos os vínculos globais), ele **bloquearia**; se a
ativação continuaria possível depende de `identity.user_company` + permissão
efetiva, que não é visível na UI e não foi testada. O guia atual diz que grupo
só com “Todo o tenant” falha na ativação com `403 COMPANY_NOT_ALLOWED`, o que
apoia o bloqueio; a ressalva P3 do Analista (empresa direta preservada) segue
como hipótese de código, **não como observação**.

### 2.6 Cenário 6 — criação com dois grupos — APROVADO

Criei o usuário sintético **“QA Dois Grupos 1012”**
(`qa.doisgrupos.1012@example.com`) com:

- **DEMO Aprovador Fila 0712 · Empresa ativa**;
- **DEMO Filial 0712 · Todo o tenant**.

Após salvar, o cartão lista os dois grupos e “Gerenciar vínculos” mostra
exatamente os dois vínculos, com os escopos corretos — persistência confirmada
pela leitura de volta da própria API/UI. O código de ativação foi exibido uma
vez e **não foi copiado**.

### 2.7 Cenário 7 — pt-BR e es-419 — APROVADO

Em **es-419** (usuário e telas):

- “Reenviar invitación” com `aria-disabled="true"` e motivo
  **“Vincule un grupo del usuario a una empresa antes de reenviar la
  invitación.”** (usted);
- “Pendiente de activación”, “Ver detalles”, “Editar usuario”,
  “Revocar sesiones”, “Gestionar asignaciones”, “Crear usuario”;
- Tab a partir de “Editar usuario” focou “Reenviar invitación”; clique sem
  diálogo e **0** POST.
- Sem grupos: **“Usuario sin grupo. Asigne un grupo antes de reenviar la
  invitación.”** e “Sin departamentos”.

Nenhum rótulo em português foi encontrado nesses cartões em es-419.

### 2.8 Cenário 8 — saúde — APROVADO (com limite)

- **CSP:** header inalterado (`script-src 'self'`, sem inline); **0** scripts
  inline e **0** violações na passagem instrumentada (Usuários/Configuração).
- **Console/JS:** 0 erros e 0 rejeições nessa passagem.
- **HTTP:** **0** respostas 5xx entre as 183 requisições do documento; só
  listas/detalhes/gestão de vínculos 200 e criação 201.
- **Rede:** nenhum 429.

## 3. O que falta para o módulo ficar pronto

1. **Estado P3 sem prova em hml** — **BAIXO/MÉDIO** de confiança. Para fechar,
   é preciso um usuário legado/editado com `identity.user_company` direta e
   vínculos só globais (seed/DB ou dado já existente). Sem isso, não se sabe se
   o bloqueio impede uma ativação que ainda seria válida.
2. **Reenvio real não exercitado** — **BAIXO**. O diálogo e o bloqueio estão
   provados; o `POST /resend-invite` com sucesso não foi confirmado em hml para
   não disparar convite/e-mail. Cobertura fica no teste do PR/contrato.
3. **Ativação real** — fora desta prova; o código de ativação do usuário criado
   não foi copiado e nenhuma conta foi ativada.
4. **Gestão de membros pelo grupo** — o Analista já registra como fatia
   própria; a UI atual gerencia vínculos no usuário, não a lista de membros
   dentro do grupo. O usuário confirma que grupo vazio é normal e que o convite
   não pertence ao grupo; isso ainda não tem tela de “adicionar usuário ao
   grupo”.

## 4. Gaps e atualizações de documentação

1. **DOC DESATUALIZADA — guia de convite:**
   `docs/userguide/erp-acessos-usuario-convidar.md` explica o reenvio e diz que
   grupo só “Todo o tenant” falha na ativação, mas **não menciona o bloqueio do
   botão** nem o desbloqueio após vincular a empresa. Ação: Documentação/
   Userguide acrescentar o motivo e o caminho de liberação (o Analista já
   apontou).
2. **DOC DESATUALIZADA — guia de acessos:**
   `docs/userguide/administracao-acessos-rbac.md` descreve “Reenviar convite”
   sem a pré-condição de vínculo com empresa. Ação: mesma atualização.
3. **DOC — contrato:** `docs/contracts/identity-rbac-admin-v1.md` documenta o
   endpoint e o `409 INVITE_NOT_PENDING`, mas não a pré-condição de UI. Se a
   regra for mantida, registrar a expectativa do cliente.
4. **DOC OK — ativação:** o guia já registra que grupo só global falha com
   `403 COMPANY_NOT_ALLOWED`; isso é coerente com o bloqueio observado.

## 5. Não testado ou não provado

- **Leitor de tela** (NVDA/VoiceOver): não executado; só árvore de
  acessibilidade (`[disabled]`, `aria-disabled`, `aria-describedby`).
- **POST real de reenvio** com sucesso, invalidação do código anterior e envio
  de convite — não confirmado (cancelado de propósito).
- **Ativação real** de qualquer usuário; o código do novo usuário não foi
  guardado.
- **Estado P3** “empresa direta + vínculos só globais” (item 2.5).
- **Persistência PostgreSQL** além da leitura de volta pela API/UI.
- **CSP/console durante o boot** e nas telas em es (listener só na passagem
  final em pt); no restante, ausência de report da página.

## 6. Dados de teste criados (sem apagar)

- **QA Dois Grupos 1012** / `qa.doisgrupos.1012@example.com`, pendente, com dois
  vínculos (Empresa ativa + Todo o tenant); código de ativação não copiado.
- **Convite Tenant 0812**: vínculo “DEMO Aprovador Caixa 1012 · Empresa ativa”
  foi **adicionado e removido** no cenário 4; o usuário voltou ao estado
  global-only.
- Nenhum convite foi reenviado/confirmado e nenhum e-mail foi disparado por
  ação do teste; a preferência do owner foi devolvida a **pt-BR**.

## 7. NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS EVIDENCE (Líder):** para provar o cenário 5, indicar um usuário
  existente com empresa direta e vínculos só globais ou autorizar um seed
  descartável; `Default:` registrar como não provado e manter a ressalva P3.
- **NEEDS INPUT (Líder):** o bloqueio deve considerar `identity.user_company`
  direta (permitindo reenvio) ou a regra de vínculos de grupo é a definitiva?
  `Default:` manter a regra atual (global-only bloqueia), como no PR e no guia.
- **NEEDS EVIDENCE (Líder):** se o POST de reenvio precisar de prova em hml,
  indicar um endereço/ambiente que não dispare e-mail real; `Default:` aceitar
  a cobertura de teste do PR e não disparar convite.

**Conclusão:** o PR #257 cumpre o cartão em hml nos fluxos acessíveis; o
bloqueio por vínculos exclusivamente globais funciona em pt-BR e es-419, a
liberação após vínculo com empresa e a criação com dois grupos também. A única
lacuna é o estado P3 de empresa direta, não reproduzível pela UI, e a prova do
POST/ativação reais. Nada foi mesclado, publicado ou alterado no repositório.
