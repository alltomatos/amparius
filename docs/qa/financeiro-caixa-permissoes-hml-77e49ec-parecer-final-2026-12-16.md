# Parecer final de HML — Caixa e seletor de empresa (77e49ec)

**Veredito: aprovado para fechar os cartões da correção web, com ressalvas P2/P3.** A publicação corresponde ao commit revisado e a homologação cobre os dois defeitos. Nenhuma correção funcional é obrigatória para fechar. O pacote de evidências deve ser registrado com os dados pessoais minimizados. A falha do comando padrão de testes permanece aberta como P2 e o fechamento se apoia no gate local reproduzido com limite de workers.

## Correspondência entre revisão, commit e publicação

- Em 16/12/2026, `HEAD`, `origin/main` local e `refs/heads/main` no remoto apontavam para `77e49eca14d4b7f3da2a18e2ce823c9c58a5b5e8`. O commit contém os mesmos 12 caminhos web cobertos pelo [parecer do diff](financeiro-caixa-permissoes-diff-parecer-2026-12-15.md), mais o próprio parecer. Conferi a lógica de gate por `effectivePermissions`, a separação entre erro de carga e erro de troca, os catálogos e os testes alterados. O parecer anterior não registra um hash do diff pré-commit. A comparação com aquela revisão é de escopo e comportamento. `git diff --check 77e49ec^ 77e49ec` passou.
- Nenhum arquivo de backend, fiscal, migração ou Caddy no commit. A versão da API `c5dd300` e o rollback via `app.previous` (`app-VZYXQ22T.js`) constam do relato de publicação. A versão em execução da API e o conteúdo do diretório de rollback ficaram sem inspeção direta nesta rodada.
- O HTML público de HML apontava para os dois arquivos abaixo. Baixei os dois e comparei nome, tamanho e SHA-256 com os artefatos do build local do commit. Ambos coincidiram.

```text
app-MPAPOXCX.js         16033 e4be50816b6afcc494f29e22829c3b82f2deaa012e8ba77981ae00ab43b3e587
app-7592d58e95d5.css    45366 7592d58e95d5d7e758128d96fa282d17c76fbeb92e3960a0fc4d9a6a3e62991f
```

## Suficiência da homologação

- **Caixa com escrita via grupo.** O [relatório HML](hml-web-77e49ec-caixa-tenant-2026-12-16.md) relata abertura efetiva de R$ 15,00 com `finance:write` sem papel legado. Os prints t03 e t04 registram a abertura e a persistência após F5. A mesma conta, sem `context:read`, recebeu um único 403 na carga de empresas e exibiu o alerta de carga, sem alerta de troca. Status e contagem HTTP vêm do Testador.
- **Owner e perfil de leitura.** t05–t06 registram o seletor e o Caixa do owner. Para o perfil com duas empresas, t07–t10 e o relato registram ida e volta, novas consultas do Caixa com 200, empresa ativa preservada após F5 e ações de abertura desabilitadas conforme `finance:write`. As dez capturas citadas estão presentes.
- O Testador relatou zero eventos de erro JS e CSP capturados pelos listeners e verificou a rede. O console direto, os cenários autenticados em nova execução pelo Analista, erros transitórios em HML e escritas de movimento/fechamento em HML ficam fora da prova desta rodada. O smoke e os testes locais sustentam o aceite do escopo publicado.

## Pendências e cartões sugeridos

| Prioridade | Pendência | Encaminhamento e aceite |
| --- | --- | --- |
| P2 | `npm test` padrão instável sob paralelismo. Os dois hooks fora deste diff voltaram a estourar 10 s. O CI/CD informa falhas também com aumento dos timeouts sem limitar workers. | Card de infraestrutura de testes. Versionar uma configuração que faça o comando padrão passar duas vezes em sequência, com todos os testes executados. Medir hooks e concorrência. Registrar a causa e o comando reproduzível. |
| P2 | Bundle `home-app` com 40.987/41.000 B gzip, folga de 13 B. | Card de bundle. Recuperar folga medida no relatório do build sob o teto atual e correlacionar o resultado ao artefato publicado. |
| P3 | Falha transitória de carga pede nova tentativa, mas o seletor fica oculto e a recuperação depende de recarregar a página. | Card de recuperação do seletor. Oferecer “Tentar novamente” para falha transitória, preservar a empresa ativa visível e manter 403 persistente sem loop. Validar teclado e foco. |
| P3 | `isLoadDenied` aceita 403, `PERMISSION_DENIED` e sufixo `NO_PERMISSION`. O contrato da rota usa 403 `PERMISSION_DENIED` e o fallback do cliente preserva a classificação por status. | Agrupar no card do seletor. Alinhar ou documentar o mapeamento e testar 403 com e sem corpo, 401, rede/offline e 503 pelo cliente HTTP. Testar resposta tardia após desmontagem/troca de controller e recuperação sem duplicar alertas. |
| P3 | Cobertura do Caixa ainda parcial para negação real de escrita e restore. | Card de testes do Caixa. Afirmar bloqueio de movimento e fechamento em leitura, ausência de diálogo de escrita, 403 `PERMISSION_DENIED` nos diálogos e restauração de `finance:write` após refresh. Os testes existentes cobrem a mensagem unitária e erros de operador em movimento/fechamento. |
| P3 | E-mail some após F5 nos três perfis segundo o Testador. O código explica o sintoma: login interativo usa o e-mail digitado, restore lê `currentUser()?.email` e `sessionResponse` omite o campo. Esses caminhos já existiam no pai de `77e49ec`. | Card de sessão/cabeçalho. Definir apresentação consistente em login, F5 e troca. Se o e-mail for mantido, documentar sua origem no contrato e testar sem persistir novo dado pessoal no navegador. |
| P3 | Listas de Caixa aparentemente idênticas nas duas empresas. O escopo financeiro do perfil HML e os IDs da resposta não foram registrados. | Card de verificação do escopo. Comparar IDs e empresas dos pontos com perfil global, restrito A+B e restrito a uma empresa, usando dados distintos por CNPJ. A lista pode repetir no global e no restrito A+B. Se forem provadas sessões de CNPJ fora do escopo restrito ou de outro tenant, reclassificar como P1. |
| P3 | Console direto e ampliação do smoke. O SHA-256 dos dois artefatos já foi fechado neste parecer. | Incluir console direto e cenário transitório na próxima rodada do seletor. Registrar no runbook que a sessão de R$ 15,00 ficou aberta como fixture HML. |

O [contrato do Caixa v2](../contracts/finance-cash-sessions-v2.md) define escopo global por tenant e, no modo restrito, pela lista de CNPJs autorizados. `ListCashSessionPage` filtra pelo tenant e, em escopo restrito, pela empresa do ponto. A empresa ativa não é filtro exclusivo. `TestCashScopeHTTPPostgres` cobre restrito B, restrito A+B e global no código. A [homologação da #271 de 15/12](hml-parcelas-271-c5dd300-2026-12-15.md) registra o mesmo perfil com escopo global. Isso torna a lista repetida compatível com o contrato. O escopo efetivo e os IDs no smoke de 16/12 ainda precisam de comprovação para encerrar a investigação.

## Arquivos para os commits de evidência

1. **Hotfix web `77e49ec`.** Este parecer, `docs/qa/hml-web-77e49ec-caixa-tenant-2026-12-16.md` e os 10 PNGs `t01` a `t10` de `docs/qa/evidencias/77e49ec/`. Acrescentar ao [runbook de publicação](../operations/hml-caixa-publicacao.md) uma entrada com versão web, hash, referência da API e rollback conforme relato, gates e link para o smoke. O parecer de diff do dia 15 já está em `77e49ec`. PRD, DER, ADR e guia de usuário não precisam de revisão para esta correção.
2. **Remediação #326 / `6983951`, em commit separado.** Incluir `docs/qa/hml-remediacao-326-6983951-2026-12-15.md`, `docs/qa/evidencias/326-remediacao-6983951/evidencias-tecnicas.md` e os **15 PNGs** `e01`, `e01b` e `e02`–`e14`, todos presentes e ainda não rastreados. O manifesto de IDs já está em `8935c24` e o runbook §7.28 em `0ee5a58`. Vincular a este parecer a ressalva web que o smoke posterior encerrou.
3. Antes de versionar as evidências, mascarar nomes/e-mails pessoais desnecessários, preservando rótulos, estados e valores de fixtures que sustentam o aceite. Parte das capturas contém identificação de operador e a nota técnica antiga identifica o titular da conta. Remover a referência ao caminho local de credencial no parecer da remediação. Oito PNGs avulsos da F1, quatro PNGs da #295 e os demais arquivos locais ficam fora dos dois commits. As 16 capturas oficiais da F1 já estão rastreadas com prefixo `t`.

## Gates locais reexecutados

Em `web/staging/app`:

```text
npm test
check-ui-imports: 7 arquivo(s) em src/components/ui, nenhum import proibido.
# tests 70
# pass 70
# fail 0
HookTimeoutError: Hook timed out in 10000ms.
HookTimeoutError: Hook timed out in 10000ms.
Test Files  2 failed | 35 passed (37)
     Tests  352 passed | 80 skipped (432)
npm test exit=1

npm run build
entry: app-MPAPOXCX.js / app-7592d58e95d5.css
Gate de bundle: OK
Build exit=0

npm run help:check
HELP_OK: 37 páginas, índice 4827 bytes gzip, desktop validado pelo manifesto.
HELP exit=0

npx --no-install vitest run --hookTimeout=60000 --testTimeout=90000 --maxWorkers=2
Test Files  37 passed (37)
     Tests  432 passed (432)
  Duration  157.75s (tests 34%, environment 33%, import 17%, setup 8%, transform 8%)
Vitest exit=0
```

Os timeouts envolveram `payments-panel.test.jsx` e `title-detail.test.jsx`. As cifras diferem da rodada do CI/CD, que registrou seis arquivos/testes com falha no padrão, quatro testes em três arquivos com timeouts ampliados e 432/432 quando limitou a dois workers. Em `web/staging`, `node --test client-api.test.mjs client-api-tenant-scope.test.mjs` retornou `# tests 71`, `# pass 71`, `# fail 0`.
