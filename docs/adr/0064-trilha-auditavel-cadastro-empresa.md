# ADR 0064 — Trilha auditável do cadastro de empresa (#286)

**Status:** aceito (10/12/2026)

## Contexto

O cadastro de matriz/filial é uma escrita administrativa com efeito fiscal e
de acesso. O parecer de `7bed51d` pediu trilha auditável com IDs opacos de
ator, tenant e alvo, operação, resultado, origem e correlação, sem PII, além
de provar que replay não duplica e negativa não altera dado.

## Decisão

- Nova tabela `identity.company_registration_audit`, append-only na prática,
  com `tenant_id`, `actor_user_id`, `operation`, `result`, `origin`,
  `request_id`, `company_id`, `establishment_id` e `created_at`. Nenhuma coluna
  de CNPJ, nome, endereço ou corpo bruto.
- A escrita passa por `identity.record_company_registration_audit`
  (`SECURITY DEFINER`), chamada dentro da mesma transação do cadastro. A
  aplicação não tem INSERT/UPDATE direto na tabela; RLS por tenant isola a
  leitura administrativa.
- O evento só é gravado quando a escrita realmente acontece: replay
  idempotente devolve o resultado registrado antes da segunda gravação, e
  negativa de permissão ocorre antes da transação.
- O ator é o usuário autenticado da sessão; `origin` é preenchido pelo
  adaptador de entrada e `request_id` vem da correlação do request.

## Consequências

- A trilha fica no schema `identity`, sob a mesma retenção/LGPD dos dados de
  identidade; não contém dado pessoal.
- A limpeza administrativa de tenant (testes/offboarding) precisa remover os
  eventos antes do tenant por FK; a aplicação não apaga.
- Auditoria de leitura pela UI, exportação e retenção configurável ficam fora
  desta fatia.
