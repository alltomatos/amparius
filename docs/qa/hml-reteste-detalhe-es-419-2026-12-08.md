# Reteste em hml — correção es-419 do detalhe de usuário (web `31889ff`, API `c92bf2d`)

**Data:** 08/12/2026, 16:25–16:30 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `31889ff` — bundles carregados **`app-NKI35Y3E.js`** e **`AccessAdmin-GCG6GGYL.js`**
**API:** `c92bf2d` (conforme briefing)
**Cartão:** https://trello.com/c/my8u1Bx5
**Conta:** owner `ronaldo@amparius.com`
**Método:** navegador real, tudo pela UI; rede e CSP instrumentados na própria página; nenhuma senha ou token reproduzido.

---

## 1. Veredito

**APROVADO.** A correção es-419 do detalhe está completa no escopo pedido: os status da lista e do filtro aparecem traduzidos (Activo, Pendiente de activación, Desactivado), o detalhe mostra o status em espanhol e o botão X tem nome acessível **“Cerrar”**, o foco entra no diálogo e `Esc` devolve ao botão da linha, a troca de idioma funciona em runtime sem reload, pt-BR segue com “Ativo”/“Fechar”, o filtro continua filtrando com os valores crus, não há violação de CSP nem 4xx/5xx, e os diálogos do financeiro abrem e fecham.

### Resultado por cenário

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Status da lista e do filtro traduzidos em es-419 | **APROVADO** | Cartões: **Activo**, **Pendiente de activación**, **Desactivado**. Filtro: mesmas etiquetas, com valores crus `active`, `pending_auth`, `disabled` (e vazio para Todos). “Inactivo”/“Suspendido” não existem como status nesta base — nada a traduzir. |
| 2 | Detalhe em es-419: status em espanhol e X com nome acessível “Cerrar” | **APROVADO** | Detalhes de usuário ativo, pendente e desativado mostraram **Estado: Activo / Pendiente de activación / Desactivado**. O botão X (`data-slot="dialog-close"`) aparece na árvore como **`button "Cerrar"`** (texto sr-only “Cerrar”). |
| 3 | Foco entra no diálogo; Esc fecha e devolve o foco à linha (es-419) | **APROVADO** | Ao abrir, foco no botão **“Cerrar”** dentro do diálogo; `Esc` fechou (0 diálogos) e o foco voltou a **`Ver detalles de Teste Fatia3 AbaA`**. |
| 4 | Troca de idioma em runtime sem reload | **APROVADO** | pt-BR → es-419 e es-419 → pt-BR pela tela de Configurações; `performance.getEntriesByType('navigation').length` permaneceu **1** nas duas trocas, e lista/detalhe passaram a exibir o idioma novo sem recarregar a página. |
| 5 | pt-BR sem regressão | **APROVADO** | Lista com **Ativo / Aguardando ativação / Desativado**; detalhe com **Status: Ativo** e botão **“Fechar”**. |
| 6 | Regressão rápida: editar nome, vínculos, filtro por status, CSP, 5xx | **APROVADO** | Edição de nome **PATCH 200** (236 ms) e “Alteração salva.”; **Gerenciar vínculos** abriu com `GET .../groups` **200**; filtro `pending_auth` mostrou 3 cartões só com “Aguardando ativação” e `disabled`/`Desactivado` mostrou 1 cartão; **0** violações de CSP; **0** respostas 4xx/5xx em 96 requisições registradas. |
| 7 | Dialogs do financeiro (CashDialogs) abrem/fecham | **APROVADO** | Financeiro > Caixa/sessões > **Abrir caixa**: diálogo com “Ponto de caixa” e “Valor de abertura (R$)” abriu e `Esc` fechou (0 diálogos). O detalhe de sessão é expansão inline (“Sessão de caixa” / **Ocultar detalhe**) e abriu/fechou normalmente. |

---

## 2. Achados de teste

**Nenhum defeito no escopo desta correção.** Observações fora do escopo, já cobertas pelo cartão `g6EWmiHx` informado no briefing (restante de Cadastros fixo em pt-BR):

- Na lista em es-419, o rótulo do filtro continua **“Status”** (no detalhe o rótulo é **“Estado”**) e os botões de ação seguem em português (“Editar usuário”, “Redefinir senha”, “Gerenciar vínculos”). Não foram contados como falha desta fatia.
- “Inactivo” e “Suspendido” não existem como status nesta base; não foi possível validar esses rótulos.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Preferência de idioma → lista e detalhe:** a troca em Configurações reflete imediatamente nos status da lista, no filtro e no conteúdo do detalhe, sem reload.
- **Lista → detalhe:** o status exibido no detalhe acompanha o status do cartão (Ativo, Pendiente de activación, Desactivado).
- **Filtro → dados:** o filtro usa os valores crus (`pending_auth`, `disabled`) e restringe corretamente os cartões; combinado com a busca, mostra “Nenhum usuário corresponde aos filtros.” quando não há interseção.
- **Financeiro:** os diálogos de caixa continuam funcionando após a mudança de tradução.

**Não provado:**
- pt-PT (o seletor oferece pt-BR e es-419 apenas).
- Estados “Inactivo”/“Suspendido” por inexistência na base.

---

## 4. Performance e otimizações

- 96 requisições registradas na sessão, **nenhuma 4xx/5xx** e **0** violações de CSP.
- 5 aberturas de detalhe: **141–252 ms**, todas **200**.
- A troca de idioma não recarrega a página (1 navegação) e não gerou lentidão perceptível; a lista reflete o novo idioma na sequência.
- Nenhuma otimização necessária para esta correção.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Traduzir o restante da tela de Usuários (rótulo “Status”, botões de ação) no es-419 | Baixo | Tela ainda mistura idiomas | Não — fora do escopo (`g6EWmiHx`) |
| 2 | Traduzir “Inactivo”/“Suspendido” quando esses status forem criados | Baixo | Cobertura futura | Não |
| 3 | Guia do usuário em es-419 (hoje o guia está em pt-BR) | Baixo | Documentação acompanha com atraso | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC OK | `docs/userguide/erp-acessos-usuarios.md` (l. 62–70) | “Ver detalhes” já está documentado (campos, “Todas as empresas”, “Sem grupos vinculados.”, foco/Esc, cache e erro 404) e confere com o comportamento pt-BR observado. | Nenhuma ação. |
| DOC OK | `docs/contracts/identity-rbac-admin-v1.md` (l. 184–198) | Rota, campos e erros continuam compatíveis; a correção é de apresentação (i18n), sem mudança de contrato. | Nenhuma ação. |
| DOC AUSENTE | Guia do usuário em es-419 | O guia está em pt-BR; não há versão es-419 desta tela. | Avaliar tradução do guia no programa de i18n. |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 7. Não testado ou não provado

- **pt-PT** (não disponível no seletor).
- **Inactivo/Suspendido** (status inexistentes na base).
- **Leitor de tela real** (o nome acessível foi verificado pela árvore de acessibilidade, não por NVDA/VoiceOver).
- **Diálogo “Fechar caixa”** (não havia sessão aberta); foi validado “Abrir caixa” e o detalhe inline da sessão.
- **429/5xx** não foram provocados; nenhum 5xx ocorreu naturalmente.
- **Responsividade estreita/zoom** do detalhe em es-419.

**Dados de teste:** nenhum dado novo foi necessário; foi usada a base existente de hml (incluindo um usuário desativado para conferir “Desactivado”).
