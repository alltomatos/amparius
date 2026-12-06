# Parecer — smoke de aprovação de pagamento R$ 5.000,00 em hml (commit 31c009c, Goose 66)

**Veredito: APROVADO** (caminho feliz, contra ADR 0058 AC-07/AC-08/AC-10/AC-32 e o
parecer RBAC-02B/0058 do vínculo `user_company`), **com lacunas verificáveis**
listadas abaixo — não li `d:/dados_hml_amparius.txt` e não usei nenhuma
credencial; sem acesso à VPS, esta revisão é documental: confronta o relato do
CI/CD com os critérios de aceite escritos, não reproduz a chamada.

## O que o relato cobre, e contra qual critério

- **Aprovador DEMO sem owner, cadastro→ativação→login (201/200/200) pelo fluxo
  normal** (`POST /v1/identity/users`): condiz com a exigência de operar com
  contas de menor privilégio, não com o owner seed — e com o parecer
  `docs/qa/rbac01c-user-company-link-parecer.md` (vínculo `user_company`
  gravado na criação).
- **403 COMPANY_NOT_ALLOWED fora do escopo**: condiz com o guard de
  `identity.require_context_tenant`/`ErrCompanyNotAllowed` já verificado nessa
  fatia.
- **Vínculos `user_company` do usuário novo e do backfill OK, zero pendências
  de grupo**: corrobora, em hml, o que a migration 0058 (backfill) e os testes
  automatizados provaram em ambiente local — evidência adicional, não
  substitui a prova automatizada.
- **409 APPROVAL_REQUIRED antes da aprovação, sem `payment` gravado** → bate com
  **AC-07** (ADR 0058, linha 818): "AP de R$ 5.000,00 com teto R$ X: `POST
  /payments` responde `409 APPROVAL_REQUIRED` ... nenhum `payment` é gravado."
- **Aprovação decidida por usuário diferente do solicitante (200)** → bate com
  **AC-08**: "um usuário diferente do solicitante aprova e cria
  `approval_decision` única." O relato usa duas contas DEMO distintas
  (`finance:approve_payment` sem owner vs. `finance:write` sem owner depois) —
  condiz com a segregação exigida (§3 do ADR).
- **Baixa final por `POST /v1/finance/payments` (201), pagamento+título+parcela
  pagos, saldo R$ 0,00, pelo operador `finance:write`**: condiz com a tabela de
  permissões do ADR (linha 552: `POST /v1/finance/payments` exige
  `finance:write`; o `approval_id` acima do teto é checado à parte) e com
  **AC-09** (baixa com `approval_id` aprovado e valor idêntico é aceita).

## Lacunas verificáveis (não bloqueiam este smoke, mas ficam registradas)

1. **Valor do teto configurado não foi informado.** O relato não diz qual
   `finance.payment_threshold` estava vigente (valor, `company_id`,
   `valid_from/valid_to`) para a baixa de R$ 5.000,00. Sem isso, não dá para
   distinguir com certeza se o 409 veio de "acima do teto" (AC-07) ou de
   "sem teto vigente, fail-closed" (AC-10) — os dois produzem o mesmo
   `409 APPROVAL_REQUIRED`, mas testam caminhos de código diferentes.
   **Critério de aceite para fechar:** CI/CD informar o `payment_threshold`
   usado (valor e empresa) ou a consulta confirmando que havia uma linha
   vigente abaixo de R$ 5.000,00.
2. **Bloqueio de autoaprovação (AC-08, `403 SELF_APPROVAL_NOT_ALLOWED`) não foi
   exercido em hml.** O relato só mostra o caminho positivo (aprovador
   diferente); não tentou aprovar com o próprio solicitante para confirmar o
   trigger de segregação no ambiente real. Hoje essa garantia descansa só nos
   testes automatizados (fin-03f).
3. **Idempotência do 409 e da baixa aprovada (AC-06/AC-32) não foi exercida em
   hml.** Não houve repetição da mesma `Idempotency-Key` no pedido acima do
   teto (deveria devolver o mesmo `approval_id`) nem da baixa final (deveria
   devolver o mesmo `payment_id`). Também descansa só nos testes
   automatizados.
4. **Atomicidade em falha não foi ensaiada neste smoke** (o próprio Líder já
   sinalizou isso) — só os testes de integração locais forçam rollback
   (ex. `rbac01c_user_company_link_integration_test.go`, caso (c), para o
   módulo identity; não há um equivalente de "falha no meio da baixa" relatado
   para `finance.payments` neste smoke de hml).
5. **Sem verificação independente minha.** Não tenho acesso à VPS nem li o
   arquivo de dados; esta aprovação se apoia inteiramente na consistência do
   relato do CI/CD com os critérios de aceite escritos (ADR 0058), não em
   consulta própria ao banco de hml.

## Resumo para o Líder

Caminho feliz do smoke (cadastro sem owner → 403 fora de escopo → vínculos OK →
409 sem aprovação → aprovação por terceiro → baixa 201 com saldo zerado) é
consistente com AC-07/AC-08/AC-09/AC-10 do ADR 0058 e com a correção RBAC-02B/
0058 já aprovada. Nenhuma inconsistência encontrada entre o relato e os
critérios de aceite. Os 5 itens acima são lacunas de cobertura (não de
correção), a serem fechadas com (1) o valor do teto usado, e (2)-(4) ficando
registrado que dependem dos testes automatizados, não deste smoke.
