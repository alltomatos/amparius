# Parecer QA — hml #260: pendências (sem permissão, teclado/viewport, duplicidade)

- **Ambiente:** https://hml.amparius.com; **web** `app-J3XWHUGK.js`, **API**
  `ede85fe`; data 10/12/2026. Nada foi alterado no repositório; este parecer é
  o único artefato (não versionado).
- **Contas:** tenant T `demo.semempresa1210t@example.com` (já com a matriz
  QA Matriz 1210 T), tenant U `demo.semempresa1210u@example.com` (sem
  empresa) e o usuário **sem permissão** `semperm-u@teste.amparius.invalid`
  (tenant U, grupo “Somente leitura (teste)”, só `context:read`). Senhas não
  são registradas.
- **Método:** navegador real. URL/status lidos da tela/rede; nenhum item é
  declarado “ok” sem execução.

## Veredito: **APROVADO COM RESSALVAS**

O teclado da tela Empresa, a proteção contra duplicidade e o **bloqueio do
usuário sem permissão** (mensagem de orientação, sem formulário e sem POST)
**foram provados**. A ressalva do item 1 é a **cópia exata**: o usuário
provisionado só tem `context:read`, então a tela mostra `company.no_permission`
(“Você não tem permissão para ver os dados da empresa. Peça a um
administrador.”), não `company.needs_admin` (“A empresa ainda não foi
cadastrada…”), que exige `identity.company:read` sem `:write`. A
responsividade fica como **débito P3 aceito** pelo Líder (prova estática).

---

## 1. Usuário sem permissão num tenant sem empresa — **APROVADO PARCIALMENTE**

Login em `hml.amparius.com` com o usuário provisionado
`semperm-u@teste.amparius.invalid` (tenant U sem empresa, grupo “Somente
leitura (teste)”, só `context:read`):

- A URL caiu em **`#/settings/company`** e a tela mostrou, no lugar do
  formulário:
  **“Você não tem permissão para ver os dados da empresa. Peça a um
  administrador.”** (`company.no_permission`).
- **Nenhum formulário de cadastro:** `formCount=0`, sem `#company-document`,
  sem botão “Cadastrar matriz” — só as abas “Navegação/Empresa”, Configurações
  e Sair.
- Tentar abrir `#/m/financeiro` pela URL voltou para `#/settings/company`,
  com a mesma mensagem.
- **Nada foi criado:** `0` POST para `/v1/identity/companies` (nenhuma entrada
  desse endpoint em `performance`); nenhuma chamada a
  `/v1/identity/company` (a tela não consulta dados de Empresa sem leitura).
- **HTTP:** **200** em 32 recursos; **0** respostas 5xx; **0** códigos de erro
  de criação.
- **CSP:** header inalterado, **0** scripts inline e **0** violações
  `securitypolicyviolation` na passagem pós-login; **0** erros JS e **0**
  rejeições nessa passagem.

**Ressalva (cópia exata):** a mensagem observada é `company.no_permission`
(usuário sem leitura de Empresa), não `company.needs_admin` (“A empresa ainda
não foi cadastrada. Peça a um administrador com permissão de configuração para
concluir o cadastro.”). O grupo “Somente leitura” só tem `context:read`, então
o cliente cai no estado sem leitura antes de chegar ao formulário. O
comportamento de **não mostrar formulário e não criar nada** está provado; a
cópia de `company.needs_admin` exigiria um usuário com
`identity.company:read` e sem `identity.company:write`.

**Conclusão:** o critério de proteção (orientação ao administrador, sem
formulário, sem POST) está **provado**; a mensagem específica
`company.needs_admin` fica como ressalva de perfil de teste.

## 2. Teclado e responsividade — **TECLADO APROVADO; RESPONSIVIDADE NÃO PROVADA**

### Teclado (U, `#/settings/company`) — **APROVADO**

Com o foco no `h1` “Empresa”, 11 Tabs percorreram, nesta ordem:

`company-document` → `company-name` → `company-kind` →
`company-establishment-document` → `company-establishment-name` →
`company-street` → `company-number` → `company-city` → `company-state` →
`company-zip` → botão “Cadastrar matriz”.

Depois do botão, o Tab saiu para o corpo e para os botões do cabeçalho
(“Amparius”, “Configurações”), sem armadilha de foco. Com CNPJ
`00.000.000/0000-00` focado, **Enter** disparou a validação:
“CNPJ inválido. Confira os 14 caracteres e o dígito verificador.”, foco de
volta no CNPJ e **0 POST**.

### Responsividade (375 px e tablet) — **NÃO PROVADA, aceita como débito P3**

O navegador de teste não expõe emulação de viewport. Evidências das tentativas:

- `window.resizeTo(375,800)` não mudou `window.innerWidth` (ficou **1280**;
  `matchMedia('(max-width: 639px)')` permaneceu **false**).
- `window.open` com `width=375` abriu nova aba em **1280** (o recurso de janela
  não é honrado).
- `document.documentElement.style.zoom='3.4'` não altera media queries
  (`matchMedia` seguiu false; largura de layout 1280).
- Redimensionar a janela visível do Chrome não afetou o navegador da
  automação (`innerWidth` continuou 1280).

O formulário usa classes responsivas (`sm:grid-cols-2` nos campos e
`sm:grid-cols-3` no endereço), o que **sugere** empilhamento abaixo de 640 px,
mas isso é **inferência de código**, não medição em 375/768. O Líder aceitou a
prova estática como débito **P3**, sem repetir o teste.

## 3. Reexecutar cadastro de matriz existente — **APROVADO no que foi possível**

- **Pela UI não existe a ação:** no tenant T (matriz já cadastrada), a tela
  “Empresa” mostra o card da matriz e o formulário de **filial**; o formulário
  de matriz não é renderizado. Não há botão para reenviar o cadastro.
- **Duplo envio no cadastro inicial** (reteste anterior): dois
  `requestSubmit()` no mesmo tick geraram **1 POST 201** e **1 empresa**.
- **Reenvio direto do mesmo corpo** para `POST /v1/identity/companies` com a
  sessão de T e uma `Idempotency-Key` nova: **409
  `COMPANY_ALREADY_REGISTERED`** (“o tenant já tem empresa cadastrada”);
  `GET /v1/companies` continuou com **1** empresa (“QA Matriz 1210 T”).
  Nenhuma duplicata foi criada.

## 4. Saúde

- **CSP:** header inalterado (`script-src 'self'`, sem inline), **0** scripts
  inline, **0** violações `securitypolicyviolation`.
- **Console/JS:** **0** erros e **0** rejeições na passagem instrumentada.
- **HTTP:** na sessão do usuário sem permissão, **200** em 32 recursos,
  **0 POST** de empresa e **0** respostas 5xx; os **409** citados antes
  (`GET /v1/users` no estado restrito e o POST duplicado de matriz) foram de
  tentativas anteriores, sem 5xx. A validação inválida não fez POST.
- **URL da tela restrita:** `#/settings/company`; tentativa de rota
  operacional volta para ela.

## 5. O que falta para o módulo ficar pronto

1. **Prova da cópia `company.needs_admin`** — **BAIXO** (perfil de teste):
   o usuário disponível só tem `context:read`, então vê `company.no_permission`.
   Para a cópia exata, falta um usuário com `identity.company:read` e sem
   `:write`. O bloqueio em si (sem formulário/POST) já está provado.
2. **Teste de viewport 375/768** — **P3 aceito** pelo Líder como prova
   estática; não bloqueia.
3. **Lista de filiais** — **MÉDIO** para administração (já registrado no
   parecer anterior; a tela declara a limitação).
4. **Guia do usuário da jornada** — **MÉDIO** de documentação (item 6).

## 6. Gaps e atualizações de documentação

1. **DOC AUSENTE:** continua sem página em `docs/userguide/` para
   “Configurações > Empresa”, bloqueio dos módulos, cadastro de matriz/filial e
   promoção sem novo login. Ação: Documentação/Userguide.
2. **DOC OK:** `docs/contracts/identity-company-v1.md` cobre 409
   `COMPANY_ALREADY_REGISTERED`, raiz, idempotência e promoção; o observado
   bate.
3. **DOC OK:** `docs/contracts/auth-login-v1.md` registra a sessão restrita e
   o “sem novo login” após a matriz.

## 7. Não testado ou não provado

- **Cópia exata `company.needs_admin`** (usuário com `identity.company:read`
  sem `:write`); a orientação `company.no_permission`, sem formulário e sem
  POST, foi provada.
- **Responsividade real** em 375 px e tablet (item 2; P3 aceito).
- **Registro de usuário sem permissão** via UI (bloqueado pelo gate).
- **Reexecução pela UI** do cadastro de matriz (a tela não oferece).
- **Leitor de tela** e **zoom 200%**.
- **Rate limit** e volume; **persistência PostgreSQL** além da leitura de
  volta; **API `ede85fe`** por endpoint/header.

## 8. Dados de teste

Nenhum dado novo foi criado neste reteste. Permanecem:

- Tenant T com **QA Matriz 1210 T** (`99.777.666/0001-18`) e a filial
  **QA Filial 1210 T** (`99.777.666/0002-07`).
- Tenant U **sem empresa**.
- O POST duplicado de matriz foi **recusado** (409), sem alteração.

## 9. NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS EVIDENCE (Líder):** para a cópia exata `company.needs_admin`,
  provisionar um usuário no tenant U com **`identity.company:read` e sem
  `identity.company:write`**. `Default:` aceitar o item 1 como **aprovado
  parcialmente** — a proteção (mensagem `no_permission`, sem formulário, sem
  POST) está provada.
- **NEEDS INPUT (Líder):** responsividade 375/768 — o Líder já aceitou a prova
  estática como **P3**; não repetir.
- **NEEDS INPUT (Líder):** se a reexecução de matriz precisar de prova **pela
  UI**, ela exige uma tela/ação que hoje não existe; `Default:` aceitar a prova
  do duplo envio + 409 do servidor (sem duplicata).

**Conclusão:** teclado, não duplicação e o **bloqueio do usuário sem
permissão** (sem formulário, sem POST, 0 5xx) estão provados; a cópia exata
`company.needs_admin` e a responsividade real ficam como ressalvas de perfil
de teste/P3. Nada foi mesclado, publicado ou corrigido.
