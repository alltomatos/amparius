# ADR 0064 — Trilha auditável do cadastro de empresa (#286)

**Status:** aceito (10/12/2026)

## Contexto

O cadastro de matriz/filial é uma escrita administrativa com efeito fiscal e
de acesso. O parecer de `7bed51d` pediu trilha auditável com IDs opacos de
ator, tenant e alvo, operação, resultado, origem e correlação, sem PII, além
de provar que replay não duplica e negativa não altera dado.

## Decisão

- Nova tabela `identity.company_registration_audit`, append-only na prática,
  com `correlation_id` (UUIDv7 gerado pelo servidor), `tenant_id`,
  `actor_user_id`, `operation`, `result`, `origin` (enum do sistema),
  `company_id`, `establishment_id` e `created_at`. Nenhuma coluna de CNPJ,
  nome, endereço, corpo bruto ou correlação do cliente.
- A escrita passa por `identity.record_company_registration_audit`
  (`SECURITY DEFINER`), chamada dentro da mesma transação do cadastro. A
  aplicação não tem INSERT/UPDATE direto na tabela; RLS por tenant isola a
  leitura administrativa.
- **Correlação:** `correlation_id` é sempre gerado no servidor
  (`uuidv7` no INSERT). O `X-Request-Id` do cliente continua apenas em
  log/tracing e nunca é aceito pela trilha; a assinatura da função não tem
  parâmetro de correlação.
- **Origem:** `origin` é o enum `company_registration_audit_origin`
  (`api`, `panel`, `backoffice`, `migration`). Não existe texto livre: o
  repositório valida o valor e a função SQL recebe o tipo enum.
- **Integridade:** a função exige estabelecimento não nulo, pertencente à
  empresa indicada e com tipo compatível com a operação (matriz para
  `register_company`, filial para `register_branch`). O evento usa os IDs
  retornados pela própria escrita, na mesma transação.
- O evento só é gravado quando a escrita realmente acontece: replay
  idempotente devolve o resultado registrado antes da segunda gravação, e
  negativa de permissão ocorre antes da transação.

## Revalidação transacional da autorização

A autorização de `identity.company:write` é revalidada **dentro da transação
da escrita**, depois da trava de tenant e antes de qualquer INSERT
(`ensureCompanyWritePermissionTx`). A decisão evita a janela entre a checagem
do handler e a transação: uma revogação concorrente faz a requisição já
admitida falhar com `403 PERMISSION_DENIED` e nenhum dado/evento é gravado.
Teste sincronizado: a escrita é bloqueada na trava do tenant, a concessão é
revogada e só então a trava é liberada; a escrita falha.

## Preservação da trilha no rollback

Evidência não pode ser descartada por rollback em ambiente com histórico. O
down da 0072 **aborta** se existir qualquer evento na trilha, antes de tocar
em qualquer objeto. A regra operacional é exportar/arquivar a trilha antes de
reverter; sem eventos, o down remove função, tabela e tipo normalmente e não
impede o down da 0071. Exportação automatizada e retenção configurável ficam
fora desta fatia.

## Consequências

- A trilha fica no schema `identity`, sob a mesma retenção/LGPD dos dados de
  identidade; não contém dado pessoal.
- A limpeza administrativa de tenant (testes/offboarding) precisa remover os
  eventos antes do tenant por FK; a aplicação não apaga.
- Auditoria de leitura pela UI, exportação e retenção configurável ficam fora
  desta fatia.
