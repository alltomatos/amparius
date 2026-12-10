# Parecer do PR #257 · Reenvio de convite com vínculos globais

**APROVADO COM RESSALVAS.** O [PR #257](https://github.com/alltomatos/amparius/pull/257) atende ao recorte do cartão `fsN4MZ3A` como regra de interface. Os gates locais passaram e as duas mutações foram detectadas. Base `36666e0188f0416b04dba66f453a7acb731e4a2b`, head `f540f6572552d738dff84938d7304df2218bf10b`.

## Critérios verificados

- **Só vínculos “Todo o tenant”.** Para usuário pendente, o detalhe bem-sucedido com todos os `companyId` nulos ou ausentes bloqueia o botão. O motivo é visível e associado por `aria-describedby`. O botão recebe foco e `aria-disabled="true"`. Os casos em pt-BR e es-419 verificam clique e Enter, sem diálogo ou POST. [Implementação](../../web/staging/app/src/modules/configuracoes/AccessAdmin.jsx#L665) · [testes](../../web/staging/app/tests/access-lifecycle.test.jsx#L88)
- **Regras adjacentes.** A lista vazia mantém o bloqueio do #255 em ambos os idiomas. Um vínculo global acompanhado de outro com empresa libera a confirmação. Com HTTP 403 no detalhe, a confirmação abre. O caso de vínculo com empresa também verifica o POST autorizado pelo fluxo. [Testes](../../web/staging/app/tests/access-lifecycle.test.jsx#L69)
- **Criação e gestão.** O teste existente seleciona dois grupos e verifica o corpo do POST com um vínculo de empresa e um global. O formulário de criação de grupo envia código e nome. O convite fica no fluxo de usuário. A revisão estática da API confirma ausência de mínimo de grupos em `POST /v1/identity/users`. Há teste de integração existente para usuário sem grupo, consultado no código. [Teste de dois grupos](../../web/staging/app/tests/access-admin.test.jsx#L686) · [API](../../internal/modules/identity/user_admin.go#L92) · [teste de integração](../../internal/modules/identity/rbac04a_user_detail_test.go#L69)
- **Escopo.** Quatro arquivos, 40 adições e cinco remoções: `AccessAdmin.jsx`, dois catálogos e `access-lifecycle.test.jsx`. Catálogos com 143 chaves em cada idioma, paridade de parâmetros aprovada e uma única chave nova, `access.resend_tenant_only`. Os valores anteriores conferem com a base. `git diff --check` passou. O diff fica restrito ao client, catálogos e testes.

## Saídas locais

Checkout isolado no Windows, Node 22.22.3, npm 10.9.8. A instalação com `npm ci --no-audit --no-fund` adicionou 378 pacotes. A base e o head usaram a mesma instalação, com manifesto e lockfile idênticos.

```text
node --test web/staging/*.test.mjs
# tests 137
# pass 137
# fail 0
# skipped 0

cd web/staging/app
npm test  # rodadas 1, 2 e 3, cada uma com exit 0
# tests 62
# pass 62
# fail 0
Test Files  26 passed (26)
     Tests  267 passed (267)

npm run build  # head e base, ambos com exit 0
app              29.9     30.0      0.1
home-app         40.7     41.0      0.3
financeiro       88.6     90.0      1.4
CSP Select: sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk= (@radix-ui/react-select@2.4.1)
Gate de bundle: OK
# head: app-NRQPJOTQ.js / app-b276f4471d1d.css
# base: app-IRMQ5AMO.js / app-b276f4471d1d.css

npm run help:check
HELP_OK: 31 páginas, índice 3927 bytes gzip, desktop validado pelo manifesto.
```

O `bundle-report.json` mediu `home-app` em 40.682 → 40.685 de 41.000 bytes gzip, com 315 bytes disponíveis. O `app` ficou em 29.937 → 29.939 de 30.000 bytes, com 61 bytes disponíveis. O Financeiro ficou em 88.559 de 90.000 bytes nas duas versões. O hash CSP calculado coincide na base e no head.

**Flakiness.** As três rodadas completas no head passaram na configuração padrão. As três falhas de sessão relatadas na execução inicial sobre a base ficaram sem reprodução e sem causa comprovada. O tamanho gzip do índice reportado no PR é 3.925 bytes. O resultado medido aqui foi 3.927, com `HELP_OK`.

## Mutações

Comando dentro de `web/staging/app`: `node node_modules/vitest/vitest.mjs run tests/access-lifecycle.test.jsx`. Cada mutação alterou apenas a condição de vínculos globais. Restaurei os bytes originais e conferi `git diff --exit-code` após cada execução.

```text
baseline exit=0
Test Files  1 passed (1)
     Tests  23 passed (23)

M1: desativar o ramo de bloqueio por vínculos exclusivamente globais
exit=1
FAIL  bloqueia o reenvio com vínculos exclusivamente globais em pt-BR
FAIL  bloqueia o reenvio com vínculos exclusivamente globais em es-419
Tests  2 failed | 21 passed (23)

M2: negar o predicado every, preservando a lista vazia e o detalhe indisponível
exit=1
FAIL  Reenviar convite exige confirmação, restaura foco no Escape e envia o contrato
FAIL  bloqueia o reenvio com vínculos exclusivamente globais em pt-BR
FAIL  bloqueia o reenvio com vínculos exclusivamente globais em es-419
FAIL  permite abrir a confirmação quando existe vínculo com empresa
FAIL  reenvia o convite do pendente que tem grupo
FAIL  Reenviar convite informa a causa do conflito
Tests  6 failed | 17 passed (23)

restaurado em f540f65, exit=0
Test Files  1 passed (1)
     Tests  23 passed (23)
```

## Ressalvas e próximos passos

- **P1/P2 de aceite.** Nenhum identificado no recorte solicitado.
- **P3 · Reenvio e elegibilidade de ativação.** O bloqueio usa os vínculos de grupo. A ativação verifica `identity.user_company` e permissão efetiva. A migration 0065 permite mudar um vínculo para global e não remove a empresa já cadastrada. Pela leitura do código, um pendente com empresa direta e permissão efetiva pode ficar com o reenvio bloqueado mesmo tendo condições de ativar. Validar esse estado em base descartável antes de extrapolar a justificativa da regra para contas legadas ou editadas. [Migration](../../migrations/0065_identity_user_group_company_link.sql#L36) · [ativação](../../internal/modules/identity/login_service.go#L515)
- **P3 · Gestão pelo grupo.** Hoje a edição do grupo permite editar nome e permissões. Os vínculos são administrados no detalhe do usuário ou na criação. Para atender à edição de membros pelo grupo, tratar em fatia própria. Aceite: gestor autorizado abre um grupo com zero membros, adiciona usuário existente, confere o vínculo no detalhe do usuário e consegue remover o último membro. Convite segue como ação do usuário. [Detalhe do grupo](../../web/staging/app/src/modules/configuracoes/AccessAdmin.jsx#L245) · [gestão de vínculos](../../web/staging/app/src/modules/configuracoes/AccessAdmin.jsx#L518)
- **Documentação.** Atualizar os dois guias de reenvio para explicar o motivo, o desbloqueio após vincular à empresa e a disponibilidade em caso de falha na consulta. No contrato, registrar a pré-condição da interface junto da regra atual do endpoint. [Guia de convite](../userguide/erp-acessos-usuario-convidar.md#L65) · [guia de acessos](../userguide/administracao-acessos-rbac.md#L57) · [contrato](../contracts/identity-rbac-admin-v1.md#L271)

**Homologação pendente.** Usar usuários sintéticos para verificar foco por Tab e motivo nos dois idiomas, clique e Enter sem POST, bloqueio sem grupos, liberação após adicionar vínculo empresarial, detalhe com falha e criação com dois grupos persistidos. Incluir pendente com empresa direta e vínculos só globais. Leitor de tela, CSP aplicada pelo navegador, persistência PostgreSQL e ativação real permanecem fora da evidência desta revisão. Nenhum commit, merge ou deploy foi realizado.
