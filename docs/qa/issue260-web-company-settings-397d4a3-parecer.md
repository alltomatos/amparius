# Reteste da #260 — Configurações > Empresa — 397d4a3

**REPROVADO para merge.** O P1 anterior de exibir A e enviar filial para B foi fechado nos cenários reexecutados. Ficou um P2 bloqueante no critério explícito de evitar confirmação de sucesso quando o refresh retorna empresa divergente.

Revisei `397d4a3e923d38ffa79bb4cd62b7ce74fd18dd85` sobre `85b68e8` em worktree isolado. O commit altera oito arquivos de frontend. A publicação em hml depende da #286 e do saneamento.

## P2 — Promoção confirma uma empresa diferente da recém-cadastrada

Com API simulada, o cadastro da matriz respondeu `201 { companyId: "A" }`. O refresh seguinte retornou uma sessão para B. A tela chamou `onPromoted("B")`, mostrou Empresa B e anunciou “Sessão atualizada: os módulos foram liberados.” Nenhum POST de filial foi enviado. A escrita da matriz e a confirmação da sessão ficaram associadas a empresas diferentes.

[CompanySettings.jsx](../../web/staging/app/src/modules/configuracoes/CompanySettings.jsx#L361) testa apenas a presença de um `companyId` no refresh e contabiliza progresso com base no ID devolvido. A função que recebe o resultado do cadastro tem o ID esperado. [O backend](../../internal/modules/identity/login_service.go#L423) promove automaticamente uma sessão sem empresa quando há exatamente um vínculo, e o cadastro normalmente vincula o gestor à matriz criada. A divergência foi induzida apenas na resposta simulada. Sua ocorrência na jornada real permanece aberta.

**Aceite:** após 201, preservar a confirmação da matriz A e comparar A ao ID do refresh antes de anunciar sucesso ou chamar o callback de promoção do cadastro. Se vier B ou empresa ausente, orientar recuperação sem repetir o POST. Na recuperação após remontagem, quando o status só oferece `hasCompany`, validar o contexto antes de dar a promoção como concluída. Cobrir A→A, A→B e A→sem empresa com asserções sobre aviso, callback e número de escritas.

## Sete sondagens do parecer anterior

| Cenário | Resultado |
| --- | --- |
| Matriz apta e sessão restrita após remontagem | O botão reaparece e a tentativa seguinte atualiza a sessão sem repetir POST. |
| Suspensa | “Suspensa”, sob “Empresa selecionada”. |
| Corpo alterado e duplo clique | A edição usa outra chave. O duplo clique enquanto pendente gera um envio. O retry do mesmo corpo mantém a chave no teste da entrega. |
| CNPJ inválido | Foco no campo, `aria-invalid="true"` e descrição acessível com a mensagem. |
| A→B com matriz criada e leitura atrasada | Formulário some até confirmar B. A resposta atrasada de A é descartada e a filial vai somente para B confirmada. |
| Sessão restrita sem read nem write | Exibe instrução de procurar um administrador. Somente write também recebe orientação, sem formulário nem leitura de Empresa. Teste inclui falha de módulos e navegação por teclado. |
| Hash desconhecido e retorno simulado | O bloqueio mantém Empresa nos dois casos. |

Status malformado falha fechado no teste da entrega. F5, Voltar e foco em navegador real continuam sem verificação.

## Novas sondagens

- **A→B→A:** descartei as duas respostas fora de ordem. O formulário só voltou com a terceira leitura, e houve um único POST para A confirmada.
- **POST pendente durante A→B:** o cliente abortou o pedido de A e ignorou o 201 atrasado. B recebeu formulário limpo e nenhum aviso de filial cadastrada. O cancelamento HTTP observado no cliente não prova cancelamento de uma transação já iniciada no servidor.
- **Empresa removida entre leitura e envio:** 404 simulado com `COMPANY_NOT_FOUND` mostrou orientação de atualizar a página, sem sucesso. A corrida com remoção real permanece sem verificação.
- **Refresh divergente:** a filial permaneceu sem envio e o aviso indevido foi de **sessão liberada**, conforme P2.
- **Status desconhecido ou ausente:** “Indisponível” em ambos, sem exibir “Ativa”.

## Evidência local

Trechos da saída executada em `397d4a3`. Rodei o harness na raiz e os comandos npm em `web/staging/app`.

```text
node --test web/staging/*.test.mjs
# tests 137
# pass 137
# fail 0
# skipped 0

npm ci
added 378 packages in 57s

npm test
# tests 70
# pass 70
# fail 0
# skipped 0
 Test Files  28 passed (28)
      Tests  288 passed (288)
   Duration  123.06s (import 45%, transform 29%, environment 14%, tests 7%, setup 4%)

npm run build
=== bundle por fluxo (gzip, KB decimal = bytes/1000) ===
fluxo              JS     teto    folga
app              29.9     30.0      0.1
home-app         40.9     41.0      0.1
ativacao         32.2     33.0      0.8
ajuda             3.9      6.0      2.1
financeiro       88.5     90.0      1.5
CSS compartilhado: 9.0 KB / teto 11.0 KB (folga 2.0 KB)
entry: app-LP7YVJKH.js / app-7e6cdd90b18b.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)

Gate de bundle: OK

npm run help:check
HELP_OK: 31 páginas, índice 3928 bytes gzip, desktop validado pelo manifesto.

git diff --check 85b68e8..397d4a3
[sem saída, exit 0]
```

O relatório de build mediu app em 29.947/30.000 bytes e home-app em 40.904/41.000 bytes. As folgas são 53 e 96 bytes. O hash Select confere com o Caddyfile e `npm ls react react-dom` ficou vazio.

Copiei os dois testes originais para arquivos temporários fora do glob da suíte, acrescentei oito casos e rodei a configuração local com esse glob específico. O caso divergente passou porque a asserção buscou reproduzir o defeito atual. Os arquivos temporários foram removidos.

```text
npm exec -- vitest run --config vitest.qa.config.js --reporter=verbose
QA A→B→A: duas leituras abortadas, nenhum envio antes da terceira; único POST para A confirmada
QA troca durante POST: resposta 201 de A ignorada em B; POST original para A
QA remoção: POST gerou 404 orientado, sem sucesso
QA promoção divergente: 201 da matriz A, refresh para B, onPromoted(B) e aviso de sessão liberada; nenhum POST de filial
QA situação desconhecida/ausente => Indisponível
QA situação desconhecida/ausente => Indisponível
QA corpo editado: chave nova; duplo clique: um único envio adicional
QA hash desconhecido e retorno: rota de Empresa mantida
 Test Files  2 passed (2)
      Tests  29 passed (29)
   Duration  73.42s (transform 45%, import 33%, tests 12%, environment 7%, setup 3%)
```

O gate usado foi local. Persistência com backend real sob concorrência, F5 e Voltar reais e a jornada em hml permanecem pendentes.