# Parecer da #260 — Configurações > Empresa — 85b68e8

**REPROVADO para merge.** A troca de contexto pode enviar o cadastro de filial para uma empresa diferente da exibida. A jornada obrigatória também perde a orientação em dois estados de sessão. Revisei o head `85b68e86c1842897e16768c48a5fc779fef7ad12` sobre `3424f10`, em worktree isolado. O diff tem os 15 arquivos previstos.

## P1 — Empresa exibida e destino do cadastro divergem

Em [CompanySettings.jsx](../../web/staging/app/src/modules/configuracoes/CompanySettings.jsx#L340), o efeito que carrega o cartão depende de `ctx` e `status` e não acompanha a troca de `companyId`. O formulário lê o `companyId` atual e dá preferência a `created.companyId` quando presente. Em teste com API simulada e duas empresas na mesma sessão, a tela manteve “Matriz A” depois de mudar para B e o POST foi para B. Isso pode gravar a filial no alvo incorreto quando o usuário tem permissão em ambos e a API aceita o documento. O teste confirma o destino do POST no cliente, sem verificar persistência real.

**Aceite:** cartão, validação e POST usam o mesmo alvo confirmado. Na troca A→B, cancelar carregamentos antigos, limpar dados e resultados de A e desabilitar o envio até confirmar B. Cobrir troca com resposta fora de ordem e com `created` preenchido.

## P2 — Orientação obrigatória e recuperação da sessão

- **Sessão restrita sem permissão de Empresa.** A rota continua presa em Empresa, mas [o módulo de Configurações](../../web/staging/app/src/modules/configuracoes/index.jsx) cai no painel “Navegação”, sem aviso. Com somente `identity.company:read`, o teste existente confirma a orientação ao administrador. Com somente `identity.company:write`, o cliente tenta ler o status, cuja API exige `identity.company:read`, e falha fechada no 403. **Aceite:** perfil sem permissão vê orientação de contatar o administrador na rota obrigatória, sem formulário nem chamadas de dados de Empresa.
- **Matriz salva, sessão ainda restrita.** No componente recém-montado, `hasCompany: true` com `companyId: null` mostra “Ativa”, sem botão para atualizar e sem tentar refresh. A recuperação disponível no formulário original após falha de refresh depende de estado local. O teste cobre esse estado no componente. Em F5 online, o boot pode promover a sessão pelo refresh silencioso. **Aceite:** para sessão restrita com matriz já apta, expor atualização da sessão sem novo POST de matriz, inclusive após remontagem. Se a sessão seguir restrita após refresh, manter orientação apropriada.
- **Situação confundida com escopo.** [O cartão](../../web/staging/app/src/modules/configuracoes/CompanySettings.jsx#L312) usa “Ativa” fixo e seleciona a empresa da sessão. [O backend](../../internal/modules/controlplane/http.go#L580) entrega o status da empresa. `hasCompany` informa se o tenant tem matriz apta, e a empresa selecionada pode ter outro status. O teste reproduziu `suspended` exibido como “Ativa”. **Aceite:** exibir o status do registro confirmado e distinguir empresa selecionada de matriz. Sem metadados retornados, usar estado indisponível.

## P3 — Navegação, acessibilidade e orçamento

- Deep link restrito passou no teste original. Hash desconhecido e evento simulado de retorno voltaram a Empresa. O bloqueio usa o estado da sessão. Alterar só a rota não muda as permissões. A API segue como limite de autorização. Falha de `visible-modules` limpa os códigos e mantém a navegação operacional fechada, por leitura de [AuthenticatedApp.jsx](../../web/staging/app/src/AuthenticatedApp.jsx#L251). O erro não ganha aviso próprio na aba Empresa. Resposta de status malformada é tratada como `hasCompany: false`. Vale explicitar estado de erro de consulta em ambos os casos.
- O foco volta ao CNPJ inválido e o formulário tem rótulos. O teste constatou ausência de `aria-invalid` e associação da mensagem com o campo. Associar a mensagem e testar foco na entrada da rota obrigatória por teclado. Leitor de tela permanece sem verificação.
- Erros de domínio passam pelo mapeamento de mensagens localizadas. O texto interno do servidor não é exibido pelo formulário. Erro genérico pode mostrar diagnóstico `HTTP_<status>`. A leitura persistida recebe CNPJ mascarado da API. A confirmação local de criação formata o CNPJ recém-digitado com todos os dígitos, aspecto a alinhar caso a máscara esperada seja de privacidade também nessa confirmação. As mensagens da tela estão em pt-BR e a tradução restante fica como débito previsto.
- Folgas medidas em gzip de **52 bytes** no app e **149 bytes** no home-app. Ambos passam no orçamento e a folga, por si só, não bloqueia. O hash CSP Select é igual ao do Caddyfile da base. A validação do hash no build não prova o comportamento da política em navegador.
- A ausência de lista de filiais fica na fatia de API acordada. Após recarga, a validação de raiz da filial fica com o servidor, conforme decisão já tomada.

## Comandos e saídas

No worktree isolado, com `npm ci` na raiz de `web/staging/app` (378 pacotes).

```text
node --test web/staging/*.test.mjs
# tests 137
# pass 137
# fail 0
# skipped 0

npm test
# tests 70
# pass 70
# fail 0
# skipped 0
 Test Files  28 passed (28)
      Tests  283 passed (283)
   Duration  120.39s

npm run build
app              29.9     30.0      0.1
home-app         40.9     41.0      0.1
ativacao         32.2     33.0      0.8
ajuda             3.9      6.0      2.1
financeiro       88.5     90.0      1.5
CSS compartilhado: 9.0 KB / teto 11.0 KB (folga 2.0 KB)
entry: app-BEWBANXE.js / app-7e6cdd90b18b.css
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK

npm run help:check
HELP_OK: 31 páginas, índice 3928 bytes gzip, desktop validado pelo manifesto.

git diff --check 3424f10..85b68e8
[sem saída, exit 0]
```

Acrescentei sete sondagens temporárias a `tests/company-settings.test.jsx` e `tests/app-company-gate.test.jsx` para verificar também os casos que a suíte da entrega não cobre. Os arquivos foram restaurados em seguida. “Passed” abaixo confirma inclusive a reprodução dos defeitos, pois as sondagens buscaram o comportamento atual.

```text
npm exec -- vitest run --reporter=verbose tests/company-settings.test.jsx tests/app-company-gate.test.jsx
QA sessão sem read/write: hash de Empresa, painel Navegação, sem aviso
QA hash desconhecido e hashchange de retorno: mantidos na Empresa
QA remount: restrita, matriz apta no servidor, botão ausente, refresh=0
QA empresa com status suspended apresentada como Ativa
QA corpo diferente: nova chave; duplo clique pendente: apenas uma escrita adicional
QA CNPJ inválido: foco correto, sem aria-invalid ou aria-describedby
QA troca A→B: tela mantém Matriz A e envia cadastro da filial para B

 Test Files  2 passed (2)
      Tests  23 passed (23)
   Duration  16.45s
```

A suíte original confirma a reutilização da chave no retry, a tentativa de promoção e a recuperação no formulário ainda montado. Permanecem sem verificação independente as nove mutações relatadas, F5 e Voltar em navegador real, promoção com API real, persistência do cadastro de filial e a jornada em hml. O gate de revisão é local. A publicação em hml segue vinculada à #286 e ao saneamento.
