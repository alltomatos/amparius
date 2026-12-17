# Parecer hml — #273 Centro de custo: Nova conta, reclassificação no detalhe e histórico (fdc0d9c)

Data: 16/12/2026 (execução até ~22:10 America/Sao_Paulo) · Ambiente: https://hml.amparius.com · Testador de Homologação
Contas usadas: owner de teste (`finance:write`, escopo global, duas empresas da tenant Amparius Homologação); `qa.escopo261.b@example.com` (escopo financeiro restrito à Filial, read-only); `teste.filial0712@example.com` (legado, read-only, só Filial no contexto). Sem senhas neste documento. Sem commit.
Publicado conferido no navegador: web entry `app-JM3I773B.js`, CSS `app-7592d58e95d5.css`; CSP servida (`default-src 'none'; script-src 'self'; img-src 'self'; style-src 'self' 'sha256-…'; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'`).
Nota de sanitização (16/12/2026, posterior ao teste, sem mudança de veredito): os prints p01–p16 foram sanitizados para remover PII real — o e-mail do cabeçalho foi substituído pelo rótulo neutro `[e-mail mascarado]` em p01, p02, p03, p04, p05, p06, p07 e p16, e o nome real do ator no histórico foi substituído por `[ator mascarado]` em p06, p07, p08, p09, p10 e p14 (p07, p08 e p14 tinham duas linhas de ator). O restante da evidência (valores, datas/horas, centros, motivos, mensagens e estados) permaneceu inalterado. As referências ao nome real do ator no texto deste parecer também foram substituídas por `[ator mascarado]`. Os e-mails `@example.com` visíveis em p12–p15 são contas de teste fictícias e foram mantidos como evidência.

Dados de teste criados em hml (não apagar):

- Empresa A (Amparius Funerária Homologação, `01a22c81-126f-79fd-b311-35eedbce124c`):
  - Centros: "Atendimento 273" (`01a2815b-9bfe-749f-bfbe-47a4e7711d42`, active); "Centro Inativo 273" (`01a2815b-9c03-7ed5-b75b-e28c7b872723`, inactive).
  - Título AP `01a28160-c7ee-768a-8809-098a33bccbf2` — "QA 273 AP com centro", R$ 185,50, venc. 30/12/2026, 1 parcela. Estado final: v3, centro "Atendimento 273". Histórico: Atendimento 273 → Centro Inativo 273 (inativo) · Centro de custo desativado; Centro Inativo 273 (inativo) → Atendimento 273 · Mudança de classificação.
  - Título AP sem centro `01a28161-8c5b-7c59-9dd5-d56d1785e4f8` — "QA 273 AP sem centro", R$ 92,40, venc. 31/12/2026, sem histórico.
  - Título AR com centro `01a28162-2c59-7ab0-a67f-e1a4a2f14605` — "QA 273 AR com centro", R$ 640,00, venc. 28/12/2026.
  - Título AR sem centro `01a28162-8643-74aa-919d-2d459302ddc2` — "QA 273 AR sem centro", R$ 310,00, venc. 29/12/2026. Estado final: v3, "Sem centro". Histórico: Sem centro → Atendimento 273 · Mudança de classificação; Atendimento 273 → Sem centro · Outro.
- Empresa B (Amparius Filial Homologação, `01a251b9-ea82-73f7-b753-07952b798226`):
  - Centro "Compras 273" (`01a2815b-9c03-787b-9975-674f33271e04`, active).
  - Título AP `01a28165-d1d1-719a-88ab-aa67ccc98d2d` — "QA 273 AP Filial com centro", R$ 125,00, venc. 27/12/2026. Estado final v3, "Compras 273". Histórico: Compras 273 → Sem centro · Outro; Sem centro → Compras 273 · Correção de cadastro.

## 1. Veredito: APROVADO COM RESSALVAS

Checklist 1 a 8 coberto. O fluxo principal (Nova conta AP/AR, detalhe, reclassificação sem reload, remoção, histórico, 409 de empresa, 404, título cancelado, centro inativo, ajuda, permissões, escopo restrito, teclado/foco, CSP) foi provado em hml. Ressalvas médias/baixas, nenhuma bloqueante para a fatia. O achado 1 (tela não mostra a empresa do título) e o achado 2 (ajuda v3 diverge da tela no `VERSION_CONFLICT`, agora reproduzido) são os principais.

## 2. Achados de teste

| # | Sev. | Achado | Evidência |
|---|------|--------|-----------|
| 1 | Médio | **A tela não mostra a empresa do título** (nem no detalhe nem na lista de Contas a pagar/receber há nome/CNPJ da empresa). No `409 FINANCE_COMPANY_MISMATCH` a orientação é "Troque para a empresa do título no seletor...", mas o usuário não tem como saber qual é a empresa do título nessa tela. O desenho §1.2 afirma que "a tela de detalhe já mostra a empresa do título ao lado do valor" — não mostra (`TitleDetail.jsx:210-235`). | p02, p04, p08, p09, p12; código |
| 2 | Baixo (doc x tela) | **`VERSION_CONFLICT` diverge da ajuda v3.** Ajuda v3: "o diálogo é atualizado com os dados atuais". Na tela: PATCH 409; o diálogo mantém os dados antigos (prévia "De Centro Inativo 273 (inativo) → Para Sem centro") enquanto o detalhe atrás já mostra "Atendimento 273"; "Salvar" fica desabilitado; mensagem "O registro foi alterado. Feche e abra novamente para usar a versão atual." Só depois de fechar e reabrir aparece "De Atendimento 273 → Para Atendimento 273". | p10; `TitleCostCenter.jsx:27-51,110-112`; `CategoryDialog.jsx:27-31,61` |
| 3 | Baixo (doc x tela) | O desenho §1.2 diz que no `409 FINANCE_COMPANY_MISMATCH` o diálogo "fecha o diálogo sem alterar nada". Na tela o diálogo **permanece aberto** com a mensagem orientadora (coerente com o guia v3, que não promete fechamento). Nada foi gravado. | observação em tela; `docs/design/financeiro-273-centro-de-custo.md:214-222` |
| 4 | Baixo (regra a decidir) | **API aceita centro inativo como destino** de reclassificação (PATCH 200, "Centro Inativo 273", `categoria_desativada`), embora a UI só ofereça centros ativos e o guia diga que o centro inativo "não pode ser escolhido como destino". Pode ser intencional para correção administrativa; se não for, falta validação no servidor (o contrato não veda). | título `01a28160-…`; p09 |
| 5 | Baixo (formato/doc) | Histórico mostra data/hora de São Paulo como `16/12/2026, 21:24` (com vírgula); o exemplo do guia v3 é `16/12/2026 10:30` (sem vírgula). O horário está correto (`occurred_at` 2026-12-17T00:24:44Z → 16/12 21:24 em America/Sao_Paulo). | p06; guia v3 §Campos |
| 6 | Médio (pendência de escopo já conhecida, a decidir) | Usuário legado `teste.filial0712` (contexto só Filial, read-only; tratado como escopo financeiro global em pareceres anteriores, ver `docs/qa/hml-f1-contas-a-receber-110ef8d-2026-12-14.md` NEEDS INPUT 1) enxerga títulos/listas/pagamentos/parcelas da Matriz (API 200: 48 itens de A + 2 de B em 50 em `/v1/finance/titles?direction=payable`, 44 A + 1 B em `/v1/finance/titles?direction=receivable`, `installments`/`payments?company_id=A` 200), **mas** os endpoints novos da #273 negam a Matriz (`GET /cost-centers?company_id=A` → 403 `FINANCE_SCOPE_DENIED`; `GET /titles/{A}/cost-center-history` → 404) e o PATCH da Filial → 403 `PERMISSION_DENIED`. Resultado na tela: título da Matriz abre com "Centro de custo: Centro indisponível" e "Histórico indisponível para este título." (p12/p13). Não classifiquei como vazamento porque o escopo financeiro desse usuário legado é indeterminado (NEEDS INPUT já registrado). O usuário realmente restrito (`qa.escopo261.b`) se comportou corretamente (item 8). | p12, p13; respostas de API |
| 7 | Baixo (observação) | Em Nova conta (AP e AR), a lista de Categoria oferece as 31 categorias, inclusive de direção oposta (já observado em #272); não é regressão desta fatia. | p01/observação |

## 3. Checklist — o que foi provado em tela

**(1) Nova conta AP e AR com o campo Centro de custo — PROVADO (p01–p04).**
- AP: Nova conta abriu com "Centro de custo" listando "Sem centro de custo" + "Atendimento 273". `GET /v1/finance/cost-centers?company_id=01a22c81-...&status=active&limit=100&offset=0` → 200, 260 ms, somente "Atendimento 273" (o inativo não aparece). Título criado COM centro: POST `/v1/finance/titles` 201, 304 ms, corpo com `"cost_center_id":"01a2815b-9bfe-749f-bfbe-47a4e7711d42"`, `amount_cents:18550`, 1 parcela de 18550; resposta `cost_center_name:"Atendimento 273"`, `cost_center_status:"active"`. Detalhe: "Centro de custo: Atendimento 273", total R$ 185,50, saldo R$ 185,50, parcela 1 R$ 185,50 (p02).
- AP SEM centro: POST sem `cost_center_id`, 201, 277 ms; resposta `cost_center_id:null`; detalhe "Centro de custo: Sem centro" (p03).
- AR: Nova conta a receber lista os mesmos centros. AR COM centro: POST 201, 171 ms, `cost_center_id` presente, R$ 640,00, parcela 1 de 640,00 (p04). AR SEM centro: POST 201, 235 ms, sem `cost_center_id`, R$ 310,00.
- Com empresa ativa B, Nova conta listou somente "Compras 273" (B) enviando `company_id` de B; título AP da Filial criado com `company_id` B e `cost_center_name:"Compras 273"` (POST 201, 180 ms).

**(2) Detalhe, reclassificação, histórico e remoção — PROVADO (p05–p07, p16).**
- Diálogo "Alterar centro de custo": motivo obrigatório (4 opções: Correção de cadastro, Mudança de classificação, Centro de custo desativado, Outro); "Salvar" desabilitado sem destino/motivo e habilitado só com os dois; prévia ao vivo "De Sem centro → Para Atendimento 273" (p05).
- Salvar sem reload: PATCH `/v1/finance/titles/01a28162-8643-.../cost-center` 200, 271 ms, corpo `{"cost_center_id":"...","expected_version":1,"reason_code":"mudanca_classificacao"}`, versão 2; detalhe mudou para "Atendimento 273" sem recarregar (`window.__netInstalled` persistiu e `navigation`=1). Valor, saldo e parcela (R$ 310,00) preservados.
- Histórico: `GET .../cost-center-history?offset=0&limit=50` 200, 253 ms; tela "16/12/2026, 21:24 · [ator mascarado] / Sem centro → Atendimento 273 · Mudança de classificação" (p06). Sem UUID cru. Histórico vazio (título AP sem centro): "Nenhuma alteração de centro de custo registrada." (p16).
- Remoção: destino "Sem centro de custo" + motivo Outro → PATCH 200, 259 ms, `{"cost_center_id":null,"expected_version":2,"reason_code":"outro"}`, versão 3; tela "Centro de custo: Sem centro"; histórico passou a mostrar primeiro "Atendimento 273 → Sem centro · Outro" e depois a entrada anterior (p07). Valor/saldo/parcela preservados.
- Teclado/foco: o diálogo abre com foco no select "Centro de custo"; Tab vai para "Motivo", depois "Cancelar" e volta ao primeiro campo (foco preso no diálogo); Esc fecha e devolve o foco ao botão "Alterar centro de custo" (3 aberturas/fechamentos testados).
- **Não exercitado com baixa real:** "Histórico de baixas" permaneceu vazio nos títulos de teste; apenas valor total, saldo e parcelas foram conferidos antes/depois.

**(3) 409 FINANCE_COMPANY_MISMATCH — PROVADO.**
- Com empresa ativa B (Filial) aberto o título da empresa A (`01a28162-8643-...`), o diálogo abriu com os centros da empresa do título e o PATCH respondeu **409** em 133 ms: `code:"FINANCE_COMPANY_MISMATCH", details:{company_id:"01a22c81-126f-79fd-b311-35eedbce124c"}`. A tela exibiu "Troque para a empresa do título no seletor de empresa e tente novamente." (`role=alert`), título continuou "Sem centro". O diálogo permaneceu aberto (achado 3).
- Trocando a empresa ativa para B (Filial), o seletor persistiu B após reload e Nova conta ofereceu "Compras 273". Título `01a28165-...` (empresa B): remoção e reclassificação para "Compras 273" responderam 200 (281 ms e 191 ms), com histórico na B (p08). Retorno à empresa A feito; o título da Filial continuou abrindo em leitura com "Centro de custo: Compras 273" (resolução cross-company de leitura funcionando para o owner global).

**(4) Centro oculto/inexistente (404) — PROVADO (API real + estado de UI simulado).**
- API, título A `01a28160-...`: PATCH com centro de outra empresa ("Compras 273" da B) → **404 `FINANCE_REFERENCE_NOT_FOUND`**; PATCH com UUID inexistente `00000000-0000-7000-8000-000000000000` → **404 `FINANCE_REFERENCE_NOT_FOUND`**; título inalterado (version 1, centro "Atendimento 273", valor 18550).
- UI: para provar o tratamento do 404 no diálogo foi simulada uma opção de destino com o ID do centro da empresa B no select (backend real respondeu 404 ao PATCH de 154 ms). A tela mostrou em `role=alert` **"Centro indisponível"** — não orientou troca de empresa — e o título ficou sem alteração. A simulação da opção é estado de UI, não caminho normal do usuário.

**(5) Título cancelado — PROVADO.**
- Fixture "Titulo ficticio de demonstracao #21" (`4eb18abc-f56c-f9b9-e53d-3e8dcdfbe683`, Cancelado), usado somente para leitura e tentativa rejeitada: o botão "Alterar centro de custo" está com `aria-disabled="true"` e `aria-describedby` apontando para "Título cancelado não permite reclassificação."; clicar não abre o diálogo. PATCH direto com destino válido → **409 `TITLE_CANCELLED`**; GET antes e depois: version 1, `cost_center_id:null` (nada gravado).

**(6) Centro inativo e fallback — PROVADO.**
- "Centro Inativo 273" atribuído por API ao título A (`01a28160-...`, PATCH 200, v2): após reload o detalhe mostra "Centro de custo: Centro Inativo 273 (inativo)" e o histórico "Atendimento 273 → Centro Inativo 273 (inativo) · Centro de custo desativado" (p09). O diálogo mostra o centro atual como opção desabilitada "Centro Inativo 273 (inativo)" e só oferece ativos + "Sem centro de custo" como destino.
- Fallback real "Centro indisponível": com o usuário legado `teste.filial0712` no título A (`01a28160-...`) a tela mostrou "Centro de custo: Centro indisponível" e o histórico respondeu 404 com "Histórico indisponível para este título." (p12). Centro inativo no histórico com nome: p09.

**(7) Ajuda — PROVADO.**
- O "?" do detalhe de Contas a pagar abriu "Contas a pagar: lista, detalhe, nova conta e retomada — **Versão 9 · 2026-12-16**"; o link "reclassificacao-centro-custo-titulo" abriu "Reclassificar o centro de custo de um título — **Versão 3 · 2026-12-16**", com o texto previsto (motivo, De → Para, histórico, estados, tabela de erros). O "?" dos diálogos Nova conta também está presente.
- O "?" de Contas a receber abriu "Contas a receber — **Versão 4 · 2026-12-16**", incluindo o texto de Centro de custo ("lista os centros ativos da empresa e vem em 'Sem centro de custo'...") (p11).
- Divergência do `VERSION_CONFLICT` reproduzida e registrada no achado 2 (p10). O painel fechou com "Fechar" devolvendo a rota ao detalhe.

**(8) Permissões/estados — PROVADO.**
- **Perfil sem `finance:write` / escopo restrito (`qa.escopo261.b`, restrito à Filial, read-only):** a lista de Contas a pagar trouxe só 2 títulos da Filial ("QA 269 Pagamentos - flores e capela" R$ 15,00 e "QA 273 AP Filial com centro" R$ 125,00), sem botão "Nova conta"; API: título da Matriz → 404, `cost-centers` da Matriz → 404, histórico da Matriz → 404, `cost-centers` da Filial → 200, histórico da Filial → 200 com ator "[ator mascarado]", PATCH na Filial → 403 `PERMISSION_DENIED`; abrir a URL do título da Matriz → "Título não encontrado" (p15). No título da Filial: "Centro de custo: Compras 273", histórico visível, sem "Alterar centro de custo" (p14).
- **Leitura sem `finance:write` (`teste.filial0712`):** sem "Nova conta"; não abri o título da Filial em tela com este login, mas a API com o token dele devolveu `GET /v1/finance/titles/{B}/cost-center-history` 200 com ator "[ator mascarado]"; no título da Matriz a tela mostrou "Centro de custo: Centro indisponível" e "Histórico indisponível para este título." (p12/p13).
- **CSP servida:** cabeçalho HTTP confirmado.
- **Erros:** nenhum erro JS/CSP/5xx reportado pelas ferramentas durante o fluxo; os únicos 401 foram de chamadas manuais minhas com token ausente/expirado (não são defeito da tela). Nenhum 429 observado.
- Teclado/Esc/foco: provado (item 2).

## 4. Correlação entre módulos

- **Funciona:** criação de título (AP e AR) com `cost_center_id` da empresa ativa reflete no detalhe, na versão e no histórico; a reclassificação grava auditoria lida via `cost-center-history` com ator resolvido pelo Identity ("[ator mascarado]") e motivo traduzido; título de outra empresa do mesmo tenant continua legível com nome do centro ("Compras 273") para usuário global com `finance:read`, sem UUID; valor, saldo e parcelas não mudaram com a reclassificação; empresa ativa B não consegue gravar em título de A (409 antes de tocar o banco); usuário restrito à Filial recebe 404/403 nos recursos da Matriz e vê só o que é da Filial (inclusive histórico com nome do ator).
- **Quebra/lacuna:** a tela de título não identifica a empresa do título (achado 1), o que quebra a recuperação do `FINANCE_COMPANY_MISMATCH` sem consultar outra tela; para o usuário legado `teste.filial0712`, os endpoints novos da #273 negam a Matriz enquanto os antigos (títulos/parcelas/pagamentos) a expõem — pendência de definição de escopo (achado 6).
- **Não testado:** correlação com Caixa/Pagamentos/Parcelas/relatórios após baixa ou reclassificação, e com telas de auditoria/relatórios que consumam centro de custo; nenhum relatório foi aberto. A resolução de ator no histórico foi provada com `qa.escopo261.b`, cujos grupos conhecidos não incluem `identity.user:read` (não confirmei a lista completa de permissões efetivas).

## 5. Performance e otimizações

- Fluxo funcional: listagens de títulos ~161–327 ms; `GET /v1/finance/cost-centers` 142–347 ms; POST título 171–304 ms; PATCH reclassificação 133–281 ms (409s em 133–257 ms); histórico 163–337 ms; páginas abriram normalmente. Sem 429 e sem 5xx observados.
- **Incidente de rede durante o teste (~21:41–22:03 America/Sao_Paulo):** o host de teste perdeu resolução/velocidade para `hml.amparius.com` (o log de rede do sistema registrou "O nome remoto não pôde ser resolvido: 'hml.amparius.com'"), o navegador ficou em `loading` por mais de 40 s (só `config.js` baixado; `/auth-session.js` chegou a acusar 45,3 s numa tentativa; `client-api.js` truncado em 14.197 B após 8 s; página inicial 1.531 B em 4,0 s; API sem token 0,89 s e `/v1/help/erp-financeiro-parcelas` 14,1 s). Após a normalização, os mesmos estáticos voltaram em 0,39–0,74 s pelo host (home 0,39 s; client-api.js 38.820 B em 0,74 s; app.js 16.033 B em 0,50 s) e o navegador recarregou normalmente. **Conclusão:** instabilidade transitória no caminho de rede/DNS do ambiente de teste, não atribuível ao código da #273 nem comprovadamente ao servidor hml; não bloqueou o teste (foi retomado após a normalização). Se recorrer, CI/CD deve olhar DNS/egress do lado de quem testa e logs do Caddy.
- Sem evidência de N+1 na tela de detalhe: 1 GET título, 1 de parcelas, 1 de histórico de baixas, 1 de histórico de centro e 1 de centros; dentro do esperado. A listagem de títulos não exibe centro (não faz chamada extra por item). O histórico busca 50 itens por página e o select de centros 100; "Carregar mais" existe no código para volume maior (não exercitado com >50).

## 6. O que falta para o módulo ficar pronto

- Exibir a empresa do título no detalhe (e idealmente na lista) para dar sentido à orientação do `FINANCE_COMPANY_MISMATCH` (achado 1). Severidade média; impacto: atendente/financeiro não sabe para qual CNPJ trocar; bloqueante? Não para a fatia, recomendado antes de uso multiempresa real.
- Decidir se o PATCH deve recusar centro inativo como destino (achado 4). Baixa; se a regra for "não pode ser escolhido como destino", validar no servidor; não bloqueante.
- Alinhar ajuda v3 e desenho sobre `VERSION_CONFLICT` (achado 2) e fechamento do diálogo no mismatch (achado 3). Baixas; não bloqueantes. A tela já dá mensagem correta ("Feche e abra novamente...") e não grava errado.
- Decidir o escopo financeiro do usuário legado `teste.filial0712` (achado 6 / NEEDS INPUT já existente). Não bloqueante para a #273; os endpoints novos se comportam conforme o contrato.
- Ajustar o exemplo de data/hora do guia (vírgula) (achado 5). Cosmético.
- Itens não provados desta rodada (ver §8) para reteste: baixa + preservação de extrato, >50 alterações/"Carregar mais", offline, repetição idempotente, duplo envio/duas abas, sessão expirada, 400/403 de tela, título sem empresa, viewport estreito/leitor de tela, correlação com relatórios/Caixa.

## 7. Gaps e atualizações de documentação

| Tipo | Arquivo/trecho | O que a tela mostra | Ação sugerida |
|---|---|---|---|
| DOC DESATUALIZADA (guia — confirmado em tela) | `docs/userguide/reclassificacao-centro-custo-titulo.md` linha 102: `VERSION_CONFLICT` → "o diálogo é atualizado com os dados atuais" | O diálogo mantém os dados antigos, mostra "O registro foi alterado. Feche e abra novamente para usar a versão atual." e desabilita Salvar; só fecha/reabre atualiza (p10) | Corrigir o texto do guia ou o código (decidir se o diálogo deve se atualizar sozinho) |
| DOC DESATUALIZADA (design) | `docs/design/financeiro-273-centro-de-custo.md` §1.2: no 409 mismatch o diálogo "fecha o diálogo sem alterar nada"; e "a tela de detalhe já mostra a empresa do título ao lado do valor" | O diálogo permanece aberto com a mensagem; o detalhe não mostra a empresa do título | Corrigir o desenho e/ou o código (alinhar comportamento e exibição da empresa) |
| DOC (exemplo) | `docs/userguide/reclassificacao-centro-custo-titulo.md` linha 56: exemplo `16/12/2026 10:30` | Tela mostra `16/12/2026, 21:24` | Ajustar exemplo ou formato |
| DOC AUSENTE (transitória) | Runbook hml (`docs/operations/hml-caixa-publicacao.md`) tem §7.30 (#272) sem §7.31 (#273) | Funcionalidade publicada em hml (fdc0d9c) | CI/CD + Documentação registrarem §7.31 com artefatos, migração 0081, backup e rollback |
| GAP de guia/produto | Guias dizem que centro inativo não pode ser escolhido como destino; contrato `finance-titles-payments-v1.md` (§PATCH cost-center) não veda destino inativo | PATCH direto com centro inativo → 200 | Decidir se é regra de API; se sim, validar no servidor e registrar no contrato |
| GUIA OK | `docs/userguide/erp-financeiro-contas-a-pagar.md` (v9) linhas 90, 101–109; `erp-financeiro-contas-a-receber.md` (v4) linhas 30–33, 74–76 | Confere com a tela (p01, p02, p05, p11, p12) | Nenhuma |

## 8. Não testado ou não provado

- Baixa (parcial/total) antes e depois da reclassificação para provar preservação do histórico de baixas e correlação com Caixa/Pagamentos/Parcelas/relatórios/auditoria.
- Paginação "Carregar mais" (mais de 50 alterações no histórico / mais de 100 centros), idempotência após falha de rede (mesma `Idempotency-Key`), replay após nova alteração (janela de idempotência).
- Estados "Carregando centros de custo…", "Carregando histórico…", offline ("Alterar o centro de custo exige conexão..." com o botão indisponível) e título sem empresa ("Este título está sem empresa vinculada.").
- Erros de tela 400 (`Confira o centro de custo e o motivo informados.`), 403 (`Você não tem permissão para consultar ou alterar o centro de custo.`) e falha de carga com "Tentar novamente" (não forçados em tela).
- Duplo clique/envio duplicado no diálogo, duas abas reclassificando o mesmo título (concorrência real em tela), sessão expirada no meio do diálogo, voltar/avançar do navegador durante o diálogo.
- Viewport 320–375 px e leitor de tela.
- Lista completa de permissões efetivas de `qa.escopo261.b` (não confirmei ausência de `identity.user:read`, embora os grupos conhecidos não o incluam).

## NEEDS ACTION

- **Engenheiro Frontend Web Amparius** (via Líder): exibir a empresa do título no detalhe (e lista) — achado 1; decidir com o Líder se o diálogo deve se atualizar sozinho ou apenas orientar fechar/reabrir no `VERSION_CONFLICT` — achado 2.
- **Líder/Analista**: decidir se o PATCH deve recusar centro inativo como destino (achado 4); decidir se o diálogo deve fechar no mismatch (achado 3); confirmar o escopo financeiro do usuário legado `teste.filial0712` (achado 6 / NEEDS INPUT já aberto em `hml-f1-contas-a-receber-110ef8d-2026-12-14.md`).
- **Documentação e Userguide** (via Líder): corrigir guia v3 (`VERSION_CONFLICT` e exemplo de data), alinhar desenho §1.2 e registrar runbook §7.31 após a Documentação versionar.
- **Especialista CI/CD e Deploy** (via Líder): apenas acompanhar se a instabilidade de rede/DNS observada ~21:41–22:03 voltar; nada pendente de publicação da #273.

Evidências: `docs/qa/evidencias/273-fdc0d9c/p01…p16`. Sem commit.
