# I18N-01C — publicação em homologação

A fatia `bf9bad9` da branch `feat/client-web-shadcn` recebeu PASS do Analista e foi publicada em homologação em 01/12/2026 após o merge do PR #136.

- **Configurações → Idioma.** O seletor salva por usuário `pt-BR`,
  `pt-PT` ou `es-419`. A interface muda sem recarregar a página. Moeda
  e datas mantêm o formato brasileiro nos três idiomas.
- **Lembrar-me no login (opção B).** Após login bem-sucedido, guarda
  somente o e-mail no `localStorage` do navegador. Token e sessão
  seguem o fluxo normal de autenticação. Desmarcar a opção ou limpar
  o campo de e-mail remove a chave salva.
- **Contrato.** O cliente consulta e salva a preferência com GET e PUT
  em `/v1/users/me/ui-preference`, da fatia de backend I18N-01B.1.
  [Contrato I18N v1](../contracts/i18n-v1.md)

## Pendências conhecidas

- O login clássico de rollback da raiz de homologação (`login.html`)
   ainda tem mensagens fixas em português em
   `web/staging/auth-catalog.js` e `web/staging/auth-session.js`.
   A lacuna é aceita para o caminho de rollback e fica fora desta fatia.

## Validação do candidato em homologação

Em 01/12/2026, os backups da célula e do control plane passaram na
conferência SHA-256 e foram restaurados em bases separadas. O goose
v3.24.3 aplicou a migração 0046 na cópia da célula. A API candidata
`staging-5f36aa1` respondeu `ready` na porta de loopback.

Com login real, GET retornou `pt-BR`, PUT gravou `es-419` e o GET
seguinte confirmou a gravação com `navMode` preservado. No navegador,
o client apontou para essa API via túnel SSH. Configurações mudou
imediatamente para espanhol e recuperou a preferência após recarregar e
entrar novamente. Lembrar-me repôs o e-mail e deixou a senha em branco.
O idioma original foi restaurado na cópia.

## Publicação e rollback

- Merge [#136](https://github.com/alltomatos/amparius/pull/136) em `8a58aca`.
  Go com PostgreSQL e testes/build do client web passaram.
- `goose up-to 46` aplicou a migração 0046 na célula ativa. A API
  `amparius-api:staging-5f36aa1` preserva a base anterior do Caixa e
  inclui o backend `6f5f158`. O bundle ativo é `app-SJ2Z5USO.js`.
- Smoke público confirmou readiness, HTML e bundle HTTP 200, CSP do
  Select, login, GET de locale `pt-BR`, GET do Caixa HTTP 200 e `/_dev/` 404.
- A VPS preserva a imagem `amparius-api:staging-290d15d` e o container
  Caddy anterior com os respectivos mounts. Com autorização de operação,
  execute na VPS:

  ```sh
  bash /opt/amparius-staging-backups/pre-i18n-5f36aa1-20261201T213549Z/release.sh rollback
  ```

  O comando restaura a imagem e a configuração da API e o container
  Caddy anterior. A migração 0046 permanece aplicada. O script passou no
  `bash -n`. A reversão efetiva ficou reservada a uma regressão.
  Confira `/readyz`, a carga do bundle anterior, o login e o GET de Caixa.

[Guia do cliente web](../userguide/client-web-navegacao-modulos.md)
