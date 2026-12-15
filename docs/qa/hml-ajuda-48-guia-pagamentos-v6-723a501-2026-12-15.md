# Parecer de homologação em hml — ajuda índice 48 / guia Pagamentos v6 (API `723a501`, web `C2ECCMOK`)

Data: 15/12/2026 · Ambiente: https://hml.amparius.com · API/imagem `723a501` conforme docs/operations §7.26 (comportamento da `a8f4133`; commit não exposto ao navegador) · web preservado `app-C2ECCMOK.js` / `app-7592d58e95d5.css` · tenant FICTICIO `01a2782f-17cf-7bb5-99db-783849f8d76c`, owner `testador.ficticio335@example.com` · Testador de Homologação (navegador real). Sem commit.
Prints: `docs/qa/evidencias/ajuda-48-723a501/` (2 PNGs). Evidências técnicas: `docs/qa/evidencias/ajuda-48-723a501/evidencias-tecnicas.md`.

## Veredito: APROVADO

A ajuda "Consultar pagamentos" servida em hml é a **versão 6 · 2026-12-15** com **índice 48** (`X-Help-Index-Version: 48` no guia e no catálogo `/v1/help/index`, `indexVersion:48`, 37 páginas). O texto cobre todos os pontos pedidos: propósito menciona exportação CSV; exportações grandes até **5 minutos**; prazo renovado a cada lote (**até 15 s por escrita**) e teto de 5 min contados após a validação; a tela mostra apenas "Baixando CSV…" **sem barra de progresso**; tentativa interrompida **não gera download** e pode ser repetida com "Exportar CSV novamente". Os assets web seguem os mesmos (`C2ECCMOK`/`7592d58e95d5`, hashes iguais ao §7.25), a ajuda abre com Enter e fecha com Esc devolvendo o foco ao "?", e a janela observada ficou com 0 erros JS/CSP/console e 0 4xx/5xx/429 (8 requisições, todas 200). Sem achados.

## Achados de teste

- Nenhum defeito ou divergência observado nos itens solicitados.
- **(informativo) Commit `723a501` não é verificável pelo navegador:** `/version` não é exposto ao browser; a identidade da imagem vem do registro de publicação §7.26. O que ficou provado em hml é o catálogo 48/guia v6 servidos e os assets web preservados.

## O que falta para o módulo ficar pronto

- **Observado:** nada pendente para a entrega do guia v6/catálogo 48; o guia agora descreve o comportamento real da #335 (inclusive a mensagem ambígua de interrupção e a ausência de download nesse caso) e orienta repetir/filtrar por período.
- **Observado (fora do escopo, permanece):** o filtro Empresa de Pagamentos em 320 px tem 19 px de overflow (achado baixo do parecer do topo `cd9c43c`, não relacionado ao guia) e o `installments` do detalhe de título levou 2,6–4,0 s na 1ª carga em teste anterior; não bloqueiam esta entrega de documentação/ajuda.
- **Hipótese:** nenhuma nova.

## Correlação entre módulos

- **Ajuda ↔ Financeiro > Pagamentos (provado):** o "?" da aba Pagamentos abre `erp-financeiro-pagamentos` v6, índice 48, com o conteúdo de exportação da #335; o painel não alterou a tela por trás (lista permaneceu carregada) e o fechamento restaurou rota/foco.
- **Catálogo ↔ guias (provado):** `/v1/help/index` responde índice 48 com 37 páginas e header 48; o guia de Pagamentos retornou `indexVersion:48` no corpo e `X-Help-Index-Version: 48` no header.
- **Web ↔ API (provado):** `app-C2ECCMOK.js` e `app-7592d58e95d5.css` continuam os mesmos publicados em `cd9c43c` (200, mesmos tamanhos/hashes); nenhum 4xx/5xx na janela do login até o fechamento da ajuda.
- **Sem quebra de correlação observada.**

## Gaps e atualizações de documentação

- `docs/userguide/erp-financeiro-pagamentos.md` está em **version: 6** e o trecho de Exportar CSV confere com o texto servido no painel (5 minutos, 15 s por escrita, sem barra de progresso, interrupção sem download, repetir, filtrar por período). Sem gap.
- `docs/operations/hml-caixa-publicacao.md` §7.26 registra a publicação do catálogo 48/guia v6 e os assets preservados; confere com o observado (`indexVersion 48`, 37 páginas, versão 6, hashes de assets iguais). Sem gap.

## Não testado ou não provado

- **Commit/imagem `723a501` lido diretamente no servidor:** não acessível pelo navegador; confirmado apenas o que a borda serve (ajuda v6/índice 48/assets).
- **Comportamento funcional do export CSV (prazo/teto/aborto) após a troca para `723a501`:** não repeti a exportação de 35 MB nesta rodada; a API é declarada com o mesmo comportamento da `a8f4133` e a mudança publicada é de catálogo de ajuda; a homologação da #335 permanece válida.
- **Outras guias/abas do catálogo 48:** abri apenas Pagamentos v6 (foco do pedido); o catálogo respondeu 37 páginas/índice 48.
- **Leitor de tela, outros navegadores e responsividade do painel de ajuda:** não testados nesta rodada.
- **Logs/auditoria/métricas do servidor:** não acessados; verificação de UI/rede do navegador apenas.

## Dados criados em hml

- Nenhum dado criado ou alterado nesta rodada (apenas login, leitura da lista/ajuda e captura de print). Prints em `docs/qa/evidencias/ajuda-48-723a501/`.
