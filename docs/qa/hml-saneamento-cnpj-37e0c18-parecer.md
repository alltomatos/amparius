# Parecer — Saneamento de CNPJs em hml — 37e0c18

**APROVADO COM RESSALVAS para o saneamento registrado.** Os três CNPJs passaram na validação do produto e o ensaio do upgrade 0068→0072 passou. A evidência do §6 é compatível com o gate de matriz apta em hml. A liberação da publicação ainda exige evidência operacional do backup integral, verificação da versão atual e smoke com API e navegador reais.

Revisei o [runbook em 37e0c18](../operations/hml-inventario-empresas-saneamento.md) e o registro local `D:/dados_hml_amparius.txt`. Reproduzi o roteiro em PostgreSQL 16 descartável com 3 tenants, 4 empresas, 3 estabelecimentos matriz e vínculos sintéticos. A restauração e as migrations foram ensaiadas no banco descartável. As medições da VPS abaixo são as registradas pelo CI/CD.

## 1. Decisão de usar UPDATE direto

Aceitável para a correção autorizada em hml. O alvo é um cadastro existente. O POST da primeira matriz corretamente recusa um segundo cadastro. A trilha da #286 cobre as operações de criação de matriz e filial e os eventos são gerados a partir da escrita da API. O registro operacional do saneamento, com aprovação, alvo, transação, backup e inventários antes/depois, documenta outra operação. O ensaio conservou os IDs e vínculos. [Contrato de cadastro](../contracts/identity-company-v1.md) · [ADR 0064](../adr/0064-trilha-auditavel-cadastro-empresa.md).

## 2. DVs e aptidão

| Tenant | CNPJ | Resultado de `party.NormalizeCNPJ` |
| --- | --- | --- |
| Amparius Homologação | 10.000.001/0001-90 | `10000001000190`, DV 90 |
| DEMO Smoke 186 | 10.000.002/0001-34 | `10000002000134`, DV 34 |
| Amparius Tenant B Teste | 10.000.003/0001-89 | `10000003000189`, DV 89 |

O registro local contém os mesmos três valores. O §6 registra zero colisões em `identity.company` e `identity.establishment`, e aplicação do mesmo CNPJ à empresa mais antiga e ao estabelecimento matriz de cada tenant. DV válido e ausência de colisão na base de hml são as condições avaliadas. A existência desses números em cadastro externo não foi verificada.

O §6 registra 3 matrizes aptas e a filial de homologação como única linha inválida remanescente. Isso é coerente com o predicado, que escolhe a empresa mais antiga ativa e exige estabelecimento matriz ativo. O código valida o documento da empresa selecionada. Confirmei o predicado Go como `amparius_app` nos três tenants sintéticos após 0072. A filial secundária fora do escopo continua inadequada para um smoke que dependa de CNPJ válido nela. [Predicado do produto](../../internal/modules/identity/company_registration.go#L110).

## 3. Coerência do §6 e rollback

- **P2 operacional — execução literal do §5 desfaz a escrita.** O §5 orienta rodar o inventário do §1 na mesma sessão antes do commit. O SQL completo do §1 abre transação somente leitura e termina com `ROLLBACK`. No ensaio incluindo esse invólucro, o inventário viu 3 matrizes aptas antes de desfazer as mudanças, e o `COMMIT` subsequente encontrou a sessão sem transação. Isso não invalida o §6, que registra o pós-check após o commit. Antes de reusar o procedimento, separar o corpo de consultas do invólucro e repetir o inventário em nova transação após o commit. O SQL do §5 só expõe no SELECT final o retorno dos estabelecimentos. A evidência do executor deve guardar a contagem e os IDs dos dois conjuntos.
- **P3 — distinguir backup de referência, correção inversa e restore integral.** O §6 registra dump de 7 linhas, das quais 6 mudaram. O dump é referência para o `UPDATE` inverso por tenant e ID. Os INSERTs do dump não devem ser reaplicados sobre IDs existentes. No ensaio, reverti os documentos das 3 empresas e 3 matrizes e comparei o resultado. Os horários de atualização continuaram distintos dos originais. Antes de executar um inverso real, conferir os valores atuais esperados, preservar a filial fora do escopo e registrar se o horário representa a nova correção ou se o objetivo é restauração exata. O hash, modo 600 e conteúdo do backup remoto foram reportados pelo CI/CD e não verificados nesta revisão.
- **P3 — reconciliar o runbook.** O prefácio e os checklists continuam descrevendo proposta e itens pendentes já executados. Registrar o §6 como histórico, marcar os itens de saneamento e inventário posteriores como feitos e listar os vínculos por nome do tenant. A ordem 46/2/3 do §6 é compatível com ordem alfabética da consulta e com a tabela 46/3/2 do §2, que lista DEMO antes do Tenant B. Contagem não equivale a identidade das linhas. Para publicação, registrar um comparativo por tenant e ID ou uma impressão digital das associações. O inventário só valida CNPJ numérico, suficiente para os três valores desta revisão.

## 4. Gate 0069→0072 e publicação

**Os dados registrados estão aptos a avançar para a preparação da etapa.** Apliquei 0069, 0070, 0071 e 0072 uma por vez no ensaio com fixture saneada sobre 0068. Obtive 15 concessões novas para os três tenants sintéticos e zero diferença de associações em `identity.user_company` e `identity.user_group`. O `main` local em `019420d` inclui a correção `ccd1e6e` e a #286 de `ddc4778`.

Antes de iniciar em hml, o operador precisa capturar a versão atual do Goose e da API, confirmar o inventário pós-saneamento por tenant e conferir backup integral com hash e restore ensaiado. O backup de sete linhas é evidência do saneamento. O backup integral cobre a publicação. Em seguida, usar a ordem do Líder com SHA, aplicar as quatro migrations com verificação intermediária, confirmar RLS e as permissões da aplicação, e registrar os artefatos da API e web, CSP e opções de rollback. A 0072 bloqueia o down com eventos. Depois da publicação, fazer smoke da borda e da jornada de cadastro, sessão restrita, promoção, filial e escopo entre empresas com perfil e dados de teste. Incluir um tenant adequado para o fluxo sem matriz, já que os três tenants saneados agora devem estar aptos.

## 5. Evidência executada

Trechos do ensaio local. Os programas Go temporários chamaram o normalizador e o repositório da revisão. As consultas SQL vieram dos §§1 e 5. O teste do inverso usou as linhas anteriores capturadas no banco descartável.

```text
go run qa_san_cnpj.go
10.000.001/0001-90 -> 10000001000190, DV=90
10.000.002/0001-34 -> 10000002000134, DV=34
10.000.003/0001-89 -> 10000003000189, DV=89

psql -X -v ON_ERROR_STOP=1 ...  [§5 seguido do §1 completo na mesma sessão]
UPDATE 3
WARNING: there is already a transaction in progress
QA A, QA B, QA C: matriz_apta=t na transação
ROLLBACK
WARNING: there is no transaction in progress
COMMIT
docs_new_after_nested_rollback = 0

psql -X -v ON_ERROR_STOP=1 ...  [§5 com verificação sem invólucro]
UPDATE 3
QA A, QA B, QA C: matriz_apta=t; apenas fixture-hml-filial-0712 inválida
COMMIT

psql -X -v ON_ERROR_STOP=1 ...  [ensaio de UPDATE inverso]
UPDATE 3
UPDATE 3
docs_company_diff = 0 | docs_estab_diff = 0 | timestamps_company_diff = 3

goose -dir migrations up-to 69  # seguido por 70, 71 e 72
OK 0069, 0070, 0071 e 0072
goose: successfully migrated database to version: 72
company_diff_except_doc_and_updated = 0
user_company_delta = 0 | user_group_delta = 0
seed_company_permissions = 15

go run qa_san_guard.go
fixture 1: TenantHasCompany=true como amparius_app
fixture 2: TenantHasCompany=true como amparius_app
fixture 3: TenantHasCompany=true como amparius_app

git diff --check 37e0c18^..37e0c18
[exit 0]
```

A revisão não acessou a VPS nem conferiu o arquivo remoto de backup ou a execução da API/UI em hml. O parecer se baseia no §6 para o estado do ambiente e no ensaio local para DVs, roteiro e migrações.
