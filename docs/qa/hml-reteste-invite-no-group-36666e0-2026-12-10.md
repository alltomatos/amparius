# Reteste em hml — "Reenviar convite" bloqueado para pendente sem grupo (web 36666e0, PR #255)

Data: 10/12/2026 · Ambiente: https://hml.amparius.com · API c92bf2d · Testador de Homologação
Versão servida confirmada na sessão: entry `./dist/app-IRMQ5AMO.js`, chunk `AccessAdmin-MRI5ZM6N.js`, CSS `app-b276f4471d1d.css` (exatamente o pacote do brief).
Login: usuário comum de homologação na empresa **Amparius Funerária Homologação**; troca de empresa exercitada para a Filial.
Todos os dados criados são de teste e ficaram em hml (registrados em `D:\dados_hml_amparius.txt`).

## Veredito: APROVADO COM RESSALVAS

O bloqueio do "Reenviar convite" para usuário **pendente sem grupo** funciona no navegador, em pt-BR e es-419, e reativa sozinho quando o grupo é atribuído (com e sem recarregar). Não houve regressão em usuário ativo, na troca de idioma, na paginação nem nas ações vizinhas. Nenhum 5xx, nenhum erro de console, nenhuma violação de CSP observada.

As ressalvas são de escopo/UX, não de regressão do que foi entregue: (1) grupo **arquivado** conta como grupo e o botão fica ativo, sem rótulo de arquivado no detalhe; (2) pendente cujo único vínculo é "Todo o tenant" (ou grupo sem permissão efetiva) continua com o botão ativo e o reenvio é inútil — o bloqueio só cobre `groups` vazio; (3) uma consulta de detalhe por linha visível, refeita a cada mudança de busca, com muitas requisições abortadas.

---

## Achados de teste

### 1. [BAIXO] Grupo arquivado é tratado como grupo: botão ativo e detalhe sem rótulo de arquivado

- **Rota/tela:** `#/cadastros/usuarios` (cartão + "Ver detalhes"), e `#/cadastros/grupos` para arquivar.
- **Passos:** criar grupo `TESTE Arquivado 1012` (código `teste_arq_1012`, Empresa ativa, sem permissões) → criar pendente `teste.arq.1012@example.com` com esse grupo → arquivar o grupo (POST `/v1/identity/groups/{id}/archive` **200**) → voltar a Usuários e buscar o pendente.
- **Esperado:** usuário sem grupo **utilizável** deveria herdar o bloqueio (ou, no mínimo, o detalhe indicar "arquivado").
- **Obtido:** botão "Reenviar convite" **ativo** (`aria-disabled` ausente) e o detalhe lista `TESTE Arquivado 1012 · Amparius Funerária Homologação` **sem nenhuma marca de arquivado**; GET `/v1/identity/users/01a25ffa-…/groups` **200**.
- **Impacto:** o operador reenvia um convite que provavelmente não ativa (grupo arquivado "deixa de aceitar novos vínculos ou permissões", userguide de RBAC) e não tem como perceber isso na tela. Não provei que a ativação falha, porque o grupo de teste também não tinha permissões (ver "Não testado").

### 2. [MÉDIO] Pendente com grupo "Todo o tenant" (ou sem permissão efetiva) continua com reenvio ativo

- **Rota/tela:** `#/cadastros/usuarios`.
- **Passos:** buscar `convite.tenant.0812@example.com` (vínculo só em `DEMO Aprovador Fila 0712` com escopo "Todo o tenant") e ler o cartão.
- **Esperado:** coerência com o motivo do bloqueio novo — esse convite também não ativa (`403 COMPANY_NOT_ALLOWED`, token **não** consumido; já registrado em `docs/qa/hml-reteste-invite-company-fba9171-2026-12-09.md`).
- **Obtido:** cartão com "Reenviar convite" **ativo, sem aviso**; o detalhe é o único lugar que explica o beco.
- **Impacto:** o reenvio é inútil e repetível; o operador acredita que resolveu. É o mesmo beco já conhecido, agora com uma inconsistência a menos explicada: "sem grupo" bloqueia, "grupo que não serve" não.
- **Decisão de produto pendente** (ver NEEDS INPUT).

### 3. [BAIXO] Falha da consulta de detalhe: alerta genérico e estado herdado do cache

- **Passos:** com a lista já carregada (`detalhe.semgrupo.0812@example.com` bloqueado), injetei falha nas chamadas `…/groups` no próprio navegador e refiltrei a lista.
- **Esperado:** mensagem que diga qual vínculo/usuário não pôde ser verificado (a tela já tem o estado "vínculos parciais" documentado).
- **Obtido:** alerta **"Não foi possível concluir a operação."** (sem contexto) e o botão manteve o estado anterior vindo do cache. O comportamento *fail-open* do código não foi exercitado de fato, porque o cache serviu a resposta antiga (ver "Não testado").
- **Impacto:** baixo; o backend segue como barreira.

### 4. [BAIXO — desempenho] Uma consulta de detalhe por linha visível, refeita a cada mudança de busca

- **Medições no navegador (listas reais de hml):**
  - Carga fria da lista: **20 requisições `/v1/**`, 31 KB de API, 92 KB de recursos, DOMContentLoaded em 959 ms**.
  - `GET /v1/identity/users` (17 KB) em **225 ms**; **13** `GET /v1/identity/users/{id}/groups` para uma página de **12** usuários, cada um entre **308 e 406 ms**.
  - Página 2: **11** `…/groups` para 12 cartões; paginação "Página 1 de 4", 12 por página.
  - Digitar `teste` na busca gerou **21 requisições** (18 `…/groups` + 3 `GET /v1/identity/users/{id}`), com **7 abortadas** (`signal is aborted without reason`); dois filtros seguidos somaram **20 abortos**.
- **Observação:** a consulta de detalhe é feita para **toda** linha (inclusive ativo/desativado), não só para pendentes; o botão só aparece depois que o detalhe responde.
- **Sugestões (não implementadas):** devolver `groups` no payload da lista; consultar detalhe só para `pending_auth`; debounce de ~250–300 ms na busca; considerar cache por usuário com invalidação explícita.

### 5. [INFO] Semântica entre empresas: detalhe lista vínculos de todo o tenant

- Na empresa **Filial**, o pendente `teste.comgrupo.1012@example.com` (vínculo só na matriz) continua listado, e o detalhe mostra `DEMO Aprovador Fila 0712 · Amparius Funerária Homologação`. O botão fica ativo — o que é defensável, já que o convite vale para a empresa do vínculo. Registro porque a decisão do bloqueio considera o tenant inteiro, não a empresa em uso.

### 6. [OK] O que passou, com evidência

| Cenário | Resultado | Evidência |
|---|---|---|
| Pendente sem grupo: botão focável | **OK** | `tabIndex 0`; Tab a partir da busca para em "Reenviar convite"; foco programático aceito |
| Pendente sem grupo: `aria-disabled` + motivo visível/associado | **OK** | `aria-disabled="true"`, `aria-describedby="resend-blocked-01a25ff2-0872-…"` → `<span>` **visível** (12 px, muted) "Usuário sem grupo. Atribua um grupo antes de reenviar o convite." |
| Clique, Enter e Espaço não abrem diálogo nem geram POST | **OK** | 0 diálogos e 0 escritas nas três ações (contador de rede antes/depois: 2→2) |
| Atribuir grupo (sem recarregar) | **OK** | `PUT …/groups/01a250d0-…` 200 + "Alteração salva."; ao fechar, `aria-disabled` e `aria-describedby` somem |
| Atribuir grupo (recarregando) | **OK** | após reload, botão ativo; confirmar → **1** `POST /v1/identity/users/{id}/resend-invite` **200** |
| Confirmar reenvio mostra o código | **OK** | diálogo "Copie o código antes de fechar…", campo `Código de ativação` com 64 hex; duplo clique no Confirmar gerou **1** POST; Esc fecha e devolve o foco ao botão |
| Remover grupo: bloqueio volta | **OK** | `DELETE …/groups/…` 200 → "Nenhum vínculo cadastrado."; ao fechar, `aria-disabled="true"` e motivo de novo |
| Pendente com grupo desde a criação | **OK** | `teste.comgrupo.1012@example.com`: sem `aria-disabled`/`describedby`; 1 POST 200; código 64 hex |
| Usuário ativo/não pendente | **OK** | `Aprovador Homolog 0612` (Ativo): sem "Reenviar convite"; ações "Editar/Redefinir/Desativar/Revogar/Gerenciar vínculos" como antes |
| es-419 (usted) | **OK** | "Reenviar invitación" + `aria-disabled="true"` + "Usuario sin grupo. Asigne un grupo antes de reenviar la invitación."; clique/Enter/Espaço → 0 diálogo, 0 escrita |
| Volta a pt-BR | **OK** | motivo em português de novo, bloqueio preservado |
| Estados de tela | **OK** | vazio: "Nenhum usuário corresponde aos filtros."; aviso "O filtro por departamento verifica apenas os usuários desta página, até 12 por vez."; "Página 1 de 4 / Anterior / Próxima"; cartão sem vínculo mostra "Sem departamentos" |
| Rede/console | **OK** | sem 5xx; sem erro de console; **0** violações de CSP (listener instalado após o load — ver "Não testado") |

---

## O que falta para o módulo ficar pronto

| # | Item | Severidade | Impacto para a funerária/cemitério/floricultura | Bloqueante? |
|---|---|---|---|---|
| 1 | Bloqueio só considera "lista de grupos vazia"; não distingue grupo **arquivado**, "Todo o tenant" ou grupo **sem permissão efetiva** — os três geram convite que não ativa | Médio | Atendente reenvia convite, a pessoa não consegue entrar e ninguém entende por quê | Não (backend barra), mas é a maior fonte de suporte |
| 2 | Detalhe e cartão não marcam grupo arquivado | Baixo | Leitura errada do vínculo; decisões de acesso tomadas no escuro | Não |
| 3 | Mensagem genérica "Não foi possível concluir a operação." quando a consulta de vínculos falha, sem indicar a linha | Baixo | Operador não sabe o que falhou nem o que fazer | Não |
| 4 | Detalhe por linha para todos os usuários e refetch sem debounce (13 GETs/página, 21 requisições ao digitar 5 caracteres) | Baixo | Lentidão perceptível em diretórios maiores; custo de servidor | Não |
| 5 | Filtro por departamento vale só para os 12 da página (a tela avisa), sem busca global por departamento | Baixo | Em diretórios grandes o filtro "mente" por omissão; risco de o admin concluir que não há usuários no grupo | Não |
| 6 | Falta tela/ação para "corrigir o vínculo e reenviar" em um passo (hoje: Gerenciar vínculos → fechar → reenviar) | Baixo | Mais cliques no atendimento | Não |
| 7 | Sem indicação, no cartão, de que o usuário **não tem grupo** fora do texto do botão bloqueado (o status continua só "Aguardando ativação") | Baixo | Diagnóstico mais lento na lista | Não |

Observado na tela vs. inferido: itens 1, 2, 4 e 5 são **observados** (com número/atributo). Itens 6 e 7 são **inferência** a partir do fluxo que executei; não medi tempo de operador.

## Correlação entre módulos

- **RBAC/permissões:** o bloqueio usa a mesma fonte do detalhe (`GET /users/{id}/groups`) e reflete corretamente o vínculo criado/removido em "Gerenciar vínculos" — a lista atualizou sem recarregar nas duas direções (adicionar → libera; remover → bloqueia).
- **Ativação (`#/ativar-conta`):** não executei a ativação com um código reenviado. O elo lógico existe (convite → token → ativação) e o bloqueio evita o caso mais óbvio de token inútil, mas **não** cobre `COMPANY_NOT_ALLOWED`/`NO_PERMISSION`.
- **Auditoria:** não há tela de auditoria de reenvio de convite visível nesta fatia; não verifiquei se o `POST resend-invite` gera registro auditável (não provado).
- **Financeiro/fiscal/funerário:** sem relação direta nesta fatia.

## Gaps e atualizações de documentação

| Tipo | Arquivo e trecho | O que a tela mostra | Ação sugerida |
|---|---|---|---|
| DOC DESATUALIZADA | `docs/userguide/administracao-acessos-rbac.md:57` — "**Reenviar convite:** disponível enquanto o usuário aguarda ativação." | Pendente **sem grupo** tem o botão bloqueado, com motivo textual | Acrescentar a condição ("exceto sem grupo") e o texto do motivo |
| DOC DESATUALIZADA | `docs/userguide/erp-acessos-usuario-convidar.md:65-66` — "**Reenviar convite** — no cartão de um usuário Aguardando ativação, emite um novo código…" | Idem; além disso o motivo aparece sob o botão, em 12 px | Documentar o estado bloqueado e a reativação ao vincular grupo (com e sem recarregar) |
| DOC DESATUALIZADA | `docs/userguide/erp-acessos-usuarios.md:111-112` — "`aguardando ativação`: o cartão não oferece **Redefinir senha**; use **Reenviar convite**…" | Sem grupo, "Reenviar convite" está lá mas inerte | Citar o bloqueio e a mensagem "Usuário sem grupo. Atribua um grupo antes de reenviar o convite." |
| DOC AUSENTE | Nenhum arquivo de `docs/userguide` traz a string do motivo (pt-BR/es-419) | "Usuário sem grupo…" / "Usuario sin grupo…" | Incluir as duas strings |
| DOC AUSENTE | `docs/userguide/erp-acessos-usuarios.md` (estados do cartão) | Grupo **arquivado** aparece no detalhe sem rótulo | Decidir e documentar como o arquivado é exibido |
| DECIDIR | `docs/contracts/identity-rbac-admin-v1.md:271` — "`resend-invite` só vale para usuário ainda pendente" | API inalterada; a pré-condição de grupo é só de UI | Registrar no contrato (ou em nota de UI) que a tela bloqueia sem grupo; API segue aceitando |

## Não testado ou não provado

- **Leitor de tela real** (NVDA/VoiceOver): só verifiquei `aria-disabled`, `aria-describedby` e a existência/visibilidade do texto.
- **Pop-in** do botão durante o carregamento do detalhe: sem ferramenta de throttling/CDP nesta sessão; medi as requisições, não o quadro visual.
- **Fail-open real** (detalhe falhando sem cache): a injeção de falha no navegador não derrubou o cache do React Query; para exercitar de verdade seria preciso recarregar com a injeção já ativa, o que não consegui fazer pela ferramenta.
- **Ativação do código reenviado**: não executei `#/ativar-conta` com o novo código (não era o alvo da fatia).
- **Bloqueio reavaliado quando o grupo é atribuído em outra aba** (P3-4 do Analista).
- **CSP do carregamento inicial**: listener instalado após o load; nas janelas instrumentadas foram **0** violações.
- **Responsividade em largura estreita**: a ferramenta de navegador desta sessão não altera o viewport; não testado.
- **Grupo arquivado impedindo ativação de fato**: meu grupo de teste estava arquivado **e** sem permissões; não isolei a causa.
- CI do GitHub: não consultada (não é gate).

## NEEDS INPUT

1. **Decisão de produto:** o bloqueio deve cobrir também (a) grupo arquivado, (b) vínculo só "Todo o tenant", (c) grupo sem permissão efetiva? Hoje cobre só lista vazia. **Default sugerido:** manter o bloqueio apenas para lista vazia nesta fatia e abrir item separado para os três casos, com mensagem específica por caso (o detalhe já sabe distinguir).
2. **Decisão de documentação:** quem atualiza os quatro pontos de `docs/userguide` acima — bot de Documentação e Userguide, acionado pelo Líder.
