# Reteste da #260 — Configurações > Empresa — 1380628

**APROVADO COM RESSALVAS para merge.** O cenário bloqueante foi corrigido. Um refresh para B depois do cadastro da matriz A mantém a orientação de recuperação, sem mensagem de sucesso e sem executar `onPromoted`. Cada cenário de promoção abaixo enviou exatamente um POST da matriz. A publicação em hml segue condicionada à #286 e ao saneamento.

Revisei `1380628b3205c981f4914b5555260644cb64c27b` sobre `397d4a3` em worktree isolado. O commit tem dois arquivos alterados. Reexecutei a suíte da entrega e acrescentei cinco sondagens temporárias com as respostas HTTP e a sessão simuladas.

## Resultados por cenário

| Cenário | Resultado |
| --- | --- |
| Matriz A, refresh para B | Sem aviso de sucesso ou callback, inclusive após retry. Orientação visível. |
| Matriz A, refresh para A | Sucesso e um callback para A. |
| Matriz A, refresh sem empresa | Sem aviso de sucesso ou callback. Orientação visível e retry disponível. |
| Remontagem com `hasCompany: true` e sessão sem empresa | Mantém a orientação. Após retry, nem A nem B são anunciadas como matriz promovida, pois o status não fornece o ID esperado. |
| ID de A com metadados de B no payload de refresh | O cartão mantém os dados de A e a confirmação usa o ID de A. |
| Promoção lenta, seguida de nova tentativa | Enquanto o primeiro refresh está pendente, a tela oculta as ações de retry e cadastro. Após resposta restrita, um duplo clique em retry chamou `refreshNow` e o callback duas vezes com a mesma matriz A. |
| Falha de rede seguida de sucesso para A | Dois refreshes, uma confirmação para A. |
| Troca de empresa durante promoção | Com B ativa e resposta tardia para A, a tela não anuncia sucesso. O callback antigo ainda roda para A. |

## Ressalvas de merge

- **P3 — Retry duplicável.** Em [CompanySettings.jsx](../../web/staging/app/src/modules/configuracoes/CompanySettings.jsx#L361), o handler depende da renderização para tirar o botão da tela. O teste com dupla ativação registrou duas chamadas, além da primeira tentativa lenta. O gerenciador real de sessão compartilha a requisição quando duas tentativas de mesmo alvo se sobrepõem. A quantidade de requisições HTTP nesse cenário continua sem verificação. Critério de ajuste: uma tentativa e um callback por ação de recuperação, mesmo com dupla ativação.
- **P3 — Resposta tardia após troca de empresa.** O componente oculta a mensagem de sucesso quando a empresa ativa diverge, mas o callback segue condicionado só ao ID da resposta. No shell atual, o callback recarrega módulos e preferências usando a sessão vigente. O teste não mostrou troca de volta para A nem sucesso visível em B. Critério de ajuste: ignorar a conclusão se o contexto vigente já divergir do resultado. [Gerenciador de sessão](../../web/staging/auth-session.js#L166) · [Callback do shell](../../web/staging/app/src/AuthenticatedApp.jsx#L134).
- Após remontagem sem ID conhecido, a recuperação conserva o aviso mesmo se o retry retornar A. Esse comportamento atende ao critério conservador do reteste. O aviso orienta recarregar ou entrar novamente. A jornada com F5 e backend real permanece pendente.

## Comandos e saídas

Harness na raiz e comandos npm em `web/staging/app`. Trechos da saída:

```text
node --test web/staging/*.test.mjs
# tests 137
# pass 137
# fail 0
# skipped 0

npm ci
added 378 packages in 59s

npm test
# tests 70
# pass 70
# fail 0
# skipped 0
 Test Files  28 passed (28)
      Tests  291 passed (291)
   Duration  118.63s (import 46%, transform 30%, environment 13%, tests 7%, setup 4%)

npm run build
=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===
fluxo              JS     teto    folga
app              29.9     30.0      0.1
home-app         40.9     41.0      0.1
ativacao         32.2     33.0      0.8
ajuda             3.9      6.0      2.1
financeiro       88.5     90.0      1.5
CSS compartilhado: 9.0 KB / teto 11.0 KB (folga 2.0 KB)
entry: app-RLXJBWSM.js / app-7e6cdd90b18b.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)

Gate de bundle: OK

npm run help:check
HELP_OK: 31 páginas, índice 3928 bytes gzip, desktop validado pelo manifesto.

git diff --check 397d4a3..1380628
[sem saída, exit 0]
```

Folgas gzip de 52 bytes no app e 95 bytes no home-app. O hash coincide com o esperado pelo build. O gate foi local.

A primeira rodada focada teve 23 testes verdes e duas asserções falhas. A contagem do duplo clique expôs duas chamadas de retry. Na sondagem de troca em voo, a asserção inicial leu o callback antes da conclusão assíncrona. Na segunda rodada, aguardei o callback e confirmei as duas observações, mantendo a verificação de um único POST. O caso que reproduz cada ressalva passou porque registra o comportamento atual.

```text
npm exec -- vitest run --config vitest.qa.config.js --reporter=verbose
 ✓ qa-company-settings.test.jsx > preserva a matriz salva se o refresh devolve outra-empresa 567ms
 ✓ qa-company-settings.test.jsx > preserva a matriz salva se o refresh devolve null 607ms
 ✓ qa-company-settings.test.jsx > após remontar não confirma promoção sem o ID retornado pelo cadastro 586ms
QA metadados divergentes: cartão mantém A, nenhum nome de B; 1 POST
QA promoção lenta: 1 refresh inicial; duplo clique no retry: 2 refreshNow e 2 callbacks para A; 1 POST
QA falha de rede e retry: 2 refreshes, 1 callback para A, 1 POST
QA troca em voo: resposta tardia A com sessão já em B não mostra sucesso; callback antigo ainda dispara para A; 1 POST
QA remontagem: mesmo refresh de A mantém orientação porque o ID esperado se perdeu; 1 POST
 Test Files  1 passed (1)
      Tests  25 passed (25)
   Duration  18.01s (tests 72%, environment 18%, setup 5%, transform 4%, import 1%)
```

Os testes temporários ficaram fora do glob da suíte original e foram removidos após a execução. A integração das corridas com backend real e a jornada em hml permanecem sem verificação.