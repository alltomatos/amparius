# Reteste em hml — detalhe do usuário revalida ao reabrir (web `4bead2e`, API `c92bf2d`)

**Data:** 08/12/2026, 17:18–17:24 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `4bead2e` — bundles carregados **`app-CP6AGGZZ.js`** e **`AccessAdmin-KG4UX4E6.js`**
**API:** `c92bf2d` (inalterada, conforme briefing)
**Cartão:** `pAUy6SPQ` — detalhe do usuário revalida ao reabrir
**Conta:** owner `ronaldo@amparius.com` + segunda aba com a mesma conta para editar em outra sessão
**Método:** navegador real, tudo pela UI, com contagem de requisições instrumentada na página (início, status, duração e abortos); nenhuma senha ou token reproduzido.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** A correção funciona: a primeira abertura faz **1 GET 200**; cada reabertura feita após o fechamento concluir dispara **novo GET** (2º, 3º…), mostra o conteúdo em cache **sem “Carregando detalhes…”** e atualiza quando a resposta chega; nome alterado em outra aba apareceu ao reabrir; A→B não vaza dados; a reabertura rápida não mostra erro; e falha de revalidação com cache cai no estado de erro com “Recarregar a lista”, recuperando em seguida.

Ressalva não bloqueante: **o título do modal continua com o nome antigo** quando o usuário foi renomeado em outra sessão — o corpo (Nome e Versão) atualiza, mas o cabeçalho usa o nome da linha da lista, que só muda após recarregar a lista.

### Resultado por cenário

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Primeira abertura: 1 GET 200 | **APROVADO** | `GET /v1/identity/users/01a25257…` **200**, **150 ms**, 1 requisição; modal com “Carregando detalhes…” apenas na primeira abertura (sem cache). |
| 2 | Fechar e reabrir: novo GET a cada abertura, sem reload e sem “Carregando…” com cache | **APROVADO** | 2ª abertura: **+1 GET** (157 ms, 200); 3ª: **+1 GET** (155 ms, 200). Aos 40 ms da reabertura a tela já mostrava o conteúdo em cache, **sem** “Carregando detalhes…”, e atualizou ao responder. `performance.navigation` permaneceu **1** (sem reload). |
| 3 | Alterar o nome por outra via e reabrir: dado novo aparece | **APROVADO (com ressalva de título)** | Nome alterado em **outra aba** (`PATCH 200`, 238 ms) para “Teste Fatia3 Revalida 1718”; ao reabrir, **novo GET 200** (156 ms), corpo com **Nome novo e Versão 11**. Aos 40 ms ainda aparecia o cache antigo (esperado); após a resposta, o corpo atualizou. O **título** continuou “Detalhes de Teste Fatia3 AbaA” até a lista ser recarregada. |
| 4 | Abrir A, fechar, abrir B: sem vazamento de A | **APROVADO** | A (Teste Fatia3) → B (Teste Pendente F3): **2 GETs** (um por usuário) e o texto de B não continha nome, e-mail nem versão de A. |
| 5 | Reabertura muito rápida antes da resposta: sem erro; contar GETs | **APROVADO** | Com resposta normal, fechar/reabrir dentro da animação resultou em **1 GET** e nenhum erro. Forçando resposta lenta (1,5 s) para garantir requisição em voo: **2 GETs** — o primeiro **abortado** (`AbortError`) e o segundo **200** (162 ms) —, **sem erro visível** e com o conteúdo correto no final. |
| 6 | Falha na revalidação com cache | **APROVADO (comportamento esperado)** | Cache existente + revalidação forçada para UUID inexistente: **404 `USER_NOT_FOUND`** (131 ms) e a tela mostrou “Usuário não encontrado. A lista pode estar desatualizada; recarregue-a.” com **Recarregar a lista**, **Tentar novamente** e **Fechar** (não exibiu o dado antigo). Ao clicar, a lista recarregou e o detalhe voltou **200** (260 ms), com nome e versão corretos. |
| 7 | Regressões (es-419, pt-BR, foco/Esc, 404, editar, vínculos, filtro, CSP, 4xx/5xx) | **APROVADO** | es-419: **Activo** e **Cerrar**; pt-BR: **Ativo** e **Fechar**; foco entra no “Fechar” e `Esc` devolve ao botão da linha; editar **200**; vínculos abriu com `GET .../groups` **200** (138 ms); filtro `pending_auth` mostrou 3 cartões só com “Aguardando ativação”; **0** violações de CSP; **89** requisições registradas, **1** 404 intencional (teste 6) e **nenhum 5xx**. |

---

## 2. Achados de teste

### 1. BAIXO — título do modal não acompanha o nome revalidado

- **Tela/rota:** `#/cadastros/usuarios` → “Ver detalhes de …”.
- **Passos:** abrir o detalhe de um usuário; em outra aba/sessão, renomeá-lo; voltar e reabrir o detalhe.
- **Esperado:** corpo e título refletindo o dado revalidado.
- **Obtido:** corpo atualiza (Nome “Teste Fatia3 Revalida 1718”, Versão 11), mas o **título** permanece “Detalhes de Teste Fatia3 AbaA” porque usa o nome da linha da lista, que ainda está velho. Depois de **Recarregar a lista**, o título passou a “Detalhes de Teste Fatia3 Revalida 1718”.
- **Impacto:** inconsistência visual momentânea; não impede ver o dado novo e não bloqueia a correção.

### 2. Observação — falha de revalidação com cache mostra erro, não o dado antigo

- Com cache e revalidação 404, a tela troca o conteúdo pelo estado de erro com “Recarregar a lista” (conforme a ressalva já registrada pelo Analista). O caminho de recuperação funciona. Não é defeito desta fatia; é o comportamento documentado.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Edição em outra sessão → detalhe:** o corpo do detalhe revalida ao reabrir e mostra nome/versão novos, sem reload.
- **Lista → detalhe:** o título do modal é alimentado pela linha da lista; por isso, enquanto a lista não recarrega, o título fica velho (achado 1).
- **Detalhe → autenticação/permissões:** sem mudança; foco/Esc e o botão de fechar seguem corretos em pt e es.
- **Detalhe → financeiro:** nenhuma dependência nova; diálogos do financeiro não foram tocados por esta correção (regressão de caixa não fazia parte do escopo desta rodada).

**Não provado:**
- Perda real de conexão no meio da revalidação (foi simulado atraso/abort, não offline).
- Edição simultânea conflitante (duas sessões salvando o mesmo usuário).

---

## 4. Performance e otimizações

- 14 chamadas de detalhe na sessão: **12×200** (150–260 ms), **1 abortada** e **1×404** intencional.
- Reaberturas revalidam em ~**155–157 ms** e não recarregam a página (`navigation = 1`).
- O conteúdo em cache aparece imediatamente; não há spinner na reabertura.
- 89 requisições no total, sem 5xx e sem violação de CSP.
- Nenhuma otimização necessária; se o título for corrigido, usar o nome retornado pelo detalhe (ou atualizar a linha da lista após a revalidação).

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Título do modal usar o nome revalidado (ou atualizar a linha após o refetch) | Baixo | Cabeçalho velho após renomear em outra sessão | Não |
| 2 | Atualizar o guia que ainda diz que reabrir reaproveita cache e pode mostrar dado antigo | Baixo | Documentação contradiz o comportamento novo | Não |
| 3 | Exercitar perda de conexão real e conflito simultâneo | Baixo | Cobertura de falha incompleta | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/userguide/erp-acessos-usuarios.md` (l. 66–68) | Diz “reabrir sem alteração local reaproveita o cache e pode mostrar dado antigo se outra sessão alterou o usuário”. No build `4bead2e` a reabertura **revalida** (novo GET), mostra o cache por instantes e atualiza. | Atualizar o texto: reabrir revalida; o cache aparece por instantes até a resposta. |
| DOC OK | `docs/contracts/identity-rbac-admin-v1.md` (l. 184–198) | Contrato da rota não mudou; a alteração é de comportamento de montagem no cliente. | Nenhuma ação. |
| DOC OK | `docs/qa/web-detail-refresh-4bead2e-parecer.md` | Parecer do Analista já registra as ressalvas de reabertura rápida e de erro com cache; o observado em hml confere. | Nenhuma ação. |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 7. Não testado ou não provado

- **Perda de conexão real** durante a revalidação (o atraso/abort foi induzido por instrumentação, não por queda de rede).
- **Conflito simultâneo** de duas sessões salvando o mesmo usuário.
- **429/503** reais na revalidação.
- **Leitor de tela real** e responsividade estreita do modal.
- **CashDialogs**: não fazia parte deste escopo; a regressão de caixa foi coberta na rodada anterior.
