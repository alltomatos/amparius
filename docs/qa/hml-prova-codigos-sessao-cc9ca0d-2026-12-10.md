# Parecer QA — prova dos códigos de sessão em hml (web `cc9ca0d`)

- **Ambiente:** https://hml.amparius.com, somente UI e leitura do repositório.
- **Build web:** `cc9ca0d` (PR #246, cartão **YuBDoIro**); entry
  `app-V7AMC2JW.js`; API informada `c92bf2d`.
- **Data:** 10/12/2026. Nada foi alterado no repositório; este parecer é o
  único artefato (não versionado).
- **Escopo:** provar em hml os três códigos que ficaram sem prova no reteste do
  #246: `REFRESH_REUSE_DETECTED`, `TENANT_MISMATCH` e `SESSION_CLOSED`.
- **Método:** navegador real. Onde houve arranjo de cliente (reinserir token
  antigo, atrasar a entrega de uma resposta, abortar uma requisição), está
  declarado no item. Nenhuma resposta de servidor foi fabricada para provar
  `TENANT_MISMATCH`.

## Veredito: **APROVADO COM RESSALVAS**

Dois dos três códigos foram **provados com backend real**: o reuso de refresh
token encerra a sessão e **revoga a família inteira** (o token novo também
deixa de valer), e o `SESSION_CLOSED` **nunca apareceu como texto cru** na UI,
inclusive com Sair durante uma troca em voo e login B em seguida.
`TENANT_MISMATCH` **não é alcançável em hml** sem uma resposta de servidor
divergente da requisição; as tentativas reais feitas e o motivo estão no item 2,
sem simulação apresentada como real.

---

## 1. Build conferido

| Item | Resultado |
|---|---|
| `index.html` | entry `dist/app-V7AMC2JW.js` |
| `/auth-session.js` | 15.377 B, sha256 `19e85e38…9ddedefdc` (igual ao blob de `cc9ca0d` e ao esperado) |
| `/client-api.js` | `41b635d0…1397d194` |
| `/company-switch.js` | `315531ea…9bb7f33df` |

## 2. `REFRESH_REUSE_DETECTED` — **PROVADO REAL**

### 2.1 Pela UI (troca de empresa)

Sessão real do owner em pt-BR, empresa Matriz. Sequência (o único arranjo de
cliente é reinserir um token antigo no `sessionStorage`; as respostas são todas
do backend):

1. login → **T0**;
2. `session.refreshNow()` → **200** → **T1**;
3. troca para a Filial pela UI → **200** → **T2**;
4. T0 (já rotacionado) foi reinserido e a troca para a Matriz foi disparada.

Observado:

- `POST /v1/auth/refresh` → **401 `REFRESH_REUSE_DETECTED`**; em seguida
  `POST /v1/auth/logout` → 204.
- URL `#/`; faixa **"Sessão expirada. Entre novamente."**; e-mail preenchido;
  `sessionStorage` **vazio**.
- Nenhum toast de erro da troca e nenhum código cru
  (`REFRESH_REUSE_DETECTED`, `REFRESH_INVALID`, `SESSION_CLOSED`,
  `UNAUTHENTICATED`) na tela.
- CSP: 0 violações; erros JS/rejeições: 0.

O 401 de reuso (e não um replay idempotente) mostra que a requisição usou uma
`Idempotency-Key` nova para o token antigo — se fosse a mesma chave, o servidor
devolveria a resposta cacheada.

### 2.2 Efeito no servidor (família revogada)

Em uma segunda sessão real: T0 → `refreshNow` → T1 → troca para a Filial → T2
(sempre 200). Sem logout entre os passos, chamei a API real diretamente com os
tokens capturados e chaves de idempotência novas:

| Chamada | Resposta |
|---|---|
| reuso de **T0** | **401 `REFRESH_REUSE_DETECTED`** |
| **T2** (o mais novo, ativo) | **401 `REFRESH_INVALID`** |
| **T1** | **401 `REFRESH_INVALID`** |
| **T0** de novo | **401 `REFRESH_INVALID`** |

Conclusão observada: o reuso **revoga a família inteira** — o token mais novo
(T2) também deixa de valer. Isso confirma o contrato/ADR 0048 §7 e o
`RevokeRefreshFamily` do backend. Depois disso, o "Sair" da sessão ainda morta
funcionou e não mostrou código cru.

## 3. `TENANT_MISMATCH` — **NÃO ALCANÇÁVEL EM HML (sem resposta divergente)**

O guard é de cliente: em `company-switch.js`, depois de `switchCompany(target)`
ele compara `session.currentUser().companyId` com o alvo; se diferir, devolve
`TENANT_MISMATCH`. A mensagem mapeada é **"A empresa ativa não mudou. Tente
novamente."** (`shell.company.mismatch`). Para ocorrer de verdade, o servidor
precisa devolver uma sessão de empresa diferente da pedida.

Tentativas **reais** feitas (sem fabricar resposta):

1. **Preventiva em voo + troca:** `refreshNow()` iniciado e, no mesmo tick, a
   troca para a Filial disparada pela UI. Resultado: dois `refresh` 200 —
   (sem `companyId` → resposta Matriz) e (pedido Filial → resposta Filial);
   empresa final **Filial**; nenhum alerta, nenhum código cru.
2. **Troca em voo + preventiva:** troca para a Matriz e, no mesmo tick,
   `refreshNow()`. Resultado: (pedido Matriz → resposta Matriz) e (sem
   `companyId` → resposta Matriz); empresa final **Matriz**; nenhum alerta.

O servidor só emite a empresa pedida quando ela é permitida; quando não é,
responde `COMPANY_NOT_ALLOWED` (já provado no reteste do #246). Não há caminho
real, pela UI ou pela API, para uma resposta **bem-sucedida** com empresa
divergente. Portanto:

- **Não provado em hml.** Não simulei uma resposta falsa nem apresentei o
  mapeamento como se tivesse ocorrido.
- A cobertura possível hoje é unitária (`tenant-switch.test.jsx`, mutação que
  troca a mensagem por `state.error` falha). O guard permanece como defesa para
  resposta fora de ordem/corrompida.

## 4. `SESSION_CLOSED` — **PROVADO (nunca cru na UI)**

Fluxo real, com apenas o atraso de entrega sintético (a requisição foi feita e
respondida pelo servidor na hora; a resposta foi entregue 25 s depois):

1. owner autenticado; troca para a Filial iniciada — o backend respondeu
   **200** com tokens da Filial;
2. a resposta ficou retida no cliente;
3. **Sair** durante a troca em voo;
4. login do administrador do tenant B pela UI;
5. a resposta antiga foi finalmente entregue.

Observado:

- B permaneceu autenticado em `#/home`, empresa **"Empresa Tenant B Teste"**,
  com token e seletor de empresa populado; abriu o Financeiro normalmente
  depois.
- **Nenhuma** ocorrência de `SESSION_CLOSED` no texto da página ou em
  `role=alert`; nenhum toast; nenhuma faixa de sessão expirada.
- A resposta tardia de A não derrubou B; o caminho de época (`epoch`) descartou
  o resultado antigo.
- CSP: 0 violações; erros JS/rejeições: 0.

Também foi verificado o login B após Sair normal (sem corrida): a tela de B não
contém `SESSION_CLOSED` nem código cru, e o Sair de A não pinta faixa.

## 5. Saúde

- **HTTP:** nenhum 5xx. Só 200 (refresh/troca), 401 (`REFRESH_REUSE_DETECTED`,
  `REFRESH_INVALID`, login errado), 403 (`COMPANY_NOT_ALLOWED`, de prova
  anterior) e 204 (logout).
- **CSP:** 0 violações nas páginas instrumentadas.
- **Console/JS:** 0 erros e 0 rejeições não tratadas nas mesmas páginas.
- **429:** nenhum.

## 6. Correlação e multi-tenant

- A revogação da família encerra a sessão do usuário; o tenant B, em outra
  sessão/família, não foi afetado pela resposta tardia de A nem pelo reuso de
  A.
- O login B só mostrou a empresa do tenant B; o Financeiro de B abriu depois da
  corrida.
- Nenhum dado de negócio foi criado; nada a limpar.

## 7. Performance

- Refresh/troca: 1 requisição por ação, sem repetição; renovação e troca
  simples concluídas em menos de ~2,6 s incluindo a atualização de tela.
- O atraso de 25 s do item 4 e a reinserção do token antigo do item 2.1 são
  arranjos de teste, não comportamento normal.
- Nenhum spinner longo, travamento ou 429 percebido.

## 8. O que falta para o módulo ficar pronto

1. **`TENANT_MISMATCH` sem prova ponta a ponta** — **BAIXO**. O código é uma
   defesa contra resposta fora de ordem/corrompida; em hml o servidor não
   produz essa resposta. Para "pronto", basta documentar que é defesa de
   cliente coberta por teste unitário **ou** criar um teste de contrato/
   injeção controlada que devolva empresa divergente. Não é bloqueante.
2. **Página clássica de troca inalcançável** — **BAIXO**, herdado do reteste
   anterior: `company-switch-ui.js` está publicado, mas nenhum HTML o monta; o
   débito P3 da chave crua continua sem observação em hml.

## 9. Gaps e atualizações de documentação

1. **DOC AUSENTE (pequena):** o desenho (`docs/design/auth-01d-telas-login.md`)
   e os testes citam `TENANT_MISMATCH`, mas não há registro de que ele **não é
   alcançável em hml** sem resposta de servidor divergente. Ação: Documentação/
   Userguide (ou o Analista) registrar que é guarda defensiva de cliente,
   coberta por unitário, e não um fluxo de hml.
2. **DOC OK — reuso:** o contrato/ADR 0048 §7 e o backend prometem revogar a
   família; o observado (T2 inválido após o reuso) confirma. Nada a corrigir.
3. **DOC DESATUALIZADA (herdada):** o runbook ainda lista
   `company-switch-ui.js` como caminho de rollback sem dizer que a home clássica
   foi aposentada — já apontado no parecer do #246.

## 10. Não testado ou não provado

- **`TENANT_MISMATCH` em runtime**: não alcançável sem adulterar a resposta;
  não simulado como real.
- **Reuso com duas requisições estritamente simultâneas**: o reuso provado foi
  sequencial (token antigo reinserido); a corrida concorrente do mesmo token é
  tratada pelo backend como reuso, mas não foi observada nesta rodada.
- **Mensagem visual de `TENANT_MISMATCH`**: não exibida (o código não ocorreu);
  só o mapeamento estático foi conferido.
- **Console**: capturado nas páginas instrumentadas; não há listener
  permanente no navegador.

## 11. NEEDS INPUT / NEEDS EVIDENCE

- **NEEDS EVIDENCE (Líder/Engenharia):** se for obrigatório provar
  `TENANT_MISMATCH` ponta a ponta, indicar um ambiente/teste de contrato que
  possa devolver empresa divergente da pedida; `Default:` aceitar como guarda
  defensiva coberta por unitário e registrar em documento.
- **NEEDS INPUT (Líder):** o P3 da página clássica continua sem verificação em
  hml; `Default:` considerar não aplicável e planejar a limpeza do ativo/runbook.

**Conclusão:** `REFRESH_REUSE_DETECTED` e `SESSION_CLOSED` provados com backend
real; `TENANT_MISMATCH` declarado não alcançável em hml, sem simulação
apresentada como real. Nada foi mesclado, publicado ou alterado no repositório.
