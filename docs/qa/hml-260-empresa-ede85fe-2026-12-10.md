# Parecer QA — hml #260: cadastro da primeira empresa (`ede85fe`, web `app-J3XWHUGK.js`)

- **Ambiente:** https://hml.amparius.com, somente UI e leitura do repositório.
- **Build web:** entry servido **`app-J3XWHUGK.js`**; API informada
  **`ede85fe`**; data 10/12/2026. Nada foi alterado no repositório; este
  parecer é o único artefato (não versionado).
- **Contas de teste:** tenant **T** (`demo.semempresa1210t@example.com`,
  “DEMO FICTICIO Sem Empresa 1210 T”) e tenant **U**
  (`demo.semempresa1210u@example.com`, “… U”), owners sem empresa. Senhas não
  são registradas aqui. CNPJs criados foram anotados em
  `D:/dados_hml_amparius.txt`.
- **Método:** navegador real, dois contextos de aba para T e U. Textos e
  requisições lidos da tela; nenhum “ok” sem execução.

## Veredito: **APROVADO COM RESSALVAS**

O fluxo principal da #260 funciona na tela: o owner sem empresa cai em
**Configurações > Empresa**, os módulos ficam bloqueados (inclusive por URL),
CNPJ inválido é recusado com máscara e mensagem, o cadastro válido promove a
sessão sem novo login e resiste a envio duplicado, o F5 mantém a sessão, a
filial de mesma raiz é criada e a de raiz diferente é recusada, e T/U ficam
isolados. A ressalva é a validação de raiz da filial no cliente após reload,
que cai na mensagem genérica do servidor (o servidor protege), e a ausência de
guia da nova tela.

---

## 1. Cenário 1 — owner sem empresa e bloqueio — **APROVADO**

Login de T:

- URL final **`#/settings/company`**; título **“Empresa”**; aviso
  **“Cadastre a empresa matriz para liberar os módulos”** com o texto de que
  Financeiro, Catálogo e Funerário ficam bloqueados.
- Menu superior só com **Configurações** e **Sair**; nenhuma grade de módulos.
- Tentei abrir `#/m/financeiro` pela URL: o hash foi **substituído de volta**
  para `#/settings/company` e a tela de cadastro permaneceu; nenhum painel de
  Financeiro apareceu.

## 2. Cenário 2 — CNPJ inválido e máscara — **APROVADO**

- Todos os zeros: ao digitar `00000000000000`, o campo mostrou
  **`00.000.000/0000-00`** (máscara ok). Envio → alerta
  **“CNPJ inválido. Confira os 14 caracteres e o dígito verificador.”**, foco
  no campo CNPJ e **0 POST**.
- DV errado: `99777666000199` → **`99.777.666/0001-99`** e a mesma mensagem,
  foco no CNPJ, **0 POST**.

## 3. Cenário 3 — matriz válida, promoção e duplo envio — **APROVADO**

- Matriz **“QA Matriz 1210 T”**, CNPJ **99.777.666/0001-18**, tipo
  Funerária. Enviei o formulário **duas vezes no mesmo tick**
  (`requestSubmit()` duplo): **1 único POST** `POST /v1/identity/companies` →
  **201**.
- Sem nova tela de login: **“Sessão atualizada: os módulos foram liberados.”**,
  card **Matriz** com nome, CNPJ e **Situação: Ativa**.
- Navegação passou a mostrar **Financeiro, Catálogo, Cadastros,
  Configurações**; `#/home` exibiu “Módulos disponíveis — 4 módulos liberados”.
- `GET /v1/companies` com a sessão de T devolveu **1** empresa
  (“QA Matriz 1210 T”), confirmando que o envio duplo não criou duplicata.

## 4. Cenário 4 — F5 após promoção — **APROVADO**

Reload de `#/home`: continua autenticado, empresa **QA Matriz 1210 T**,
4 módulos disponíveis, sem tela de login; **1** `POST /v1/auth/refresh` 200
para restaurar a sessão.

## 5. Cenário 5 — filial — **APROVADO COM RESSALVA**

- Filial de mesma raiz: **“QA Filial 1210 T”**, CNPJ
  **99.777.666/0002-07** → `POST …/establishments` **201** e
  **“Filial cadastrada.”**; formulário limpo.
- Filial de raiz diferente: **99.666.555/0001-34** → o cliente **enviou** o
  POST, o servidor respondeu **400** e a tela mostrou
  **“O servidor recusou os dados. Confira o CNPJ (inclusive a raiz do
  estabelecimento), o nome e o endereço.”** A filial **não** foi criada.
- **Ressalva (baixa):** a mensagem específica
  “A raiz do CNPJ da filial deve ser igual à raiz da matriz.” não apareceu
  nesse caminho. A validação de raiz no cliente usa o CNPJ sem máscara da
  matriz recém-criada **em memória**; depois do reload (e com o CNPJ mascarado
  no card), ela fica vazia e o pedido vai ao servidor. O servidor protege, mas
  a mensagem fica genérica. Reprodução: após criar a matriz e recarregar
  `#/settings/company`, cadastrar filial de outra raiz.

## 6. Cenário 6 — isolamento T × U — **APROVADO**

- U em aba nova/limpa: login cai em **`#/settings/company`**; `GET
  /v1/companies` → **0** empresas, `GET /v1/identity/company` →
  `hasCompany: false`; nenhuma menção a “QA Matriz 1210 T”.
- Sessão de T: `GET /v1/companies` → **1** empresa, apenas “QA Matriz 1210 T”;
  nenhuma menção ao tenant U. Não há vazamento entre tenants.

## 7. Cenário 7 — regressão — **APROVADO**

- Login do owner de **Amparius Homologação** (tenant com matriz apta): caiu em
  **`#/home`**, com 4 módulos, empresa Amparius; **não** abriu a tela de
  cadastro.
- **Sair** funcionou; em seguida o login de U entrou normalmente e caiu em
  **Empresa**, provando a troca de usuário.

## 8. Cenário 8 — saúde — **APROVADO (com limite)**

- **CSP:** header inalterado (`script-src 'self'`, sem inline), **0** scripts
  inline e **0** violações na passagem instrumentada.
- **Console/JS:** **0** erros e **0** rejeições na passagem instrumentada;
  nenhuma página reportou erro JS durante os fluxos.
- **HTTP:** **0** respostas 5xx. Falhas esperadas: 409 em `GET /v1/companies`
  na sessão restrita de U (sem empresa) e 400 na filial de raiz diferente;
  cadastros 201; refresh 200.

## 9. Achados e ressalvas

1. **BAIXO — validação de raiz da filial no cliente após reload.** Depois de
   recarregar a tela, o formulário de filial não tem o CNPJ sem máscara da
   matriz para comparar; envia ao servidor e mostra a mensagem genérica de
   validação, não a específica de raiz. O servidor recusa (400), então não há
   gravação indevida. Impacto: mensagem menos precisa e uma ida desnecessária
   ao servidor. Sugestão: manter o CNPJ sem máscara em memória ou buscar o dado
   para validar, mantendo a máscara na exibição.
2. **INFO — lista de filiais indisponível.** A própria tela avisa “A listagem
   de filiais ainda não está disponível nesta versão”; após criar, não há
   lista para conferir a filial. Não bloqueia este cartão, mas é lacuna do
   módulo de empresa.
3. **INFO — máscara do CNPJ.** O card da matriz mostra `**********0118`; isso
   é privacidade, mas é a causa da ressalva 1.

## 10. Correlação entre módulos e multi-tenant

- A promoção libera a grade (Financeiro/Catálogo/Cadastros/Configurações) sem
  novo login; a empresa criada vira a empresa ativa e o `refresh` seguinte
  mantém a sessão.
- T e U são tenants distintos: listas de empresas, `hasCompany` e telas não se
  cruzam.
- A filial é criada sob a matriz; a listagem ainda não existe na UI, então não
  foi possível conferir a filial em outra tela. Nenhuma correlação financeira
  foi exercitada (fora do recorte).

## 11. Performance

- Login restrito → tela Empresa: sem spinner longo; o formulário aparece após
  a checagem de empresa.
- Cadastro da matriz: **1** POST 201 + promoção por `refresh`; envio duplo não
  gerou segunda requisição de cadastro.
- Filial: 1 POST 201; raiz diferente: 1 POST 400.
- Sem 429, sem repetição de GETs perceptível, sem travamento.

## 12. O que falta para o módulo ficar pronto

1. **Validação de raiz da filial após reload** — **BAIXO** (mensagem/UX); o
   servidor é a guarda.
2. **Listagem de filiais** — **MÉDIO** para administração: hoje só cadastra;
   não mostra as filiais existentes nem permite conferir a criação. A tela já
   declara a limitação.
3. **Guia do usuário da nova jornada** — **MÉDIO** de documentação: não há
   guia para “Configurações > Empresa / cadastro da matriz” (item 13).
4. **Rate limit da sessão restrita** — a API `ede85fe` corrige o limitador
   pós-auth; não exercitei volume/429. Fora do recorte dos 8 cenários.

## 13. Gaps e atualizações de documentação

1. **DOC AUSENTE — guia da primeira empresa:** não encontrei página em
   `docs/userguide/` para a tela “Configurações > Empresa”, o bloqueio dos
   módulos, o cadastro da matriz/filial e a promoção sem novo login. O contrato
   `docs/contracts/identity-company-v1.md` e o ADR 0062/0063 existem, mas o
   usuário final não tem guia. Ação: Documentação/Userguide criar a página
   (com os textos observados e a limitação da lista de filiais).
2. **DOC OK — contrato:** `identity-company-v1.md` descreve CNPJ, raiz,
   idempotência, 201/400/409 e a promoção; o comportamento observado bate.
3. **DOC OK — auth:** `docs/contracts/auth-login-v1.md` registra a sessão
   restrita sem empresa e o “sem novo login” após a primeira matriz.
4. **DOC DESATUALIZADA (pequena):** se a mensagem específica de raiz da filial
   for considerada requisito de UX, o guia/contrato devem dizer que ela só
   aparece na mesma sessão do cadastro da matriz; caso contrário, corrigir o
   cliente para sempre exibir a mensagem específica.

## 14. Não testado ou não provado

- **Listagem de filiais** (não existe na UI) e edição de matriz/filial.
- **Rate limit** da API `ede85fe` e comportamento sob volume/429.
- **Responsividade estreita**, leitor de tela e teclado além do básico
  (foco/erros).
- **Persistência além da leitura de volta** pela API/UI (PostgreSQL não foi
  acessado).
- **API `ede85fe`**: commit informado no lote; não há endpoint/header que o
  exponha.
- **Console no boot**: listener só na passagem final; erros anteriores não
  foram capturados continuamente.

## 15. Dados de teste

Criados via UI no tenant T e anotados em `D:/dados_hml_amparius.txt`:

- Matriz **QA Matriz 1210 T** — CNPJ **99.777.666/0001-18**,
  `companyId 01a2619e-075d-77ef-bbf1-bceee47ac300`, Situação Ativa.
- Filial **QA Filial 1210 T** — CNPJ **99.777.666/0002-07** (201).
- Rejeitados: `00.000.000/0000-00`, `99.777.666/0001-99` (DV) e
  `99.666.555/0001-34` (raiz diferente). U permanece sem empresa.

## 16. NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS INPUT (Líder):** a mensagem específica de raiz da filial deve
  aparecer após reload? `Default:` considerar ressalva baixa e abrir item de
  UX; o servidor já recusa.
- **NEEDS INPUT (Líder):** a lista de filiais entra em fatia própria? `Default:`
  registrar como lacuna média do módulo de empresa, sem bloquear a #260.
- **NEEDS EVIDENCE (Líder):** se o rate limit da sessão restrita precisar de
  prova em hml, indicar o volume/rota esperados; não foi exercitado.

**Conclusão:** a #260 está **aprovada com ressalvas** em hml; o fluxo de
primeira empresa, a promoção sem novo login, o F5, o bloqueio por URL, a
filial de mesma raiz/raiz diferente recusada e o isolamento T×U funcionam. As
ressalvas são a mensagem genérica de raiz após reload, a ausência de lista de
filiais e o guia do usuário. Nada foi mesclado, publicado ou corrigido.
