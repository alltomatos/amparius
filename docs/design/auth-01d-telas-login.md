# AUTH-01D — Telas de login, sessão e permissões (desenho de UX)

Versão 0.1 · 28/11/2026 · Designer de Produto · issue #103, parte 1 (só
desenho; sem código)

Referências: `AGENTS.md`, `docs/adr/0048-auth-emissor-proprio-login.md`
(§5, §7, §8, §9, §10, §11, §15), `docs/contracts/auth-login-v1.md`,
`docs/qa/auth-01c-evidencias.md` (§"Cache offline de permissões", confirma
que o snapshot assinado é escopo da AUTH-01D), `docs/adr/0049-i18n-localizacao.md`
e `docs/contracts/i18n-v1.md`, `docs/design/MOCKUPS.md`,
`docs/design/entitlement-ux.md` (convenções de tela reaproveitadas).

Fora de escopo nesta entrega (confirmado com o Líder): OIDC externo, MFA de
tenant, emissão real de NFS-e, cliente desktop Rust (fica para uma fatia
posterior — aqui só o contrato que o desktop vai consumir é referenciado,
não desenhado tela a tela). MFA de **plataforma** (TOTP) é desenhado porque
`/admin/v1/auth/login` não existe sem ele (ADR 0048 §9).

Placeholders usam "Ana Dono", "Funerária Exemplo", `dono@exemplo.com`; nenhum
dado real, nenhum token real, nenhuma senha real.

---

## 0. Princípios

- **Anti-enumeração é um requisito de tela, não só de backend.** Nenhuma
  mensagem de erro do login pode diferenciar "e-mail não existe" de "senha
  errada" nem revelar quantos tenants um e-mail tem (ADR 0048 §5).
- **Fail-closed em tudo.** Chave de assinatura indisponível, snapshot de
  permissão expirado, papel desconhecido: a tela nega e explica, nunca
  libera por omissão.
- **Código de erro decide; texto só exibe.** A tela nunca ramifica lógica
  pelo texto traduzido — só pelo `code` do contrato (`docs/contracts/i18n-v1.md`
  §4: "`code` é a chave de decisão de qualquer cliente; `message` é só
  exibição").
- **Pouco clique, linguagem humana** — mesmo princípio do `entitlement-ux.md`:
  quem está logando é um atendente no balcão, não um administrador de TI.
- **Tenant/plataforma são superfícies visualmente distintas.** O painel
  `manager.amparius.com` nunca usa o mesmo tema/rótulo do cliente web, para
  que ninguém confunda em qual está (mesma separação de chave/tabela do ADR
  0048 §1, espelhada na UI).

---

## 1. Tela de login — cliente web (`app.amparius.com`, `/v1/auth`)

### 1.1 Campos

| Campo | Tipo | Obrigatório | Observação |
|---|---|---|---|
| E-mail | texto | sim | normalizado em minúsculas no cliente antes de enviar (espelha `lower(btrim(...))` do backend, só para evitar erro óbvio de digitação — o backend normaliza de novo, é a fonte de verdade) |
| Senha | senha (mascarada, botão mostrar/ocultar) | sim | sem indicador de força nesta tela (política fica no bootstrap/recuperação de senha) |
| Empresa | não é um campo do formulário de login | — | ver §1.3 (decidido, correção de fluxo de 29/11/2026): a tela de login pede só e-mail e senha; a escolha de empresa, quando existe, é uma tela separada de cards que aparece **depois** da senha validar, nunca um campo/seletor dentro do formulário de credenciais |

Não há campo de tenant/subdomínio: `app.amparius.com` é domínio único (ADR
0048 §5); o usuário nunca digita ou escolhe o tenant diretamente.

### 1.2 Wireframe — estado inicial

```
┌──────────────────────────────────────────────┐
│                  AMPARIUS                     │
│                                                │
│   E-mail                                      │
│   ┌──────────────────────────────────────┐   │
│   │ dono@exemplo.com                      │   │
│   └──────────────────────────────────────┘   │
│                                                │
│   Senha                                       │
│   ┌──────────────────────────────────────┐   │
│   │ ••••••••••••               [mostrar]  │   │
│   └──────────────────────────────────────┘   │
│                                                │
│   [        Entrar        ]                    │
│                                                │
│   Esqueci minha senha                         │
│                                                │
│   [pt-BR ▾]   ·   [● online]                  │
└──────────────────────────────────────────────┘
```

- Seletor de idioma (`pt-BR`/`pt-PT`/`es-419`) fica visível antes do login,
  pré-selecionado pelo `Accept-Language` do navegador como sugestão (i18n-v1
  §2 item 3) — escolher aqui não persiste em lugar nenhum até existir sessão;
  é só a sugestão de exibição desta tela e da próxima.
- Indicador de conexão (`● online` / `○ offline`) sempre visível, mesma
  convenção de `entitlement-ux.md` §3.1. Login **exige rede**; ver §1.6
  para o estado offline.

### 1.3 Resolução de tenant/empresa — decidido (correção de fluxo, Ronaldo, 29/11/2026)

O backend só sabe a qual tenant o usuário pertence depois de validar a
senha contra os candidatos de `identity.resolve_login_candidates` (ADR 0048
§5). A Lacuna 1 (opção a vs. heurística b) está **decidida**: nenhuma
heurística de "última empresa usada neste navegador", nenhum campo/seletor
de empresa antes das credenciais. O fluxo é:

1. A tela de login pede **só e-mail e senha**. O primeiro `POST
   /v1/auth/login` nunca envia `companyId` — não existe campo de empresa no
   formulário de credenciais (ver §1.1). Isso é possível sem mudar o
   contrato porque AUTH-01D.0 (#103) tornou `companyId` opcional no corpo
   de `/v1/auth/login` (`docs/contracts/auth-login-v1.md`,
   `docs/qa/auth-01d0-evidencias.md`).
2. Depois de validar e-mail/senha, o backend responde de duas formas
   (contrato `auth-login-v1`):
   - **Uma única empresa vinculada:** o backend já resolve e devolve a
     sessão completa (`accessToken`/`refreshToken`/`user`) — a pessoa entra
     direto, sem nenhuma tela intermediária; ela continua vendo qual é a
     empresa ativa na tela principal (§3).
   - **Mais de uma empresa vinculada:** `200 {"status":
     "company_selection_required", "companies": [...]}`. A tela mostra um
     **card por empresa** (`legalName` + CNPJ mascarado, exatamente como
     vem do contrato — nunca o CNPJ completo) e, ao escolher um card,
     reenvia o mesmo `POST /v1/auth/login` com o `companyId` daquele card.
     Essa lista de empresas fica **só em memória** durante a escolha —
     nunca em `localStorage`/`sessionStorage`.
3. `COMPANY_NOT_ALLOWED` só pode aparecer nesta etapa de escolha de card
   (nunca na tela de e-mail/senha) — ver §1.4.
4. Se a conta pertence a mais de um tenant com o mesmo e-mail (ADR 0048 §5,
   caso N>1), o fluxo continua **transparente para o usuário**: a tela
   nunca pergunta "qual tenant", só "qual empresa" quando há ambiguidade de
   empresa dentro do tenant já resolvido pela senha.
5. Depois do primeiro login bem-sucedido, a sessão fixa `companyId` ativo.
   Trocar de empresa (para quem tem mais de uma) acontece **na tela
   principal, a qualquer momento, sem logout** — nunca voltando à tela de
   login: um controle "Trocar de empresa" no cabeçalho lista as empresas do
   usuário (lidas de `GET /v1/companies`, já corretamente escopado a
   `identity.user_company` e com CNPJ mascarado — confirmado em código,
   sem lacuna de backend) e, ao escolher outra, reenvia `POST
   /v1/auth/refresh` com o `companyId` novo (ADR 0048 §8), substituindo o
   par de tokens e recarregando a tela para descartar qualquer estado/cache
   da empresa anterior (detalhe de implementação em §3.1).

### 1.4 Estados de erro (mapeados 1:1 ao contrato)

| Estado da tela | `code` do contrato | Mensagem (pt-BR, catálogo `errors.AUTH.*`) | Ação |
|---|---|---|---|
| Credencial inválida | `401 INVALID_CREDENTIALS` | "E-mail ou senha incorretos." | tentar de novo; após a 3ª tentativa, aviso sutil "restam poucas tentativas" sem citar o número exato (evita dar ao atacante o contador exato) |
| Conta bloqueada | `403 ACCOUNT_LOCKED` | "Conta temporariamente bloqueada por tentativas incorretas. Tente novamente em alguns minutos." | sem contagem regressiva exata no corpo da mensagem (o backend não devolve `locked_until` ao cliente não autenticado, por design anti-enumeração); botão "Tentar de novo" habilita após um tempo fixo de UI (ex. 60s) só para não deixar a tela morta, mas a tentativa real pode continuar bloqueada pelo backend |
| Cadastro pendente | `403 ACCOUNT_PENDING_AUTH` | "Esta conta ainda não concluiu a ativação. Veja seu convite para definir a senha." | link "Já tenho um convite" → tela de bootstrap (`/v1/auth/bootstrap/complete`) |
| Empresa não permitida | `403 COMPANY_NOT_ALLOWED` | "Esta conta não tem acesso a esta empresa." | aparece na escolha de card da empresa (login, §1.3 item 2) ou na troca de empresa na tela principal (§3.1) — nunca na primeira tela de e-mail/senha; na troca, a sessão atual permanece intacta (o backend nunca roda a rotação de refresh nesse ramo) |
| Campo inválido | `400 VALIDATION_ERROR` | "Preencha e-mail e senha." | validação no próprio campo, inline, antes de habilitar o botão |
| Emissor/cofre indisponível | `503 AUTHENTICATION_UNAVAILABLE` | "Não foi possível entrar agora. Tente novamente em alguns minutos." | ver §1.5 — estado de página inteira, não erro de campo |

**Regra de uniformidade anti-enumeração:** os três primeiros estados da
tabela (`INVALID_CREDENTIALS`, e qualquer falha de resolução de tenant
ambígua) renderizam **exatamente o mesmo componente visual** — mesmo ícone,
mesma cor, mesmo texto. `ACCOUNT_LOCKED` e `ACCOUNT_PENDING_AUTH` só
aparecem depois que o backend já resolveu um tenant único (ADR 0048 §5); a
tela não precisa (e não deve) tentar adivinhar antes disso.

### 1.5 Estado `503 AUTHENTICATION_UNAVAILABLE`

```
┌──────────────────────────────────────────────┐
│                  AMPARIUS                     │
│                                                │
│              ⚠  Não foi possível              │
│              entrar agora                      │
│                                                │
│   O sistema de login está indisponível no     │
│   momento. Tente novamente em alguns minutos. │
│                                                │
│   [     Tentar de novo     ]                   │
└──────────────────────────────────────────────┘
```

Substitui a tela inteira (não é um erro de campo) porque a causa é de
infraestrutura (chave/cofre), não do usuário — mesmo padrão de "erro não
esperado" de `entitlement-ux.md` §3.2, mas sem oferecer nenhuma ação que
dependa de autenticação (não há "contatar suporte logado", por exemplo).

### 1.6 Estado offline (sem rede, antes do login)

```
┌──────────────────────────────────────────────┐
│                  AMPARIUS                     │
│                                                │
│              ○ Sem conexão                     │
│                                                │
│   É preciso estar online para entrar.         │
│   Isso não afeta o atendimento já aberto      │
│   nesta loja, se houver.                      │
│                                                │
│   [     Tentar de novo     ]                   │
└──────────────────────────────────────────────┘
```

O login do cliente web **não tem modo offline** (quem precisa operar sem
rede usa o servidor da loja/relay, AGENTS.md §2 item 4 "A operação não
para" e §8 "Offline e sincronização", ou o desktop — fora de escopo aqui). A frase "isso não afeta o atendimento já aberto" existe
porque, no modelo deste produto, uma sessão já autenticada antes de cair a
rede continua operando local via relay — a tela de login não pode sugerir
o contrário.

### 1.7 Estado "sessão expirada" (usuário já estava dentro do app)

Diferente dos estados acima, este não é a tela de login "fria": ele aparece
**depois** de uma chamada autenticada responder 401 ou de o access token vencer
e o refresh falhar (`401 REFRESH_INVALID` ou `401 REFRESH_REUSE_DETECTED`).

Decisão de implementação (09/12/2026, cartões V63XI50g/EoXkf3VN): **sem modal**.
O encerramento local (`auth-session.expire`) usa o mesmo `logout()` do Sair
(epoch++ e storage limpo antes da rede); o shell limpa o cache por tenant e a
lista do seletor de empresa e o app volta à tela de login (§1.2) com o aviso
abaixo e o e-mail da sessão preenchido — nada novo é gravado em storage.

```
Tela de login (§1.2), cartão, topo do formulário:

  Sessão expirada. Entre novamente.

  E-mail   [ marina@empresa.com.br ]
  Senha    [                      ]
  [            Entrar             ]
```

- Leva de volta à tela de login (§1.2) com o e-mail pré-preenchido (nunca a
  senha).
- **Reuso de refresh detectado** (`REFRESH_REUSE_DETECTED`) usa o mesmo
  componente visual — a tela **não** diz "detectamos uso suspeito do seu
  token" (isso ajudaria um atacante a calibrar um ataque); o texto é
  idêntico ao de expiração comum. O evento fica em `login_audit` para
  investigação, não na tela (ADR 0048 §7, §11).
- Rota protegida acessada sem sessão válida (deep link) cai nesta mesma
  tela, com um parâmetro de retorno (`returnTo`) guardado só em memória de
  navegação (nunca em querystring persistida, para não vazar rota interna
  em histórico/log de proxy) — depois do login, redireciona de volta.

---

## 2. Tela de login — painel SaaS / control plane (`manager.amparius.com`, `/admin/v1/auth`)

Visualmente distinta do cliente web (§0): tema escuro de "operação interna",
rótulo "Amparius Manager", nunca o logo de cliente final.

### 2.1 Campos

| Campo | Tipo | Obrigatório |
|---|---|---|
| E-mail | texto | sim |
| Senha | senha | sim |
| Código TOTP (6 dígitos) | texto numérico | sim desde o primeiro acesso — não existe "primeiro login sem MFA" (ADR 0048 §9) |

### 2.2 Wireframe

```
┌──────────────────────────────────────────────┐
│             AMPARIUS MANAGER                  │
│         (painel interno · plataforma)         │
│                                                │
│   E-mail        [ admin@amparius.com      ]   │
│   Senha         [ ••••••••••••            ]   │
│   Código TOTP   [ 123456                  ]   │
│                 use o app autenticador        │
│                                                │
│   [         Entrar         ]                   │
└──────────────────────────────────────────────┘
```

- Sem "lembrar dispositivo" e sem "pular TOTP" nesta fatia — MFA de
  plataforma é inegociável em toda chamada (ADR 0048 §9).
- Sem link de "esqueci minha senha" com autoatendimento: a primeira conta
  `platform_admin` é provisionada fora de banda (contrato §"Plataforma",
  não há `/admin/v1/auth/bootstrap`); recuperação de senha de plataforma é
  operação manual da equipe, fora desta tela — ver Lacuna 2.

### 2.3 Estados de erro específicos de plataforma

| Estado | `code` | Mensagem |
|---|---|---|
| TOTP incorreto | `401 TOTP_INVALID` | "Código incorreto. Verifique o horário do seu dispositivo e tente de novo." |
| Conta sem TOTP cadastrado | `403 TOTP_NOT_ENROLLED` | "Esta conta precisa concluir o cadastro de verificação em duas etapas. Fale com outro administrador." (não há autoatendimento de matrícula nesta fatia) |
| Rota não publicada (TOTP ainda não implementado no backend) | `503 AUTHENTICATION_UNAVAILABLE` | mesma tela de §1.5, com o texto "Amparius Manager" no cabeçalho |

Demais estados (credencial inválida, bloqueio, 503 genérico) seguem a
mesma uniformidade anti-enumeração de §1.4 — inclusive aqui, a tela nunca
diferencia "e-mail de admin não existe" de "senha errada".

### 2.4 Sem seletor de empresa

Plataforma não tem `companyId`/`tenant_id` (ADR 0048 §9, ADR 0040 decisão
1). O painel, após login, já abre no nível "tenants" (ver
`docs/design/entitlement-ux.md` §4 para o que vem depois do login).

---

## 3. Ciclo de sessão

### 3.1 Linha do tempo

```
login ──> access token (10 min) ──> expira ──> refresh automático (silencioso)
                                         │
                                         ├─ sucesso → novo access + novo refresh (rotação sempre)
                                         └─ falha  → tela "sessão expirada" (§1.7)
```

- **Refresh silencioso:** a UI tenta renovar **antes** do access token
  vencer (ex.: aos 8 minutos de um TTL de 10), não só depois de uma
  chamada falhar com 401 — isso evita que uma ação do atendente (ex.:
  confirmar um pagamento no caixa) seja interrompida no meio por um token
  vencendo. Uma falha de rede nesse refresh preventivo não desloga
  imediatamente: a UI tenta de novo na próxima chamada normal antes de
  declarar sessão expirada.
- **Troca de empresa** (§1.3 item 5, decidido): um controle "Trocar de
  empresa" fica disponível a qualquer momento no cabeçalho da tela
  principal, nunca exigindo logout. A lista de empresas vem de `GET
  /v1/companies` autenticado (fonte preferida, por já estar escopada a
  `identity.user_company` e trazer o CNPJ mascarado, igual ao card do
  login) — a lista recebida no login (`company_selection_required`) só
  existe quando houve ambiguidade de empresa e não é reusada aqui. Ao
  escolher outra empresa, a tela reenvia `POST /v1/auth/refresh` com o
  `companyId` novo (ADR 0048 §8): sucesso substitui o par de tokens
  (access em memória, refresh em `sessionStorage`) e recarrega a tela, que
  é a forma mais simples de garantir que nenhum estado/cache da empresa
  anterior sobrevive à troca, sem precisar enumerar cada pedaço de estado
  da aplicação. `COMPANY_NOT_ALLOWED` nessa troca mostra o erro e mantém a
  sessão/empresa atual — o backend verifica o acesso à empresa **antes**
  de rotacionar o refresh token, então a falha nunca consome a sessão em
  curso.
- **Logout** chama `/v1/auth/logout` com o refresh token atual, limpa tudo
  do armazenamento do cliente (§3.2) e volta para a tela de login — mesmo
  se a chamada ao servidor falhar (logout é fail-safe do lado do cliente:
  o app esquece os tokens localmente de qualquer forma, para nunca deixar
  o usuário "trancado logado" por uma falha de rede no logout).
- **Revogar todas as sessões** (`/v1/auth/revoke`) é uma ação explícita em
  "Minha conta → Segurança", não no fluxo de logout comum — exige
  reautenticação de senha na própria tela (contrato §"revoke"), com aviso
  claro: "Isso vai desconectar você de todos os dispositivos, incluindo
  este."

### 3.2 Onde guardar os tokens no navegador (justificativa)

O contrato (`docs/contracts/auth-login-v1.md`) devolve `accessToken` e
`refreshToken` no **corpo JSON** da resposta — não em cookie `Set-Cookie`
do servidor. Isso significa que o armazenamento é decisão do cliente, e a
escolha afeta diretamente a superfície de XSS/CSRF:

| Opção | XSS | CSRF | Sobrevive a refresh de página | Decisão |
|---|---|---|---|---|
| `localStorage` | alto risco — qualquer script injetado lê o token para sempre | n/a (não é cookie) | sim | **descartado** |
| Access token em memória (variável de estado do app, nunca serializado) | só readable durante a janela de um XSS ativo, morre ao fechar/recarregar a aba | n/a | não (exige silent refresh ao abrir) | **adotado para o access token** |
| Refresh token em `sessionStorage` | risco residual de XSS (mesma origem), mas não sobrevive ao fechar a aba/navegador | n/a | só durante a aba | **adotado para o refresh token nesta fatia**, ver nota abaixo |
| Refresh token em cookie `httpOnly` + `Secure` + `SameSite=Strict` | imune a leitura por XSS | precisa de proteção CSRF (dobro de token ou `SameSite=Strict` cobre a maioria dos casos) | sim, entre abas | **recomendado como evolução**, mas exige o backend passar a setar o cookie na resposta de login/refresh além do corpo — **mudança de contrato, fora desta fatia** (ver Lacuna 3) |

**Resultado para esta entrega:** access token só em memória (nunca
`localStorage`/`sessionStorage`); refresh token em `sessionStorage`
(aceita o risco residual de XSS documentado, mitigado por CSP estrita sem
scripts de terceiro na origem de auth, e pelo TTL de rotação — um refresh
roubado e usado é detectado e revoga a família inteira, ADR 0048 §7). Isso
cobre o caso comum sem exigir mudar o contrato HTTP já implementado em
AUTH-01B. Migrar para cookie `httpOnly` é uma melhoria de segurança
desejável, registrada como Lacuna 3 — não bloqueia esta fatia porque
exigiria reabrir o contrato e o emissor já implementados.

- Ao fechar a aba (refresh token em `sessionStorage` some), o próximo
  acesso cai direto na tela de login — não há "lembrar por 30 dias" nesta
  fatia, mesmo o refresh token do backend tendo TTL de 30 dias (ADR 0048
  §4). Ver Lacuna 4 para a decisão de produto sobre "mantenha-me
  conectado" (exigiria `localStorage` ou cookie persistente, ambos com
  trade-off de segurança documentado aqui).

### 3.3 Redirecionamento por rota protegida

1. Usuário sem sessão acessa uma URL protegida (deep link ou aba antiga).
2. App detecta ausência/invalidez de access token **antes** de chamar a
   API de negócio (guarda de rota no cliente, nunca só reagindo a 401 —
   isso evita um flash de conteúdo protegido antes do redirect).
3. Redireciona para a tela de login (§1.2) guardando a rota de destino em
   memória de navegação (não em querystring — ver §1.7).
4. Após login bem-sucedido, redireciona para a rota original; se a rota
   exigia uma empresa diferente da resolvida no login, mostra o seletor de
   empresa (§1.3 item 3) antes de completar o redirecionamento.

---

## 4. Visibilidade por permissão e snapshot offline

### 4.1 Matriz papel×permissão (de onde a UI lê)

A matriz testada em AUTH-01C (`TestDefaultRolePolicyFullMatrix`,
`internal/platform/auth/role_matrix_test.go`) cobre `owner`, `admin`,
`manager`, `operator`, `auditor` (tenant) e `platform_admin` (plataforma)
contra as permissões de `auth.Permission`. A UI **nunca reimplementa essa
matriz**: ela só espelha o que o access token (`claims.roles`) autoriza,
e cada chamada de API continua validando de novo no backend (defesa em
profundidade — a UI esconder um botão nunca é o controle de acesso real).

- Item de menu/botão sem permissão: **oculto**, não "desabilitado com
  cadeado" — reduz a chance de a UI insinuar uma funcionalidade que o
  papel nunca vai ter (ex.: `operator` nunca vê "Configurações de
  entitlement").
- Excepção: ações que fazem sentido o usuário saber que existem mas não
  pode usar agora por motivo temporário (ex.: módulo sem licença) seguem a
  convenção já desenhada em `entitlement-ux.md` §3.2 ("Bloqueado por
  licença"), que é diferente de "sem permissão de papel" — não confundir
  os dois motivos na mesma mensagem.

### 4.2 Snapshot offline de permissões (ADR 0048 §15) — o que o cliente consome

Confirmado em `docs/qa/auth-01c-evidencias.md` ("Cache offline de
permissões, §15, ADR 0048"): **AUTH-01C não implementou** o endpoint/
contrato do snapshot assinado — é consumo desta fatia (AUTH-01D) que
define a experiência; o contrato HTTP concreto do snapshot ainda não
existe e é uma lacuna explícita (Lacuna 5) a fechar antes do código.

Esta fatia desenha o **comportamento esperado na tela**, assumindo a forma
descrita no ADR (envelope assinado Ed25519, versão monotônica, TTL,
`key_id` próprio do principal de usuário):

1. No login online, além do access/refresh token, o cliente recebe um
   snapshot assinado de permissões efetivas (papéis + empresas permitidas)
   e guarda localmente (no desktop; no cliente web esta fatia **não**
   oferece modo offline — §1.6 — então o consumo pleno do snapshot é do
   cliente desktop, fora de escopo de tela aqui; esta seção documenta o
   contrato de UX que a fatia de desktop vai implementar).
2. **Online:** a tela sempre revalida contra o backend a cada ação
   sensível; o snapshot é só para continuidade quando a rede cai no meio
   do atendimento.
3. **Offline, snapshot válido (dentro do TTL):** a UI opera com as
   permissões do snapshot, com um indicador visível "offline · permissões
   em cache até HH:MM" (nunca escondido) — mesma convenção de
   "Expiração de cache" de `entitlement-ux.md` §3.2, mas para permissão, não
   para licença.
4. **Offline, snapshot expirado:** fail-closed — a tela bloqueia qualquer
   ação que exija verificação de permissão (nunca "last known good"
   indefinido) e mostra:

```
┌──────────────────────────────────────────────┐
│         ○ Sem conexão                          │
│                                                │
│   Suas permissões salvas expiraram.           │
│   Não é possível continuar sem conectar.      │
│                                                │
│   [     Tentar reconectar     ]                │
└──────────────────────────────────────────────┘
```

5. **Online de novo:** reconexão renova o snapshot automaticamente (mesmo
   fluxo do refresh silencioso, §3.1) — não exige logout/login de novo só
   porque ficou offline.

**O que nunca acontece:** continuar liberado indefinidamente sem rede. O
próprio ADR 0048 §15 já determina isso para este snapshot ("expirado o TTL
sem renovação, bloqueia (fail-closed)"); `docs/AI-AGENT-GOVERNANCE.md:20`
lista "fail-closed fiscal" entre os critérios transversais de qualquer
entrega (não um "fail-closed" genérico de `AGENTS.md`, que não usa esse
termo). A tela nunca mostra uma permissão "talvez" — é "autorizado pelo
snapshot válido" ou "bloqueado", sem estado intermediário.

---

## 5. i18n e acessibilidade

### 5.1 Catálogo, nunca texto fixo

Todo texto desta especificação (as frases em português citadas nas tabelas
acima) é **exemplo do conteúdo em `pt-BR`**, não a implementação — cada um
vira uma chave no catálogo (`docs/contracts/i18n-v1.md` §3), por exemplo:

| Chave | Conteúdo (`pt-BR`) |
|---|---|
| `auth.login.email_label` | "E-mail" |
| `auth.login.password_label` | "Senha" |
| `auth.login.submit_button` | "Entrar" |
| `auth.login.forgot_password_link` | "Esqueci minha senha" |
| `errors.AUTH.INVALID_CREDENTIALS` | "E-mail ou senha incorretos." |
| `errors.AUTH.ACCOUNT_LOCKED` | "Conta temporariamente bloqueada por tentativas incorretas. Tente novamente em alguns minutos." |
| `errors.AUTH.ACCOUNT_PENDING_AUTH` | "Esta conta ainda não concluiu a ativação. Veja seu convite para definir a senha." |
| `errors.AUTH.COMPANY_NOT_ALLOWED` | "Esta conta não tem acesso a esta empresa." |
| `errors.AUTH.AUTHENTICATION_UNAVAILABLE` | "Não foi possível entrar agora. Tente novamente em alguns minutos." |
| `auth.session.expired_title` | "Sua sessão expirou" |
| `auth.session.expired_body` | "Por segurança, é preciso entrar de novo. O que você estava fazendo foi salvo quando possível." |
| `auth.offline.permissions_expired_body` | "Suas permissões salvas expiraram. Não é possível continuar sem conectar." |
| `platform.login.totp_label` | "Código TOTP" |
| `errors.AUTH.TOTP_INVALID` | "Código incorreto. Verifique o horário do seu dispositivo e tente de novo." |

- `pt-PT` e `es-419` recebem as mesmas chaves; nenhuma chave nova para
  esses locales (contrato i18n-v1 §1: fallback para `pt-BR` se a tradução
  ainda não existir, nunca tela quebrada).
- O seletor de idioma pré-login (§1.2) é o único lugar desta fatia que lê
  `Accept-Language` como sugestão; depois do login, o locale vem de
  `identity.app_user.locale` (i18n-v1 §2) e a tela para de confiar no
  cabeçalho do navegador.
- Nenhum texto fiscal aparece nestas telas (não há ISS, CFOP, alíquota em
  login/sessão), então a fronteira do ADR 0049 §5 não é tocada aqui.

### 5.2 Acessibilidade (WCAG 2.2 AA)

- **Teclado:** toda a tela de login é operável só com Tab/Enter; ordem de
  foco segue a ordem visual (e-mail → senha → mostrar/ocultar → entrar →
  esqueci senha → seletor de idioma); `Esc` fecha o modal de "sessão
  expirada" **sem** invalidar o redirect pendente.
- **Rótulos:** todo campo tem `<label>` associado (não placeholder como
  único rótulo); erro de campo é anunciado via `aria-describedby` ligado à
  mensagem, não só por cor.
- **Foco em erro:** ao receber um erro do servidor, o foco move
  automaticamente para a mensagem de erro (`role="alert"`), para leitor de
  tela não depender de o usuário "descobrir" o erro visualmente.
- **Contraste:** mensagens de erro usam texto + ícone (nunca só a cor
  vermelha) e contraste mínimo 4.5:1 sobre o fundo, mesma régua de
  `entitlement-ux.md` §8 ("Acessibilidade e LGPD").
- **TOTP (painel SaaS):** campo numérico com `inputmode="numeric"` e
  `autocomplete="one-time-code"` (ajuda leitores de SMS/app autenticador
  em navegadores que suportam, sem depender de clipboard).
- **Indicador online/offline e de permissões em cache** (§4.2) tem texto
  equivalente, não só o ícone de bolinha — leitor de tela anuncia "offline,
  permissões em cache até às 14:32", não só um glifo.

---

## 6. Critérios de aceite testáveis

1. Para cada `code` de erro do contrato (`INVALID_CREDENTIALS`,
   `ACCOUNT_LOCKED`, `ACCOUNT_PENDING_AUTH`, `COMPANY_NOT_ALLOWED`,
   `VALIDATION_ERROR`, `AUTHENTICATION_UNAVAILABLE`,
   `REFRESH_INVALID`, `REFRESH_REUSE_DETECTED`, `TOTP_INVALID`,
   `TOTP_NOT_ENROLLED`) existe exatamente um componente/tela correspondente
   nesta especificação, verificável por teste de snapshot de UI (um
   snapshot por `code`, nome do teste contendo o `code`).
2. `INVALID_CREDENTIALS` e qualquer falha de resolução de tenant ambígua
   renderizam o mesmo componente visual (mesmo texto, ícone e cor) —
   testável comparando o snapshot dos dois casos byte a byte no texto
   renderizado.
3. Nenhuma tela de login/sessão contém texto fixo fora do catálogo —
   testável pelo gate de cobertura de chaves do CI (i18n-v1 §9), aplicado
   também às telas desta fatia.
4. Access token nunca é escrito em `localStorage`; refresh token nunca é
   escrito em `localStorage` — testável por um teste de integração de UI
   que faz login e inspeciona `window.localStorage` (deve estar vazio de
   chaves de auth).
5. Logout limpa o armazenamento do cliente mesmo quando a chamada ao
   servidor falha (simular 500/timeout em `/v1/auth/logout` e confirmar que
   a UI redireciona para login e que `sessionStorage` fica vazio de
   chaves de auth).
6. Refresh silencioso dispara antes do vencimento do access token (relógio
   controlado em teste, igual ao padrão já usado para o TTL do snapshot no
   ADR 0048 — "sem depender de esperar o TTL real"); uma falha de rede no
   refresh preventivo não desloga antes da próxima tentativa.
7. Com snapshot de permissões expirado e sem rede, qualquer ação que exija
   permissão é bloqueada (fail-closed) — testável com relógio controlado
   avançando além do TTL do snapshot, sem esperar o tempo real.
8. `/admin/v1/auth` nunca renderiza sem o campo de TOTP, mesmo para "o
   primeiro login" de uma conta nova — testável garantindo que o formulário
   de login de plataforma sempre inclui o campo, sem variante condicional.
9. Guarda de rota protegida redireciona para login **antes** de qualquer
   chamada de API de negócio ser disparada quando não há access token
   válido — testável interceptando chamadas de rede e confirmando zero
   chamadas de negócio antes do redirect.
10. (a) O primeiro `POST /v1/auth/login` nunca contém `companyId` e o
    formulário de login não tem nenhum campo/seletor de empresa —
    testável inspecionando o corpo da primeira chamada e o markup do
    formulário.
11. (b) `company_selection_required` renderiza um card por empresa
    (`legalName` + CNPJ mascarado) e escolher um card reenvia o login com
    o `companyId` daquele card, nunca o primeiro da lista por padrão —
    testável simulando a escolha de uma empresa que não é a primeira do
    array e confirmando que o `companyId` reenviado corresponde à
    escolhida.
12. (c) Trocar de empresa na tela principal chama `POST /v1/auth/refresh`
    com o `companyId` novo, sem logout, e nenhuma chamada subsequente usa
    tokens/estado da empresa anterior — testável confirmando a chamada de
    refresh com o `companyId` esperado e que a troca bem-sucedida dispara
    o descarte de estado (recarregamento da tela).
13. (d) `COMPANY_NOT_ALLOWED` na troca de empresa mantém a sessão atual
    (nenhum logout, nenhum descarte de tokens) e mostra o erro —
    testável simulando a resposta 403 na troca e confirmando que a sessão
    permanece autenticada e nenhum recarregamento ocorre.
14. (e) A lista de empresas usada para a escolha de card (login) e para a
    troca (tela principal) existe só em memória — testável inspecionando
    `localStorage`/`sessionStorage` após ambos os fluxos e confirmando a
    ausência de qualquer chave com a lista de empresas.

---

## 7. Fatiamento sugerido

| Fatia | Entrega | Exige backend novo? |
|---|---|---|
| **AUTH-01D.1 — web, login e sessão** | §1 (login web), §3 (ciclo de sessão, storage), §1.7 (sessão expirada), guarda de rota (§3.3) | Não — consome `docs/contracts/auth-login-v1.md` já implementado em AUTH-01B/C |
| **AUTH-01D.2 — painel SaaS** | §2 (login manager, TOTP) | Não para a tela; **sim** para a rota em si continuar `503` até o TOTP real existir no backend (ADR 0048 §9) — a tela fica pronta, mas só "liga" quando `/admin/v1/auth/login` deixar de responder 503 |
| **AUTH-01D.3 — permissões e visibilidade** | §4.1 (ocultar por papel) | Não — só consome `claims.roles` do access token já emitido |
| **AUTH-01D.4 — snapshot offline (desenho → desktop)** | §4.2 (comportamento esperado do snapshot) | **Sim** — o endpoint/contrato do snapshot assinado não existe ainda (confirmado em `auth-01c-evidencias.md`); esta fatia web/manager só documenta o comportamento esperado, a implementação real é do desktop Rust numa fatia futura, dependente de um novo contrato HTTP |
| **AUTH-01D.5 — i18n aplicado** | §5.1 (chaves de catálogo das telas acima) | **Sim**, parcialmente — depende de I18N-01B (coluna `locale`, catálogo de erros no backend) e I18N-01C (catálogo ICU no cliente web/manager) estarem na fila antes de poder traduzir de fato; esta fatia pode entregar as chaves e os textos `pt-BR` sem esperar, mas `pt-PT`/`es-419` reais dependem da tradução revisada (ADR 0049 §8) |

---

## 8. Lacunas e decisões pendentes (Ronaldo)

1. **(Decidida — Ronaldo, 29/11/2026)** Como a tela resolve `companyId` no
   primeiro envio de login quando a conta tem mais de uma empresa (§1.3):
   nenhuma heurística de "última empresa usada neste navegador"; a tela
   pede só e-mail/senha, e a ambiguidade de empresa é resolvida **depois**
   de autenticar, via `company_selection_required` (cards) no login para a
   primeira vez, e via o controle "Trocar de empresa" (lendo `GET
   /v1/companies` autenticado) na tela principal para qualquer troca
   posterior, sem logout. Não houve necessidade de mudança de contrato
   HTTP (`companyId` opcional em `/v1/auth/login` já veio de AUTH-01D.0,
   #103) nem de endpoint novo — `GET /v1/companies` já existia e já estava
   corretamente escopado a `identity.user_company` com CNPJ mascarado,
   verificado em código nesta fatia (AUTH-01D.1).
2. **Recuperação de senha e matrícula de TOTP do painel de plataforma.**
   `/admin/v1/auth` não tem autoatendimento de recuperação nem de primeiro
   cadastro de TOTP (contrato confirma: provisionamento é fora de banda).
   Falta decidir se isso é aceitável indefinidamente ou se precisa de uma
   tela administrativa futura. **Default proposto (Designer):** aceitável
   para o piloto (poucos `platform_admin`), revisar se o número de contas
   de plataforma crescer.
3. **Armazenamento do refresh token em cookie `httpOnly` em vez de
   `sessionStorage`** (§3.2). Reduziria a superfície de XSS de forma
   relevante, mas exige o backend passar a setar `Set-Cookie` na resposta
   de login/refresh — mudança de contrato que não está em
   `docs/contracts/auth-login-v1.md` hoje. **Default proposto (Designer):**
   manter `sessionStorage` nesta fatia (não bloqueia o piloto); registrar
   como melhoria de segurança a priorizar antes de escalar para clientes
   com maior exposição.
4. **"Mantenha-me conectado" (sessão que sobrevive a fechar o navegador).**
   O desenho atual (§3.2) não oferece isso — fechar a aba exige login de
   novo, mesmo o refresh token tendo TTL de 30 dias no backend. Falta
   confirmar se isso é aceitável para o perfil de uso (atendente de balcão
   que talvez prefira não logar de novo a cada abertura do navegador) ou
   se vale introduzir uma opção explícita (com o trade-off de segurança
   documentado em §3.2). **Default proposto (Designer):** sem "mantenha-me
   conectado" nesta fatia; revisar com telemetria real de uso do piloto,
   mesmo espírito do item 3 da Lacuna 3 do ADR 0048.
5. **Contrato HTTP do snapshot assinado de permissões offline** (§4.2,
   ADR 0048 §15, Lacuna 6 do próprio ADR 0048). Não existe endpoint, forma
   do envelope nem política de rotação de `key_id` ainda — esta entrega
   desenhou só o comportamento esperado na tela, assumindo a forma descrita
   no ADR; falta um ADR/contrato dedicado antes de qualquer código de
   desktop consumir isso. **Default proposto (Designer):** tratar como
   bloqueador de código para AUTH-01D.4 (desktop), não para AUTH-01D.1–3
   (web/manager), que não dependem do snapshot.
6. **Tradução real de `pt-PT`/`es-419` para as chaves listadas em §5.1.**
   Esta entrega fixa as chaves e o texto-fonte `pt-BR`; a tradução revisada
   por falante nativo (ADR 0049 §8) ainda não existe. **Default proposto
   (Designer):** publicar com fallback `pt-BR` até a tradução revisada
   chegar, nunca com tradução automática não revisada em produção.

---

## 9. Fora de escopo (confirmado)

- OIDC externo e MFA de tenant (adiados por decisão de Ronaldo, ADR 0048).
- Emissão real de NFS-e e qualquer tela fiscal.
- Telas do cliente desktop Rust (login online do desktop reaproveita os
  mesmos endpoints `/v1/auth`, mas a tela em si — incluindo a UI real do
  cache offline de permissões — é de uma fatia futura específica do
  desktop).
- Cópia de fluxo/tela de qualquer outro ERP — todo o desenho acima é
  originado dos contratos e ADRs deste repositório.
