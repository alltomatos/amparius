# Reteste da #260 — Corridas na promoção da sessão — ccd1e6e

**APROVADO para merge.** As duas ressalvas do [parecer anterior](issue260-web-company-settings-1380628-parecer.md) foram fechadas nos testes com API simulada. A publicação exige validação da jornada com backend real e o saneamento previsto.

Revisei `ccd1e6ea7a3eb665beea62095500ec9dbe06f0a2` sobre `ddc4778`, em worktree isolado. O diff muda apenas [CompanySettings.jsx](../../web/staging/app/src/modules/configuracoes/CompanySettings.jsx) e seu teste. O componente mantém uma tentativa em voo, guarda a promoção concluída e valida tentativa e empresa atual ao receber a resposta. O descarte cobre também a desmontagem.

## Verificações

| Verificação | Resultado observado |
| --- | --- |
| Duplo clique no retry após refresh sem empresa | Um refresh de recuperação e uma chamada `onPromoted(A)`, com um único POST de matriz. |
| Retry após promoção confirmada | Acionar a referência antiga do botão não gerou refresh nem callback adicional. Total de um POST e um callback. |
| Resposta tardia de A com B ativa | Com matriz criada em estado local, um POST. Sem esse estado, zero POST. Nos dois casos, zero callbacks e nenhum anúncio de promoção ou erro antigo em B. |
| Limite de callback por cenário | Uma confirmação para a promoção válida, zero nos casos divergentes, restritos, de mudança antes da renderização e de desmontagem. |
| Regressões | A→A promove. A→B e A→sem empresa conservam a orientação e um único POST. Após remontar com sessão restrita e matriz apta, a orientação continua disponível e não anuncia sucesso sem o ID da matriz resultante do cadastro. |
| Mutações isoladas | Resultados e trechos da saída abaixo. |

A troca antes da renderização foi sondada alterando a sessão simulada antes de resolver a promessa de A. A sondagem de desmontagem resolveu a promessa da instância antiga depois de remontar a tela. As duas mantiveram zero callbacks e um único POST.

## Publicação

1. Integrar a correção aprovada e confirmar a API que inclui #286 e a migration 0072 no plano do ambiente.
2. Concluir o saneamento dos cadastros legados que impedem reconhecer matriz apta.
3. Fazer smoke com navegador e backend reais. Cobrir sessão restrita em pt-BR, cadastro da matriz e refresh, retry após falha, troca A→B com resposta pendente, F5 e filial na empresa ativa. Conferir CSP e os artefatos da versão servida.

O reteste de UI usou jsdom e API simulada. Navegador real, hml e backend real ficaram sem validação neste parecer.

## Evidência local

O catálogo de Empresa em pt-BR, os limites do bundle e o Caddyfile ficaram idênticos à base. Os testes verificaram as mensagens em pt-BR. O CSP Select no build corresponde ao hash fixado no Caddyfile. Folga de 53 bytes no app e 96 bytes no home-app.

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
      Tests  295 passed (295)
   Duration  125.59s

npm run build
=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===
fluxo              JS     teto    folga
app              29.9     30.0      0.1
home-app         40.9     41.0      0.1
ativacao         32.2     33.0      0.8
ajuda             3.9      6.0      2.1
financeiro       88.5     90.0      1.5
CSS compartilhado: 9.0 KB / teto 11.0 KB (folga 2.0 KB)
entry: app-J3XWHUGK.js / app-7e6cdd90b18b.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)

Gate de bundle: OK

npm run help:check
HELP_OK: 31 páginas, índice 3928 bytes gzip, desktop validado pelo manifesto.

git diff --check ddc4778..ccd1e6e
[exit 0, sem saída]
```

O teste focal usou cópia temporária da suíte de Empresa, com duas sondagens adicionais.

```text
npm exec -- vitest run --config vitest.qa-ccd.config.js --reporter=verbose
 ✓ qa-ccd-company.test.jsx > cadastra a matriz, promove a sessão e libera a filial sem novo login 704ms
 ✓ qa-ccd-company.test.jsx > preserva a matriz salva se o refresh devolve outra-empresa 544ms
 ✓ qa-ccd-company.test.jsx > preserva a matriz salva se o refresh devolve null 604ms
 ✓ qa-ccd-company.test.jsx > após remontar não confirma promoção sem o ID retornado pelo cadastro 548ms
 ✓ qa-ccd-company.test.jsx > duplo clique confirma a promoção de A uma vez 576ms
 ✓ qa-ccd-company.test.jsx > retry após sucesso confirma a promoção de A uma vez 581ms
 ✓ qa-ccd-company.test.jsx > ignora a resposta tardia de A com B ativa (created=true) 594ms
 ✓ qa-ccd-company.test.jsx > ignora a resposta tardia de A com B ativa (created=false) 40ms
QA sessão mudou antes do render: zero callbacks e um POST
QA instância desmontada: zero callbacks, um POST
      Tests  26 passed (26)
```

### Controles negativos

Cada rodada alterou apenas uma cópia do componente. O controle com o componente original passou nos seis casos selecionados. Na rodada M2 aguardei explicitamente a resposta de um eventual retry extra, para que o teste verificasse a duplicação do callback.

| Controle negativo | Resultado |
| --- | --- |
| M1 remove descarte por identidade da tentativa, geração e alvo | **4 falhas em 6.** Com estado local, o callback de A reapareceu em B. Sem estado local, reapareceu a mensagem de recuperação antiga. Mudança de sessão antes da renderização e desmontagem também voltaram a chamar o callback. |
| M2 libera a tentativa após o sucesso, mantendo descarte de geração e alvo | **1 falha.** O retry acionou duas chamadas `onPromoted(A)` após aguardar a resposta extra. |
| M3 permite nova tentativa enquanto ainda há refresh pendente | **1 falha em 6.** O duplo clique voltou a chamar refresh duas vezes no retry. |
| Componente da base `ddc4778` com os quatro testes da entrega | **4 falhas em 4.** Duplo clique repetiu o callback, retry após sucesso iniciou novo refresh e os dois cenários de resposta atrasada falharam. |

```text
npm exec -- vitest run --config vitest.qa-ccd.config.js --reporter=verbose -t <cenários>
Controle: 6 passed | 20 skipped (26), exit=0
M1: 4 failed | 2 passed | 20 skipped (26), exit=1
M1 com estado local: expected "vi.fn()" to be called +0 times, but got 1 times
M1 sem estado local: expected <p role="alert"></p> to be null
M2 com espera explícita: 1 failed | 25 skipped (26), exit=1
M2: expected [ [ 'company' ], [ 'company' ] ] to deeply equal [ [ 'company' ] ]
M3: 1 failed | 5 passed | 20 skipped (26), exit=1
M3: expected "vi.fn()" to be called 2 times, but got 3 times
Base ddc4778: 4 failed | 22 skipped (26), exit=1
```

A primeira captura do controle negativo parou quando o PowerShell tratou a saída de erro esperada do Vitest como erro do próprio script. Reexecutei registrando explicitamente o código de saída. As cópias temporárias foram removidas. A análise segue o gate local da equipe.
