# I18N-01C — preparação para homologação

A fatia `bf9bad9` da branch `feat/client-web-shadcn` recebeu PASS do
Analista. A publicação aguarda validação de integração em homologação.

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

1. O teste do cliente usa respostas simuladas do contrato. Antes de
   publicar esta fatia, validar manualmente ou por E2E contra o backend
   de homologação. Conferir a leitura, a gravação e a recuperação da
   preferência após entrar novamente. O Líder Amparius coordena essa
   validação com CI/CD.
2. O login clássico de rollback da raiz de homologação (`login.html`)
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
O idioma original foi restaurado na cópia. A promoção pública fica
registrada após os checks do PR e os testes pós-deploy.

[Guia do cliente web](../userguide/client-web-navegacao-modulos.md)
