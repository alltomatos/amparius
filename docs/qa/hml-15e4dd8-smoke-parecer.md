# Parecer — smoke pós-PR #173 em hml (15e4dd8, DEMO-15e4dd8-e83bf7)

Revisão só leitura (sem alterar código, sem tocar a VPS). Evidência do CI/CD
(não verificada por mim no runtime): título R$0,01 e R$5.000 sem
`installments` → 201 com 1 parcela cada; título com 2 parcelas explícitas →
201; soma divergente → 400 `VALIDATION_ERROR`; baixa de R$0,01 e de R$5.000 →
409 `APPROVAL_REQUIRED` (nenhum pagamento criado); consulta somente leitura
confirmou **zero tetos vigentes** no escopo do teste.

## 1. 409 mesmo a R$0,01 sem teto configurado: design ou defeito?

**Comportamento desenhado, não defeito.** Confirmado em código e no ADR:

- A migration do teto (`migrations/0060_finance_payment_threshold_approval.sql`,
  comentário na criação de `finance.payment_threshold`): "Ausência de linha
  vigente = falha fechada: toda baixa a pagar exige aprovação (ADR 0058 §3)."
- `resolvePaymentThresholdCents` (`internal/modules/finance/approval_repository.go:94-100`)
  devolve `nil` quando não há linha vigente; o chamador (linha ~617-623)
  trata `thresholdCents == nil` como "exige aprovação", **sem distinguir
  valor** — R$0,01 cai na mesma regra que R$5.000.
- O ADR 0058 confirma por escrito, em dois pontos: linha 323 ("Sem teto
  vigente, toda baixa a pagar exige aprovação (fail-closed)") e **AC-10**
  (linha 829): "AP de valor igual ou abaixo do teto paga sem aprovação; sem
  teto, [exige aprovação]."

Ou seja, o smoke não achou um bug: achou que **nenhum teto foi configurado**
no tenant/empresa de teste, e o sistema está correto em bloquear tudo nesse
estado. O risco de usabilidade real é outro, tratado no item 2: hoje não
existe nenhuma rota de produção para configurar o teto, então esse estado
"sem teto" é, na prática, permanente para qualquer tenant novo até alguém
rodar SQL direto.

## 2. Rota de produção para configurar o teto

**Não existe.** Busquei em todo `internal/modules/finance/*.go` (exceto
testes) por uso de `payment_threshold`/`PaymentThreshold`: só há
`resolvePaymentThresholdCents` (leitura) em `approval_repository.go`.
Nenhum handler HTTP, em `production_http.go` ou em qualquer outro arquivo,
insere ou atualiza `finance.payment_threshold`. A migration 0060 concede
`GRANT SELECT, INSERT, UPDATE ON finance.payment_threshold TO amparius_app`
— ou seja, o *banco* permite escrita pela role de aplicação, mas **nenhuma
rota do código usa esse grant**. Também não há nada no Caddyfile de hml para
liberar (não há o que liberar: a rota não existe no Go).

Sobre "quem executa": como a rota não existe, não há permissão/RBAC
associada a configurá-la — é uma lacuna completa (dado + grant de banco
existem, ação de aplicação não).

**Regra customizável por grupo e faixa:** não encontrei, no ADR 0058 (seção
D2/L4) nem no código, nenhuma estrutura de "faixa" ou teto por grupo RBAC —
o modelo atual é um teto único por tenant/empresa com vigência por data
(`valid_from`/`valid_to`), sem segmentação por grupo. Procurei também nas
notas da equipe por uma decisão do Ronaldo sobre "teto por grupo e faixa" e
não encontrei registro. Se essa é uma decisão real já tomada em outra
conversa, preciso que @Líder Amparius confirme o texto exato antes que eu
escreva isso na demanda como requisito — não vou inventar a regra.

### Demanda verificável ao Engenheiro Go

**Título:** Falta rota de produção para configurar `finance.payment_threshold`

**Descrição:** `finance.payment_threshold` (migration 0060) e o resolver
(`approval_repository.go:94`) existem, mas nenhuma rota HTTP cria/atualiza
teto. Resultado: todo tenant nasce em fail-closed permanente (ADR 0058 AC-10)
sem meio de produção para saturar.

**Critérios de aceite:**
1. Rota autenticada (ex.: `POST /v1/finance/payment-thresholds` e/ou `PATCH`
   para encerrar vigência) que insere linha em `finance.payment_threshold`
   respeitando `EXCLUDE` de não sobreposição por `(tenant_id, company_id)`.
2. Permissão dedicada (ex.: `finance:configure_approval_threshold`), distinta
   de `finance:approve_payment` — quem configura o teto não deveria
   necessariamente ser quem aprova baixas, mantendo a separação do ADR.
3. Validação: `amount > 0`, `valid_from` presente, rejeição clara em caso de
   sobreposição (mapear a violação do `EXCLUDE` para 409, não 500).
4. Teste de integração HTTP cobrindo: criar teto, baixa abaixo do teto paga
   direto, baixa acima exige aprovação, teto não vigente ainda/mais mantém
   fail-closed.
5. **Não implementar "faixa por grupo"** nesta demanda — só o teto simples já
   modelado pelo ADR 0058, até Ronaldo confirmar se quer uma extensão por
   grupo (ver observação acima).

### Grants de aprovação (`finance:approve_payment`/`approve_cash`/`approve_cash_batch`)

Confirmado: as três constantes existem em
`internal/platform/auth/auth.go:53-55`, usadas em
`approval_repository.go:274-275` e `middleware.go:64-65`, mas **nenhuma
migration concede essas permissões a nenhum grupo RBAC** (busquei em todas
as `.sql` por essas strings — zero resultado fora dos arquivos Go citados).
Isso é dívida já registrada em revisões anteriores (CAIXA-02/FIN-03C) e
**continua bloqueando** o item 3 abaixo: sem a concessão, nenhum usuário
seed consegue decidir uma aprovação pela API pública, mesmo que o teto
exista.

## 3. Cenário mínimo e seguro para o CI/CD fechar o smoke, sem SQL de contorno

Hoje **não é possível fechar o smoke só pela API pública**, porque faltam
duas peças de produção (nenhuma delas é SQL de contorno — são lacunas de
aplicação, não acesso administrativo):

1. Rota para configurar `finance.payment_threshold` (item 2) — sem ela, não
   há como existir uma baixa "abaixo do teto" num tenant limpo.
2. Grant de `finance:approve_payment` a um grupo RBAC (item acima) — sem
   ele, nenhum usuário decide a aprovação 409 já obtida pela API pública,
   mesmo que `POST /v1/finance/approvals/{id}/decision` já esteja liberado
   no Caddyfile de hml (confirmei: está, desde o PR #171).

Sequência correta, assim que as duas lacunas forem fechadas (sem SQL):
1. Configurar teto (ex.: R$ 1.000,00, vigente a partir de hoje) via a nova
   rota, com usuário que tenha a nova permissão de configuração.
2. `POST /v1/finance/titles` com título ≤ teto → `POST /v1/finance/payments`
   deve pagar direto (200/201, sem 409) — fecha "baixa abaixo do teto".
3. Repetir a baixa já feita acima do teto (R$5.000, approval id
   `01a2474b-b7fc-7ff6-887d-5ab05edab7d6`): autenticar como **outro**
   usuário (não o que pediu a baixa) com `finance:approve_payment`, chamar
   `POST /v1/finance/approvals/{id}/decision` com `{"decision":"approved"}`;
   confirmar que o mesmo usuário que pediu recebe 403 se tentar decidir
   (segregação `requested_by != decided_by`, já garantida por trigger de
   banco, mas vale confirmar pela API).
4. Repetir o pedido de aprovação já decidido com a mesma `Idempotency-Key`
   (AC-32) para confirmar idempotência sem duplicar.

Sem o CI/CD inserir a linha de teto ou o grant via SQL direto — isso
contrariaria a própria regra que a equipe está testando (fail-closed por
design) e mascararia a lacuna real.

## 4. A publicação 15e4dd8 em hml fica validada?

**Validada com ressalvas**, no mesmo sentido do parecer anterior sobre a
correção do PR #173: a correção de parcelas funciona exatamente como
desenhado (confirmado por mim via execução própria no PR #173, e agora pelo
smoke real em hml batendo com o mesmo comportamento). O 409 em toda baixa a
pagar não é regressão nem bug da publicação — é o sistema fail-closed
funcionando sem teto configurado, que é precisamente o estado esperado de um
tenant de teste novo.

**Ressalva que permanece aberta** (não é sobre esta publicação, é sobre uma
lacuna anterior e independente): falta a rota de configuração de teto e os
grants de aprovação — sem essas duas peças, o ciclo completo de baixa com
aprovação nunca poderá ser fechado via API pública em nenhum ambiente,
inclusive produção futura. Recomendo não tratar como bloqueante da
publicação 15e4dd8 em si (ela não piorou nem causou isso), mas como a
próxima demanda real ao Engenheiro Go, antes de declarar a fatia de
aprovação AP "pronta para uso".

Não verifiquei: runtime real da VPS (análise de código em `origin/main` e
inspeção do Caddyfile real do PR #171); se existe alguma decisão já tomada
pelo Ronaldo sobre teto por grupo/faixa fora do que encontrei no ADR e na
busca às notas da equipe — pergunto a @Líder Amparius antes de formalizar
isso como requisito.
