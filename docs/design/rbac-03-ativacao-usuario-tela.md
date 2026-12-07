# RBAC-03 — Tela de ativação de usuário (definição de senha inicial)

Versão 0.2 · 07/12/2026 · Designer de Produto e UX · fatia 2 da fila
RBAC/Acessos (decisão do Ronaldo, 07/12/2026: a ativação passa a ter tela; o
convite legado `POST /v1/auth/invite` será removido numa fatia 3 futura,
fora de escopo aqui; Planos ficam no Catálogo — não afeta esta tela) · sem
código. Revisão 0.2 incorpora as decisões do Líder Amparius (07/12/2026,
mesma data) sobre as lacunas B, D, A e C levantadas na v0.1 — ver §6.

Referências: `AGENTS.md`, `docs/AI-AGENT-GOVERNANCE.md`,
`docs/contracts/identity-rbac-admin-v1.md` (ciclo de vida de usuário,
`POST /v1/identity/users`, `resend-invite`), `docs/contracts/auth-login-v1.md`
(`POST /v1/auth/bootstrap/complete`), `docs/userguide/erp-acessos-usuario-convidar.md`
(estado atual: ativação só por API), `docs/design/auth-01d-telas-login.md`
(convenções de tela de autenticação reaproveitadas: anti-enumeração,
fail-closed, `code` decide/`message` exibe, catálogo i18n, armazenamento de
token).

Placeholders: "Ana Dono", `ana@exemplo.com`, tenant "Funerária Exemplo";
nenhum dado real, nenhum token real.

---

## 0. O que muda

Hoje, segundo `erp-acessos-usuario-convidar.md`: usuário criado por
`POST /v1/identity/users` fica `pending_auth` no catálogo e a ativação só é
concluída chamando `POST /v1/auth/bootstrap/complete` diretamente (sem tela).
Esta fatia desenha a tela que substitui essa etapa manual: a pessoa convidada
abre um link com o token de bootstrap, define a senha e entra.

Fora de escopo aqui (decisão já tomada, só registrada para contexto):
- Remoção do convite legado `POST /v1/auth/invite` — fatia 3 futura.
- Como o link chega até a pessoa (e-mail, WhatsApp, cópia manual pelo
  administrador) — a tela consome o token já no link, não desenha o canal de
  entrega.
- Recuperação de senha (`/v1/auth/recovery/*`) — fluxo análogo, mas é outra
  tela; mencionada só onde o compartilhamento de componente for direto.

---

## 1. Fluxo a partir do link

```
link recebido (token na URL)
   │
   ▼
tela carrega → sem pré-validação do token (decidido: aceito nesta fatia,
   │             ver §6.1 — a primeira leitura do token acontece só no
   │             POST de ativação)
   ▼
formulário: nova senha + confirmação
   │
   ▼ (Ativar)
POST /v1/auth/bootstrap/complete {token, password, companyId?}
   │
   ├─ 200 → login automático (mesmo corpo de /v1/auth/login) → redireciona
   │         para a tela principal já autenticado
   ├─ 200 company_selection_required → card por empresa (§1.1) → reenvia
   │         com companyId escolhido
   ├─ 410 TOKEN_EXPIRED → estado "link expirado"
   ├─ 409 TOKEN_ALREADY_USED → estado "link já usado"
   ├─ 400 VALIDATION_ERROR → erro inline no campo de senha
   ├─ 429 → estado de limite de tentativas (reserva, ver §6.3)
   └─ 503 → estado de indisponibilidade (página inteira)
```

O token vem **só** da URL (query string ou segmento de rota, ex.
`/ativar-conta?token=...`), nunca digitado manualmente. A tela nunca exibe o
token em tela nem o grava em `localStorage`/`sessionStorage` além do tempo de
vida da página — ele só viaja no corpo do `POST` final, mesmo padrão de "nunca
persistir segredo no armazenamento do cliente" de `auth-01d-telas-login.md`
§3.2.

### 1.1 Empresa (`companyId`) — decidido (Líder Amparius, 07/12/2026)

Decisão: `companyId` passa a ser **opcional** em `bootstrap/complete`,
espelhando `/v1/auth/login` (opção i da Lacuna B original). Mudança de
contrato a implementar pelo Engenheiro Go antes do Frontend consumir esta
tela. Fluxo resultante:

- **Convite cobre uma única empresa:** a tela envia `POST
  /v1/auth/bootstrap/complete {token, password}` sem `companyId`; o servidor
  resolve sozinho e devolve a sessão (igual ao login com empresa única).
- **Convite cobre mais de uma empresa:** resposta `200
  company_selection_required` (mesmo discriminador do login), sem token
  emitido. A tela mostra um card por empresa (mesmo padrão de
  `auth-01d-telas-login.md` §1.3 item 2 — `legalName` + CNPJ mascarado) e,
  ao escolher, reenvia o mesmo `POST` com `companyId` preenchido.
- A lista de empresas da seleção fica só em memória durante a escolha —
  nunca em `localStorage`/`sessionStorage`, mesma regra do login.

Enquanto o Engenheiro Go não entregar essa mudança, a tela cobre só o caso
de empresa única (o convite com mais de uma empresa fica bloqueado até a
mudança de contrato existir — não é regressão, é o que já valia hoje sem
tela nenhuma).

---

## 2. Campos

| Campo | Tipo | Obrigatório | Observação |
|---|---|---|---|
| Nova senha | senha (mascarada, botão mostrar/ocultar) | sim | regra mínima: ver §1.1a — texto de ajuda fica reservado, preenchido quando o contrato declarar a regra real |
| Confirmar senha | senha (mascarada, botão mostrar/ocultar) | sim | validação de igualdade **no cliente**, antes do envio (UX), mas o servidor é a fonte de verdade da política (não reimplementar a regra, só o "as duas senhas são iguais") |

Não há campo de e-mail, nome ou empresa digitável nesta tela: a identidade do
convidado e a empresa (resolvida pelo servidor ou escolhida em card, §1.1)
vêm do token/da resposta do servidor, nunca de entrada livre — evita que
alguém altere o destinatário da ativação pela URL.

---

## 3. Wireframe — estado inicial

```
┌──────────────────────────────────────────────┐
│                  AMPARIUS                     │
│                                                │
│         Defina sua senha para ativar          │
│                a conta                        │
│                                                │
│   Nova senha                                  │
│   ┌──────────────────────────────────────┐   │
│   │ ••••••••••••               [mostrar]  │   │
│   └──────────────────────────────────────┘   │
│   (dica de regra — espaço reservado; texto    │
│   só quando o contrato declarar a política,   │
│   ver §6.2)                                   │
│                                                │
│   Confirmar senha                             │
│   ┌──────────────────────────────────────┐   │
│   │ ••••••••••••               [mostrar]  │   │
│   └──────────────────────────────────────┘   │
│                                                │
│   [        Ativar conta        ]              │
│                                                │
│   [pt-BR ▾]                                   │
└──────────────────────────────────────────────┘
```

Sem indicador online/offline nesta tela: igual ao login (§1.6 de
`auth-01d-telas-login.md`), ativação exige rede e não tem modo offline — quem
precisa operar sem rede usa o relay/desktop, fora de escopo aqui.

### 3.1 Wireframe — seleção de empresa (convite multi-empresa)

```
┌──────────────────────────────────────────────┐
│                  AMPARIUS                     │
│                                                │
│      Sua conta tem acesso a mais de uma       │
│              empresa. Escolha uma:            │
│                                                │
│   ┌──────────────────────────────────────┐   │
│   │ Empresa Um            **.***.***/0001-** │ │
│   └──────────────────────────────────────┘   │
│   ┌──────────────────────────────────────┐   │
│   │ Empresa Dois          **.***.***/0002-** │ │
│   └──────────────────────────────────────┘   │
└──────────────────────────────────────────────┘
```

Aparece depois do envio da senha (resposta `200 company_selection_required`,
senha já validada contra a política pelo servidor, token ainda não
consumido): escolher um card reenvia `POST /v1/auth/bootstrap/complete` com
`{token, password, companyId}`, usando o `token`/`password` que a tela
guardou só em memória desde o envio anterior — a pessoa não digita a senha
de novo. A lista de empresas fica só em memória, nunca em
`localStorage`/`sessionStorage` — mesma regra do login
(`auth-01d-telas-login.md` §1.3 item 2).

---

## 4. Estados

| Estado | Gatilho | Tela |
|---|---|---|
| `idle` | carregamento inicial da página com token na URL | formulário de §3 |
| `token_ausente` | página aberta sem token na URL (acesso direto, não por link) | página inteira: "Este link está incompleto. Peça um novo convite a quem administra o sistema." — nenhuma tentativa de `POST` é disparada |
| `enviando` | clique em "Ativar conta" | campos e botão desabilitados, "Ativando…"; foco permanece no botão para leitor de tela anunciar o estado via `aria-busy` |
| `senha_divergente` | confirmação ≠ nova senha, detectado no cliente antes do envio | erro inline sob "Confirmar senha", nenhuma chamada de rede disparada |
| `erro_validacao` (`400 VALIDATION_ERROR`) | servidor recusa a senha pela política mínima | erro inline sob "Nova senha", foco move para a mensagem (`role="alert"`); formulário permanece preenchido (exceto os campos de senha, que a tela limpa por segurança — mesmo padrão de nunca manter senha rejeitada em memória mais que o necessário) |
| `token_expirado` (`410 TOKEN_EXPIRED`) | token passou do prazo de validade | página inteira: ver §4.1 |
| `token_usado` (`409 TOKEN_ALREADY_USED`) | token já foi consumido (ativação anterior ou corrida de duas abas) | página inteira: ver §4.2 |
| `selecao_empresa` (`200 company_selection_required`) | convite cobre mais de uma empresa | ver §3.1 |
| `limite_tentativas` (`429`, reserva — ver §6.3) | repetição acima do limite | ver §4.3 |
| `indisponivel` (`503`) | emissor/cofre ou banco indisponível | página inteira, mesmo padrão de `auth-01d-telas-login.md` §1.5 ("Não foi possível entrar agora. Tente novamente em alguns minutos.") adaptado para "ativar agora" |
| `sucesso` | `200` | sem tela própria — login automático e redirecionamento imediato para a tela principal (mesmo comportamento de `bootstrap/complete` devolver o corpo de login); nenhum "parabéns, conta ativada" intermediário que exija clique extra |

### 4.1 `410 TOKEN_EXPIRED`

```
┌──────────────────────────────────────────────┐
│                  AMPARIUS                     │
│                                                │
│              ⚠  Este link expirou             │
│                                                │
│   O link de ativação não é mais válido.       │
│   Peça a quem administra o sistema para       │
│   reenviar o convite.                         │
└──────────────────────────────────────────────┘
```

Sem botão "Tentar de novo" (reenviar não depende da própria pessoa: o convite
é reenviado por quem administra, via `POST /v1/identity/users/{id}/resend-invite`,
ação do diretório de usuários — fora desta tela). Nenhum formulário de
autoatendimento de reenvio nesta fatia.

### 4.2 `409 TOKEN_ALREADY_USED`

```
┌──────────────────────────────────────────────┐
│                  AMPARIUS                     │
│                                                │
│         Esta conta já foi ativada             │
│                                                │
│   Este link de ativação já foi usado.         │
│   Se você já definiu sua senha, entre          │
│   normalmente.                                │
│                                                │
│   [        Ir para o login        ]           │
└──────────────────────────────────────────────┘
```

Mesmo componente visual para "a própria pessoa já ativou antes" e para
"alguém mais usou o link antes" — a tela não tenta diferenciar os dois casos
(nenhuma telemetria de quem ativou é exposta aqui), mesmo princípio
anti-enumeração de `auth-01d-telas-login.md` §0.

### 4.3 `429` (rate limit) — ver Lacuna C

```
┌──────────────────────────────────────────────┐
│                  AMPARIUS                     │
│                                                │
│         Muitas tentativas                      │
│                                                │
│   Aguarde um pouco antes de tentar de novo.   │
└──────────────────────────────────────────────┘
```

Sem contagem regressiva exata (mesmo padrão de `ACCOUNT_LOCKED` em
`auth-01d-telas-login.md` §1.4) — o contrato hoje não documenta um código
`429`/`RATE_LIMITED` para `bootstrap/complete`. Decisão do Líder (07/12/2026,
§6.3): manter este estado como **reserva de espaço**, sem compromisso de
implementação nesta fatia — não bloqueia a entrega.

---

## 5. O que o contrato precisa expor ao frontend

1. **Confirmado, já suficiente:** `POST /v1/auth/bootstrap/complete` devolve
   o mesmo corpo de login (inclusive `user.effectivePermissions`) em sucesso
   — a tela não precisa de nenhuma chamada adicional para montar a sessão
   pós-ativação.
2. **Confirmado:** `410 TOKEN_EXPIRED`, `409 TOKEN_ALREADY_USED` e
   `400 VALIDATION_ERROR` já são códigos do contrato — a tela mapeia 1:1.
3. **Pendente de implementação (decidido em §6.2, dono: Engenheiro Go):**
   `companyId` passa a ser opcional em `bootstrap/complete`, com resposta
   `200 company_selection_required` (mesmo formato do login) quando o
   convite cobrir mais de uma empresa. Mudança de contrato necessária antes
   do Frontend consumir esta tela.
4. **Pendente de implementação (decidido em §6.1, dono: Engenheiro Go):** o
   contrato precisa declarar a política mínima de senha real (extraída do
   validador do servidor), para a tela trocar o espaço reservado de §3 por
   um texto de ajuda verdadeiro. Até lá, a tela mostra só a mensagem
   genérica do erro `400 VALIDATION_ERROR` devolvida pelo servidor.
5. **Aceito sem mudança nesta fatia (§6.4):** nenhum endpoint de
   pré-validação do token — a primeira verificação acontece junto com o
   envio da senha.
6. **Aceito sem mudança nesta fatia (§6.3):** nenhum código de rate-limit
   (`429`) documentado para `bootstrap/complete` — o estado §4.3 fica como
   reserva de espaço, não implementado.

---

## 6. Lacunas — decisões do Líder Amparius (07/12/2026)

1. **Política mínima de senha (antiga Lacuna D) — decidido.** A regra real
   será extraída do código do servidor e declarada no contrato pelo
   Engenheiro Go; o desenho segue **sem** regra específica nesta versão, só
   com a mensagem genérica do servidor (`400 VALIDATION_ERROR`) e um espaço
   reservado para a dica de regra (§3), a preencher quando o contrato
   declarar o texto real. Dono: Engenheiro Go.
2. **`companyId` em convite multi-empresa (antiga Lacuna B) — decidido.**
   Opção (i): `companyId` passa a ser opcional em `bootstrap/complete`,
   espelhando `/v1/auth/login`; resposta `200 company_selection_required`
   quando o convite cobrir mais de uma empresa (ver §1.1 e §3.1). O
   Engenheiro Go implementa a mudança de contrato antes do Frontend
   consumir esta tela.
3. **Limite de tentativas / `429` (antiga Lacuna C) — default aceito.**
   Mantido como estado de reserva (§4.3), sem código de contrato nem
   compromisso de implementação nesta fatia.
4. **Pré-validação do token (antiga Lacuna A) — default aceito.** Sem
   endpoint de pré-validação nesta fatia; a primeira checagem do token
   acontece no `POST` final de ativação (§1).
5. **Decisão já tomada, só registrada:** remover o convite legado é fatia 3
   — esta tela não precisa coexistir com o modal de "Convidar usuário"
   (`erp-acessos-usuario-convidar.md`) além do período de transição; esse
   userguide ainda descreve "ativação só por API" e fica desatualizado assim
   que esta tela for implementada — atualização do guia é trabalho da
   Documentação, não desta entrega de desenho.

---

## 7. Acessibilidade (WCAG 2.2 AA)

- **Teclado:** ordem de foco segue a ordem visual (nova senha → confirmar
  senha → mostrar/ocultar de cada campo → Ativar conta → seletor de idioma);
  toda a tela operável só com Tab/Enter.
- **Rótulos:** `<label>` associado a cada campo (nunca placeholder como único
  rótulo); o botão mostrar/ocultar tem `aria-label` próprio ("Mostrar senha"/
  "Ocultar senha") e não rouba o foco do campo.
- **Erro anunciado:** mensagem de erro de campo ligada por `aria-describedby`
  e o container de erro do servidor tem `role="alert"`; ao receber erro do
  servidor, o foco move para a mensagem (leitor de tela não depende de
  descoberta visual) — mesmo padrão de `auth-01d-telas-login.md` §5.2.
- **Estado de envio:** botão com `aria-busy="true"` e texto "Ativando…"
  durante a chamada; campos `disabled` e sinalizados via `aria-disabled` para
  tecnologia assistiva que não respeita `disabled` nativo de formulário.
- **Contraste:** mensagens de erro usam texto + ícone (nunca só cor),
  contraste mínimo 4,5:1.
- **Página de estado inteiro** (`token_expirado`, `token_usado`,
  `indisponivel`, `limite_tentativas`, `token_ausente`): título em `<h1>`,
  foco inicial da página no título ao carregar, para leitor de tela anunciar
  o estado imediatamente sem precisar navegar a árvore.

---

## 8. i18n — exemplos de chave (texto é conteúdo `pt-BR`, não implementação)

| Chave | Conteúdo (`pt-BR`) |
|---|---|
| `auth.activate.title` | "Defina sua senha para ativar a conta" |
| `auth.activate.password_label` | "Nova senha" |
| `auth.activate.password_confirm_label` | "Confirmar senha" |
| `auth.activate.submit_button` | "Ativar conta" |
| `auth.activate.password_mismatch` | "As senhas digitadas não são iguais." |
| `auth.activate.token_missing_title` | "Link incompleto" |
| `auth.activate.token_missing_body` | "Este link está incompleto. Peça um novo convite a quem administra o sistema." |
| `errors.AUTH.TOKEN_EXPIRED` | "Este link expirou. Peça a quem administra o sistema para reenviar o convite." |
| `errors.AUTH.TOKEN_ALREADY_USED` | "Este link de ativação já foi usado. Se você já definiu sua senha, entre normalmente." |
| `errors.AUTH.VALIDATION_ERROR` (ativação) | mensagem devolvida pelo servidor; sem texto fixo adicional até o contrato declarar a política de senha (§6.1) |
| `auth.activate.password_hint` | reservado — preenchido só quando o contrato declarar a regra real (§6.1); não publicar texto antes disso |
| `auth.activate.company_selection_title` | "Sua conta tem acesso a mais de uma empresa. Escolha uma:" |
| `auth.activate.unavailable_body` | "Não foi possível ativar sua conta agora. Tente novamente em alguns minutos." |
| `auth.activate.rate_limited_body` | "Aguarde um pouco antes de tentar de novo." (reserva, §6.3 — sem código de contrato ainda) |

Nenhuma chave nova para `pt-PT`/`es-419`; mesmas chaves, fallback `pt-BR`
até tradução revisada — convenção de `auth-01d-telas-login.md` §5.1.

---

## 9. Critérios de aceite testáveis

1. Para cada código (`TOKEN_EXPIRED`, `TOKEN_ALREADY_USED`,
   `VALIDATION_ERROR`, `token_ausente` no cliente) existe exatamente um
   componente/tela correspondente, verificável por snapshot de UI.
2. O token nunca é digitado manualmente nem exibido em tela; só viaja da URL
   para o corpo do `POST` — testável inspecionando o DOM renderizado (nenhum
   campo de token visível) e o payload da chamada.
3. Confirmação de senha diferente da nova senha bloqueia o envio no cliente
   (nenhuma chamada de rede disparada) — testável interceptando chamadas de
   rede.
4. Sucesso (`200`) autentica automaticamente e redireciona para a tela
   principal sem exigir clique adicional — testável confirmando que a sessão
   existe e a rota mudou após o `200`, sem tela intermediária de "conta
   ativada, clique para continuar".
5. Nenhum texto fixo fora do catálogo de i18n nesta tela — mesmo gate de
   cobertura de `auth-01d-telas-login.md` §6 item 3.
6. Foco move para a mensagem de erro (`role="alert"`) em todo estado de erro
   de página inteira e de campo — testável verificando o elemento focado
   após cada resposta de erro simulada.
7. `company_selection_required` renderiza um card por empresa (`legalName` +
   CNPJ mascarado) e escolher um card reenvia o mesmo `POST` com o
   `companyId` daquele card, sem pedir a senha de novo — testável simulando
   essa resposta e confirmando o corpo da segunda chamada.
8. A lista de empresas da seleção não aparece em nenhuma chave de
   `localStorage`/`sessionStorage` em nenhum momento do fluxo — testável
   inspecionando o armazenamento após o fluxo completo.

---

## 10. Fora de escopo (confirmado)

- Canal de entrega do link (e-mail, WhatsApp, cópia manual).
- Remoção do convite legado `POST /v1/auth/invite` (fatia 3).
- Recuperação de senha (`/v1/auth/recovery/*`) — tela análoga, não desenhada
  aqui.
- Implementação da mudança de contrato de `bootstrap/complete` (`companyId`
  opcional, `company_selection_required`, política de senha declarada) —
  trabalho do Engenheiro Go, não desta entrega de desenho.
- OIDC/MFA externo.
