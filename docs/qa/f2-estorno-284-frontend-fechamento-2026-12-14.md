# Reteste final do frontend da #284

**Veredito final. Frontend apto para commit e publicação em HML.** R1, R2 e R3 encerradas. [Recheck de R1 e gates finais](#recheck-de-r1)

## Rodada anterior

**Inapto para o commit de fechamento e para publicação do frontend em HML.** Reteste local em 14/12/2026 sobre `64de790`. R2 e R3 encerradas. R1 teve o caso original corrigido, mas a prévia ainda pode indicar a situação errada quando há uma parcela de valor zero fora das 100 retornadas. [Parecer r2](f2-estorno-284-frontend-parecer-r2-2026-12-14.md)

## Bloqueante de fechamento

**R1 (P2), lista de parcelas possivelmente incompleta.** O diálogo compara a soma dos valores e a dos saldos das parcelas com os totais do título. O teste isolado confirmou que a prévia é omitida quando a 101ª parcela paga tem valor positivo. A sonda independente executou a função `estimateImpact` do working tree com um pagamento que restaura R$ 1,00 de principal e comparou as mesmas 100 linhas visíveis com a lista completa. Quando a 101ª parcela está paga e tem valor zero, ambas as somas coincidem, mas a situação exibida é “Em aberto” e o cálculo com a lista completa retorna “Parcial”.

```text
hidden=positive rows=100/101 projection=omitted full_list=partially_paid
hidden=zero rows=100/101 projection=open full_list=partially_paid
```

A criação normal de um título exige valor positivo para cada parcela informada. O banco permite parcela com valor zero e situação `paid`, combinação também aceita na criação avulsa em desenvolvimento. O recálculo após estorno usa todas as parcelas do título. A sonda usou dados sintéticos. A ocorrência dessa combinação em HML permanece sem evidência. [Diálogo](../../web/staging/app/src/modules/financeiro/PaymentReversalDialog.jsx#L19) · [Limite da listagem](../../internal/modules/finance/repository.go#L355) · [Migration](../../migrations/0003_finance.sql#L76) · [Validação e criação avulsa](../../internal/modules/finance/http.go#L637) · [Recálculo no Go](../../internal/modules/finance/reversal.go#L358)

**Aceite.** Omitir a estimativa se a completude da lista não puder ser confirmada. Com o contrato atual, é possível omiti-la quando a resposta atinge o limite de 100 linhas. Manter a confirmação explícita sujeita à validação do servidor. O teste deve cobrir a 101ª parcela paga com valor zero e garantir ausência da projeção. Se a API vier a informar a completude da lista, a UI pode aproveitar essa informação para calcular a projeção com 100 parcelas ou mais.

## Ressalvas encerradas

- **R2 (P3).** A nota de `erp.finance.payments` contém “permissão”, “própria” e “diálogo”. [Manifesto de cobertura](../design/help-coverage.json#L191)
- **R3 (P3).** Em relação a `64de790`, Pagamentos avançou de 3 para 4 e o índice de 44 para 45. Conferidos Estorno v2, Parcelas v7, Contas a Receber v3, Contas a Pagar v8 e RBAC v10.

## Gates locais

Trechos literais dos comandos executados em `web/staging/app`. O hash do Select no build coincide com o valor do `style-src` no Caddyfile de staging. O `git diff --check` emitiu avisos de normalização LF/CRLF e retornou zero.

```text
> npm run test:ui -- tests/payments-panel.test.jsx -t "truncated at 100" --reporter=verbose
 ✓ tests/payments-panel.test.jsx > omits the projection when the installment list is truncated at 100 392ms
 Test Files  1 passed (1)
      Tests  1 passed | 28 skipped (29)
exit=0

> npm test -- --maxWorkers=2
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
# tests 70
# pass 70
# fail 0
 Test Files  36 passed (36)
      Tests  412 passed (412)
   Duration  146.94s (tests 34%, environment 33%, import 17%, transform 8%, setup 8%)
exit=0

> npm run build
financeiro       75.5     90.0     14.5
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
entry: app-XWKIF7WV.js / app-bc81a9f0bb36.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK
exit=0

> npm run help:check
HELP_OK: 37 páginas, índice 4795 bytes gzip, desktop validado pelo manifesto.
exit=0

> node --test ../client-api.test.mjs
# tests 67
# pass 67
# fail 0
exit=0

> node --test ../../control-plane/tests/caddy-finance-allowlist.test.mjs
# tests 42
# pass 42
# fail 0
exit=0

> git diff --check
warning: in the working copy of 'docs/userguide/index-version.txt', LF will be replaced by CRLF the next time Git touches it
exit=0
```

## Evidência pendente

Navegador real, smoke do artefato em HML e ausência da nota nos logs publicados continuam pendentes. Nenhum commit, push ou publicação foi realizado neste reteste.

## Recheck de R1

**R1 encerrada no working tree sobre `64de790`.**

O diálogo agora omite a estimativa quando recebe 100 parcelas ou mais, pois a rota limita a lista a 100 linhas e não informa se há outras. A UI mostra “Estimativa de saldo e situação indisponível”. Após a leitura, a confirmação com motivo válido pode ser enviada ao servidor mesmo sem a prévia. O efeito no limite é conservador e também se aplica a títulos com exatamente 100 parcelas. [Estimativa](../../web/staging/app/src/modules/financeiro/PaymentReversalDialog.jsx#L19) · [Confirmação](../../web/staging/app/src/modules/financeiro/PaymentReversalDialog.jsx#L88) · [Testes do diálogo](../../web/staging/app/tests/payments-panel.test.jsx#L249)

A sonda independente carregou a função do working tree em Node e comparou o resultado com a mesma função sem a nova guarda, em memória. Simulou a 101ª parcela paga omitida, de R$ 1,00 ou R$ 0,00, e verificou a projeção para uma lista completa de 99 parcelas. Saída literal:

```text
hidden=positive rows=100/101 previous=omitted current=omitted full_list=partially_paid
hidden=zero rows=100/101 previous=open current=omitted full_list=partially_paid
rows=99/99 current=open title_balance_cents=9900
exit=0
```

Os dois testes de interface confirmaram o aviso de indisponibilidade e a ausência da projeção e de “Em aberto”.

```text
> npm run test:ui -- tests/payments-panel.test.jsx -t "outside the 100 returned" --reporter=verbose
 ✓ tests/payments-panel.test.jsx > omits the projection when a paid installment of 100n cents is outside the 100 returned 453ms
 ✓ tests/payments-panel.test.jsx > omits the projection when a paid installment of 0n cents is outside the 100 returned 127ms
 Test Files  1 passed (1)
      Tests  2 passed | 28 skipped (30)
exit=0
```

### Gates finais

```text
> npm test -- --maxWorkers=2
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
# tests 70
# pass 70
# fail 0
 Test Files  36 passed (36)
      Tests  413 passed (413)
   Duration  145.98s (tests 34%, environment 33%, import 17%, setup 8%, transform 8%)
exit=0

> npm run build
financeiro       75.5     90.0     14.5
CSS compartilhado: 9.1 KB / teto 11.0 KB (folga 1.9 KB)
entry: app-HKBHQM5O.js / app-bc81a9f0bb36.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK
exit=0

> npm run help:check
HELP_OK: 37 páginas, índice 4795 bytes gzip, desktop validado pelo manifesto.
exit=0

> node --test ../client-api.test.mjs
# tests 67
# pass 67
# fail 0
exit=0

> node --test ../../control-plane/tests/caddy-finance-allowlist.test.mjs
# tests 42
# pass 42
# fail 0
exit=0

> git diff --check
warning: in the working copy of 'docs/userguide/index-version.txt', LF will be replaced by CRLF the next time Git touches it
exit=0
```

O último comando retornou zero com avisos de normalização LF/CRLF. Permanecem pendentes o smoke em navegador real e HML e a verificação da ausência da nota nos logs publicados. Sem commit, push ou publicação neste recheck.
