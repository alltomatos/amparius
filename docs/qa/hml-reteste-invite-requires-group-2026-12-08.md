# Reteste em hml — criar usuário exige grupo (web `e8bddf6`, API `c92bf2d`)

**Data:** 08/12/2026, 17:42–17:54 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `e8bddf6` — bundles carregados **`app-WT7MK7JE.js`** e **`AccessAdmin-XTSIYRGE.js`**
**API:** `c92bf2d` (inalterada, conforme briefing)
**Cartão:** `2GGWORDc` — criar usuário exige grupo
**Conta:** owner `ronaldo@amparius.com`
**Método:** navegador real, tudo pela UI; requisições e CSP instrumentados na página; nenhuma senha ou token reproduzido neste parecer.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** O bloqueio na criação funciona exatamente como pedido: sem grupo não há POST, a mensagem é a combinada, o foco vai para o primeiro grupo, o rótulo indica “(ao menos um)” e o alerta some ao marcar um grupo. A criação com grupo gera **1 POST 201**, o convite ativa e o login entra; o duplo envio não duplicou. O detalhe distingue pendente sem grupo (aviso), ativo sem grupo (só vazio) e pendente com grupo (sem aviso).

As ressalvas são os dois becos já apontados pelo Analista e agora comprovados em hml: grupo só com **“Todo o tenant”** passa no bloqueio e falha na ativação com **403 `COMPANY_NOT_ALLOWED`** (token **não** consumido); grupo com empresa mas **sem permissão efetiva** falha com **403 `NO_PERMISSION`** e o token é **consumido** (2ª tentativa **409 `TOKEN_ALREADY_USED`**), com uma mensagem que sugere “tentar novamente em alguns minutos” — o que não resolve o problema.

### Resultado por cenário

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Criar sem grupo: bloqueia, 0 POST, mensagem exata, foco no 1º grupo, rótulo “(ao menos um)”, alerta some ao marcar | **APROVADO** | Rótulo **“Grupos iniciais (ao menos um)”**. Sem grupo: **0 POST** e mensagem **“Sem grupo, o usuário não conseguirá ativar o acesso. Selecione ao menos um grupo.”** (`role=alert`), foco no primeiro checkbox (“Gestor de acessos”). Ao marcar “DEMO Aprovador Fila 0712”, o alerta desapareceu. |
| 2 | Criar com grupo (empresa escolhida): 1 POST 201, código, duplo clique 1 POST; ativar e logar | **APROVADO** | **1 POST** `/v1/identity/users` **201** (289 ms), código exibido uma vez. Duas tentativas imediatas de clique: a primeira criou (201) e a segunda não encontrou mais o botão (modal em sucesso) → **1 POST**. Ativação do convite: **200** (359 ms), login automático na empresa. |
| 3 | Detalhe: pendente sem grupo (aviso), ativo sem grupo (só vazio), pendente com grupo (sem aviso) | **APROVADO** | Pendente sem grupo (`detalhe.semgrupo.0812`): **“Usuário aguardando ativação sem grupo. A ativação falhará até vincular ao menos um grupo.”** + “Sem grupos vinculados.”. Ativo sem grupo (após remover o único vínculo): só **“Sem grupos vinculados.”**, sem aviso. Pendente com grupo (`teste.pendente.f3`): sem aviso. |
| 4 | Becos do Analista: “Todo o tenant” e grupo sem permissão efetiva | **APROVADO (comportamento confirmado)** | (a) Grupo com **Todo o tenant**: ativação **403 `COMPANY_NOT_ALLOWED`** (“empresa não vinculada ao usuário”); nova tentativa com o mesmo token → **403 igual**, portanto **token não consumido**; login → **403 `ACCOUNT_PENDING_AUTH`**. (b) Grupo **DEMO Filial 0712** com empresa ativa (matriz), sem permissão efetiva: **403 `NO_PERMISSION`** (“Usuário sem permissão de acesso.”) e a tela “Ativação indisponível / … Tente novamente em alguns minutos.”; nova tentativa → **409 `TOKEN_ALREADY_USED`** (“token já utilizado”) → **token consumido**; login → **403 `NO_PERMISSION`**. |
| 5 | es-419, pt-BR, foco/Esc, regressões, CSP, 4xx/5xx | **APROVADO** | es-419: rótulo **“Grupos iniciales (al menos uno)”**, aviso **“Sin grupo, el usuario no podrá activar el acceso. Selecciona al menos un grupo.”** e detalhe **“Usuario pendiente de activación sin grupo. La activación fallará hasta asignar al menos un grupo.”**. pt-BR: mensagens equivalentes. `Esc` fecha o modal e devolve o foco a **“Criar usuário”**. Regressões: editar **200** (445 ms), reset **1 POST 200** (299 ms), detalhe revalida (novo GET a cada abertura, sem “Carregando…” com cache), filtro `pending_auth` com 4 cartões só “Aguardando ativação”. **0** violações de CSP e **0** 4xx/5xx inesperados na aba administrativa (141 requisições). |

---

## 2. Achados de teste

### 1. MÉDIO — o bloqueio não garante ativação: dois becos persistem

- **Tela/rota:** Criar usuário → link de ativação → `#/ativar-conta`.
- **Passos (a):** criar usuário com um grupo e “Empresa do vínculo = Todo o tenant”; abrir o link e definir a senha.
- **Esperado:** ativar e entrar.
- **Obtido:** **403 `COMPANY_NOT_ALLOWED`** (“empresa não vinculada ao usuário”) e tela “Empresa indisponível / Peça a quem administra o sistema para verificar seu acesso e abra o link novamente.”. O token **não** é consumido: repetir o link volta ao formulário e o envio falha igual.
- **Passos (b):** criar usuário com o grupo **DEMO Filial 0712** e “Empresa do vínculo = Empresa ativa” (matriz), onde o grupo não tem permissão.
- **Esperado:** ativar e entrar.
- **Obtido:** **403 `NO_PERMISSION`** (“Usuário sem permissão de acesso.”) e tela “Ativação indisponível / Não foi possível ativar sua conta agora. Tente novamente em alguns minutos.”; repetir o link → **409 `TOKEN_ALREADY_USED`**. O token foi **consumido**, então a correção do vínculo exige **novo convite**.
- **Impacto:** o usuário fica sem acesso e, no caso (b), o convite é perdido; a mensagem “tente novamente em minutos” induz o usuário a repetir uma ação que não pode funcionar.

### 2. BAIXO — guia ainda descreve grupo como opcional

- O guia de convite diz que “Grupos iniciais” é **não obrigatório** e que, sem grupo, o usuário é criado sem departamento — o oposto do comportamento novo (ver seção 6).

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Criação → ativação:** com grupo e empresa com permissão, o convite ativa (200), loga automaticamente e o detalhe passa a “Ativo”.
- **Criação → detalhe:** o aviso de pendente sem grupo aparece só nesse estado; ao remover o último vínculo de um usuário ativo, o detalhe mostra apenas “Sem grupos vinculados.”.
- **Vínculos → ativação:** remover o único vínculo de um usuário ativo funciona (DELETE 200) e não bloqueia o usuário já ativo.
- **Filtro/detalhe:** o filtro por status usa os valores crus e restringe corretamente; o detalhe revalida ao reabrir.

**Quebrado (confirmado, já conhecido):**
- Grupo “Todo o tenant” sem empresa e grupo com empresa sem permissão efetiva não ativam; o segundo consome o token.

**Não provado:**
- Entrega real do convite por e-mail (não houve envio; o fluxo usa o código exibido).

---

## 4. Performance e otimizações

- Criação: **201** em 289 ms (com grupo) e 193 ms (caso “Todo o tenant”); tentativa sem grupo: **0 POST**.
- Ativação bem-sucedida: **200** em 359 ms.
- Falhas de ativação: 403 em ~130–180 ms; a segunda tentativa do caso (b) respondeu 409.
- Aba administrativa: **141 requisições**, **0** 4xx/5xx inesperados e **0** violações de CSP.
- Nenhuma otimização necessária; o custo relevante é de UX/regra (evitar os becos), não de desempenho.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Impedir/avisar no cadastro que “Todo o tenant” sozinho não ativa e que grupo sem permissão na empresa escolhida não ativa | Médio | Convite inutilizável; no caso (b) exige novo convite | Não para o bloqueio; sim para o fluxo de convite |
| 2 | Ajustar a mensagem de `NO_PERMISSION` e decidir se o token pode ser reutilizado após correção de acesso | Médio | “Tente novamente em minutos” não resolve; token consumido | Não |
| 3 | Documentar o rótulo, a mensagem de bloqueio e o aviso do detalhe | Baixo | Suporte e guia desatualizados | Não |
| 4 | Exercitar leitor de tela e responsividade do modal | Baixo | Acessibilidade não avaliada | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/userguide/erp-acessos-usuario-convidar.md` (l. 42–49) | Diz que “Grupos iniciais” é **não obrigatório** e que, sem grupo, o usuário é criado sem departamento. Em hml o envio é **bloqueado** com mensagem e foco no primeiro grupo. | Atualizar o campo para obrigatório e citar a mensagem/label “(ao menos um)”. |
| DOC AUSENTE | `docs/userguide/erp-acessos-usuarios.md` (l. 96–100) | Estados do detalhe não mencionam o aviso de **pendente sem grupo** (“Usuário aguardando ativação sem grupo…”). | Acrescentar o estado e o texto. |
| DOC OK | `docs/userguide/authentication.md` (l. 15) | Segue correto: sem grupo/permissão na empresa não há acesso. | Nenhuma ação. |
| DOC OK | `docs/contracts/identity-rbac-admin-v1.md` | A regra é de cliente; o contrato da API não mudou. | Nenhuma ação. |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 7. Não testado ou não provado

- **CSP nas telas de ativação**: o listener foi instalado na aba administrativa; as telas de ativação não foram instrumentadas para CSP (nenhuma violação foi reportada pela página).
- **Leitor de tela real** e responsividade estreita do modal.
- **429/503** reais.
- **Envio real do convite por e-mail** (o teste usou o código exibido na tela).
- **Reteste após correção de vínculo** dos usuários dos becos (o caso (b) exigiria novo convite por consumo do token).

**Dados de teste:** `convite.comgrupo.0812@example.com` (ativo, sem grupos após remoção), `convite.tenant.0812@example.com` (pendente, token não consumido) e `convite.sempermissao.0812@example.com` (pendente, token consumido); senhas/códigos apenas em `d:/dados_hml_amparius.txt`.
