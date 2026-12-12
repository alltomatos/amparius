# Homologação em hml — publicação da ajuda/guia de Aprovações (catálogo 27)

**Ambiente:** https://hml.amparius.com (borda Caddy `b723a56b`, web `app-GPMKVVOD.js`, catálogo `help-75b85ef9c4c4`, API `4b23fcd` em 18093)
**Data do teste:** 12/12/2026, madrugada (America/Sao_Paulo)
**Testador:** Testador de Homologação (browser real, sessão de Ronaldo Davi, empresa "Amparius Funerária Homologação")
**Escopo:** só o que mudou nesta publicação — link profundo, caminho pelo Financeiro, verdade do texto da seção Ajuda, regressão curta da aba Aprovações e console/rede. Não é reteste dos 7 itens já validados da fatia.
**Evidências:** `docs/qa/evidencias/hml-approvals-help-4b23fcd/` (5 prints)

> Nota de endereço: o brief cita `hml.amparius.com.br`, que não resolve (TLS `ERR_SSL_PROTOCOL_ERROR`). O ambiente é `hml.amparius.com`. Todos os testes foram nele.

---

## Veredito

**APROVADO COM RESSALVAS.**

O link profundo abre em carga fria com o conteúdo v2 e as 8 seções, o caminho de clique pelos links do guia existe e funciona, o texto publicado é verdadeiro nos dois pontos que importavam (não promete "?" nem F1 na aba Aprovações; declara o acesso por link profundo) e a aba Aprovações não regrediu com o bundle novo: fila carrega, "Solicitado por" mostra nome, botões do solicitante desabilitados com motivo. Console e rede limpos: 0 erro 4xx/5xx inesperado, 0 violação de CSP, 0 `console.error`, 0 rejeição não tratada.

As ressalvas são de **redação do guia** (três frases que não descrevem exatamente o que a tela faz) e de **duas arestas de URL/UX** no painel de ajuda. Nenhuma bloqueia a publicação; nenhuma quebra fluxo de funerária.

---

## 1) Carga fria do link profundo — PASSA

Passos: abrir `https://hml.amparius.com/#/ajuda/erp-financeiro-aprovacoes` em documento novo (duas vezes, inclusive após reload completo), com sessão existente.

- O painel abre com o título **"Aprovações: fila, detalhe e decisão"**, selo **"Versão 2 · 2026-12-11"** e as 8 seções: Propósito, Quando usar, Campos, Ações, Estados, Erros, Permissões, Telas relacionadas.
- Não há 404, não há tela vazia, não há spinner preso. A Home aparece ao fundo porque a ajuda abre como painel lateral (`dialog.context-help`) sobre o módulo atual — comportamento esperado do componente.
- Conteúdo v2 presente e correto: fila com nomes, motivos de bloqueio, decisão, erros/409, permissões e offline.
- Rede: `GET /dist/help-75b85ef9c4c4/erp-financeiro-aprovacoes.pt-BR.json` → **200**, 16.174 B, 223 ms no primeiro acesso; `indexVersion: 27`.
- Print: `01-link-profundo-carga-fria.png`

## 2) Caminho normal a partir do Financeiro — PASSA (com ressalva de texto, achado A3)

Caminho exato percorrido, por clique real:

```
Menu Financeiro
└─ aba "Contas a pagar"
   └─ botão "?" (aria-label "Abrir ajuda desta tela", data-help="erp.finance.payables")
      → guia "Contas a pagar: lista, detalhe e nova conta" (v3)
      └─ seção "Telas relacionadas" → botão "erp-financeiro"
         → guia "Módulo Financeiro e abas" (v4)
         └─ seção "Telas relacionadas" → botão "erp-financeiro-aprovacoes"
            → guia "Aprovações: fila, detalhe e decisão" (v2)
```

- O guia abre no mesmo painel, sem sair da tela; o conteúdo é o v2.
- **Não existe nenhum link para o guia de Aprovações na página do Financeiro em si** (varredura de `a[href*="ajuda"]` e `[data-help]` em todas as abas: só o "?" de Contas a pagar). O caminho real é o encadeamento de "Telas relacionadas" descrito acima.
- Print: `03-caminho-links-telas-relacionadas.png` (painel de Aprovações aberto com a URL ainda em `#/m/financeiro/contas-a-pagar`)

## 3) Verdade do texto da seção Ajuda — PASSA nos dois pontos pedidos

Texto publicado (lido na tela, print `02-guia-secao-ajuda-texto.png`):

> "**Ajuda** — esta página está no catálogo de ajuda e abre por link profundo (`#/ajuda/erp-financeiro-aprovacoes`) e pelos links da página do Financeiro. A aba Aprovações ainda não tem botão de ajuda nem F1; nas abas do Financeiro, só Contas a pagar tem acionador hoje."

Conferido na tela:

| Afirmação | Verificação | Resultado |
|---|---|---|
| Abre por link profundo | carga fria e reload do hash | verdadeiro |
| A aba Aprovações não tem "?" | 0 elementos `[data-help]` na aba | verdadeiro |
| A aba Aprovações não tem F1 | `F1` pressionado na aba: nenhum diálogo abriu | verdadeiro |
| Só Contas a pagar tem acionador (na aba) | única `[data-help]` do Financeiro é `erp.finance.payables` | verdadeiro para a aba; ver A4 |
| "pelos links da página do Financeiro" | nenhum link na página do Financeiro; só via "Telas relacionadas" | **impreciso** (A3) |

## 4) Regressão curta da aba Aprovações — PASSA

Com `app-GPMKVVOD.js` (nada quebrou; não repeti os 7 itens):

- Fila carrega: 13 linhas, colunas `Tipo | Valor | Empresa | Solicitação | Status | Ações`; todas Pendentes.
- "Solicitação" mostra o nome **"Ronaldo Davi"** e a data/hora de São Paulo (`10/12/2026, 07:27`).
- 26 botões Aprovar/Rejeitar nas linhas, **0 habilitados**, todos com o motivo em texto: *"Você solicitou este pedido e não pode decidi-lo."* — coerente com o usuário ser o solicitante de todos os pedidos.
- "Ver detalhe" abre o detalhe (`#/m/financeiro/aprovacoes?id=…`) com Tipo, Valor, Empresa, Referência, Solicitado por, Solicitado em, Esperado, Contado, Diferença e os botões desabilitados com o mesmo motivo.
- Voltar do navegador e "Voltar para a fila" devolvem à fila.
- Prints: `04-aba-aprovacoes-fila.png`, `05-detalhe-pedido.png`

## 5) Console e requisições — LIMPOS

- Recursos da página do guia (carga fria): **0** respostas ≥400; 31 requisições, 64 KB transferidos, DCL/load **624 ms** (cache de navegador aquecido).
- Instrumentação pós-carga (`console.error`, `console.warn`, `window.onerror`, `unhandledrejection`, `securitypolicyviolation`): **tudo zero** durante toda a navegação, aberturas de guia, troca de abas, detalhe e voltar.
- Aba Aprovações: `GET /v1/finance/approvals?status=pending` → 200 (6.845 B, 142–182 ms), **uma** requisição por clique na aba (medição controlada, sem duplo fetch).
- Detalhe: `GET /v1/finance/approvals` (sem status) → 200 (16.773 B, 254 ms) — ver A5.
- Único 4xx visto: `GET /v1/help/erp-nao-existe-xyz?locale=pt-BR` → 404, provocado de propósito com um id inexistente; a tela responde com o estado vazio correto ("Ainda não há página para esta tela." + "Falar com o suporte"). Não é defeito.

**Limitação de prova:** a ferramenta de browser não expõe o console da carga inicial (o listener só passa a existir depois que a página carregou). O "0 erro de CSP" da carga inicial é inferido de: nenhum recurso bloqueado, todos os 31 recursos 200, CSS/JS aplicados e app montado. Não é leitura direta do console nesse instante.

---

## Achados

**A1 — Baixo — Fechar o painel de ajuda não limpa o hash; reload reabre o guia sobre a Home.**
Rota: `#/ajuda/erp-financeiro-aprovacoes`
Passos: abrir o link profundo → clicar **Fechar** → o painel some, a URL continua `#/ajuda/erp-financeiro-aprovacoes` → recarregar (F5) → o guia reabre em cima da Home.
Esperado: fechar devolve a URL da tela corrente (a página que estava aberta).
Obtido: URL fica presa no hash do guia e o reload reabre a ajuda.
Impacto: baixo, mas gera confusão em treinamento ("fechou e voltou sozinho"). `Back` do navegador funciona corretamente.

**A2 — Baixo — Navegar entre guias pelas "Telas relacionadas" não atualiza a URL.**
Passos: Contas a pagar → "?" → Telas relacionadas → erp-financeiro → Telas relacionadas → erp-financeiro-aprovacoes. A URL permanece `#/m/financeiro/contas-a-pagar`.
Esperado: a barra de endereço acompanhar a página aberta (ou o guia ser explicitamente um painel sem URL própria).
Obtido: URL não representa o que está na tela; copiar o endereço não leva à página vista.
Impacto: baixo; afeta quem tenta compartilhar o link de uma página aberta por clique.

**A3 — Baixo (documentação) — "e pelos links da página do Financeiro" não corresponde à tela.**
A página do Financeiro não tem link algum para o guia de Aprovações; chega-se lá pelo "?" de Contas a pagar e duas seções "Telas relacionadas". Quem seguir a frase ao pé da letra procura um link que não existe (já apontado como P3 no parecer `docs/qa/approvals-userguide-4581194-parecer.md` e mantido na v2).
Sugestão: "(com o guia do módulo Financeiro aberto, em Telas relacionadas)" ou remover a menção.

**A4 — Baixo (documentação) — "nas abas do Financeiro, só Contas a pagar tem acionador hoje".**
Verdadeiro para a aba, mas a aba Caixa tem ajuda dentro dos diálogos (abrir/movimento/fechar). A frase pode ser lida como "o caixa não tem ajuda".
Sugestão: "na própria aba, só Contas a pagar tem o '?'".

**A5 — Baixo (performance/contrato) — abrir o detalhe dispara a lista completa de aprovações.**
`GET /v1/finance/approvals` sem filtro: 16.773 B contra 6.845 B da fila pendente (2,4×), 254 ms. Cresce com o histórico do tenant. A frase do guia "Enquanto o detalhe está aberto, a fila não consulta de novo" é imprecisa: a fila não atualiza por trás, mas **abrir o detalhe consulta** (é assim que ele carrega).
Sugestão: endpoint de detalhe por id (`/v1/finance/approvals/{id}`) e ajustar a frase.

**A6 — Baixo (documentação) — cartão interno exposto ao usuário final.**
A seção Ajuda termina com "…é pendência registrada no cartão 68VRzHUG". Usuário de funerária não tem esse cartão.
Sugestão: "recurso ainda não disponível nesta versão" e manter o cartão no changelog/parecer (também já apontado como P3 no parecer anterior).

**Ponto positivo registrado:** id de ajuda inexistente cai em estado vazio tratado ("Ainda não há página para esta tela." + "Falar com o suporte"), não em tela branca.

---

## O que falta para o módulo ficar pronto

Separando o que **observei** do que **infiro**:

| # | Item | Sev. | Impacto para funerária/cemitério | Bloqueia? |
|---|---|---|---|---|
| 1 | Acionador de ajuda na própria aba Aprovações ("?"/F1) — cartão 68VRzHUG *(observado: não existe; documentado como pendência)* | médio | atendente/gerente não descobre a ajuda sem link pronto; treinamento depende de URL colada | não para operar; sim para "ajuda contextual completa" |
| 2 | Motivo da decisão gravado mas não exibido em nenhuma tela *(a própria página declara isso; observado no texto)* | médio | auditor não vê a justificativa da aprovação; conferência de teto fica só com autor/data | não bloqueia; bloqueia auditoria plena |
| 3 | Detalhe carrega a lista inteira de aprovações em vez do pedido *(observado: 16,7 KB sem status)* | baixo | em tenant com histórico grande, abrir detalhe fica lento | não |
| 4 | Fechar o guia deixa hash preso *(observado, A1)* | baixo | ruído de treinamento | não |
| 5 | URL não acompanha a página de ajuda aberta por clique *(observado, A2)* | baixo | link compartilhado não reproduz a tela | não |
| 6 | Paginação (>20 pedidos) — **não exercitada** nesta rodada *(inferência: existe, não provada aqui)* | — | — | prova pendente |
| 7 | Estados de erro forçados (409 de decisão, 403 de permissão, 429, offline) — **não exercitados** | — | — | prova pendente |
| 8 | Quatro olhos com um segundo usuário real decidindo — **não exercitado** (não criei aprovador nesta rodada) | alto se quebrado | é o coração da segregação de funções | prova pendente para "pronto" |
| 9 | Exibição do histórico de decisões (Aprovados/Rejeitados) na tela com nome de quem decidiu — **não exercitada** nesta rodada | — | — | prova pendente |

**Correlação entre módulos:** nesta rodada só revalidei a leitura da aba com dados de caixa (pedidos de fechamento de caixa aparecem com valor, diferença, empresa e solicitante). **Não** reexecutei a correlação ponta a ponta (baixa acima do teto → pedido → aprovação → repetir baixa → caixa/título/relatório/auditoria); ela continua como estava validada nas fatias anteriores e **não foi provada hoje**.

**Performance percebida:** a aba Aprovações responde em ~150 ms, sem spinner longo, e refaz uma requisição a cada retorno à aba (comportamento documentado em `docs/userguide/erp-financeiro.md`: a aba desmonta ao sair). Sem fila longa nesta conta (13 pendentes), não há sinal de lentidão perceptível.

---

## Gaps e atualizações de documentação

Comparado com `docs/userguide/erp-financeiro-aprovacoes.md` (v2), `docs/userguide/erp-financeiro.md` (v4), `docs/userguide/erp-financeiro-contas-a-pagar.md` (v3) e `docs/operations/hml-caixa-publicacao.md` §7.7:

| # | Tipo | Arquivo / trecho | O que a tela mostra | Ação sugerida |
|---|---|---|---|---|
| D1 | DOC imprecisa | `erp-financeiro-aprovacoes.md` L97-101: "…e pelos links da página do Financeiro" | não há link na página do Financeiro; caminho é "?" de Contas a pagar → Telas relacionadas ×2 | corrigir documento (A3) |
| D2 | DOC imprecisa | mesmo trecho: "nas abas do Financeiro, só Contas a pagar tem acionador hoje" | verdadeiro na aba; a Caixa tem ajuda nos diálogos | precisar a frase (A4) |
| D3 | DOC expõe item interno | mesmo trecho: "pendência registrada no cartão 68VRzHUG" | usuário final não tem cartão | trocar por texto de produto (A6) |
| D4 | DOC imprecisa | `erp-financeiro-aprovacoes.md`, Ações/Abrir detalhe: "Enquanto o detalhe está aberto, a fila não consulta de novo" | abrir o detalhe consulta `GET /v1/finance/approvals` | ajustar texto (A5) |
| D5 | DOC ok | `docs/operations/hml-caixa-publicacao.md` §7.7 | registra API `4b23fcd`/18093, web `GPMKVVOD`, catálogo 27/34, página v2 | nada a fazer |
| D6 | DOC ok | `erp-financeiro.md` (related inclui `erp-financeiro-aprovacoes`; aba desmonta ao sair) | confere com o clique e com o refetch ao voltar | nada a fazer |
| D7 | Observação técnica | entrega da ajuda por **duas vias**: JSON estático `/dist/help-75b85ef9c4c4/*.json` na carga fria e API `/v1/help/{id}?locale=pt-BR` na navegação em sessão (200/304) | as duas v2, conteúdo igual | se não for intencional, avaliar; a doc de operações só cita o estático |

Nada de "gap" (documento promete, hml não entrega) foi encontrado no escopo desta publicação.

---

## Não testado ou não provado

- **Permissões de decisão:** não havia segundo usuário aprovador nesta rodada; não provei botão habilitado, 403, `SELF_APPROVAL_NOT_ALLOWED` no servidor, `COMPANY_NOT_ALLOWED` nem `APPROVAL_ALREADY_DECIDED`.
- **Paginação >20 pedidos**, filtros Aprovados/Rejeitados/Todos, "Ver de todas as empresas", "Limpar filtros", ordenação.
- **Estados de erro:** offline, 429, 409 `APPROVAL_NOT_GRANTED`, `CASH_BATCH_INVALID_STATE`, falha de rede no envio, duplo clique no Confirmar, Esc/Cancelar e devolução de foco.
- **Motivo da decisão** gravado e não exibido: lido no texto, não exercitado (não houve decisão).
- **Correlação ponta a ponta** com caixa/título/relatório/auditoria após aprovação.
- **Console da carga inicial:** não legível pela ferramenta; CSP de carga inferido por ausência de bloqueio (ver item 5).
- **Acessibilidade com leitor de tela** e responsividade estreita.
- **NFS-e real, OIDC e MFA:** fora de escopo por decisão do Líder.

**Limitações do teste:** o painel de ajuda é um `dialog` sobre a tela corrente — não é possível provar "página cheia" nem título de documento próprio; e a ferramenta não lê o console antes da instrumentação. Nenhuma limitação impediu os itens 1–5.
