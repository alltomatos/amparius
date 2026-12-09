# Reteste em hml — criar usuário exige grupo com empresa (web `fba9171`, API `c92bf2d`)

**Data:** 09/12/2026, 09:25–09:36 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `fba9171` — entry **`app-BXKSNKQG.js`**
**API:** `c92bf2d` (conforme briefing)
**Cartão:** `rHzseC4U` — grupo com empresa na criação de usuário
**Contas:** owner `ronaldo@amparius.com`; usuários de teste criados nesta rodada (senhas só no arquivo local)
**Método:** navegador real, tudo pela UI; rede e CSP instrumentados; nenhuma senha ou token reproduzido.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** Os oito cenários passaram no essencial: criação com grupo+empresa ativa e loga; a mistura (um grupo com empresa + um “Todo o tenant”) envia 201 e ativa; só grupos “Todo o tenant” bloqueiam com **0 POST**, mensagem correta e foco no seletor, liberando ao escolher empresa; os avisos de detalhe distinguem sem grupo, só vínculo global e com empresa; o **NO_PERMISSION** agora orienta vincular grupo com empresa/permissão e entrar com a senha definida (sem “reenviar convite”, sem “tente novamente em minutos”), e o login funciona após o vínculo; o **COMPANY_NOT_ALLOWED** mantém a orientação de vínculo + reenvio e **não consome o token**; es-419 e pt-BR corretos; regressões de lista/filtros/troca de empresa/logout ok, CSP 0 e sem 5xx.

Ressalvas não bloqueantes: no detalhe de usuário **sem grupos** aparece um **“0” isolado** antes de “Grupos” (pt e es); o cartão de pendente **sem grupo** ainda oferece **“Reenviar convite”**, embora o aviso diga que a ativação falhará até vincular grupo com empresa/permissão; e a tela de ativação segue **só em pt-BR** (débito já esperado).

### Resultado por cenário

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Grupo + empresa escolhida: 201, ativar, logar | **APROVADO** | `POST /v1/identity/users` **201** (315 ms), grupo com `companyId` da matriz; ativação `bootstrap/complete` **200** (389 ms), login automático com 2 módulos. |
| 2 | Mistura: grupo com empresa + “Todo o tenant” | **APROVADO** | **201**; corpo com um grupo `companyId` da matriz e outro `companyId: null`; ativação **200** (270 ms) e login automático. |
| 3 | Só “Todo o tenant”: bloqueia no formulário | **APROVADO** | **0 POST**; mensagem **“Ao menos um grupo precisa ter empresa definida. 'Todo o tenant' não cria vínculo de empresa e a ativação falhará.”**; foco no seletor `company:<grupo>`; ao escolher “Empresa ativa”, o envio passou a **201**. Rótulo **“Grupos iniciais (ao menos um com empresa)”**. |
| 4 | Detalhe: sem grupo, só global, com empresa | **APROVADO** | Sem grupo: **“Usuário aguardando ativação sem grupo. A ativação falhará até vincular um grupo com empresa e permissão.”** + “Sem grupos vinculados.”; só global: **“Usuário aguardando ativação sem vínculo de empresa. A ativação falhará até vincular um grupo com empresa e permissão e reenviar o convite.”** + “Todas as empresas”; com empresa: **sem aviso**. |
| 5 | NO_PERMISSION real + recuperação | **APROVADO** | Grupo DEMO Filial 0712 na matriz: ativação **403 `NO_PERMISSION`** e tela **“Sem permissão de acesso / Sua senha foi definida, mas a conta ainda não tem acesso a nenhuma empresa. Peça a um administrador para vincular um grupo com empresa e permissão; depois entre com a senha que você definiu ou use a recuperação de senha.”** — **sem botões**, sem “reenviar convite”, sem “tente novamente em minutos”. Após o admin adicionar DEMO Aprovador Fila 0712 na matriz (`PUT .../groups/...` **200**), o login com a senha definida na ativação deu **200** e abriu a empresa. |
| 6 | COMPANY_NOT_ALLOWED na ativação | **APROVADO** | Token de convite só-global: **403 `COMPANY_NOT_ALLOWED`** e tela **“Empresa indisponível / Peça a quem administra o sistema para vincular um grupo com empresa e permissão e reenviar o convite.”**; segunda tentativa com o mesmo token → **403 de novo** (não 409), portanto **token não consumido**. |
| 7 | es-419 (usted) e pt-BR | **APROVADO** | es-419: **“Grupos iniciales (al menos uno con empresa)”**, **“Empresa de la asignación”**, **“Toda la organización”**; bloqueio **“Al menos un grupo debe tener una empresa definida. 'Toda la organización' no crea vínculo de empresa y la activación fallará.”**; avisos do detalhe em espanhol (“... sin grupo...”, “... sin vínculo de empresa... reenviar la invitación.”). pt-BR: rótulo, mensagem, lista/filtros, troca de empresa e logout normais. A tela de ativação permaneceu em pt-BR (débito esperado). |
| 8 | Regressões | **APROVADO** | Lista e filtro `pending_auth` com 4 cartões “Aguardando ativação”; troca matriz↔filial ok; logout volta ao login; **CSP 0**; 155 requisições na aba admin, **0** 4xx/5xx (os 403 de ativação foram intencionais, em outras abas). |

---

## 2. Achados de teste

### 1. BAIXO — “0” isolado no detalhe de usuário sem grupos

- **Tela/rota:** `#/cadastros/usuarios` → “Ver detalhes” de um usuário sem grupos.
- **Obtido:** entre o aviso e o título “Grupos” aparece uma linha **“0”** sozinha, em pt-BR e es-419.
- **Impacto:** provável contador sem rótulo; poluição visual, sem bloquear.

### 2. BAIXO — “Reenviar convite” no cartão de pendente sem grupo

- **Tela/rota:** lista de usuários, cartão de um pendente sem grupos.
- **Obtido:** o cartão oferece **“Reenviar convite”**, embora o aviso do detalhe diga que a ativação falhará até vincular grupo com empresa/permissão.
- **Impacto:** o admin pode reenviar um convite que continuará falhando; o caminho correto (vincular grupo) está no aviso, mas o botão não é bloqueado. Não bloqueia o fluxo.

### 3. Observação — tela de ativação só em pt-BR

- Todas as ativações (sucesso, NO_PERMISSION, COMPANY_NOT_ALLOWED) exibiram textos em português. É o débito declarado no briefing; não conta como falha deste cartão.

### 4. Observação — NO_PERMISSION sem ação de navegação

- A tela orienta entrar com a senha/recuperação, mas não oferece botão/atalho para o login ou recuperação; o usuário precisa navegar por conta própria.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Criação → ativação → login:** os três usuários criados (grupo+empresa, misto e NO_PERMISSION) ativaram/logaram conforme o caso.
- **Detalhe → ativação:** os avisos de sem grupo/só global correspondem ao que a ativação faria.
- **NO_PERMISSION → vínculos → login:** após adicionar um grupo com empresa/permissão, a senha definida na ativação autenticou.
- **COMPANY_NOT_ALLOWED:** token preservado, permitindo corrigir o vínculo e reenviar.

**Não provado:**
- Login **antes** de corrigir o vínculo do usuário NO_PERMISSION (esperado 403, não exercitado).
- Consumo do token após NO_PERMISSION na build nova (o fluxo usa a senha, não o token; não foi reenviado).
- Comportamento do “Reenviar convite” para pendente sem grupo (não clicado).

---

## 4. Performance e otimizações

- Criação: **201** em 315 ms (grupo+empresa) e ~200 ms (misto); bloqueio: 0 requisição.
- Ativação válida: **200** em 389 ms e 270 ms.
- Aba administrativa: 155 requisições, **0** 4xx/5xx, **0** violações de CSP.
- Nenhuma otimização necessária.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Remover/rotular o “0” no detalhe sem grupos | Baixo | Ruído visual | Não |
| 2 | Esconder “Reenviar convite” quando o pendente não tem grupo com empresa (ou explicar) | Baixo | Reenvio inútil | Não |
| 3 | Oferecer atalho para login/recuperação na tela NO_PERMISSION | Baixo | Usuário precisa navegar sozinho | Não |
| 4 | Traduzir a tela de ativação para es-419 | Baixo | Débito declarado | Não |
| 5 | Atualizar os guias (rótulo/mensagem/avisos/NO_PERMISSION) | Baixo | Documentação contradiz a tela | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/userguide/erp-acessos-usuario-convidar.md` (l. 42–48) | Diz “Grupos iniciais: sim (ao menos um)”, “Empresa do vínculo: não, por grupo” e cita a mensagem “Sem grupo…”. Em hml o rótulo é **“(ao menos um com empresa)”** e o bloqueio de só-global usa **“Ao menos um grupo precisa ter empresa definida…”**. | Atualizar campo, mensagem e regra de empresa. |
| DOC DESATUALIZADA | `docs/userguide/erp-acessos-usuarios.md` (l. 53–62) | Mesma mensagem antiga e ausência do bloqueio de só-global. | Alinhar ao novo texto. |
| DOC DESATUALIZADA | `docs/userguide/administracao-acessos-rbac.md` (l. 54) | Cita “Sem grupo…” e não menciona a exigência de empresa. | Atualizar. |
| DOC AUSENTE | `docs/userguide/erp-acessos-usuarios.md` (estados do detalhe) | Não documenta os avisos **“sem vínculo de empresa…”** e **“sem grupo…”** com a menção a reenviar convite. | Acrescentar os estados. |
| DOC AUSENTE | `docs/userguide/erp-acessos-ativacao-conta.md` | Não descreve a tela **NO_PERMISSION** (“Sua senha foi definida…”) nem a orientação de vincular grupo/permissão e entrar/recuperar. | Acrescentar o estado. |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 7. Não testado ou não provado

- Login antes de corrigir o vínculo do usuário NO_PERMISSION (não exercitado).
- Consumo do token após NO_PERMISSION na build nova (não reenviado).
- Clique em “Reenviar convite” no cartão sem grupo.
- 429/503 reais; leitor de tela; responsividade estreita.
- es-419 da tela de ativação (débito conhecido, permanece pt-BR).

**Dados de teste:** `convite.empresa.fba.0912@example.com`, `convite.misto.fba.0912@example.com` e `convite.semperm.fba.0912@example.com` (senhas e vínculos apenas em `d:/dados_hml_amparius.txt`); `convite.tenant.0812@example.com` segue pendente com token não consumido. Nenhum grupo novo foi criado.
