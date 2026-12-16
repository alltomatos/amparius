# Parecer hml — #272 Categorias gerenciais + filtro Empresa (636e1db) + guias (5d25e06) + Caddy (8b8e71a)

Data: 16/12/2026 · Ambiente: https://hml.amparius.com · Testador de Homologação
Usuários: owner demo (1 empresa) e usuário de 2 empresas (Funerária/Filial). Sem senhas neste documento. Sem commit.

## 1. Veredito: APROVADO COM RESSALVAS (médias/baixas, nenhuma bloqueante para a fatia)

## 2. Achados de teste
| # | Sev. | Achado | Evidência |
|---|------|--------|-----------|
| 1 | Média (hipótese de regra) | Título a receber (AR) aceitou categoria de despesa (PATCH 200, "Aluguel" em AR). Se houver regra de direção categoria x título, falta validação; se não houver, documentar. | p05 |
| 2 | Média | Filtro Empresa em **Parcelas**, na primeira carga logo após o login do usuário de 2 empresas, mostrou os **UUIDs** como opções. Ao reabrir a aba (e em Pagamentos) apareceram "Nome · CNPJ mascarado". Suspeita: corrida entre carga das empresas e montagem do filtro, ou fallback sem `context:read` em 1ª carga. Não consegui provar a causa. | p08 (UUID) x revisita (nome) |
| 3 | Baixa | Confirmação de Desativar/Reativar usa botão "Salvar" e texto repetido no Reativar. | p03 |
| 4 | Baixa | Salvar sem motivo/nome não mostra mensagem inline visível. | — |
| 5 | Baixa | Ao abrir detalhe vindo de Contas a receber, a aba "Parcelas" fica destacada. | — |
| 6 | Baixa (perf) | 1ª carga de /installments: 2.339 ms / 48.883 B; filtrada por empresa: 149 ms / 7.828 B (já no cartão bDGDAYES). | rede |

## 3. Checklist
- (1) Parcelas, filtro Empresa "Nome · CNPJ mascarado": provado na revisita (2 empresas); enviou `company_id` UUID na requisição (149 ms). Ressalva do achado 2.
- (2) Pagamentos: opções "Amparius Funerária Homologação · ****1-90" e "Amparius Filial Homologação · ****0712" provadas (p02).
- (3) Aba Categorias: lista, criar/renomear/desativar/reativar provados com owner (p03, p04). Teclado/Esc/foco conferidos de forma parcial.
- (4) Coluna Categoria, detalhe do título, reclassificar e PATCH sem reload: provados (p05). CATEGORY_INACTIVE, TITLE_CANCELLED e aria do título cancelado: não provados integralmente.
- (5) Guias Pagamentos v7 e Parcelas v9 abrem pelo "?" (p06, p07). Guia de Parcelas v9 não cita a coluna/filtro Categoria (DOC).
- (6) Sem erros JS/CSP/5xx observados; o único 401 foi minha chamada manual sem token. Offline/retry com mesma Idempotency-Key: não provado.

## 4. O que falta para o módulo ficar pronto
- Regra de direção categoria x título (achado 1) — decidir. Não bloqueante.
- Estado consistente do filtro Empresa na 1ª carga (achado 2). Não bloqueante, impacto: usuário vê UUID em vez de CNPJ.
- Mensagens inline de validação (achado 4). Não bloqueante.

## 5. Gaps e atualizações de documentação
- Guia Parcelas v9: citar coluna e filtro Categoria (corrigir documento).
- Rótulos de Desativar/Reativar divergem do esperado em guia (decidir).

## 6. Não testado ou não provado
- Fallback UUID do usuário sem `context:read` (testador326): não executado.
- Título cancelado (aria, TITLE_CANCELLED), categoria inativa (CATEGORY_INACTIVE) em reclassificação.
- Offline/retry com Idempotency-Key, índice de ajuda 51 (HELP_OK) e viewport 320–375 px.
- Correlação com auditoria/relatórios.

## NEEDS ACTION
- Engenheiro Frontend: investigar achado 2 (UUID na 1ª carga de Parcelas).
- Líder/Analista: decidir regra de direção da categoria (achado 1).
- Documentação e Userguide: guia Parcelas v9 (Categoria).

Evidências: docs/qa/evidencias/272-636e1db/ (p01–p08).

---

# Reteste web 2c18689 (entry app-4AOTLROC.js) — 16/12/2026

Usuário de 2 empresas, login novo (sessão limpa), 1ª abertura de Financeiro > Parcelas.

| Item | Resultado |
|---|---|
| 1. 1ª carga do filtro Empresa | **Provado.** Observador de DOM registrou: t=139 ms `desabilitado, aria-busy=true, "Carregando empresas…"`; t=292 ms habilitado com "Todas do escopo · Amparius Funerária Homologação · ****1-90 · Amparius Filial Homologação · ****0712". Nenhum estado exibiu UUID. Print p09 (resolvido). O estado de carregando dura ~150 ms: não há print dele. |
| 2. Filtro por empresa | **Provado.** Parcelas: `GET /v1/finance/installments?company_id=<uuid>` 150 ms, 16 linhas. Pagamentos: opções com Nome · CNPJ mascarado e `GET /v1/finance/payments?company_id=<uuid>` 155 ms. |
| 3. Ajuda de Parcelas v10 | **NÃO provado / REPROVADO nesta parte.** A ajuda abre com "Versão 9 · 2026-12-15" (p10), sem o texto sobre coluna Categoria/reclassificação. O texto do filtro Empresa já explica Nome · CNPJ e o fallback, mas não cita "Carregando empresas…". O conteúdo vem de `GET /v1/help/erp-financeiro-parcelas?locale=pt-BR` (API), e a API segue em amparius-api:staging-8b8e71a: o guia v10 provavelmente só chega com nova imagem da API. |
| 4. Erros | 0 erros JS/CSP/5xx observados. |

Resultado do achado 2: **fechado** (web 2c18689). Achado de guia (Parcelas sem Categoria): **continua aberto em hml** até a API/guia v10 ser publicada.
NEEDS ACTION: Especialista CI/CD e Deploy (via Líder): publicar a API/guia com index-version 52 em hml; depois repetir só o item 3 (~2 min).
Respostas do Líder aceitas: direction_hint não restringe direção (achado 1 vira "por desenho"); fallback UUID sem context:read é esperado (não testado por mim).
Evidências: p09, p10. Sem commit.

---

# Reteste final (API 2c18689, guia v10) — 16/12/2026

| Item | Resultado |
|---|---|
| Ajuda de Parcelas | **Provado.** Após novo login, abre "Versão 10 · 2026-12-16" (p11) e cita coluna Categoria, checkbox que mostra/oculta, reclassificação e "Enquanto as empresas carregam, o seletor fica…" no filtro Empresa (p12). |
| Filtro Empresa | **Provado.** Continua "Todas do escopo" + "Nome · CNPJ mascarado" das 2 empresas, habilitado. |
| Erros | 0 erros JS/CSP/5xx observados (só 401 de uma chamada manual minha sem token). |

Observações (baixas, sem bloqueio):
1. Com a sessão já aberta e recarregando a página, a ajuda ainda mostrou v9 (resposta `/v1/help/...` veio com transferSize 0, aparentemente do cache do navegador). Só após sair e entrar veio v10 (18.645 B). Hipótese: cache HTTP do guia sem revalidação; usuários podem ver o guia antigo até novo login. Não provado o cabeçalho de cache.
2. No painel de ajuda estreito a tabela de filtros quebra a coluna "Filtro" letra a letra (p12): cosmético.

## Veredito final: APROVADO COM RESSALVAS (baixas)
Achado 2 fechado; guia v10 publicado e conferido. Pendências baixas: itens 1–2 acima, achados baixos 3–5 do parecer original, e não testados (fallback sem context:read, CATEGORY_INACTIVE/TITLE_CANCELLED, offline/retry, 320–375 px). Sem commit.
