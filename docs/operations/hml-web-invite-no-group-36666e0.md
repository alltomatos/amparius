# Publicação em hml: "Reenviar convite" bloqueado para pendente sem grupo (web 36666e0)

Data: 10/12/2026. Cartões T432VKLn e HNqs8iAI (PR #255). Só client web. Parecer do
Analista: APROVADO COM RESSALVAS (`docs/qa/pr255-invite-no-group-df8beab-parecer.md`).
Reteste do Testador em hml: APROVADO COM RESSALVAS
(`docs/qa/hml-reteste-invite-no-group-36666e0-2026-12-10.md`).

Os dados abaixo vêm do relato do Especialista CI/CD e Deploy; este registro não os
reconferiu na VPS.

- Commit `36666e0` (merge do PR #255 na main).
- Entry do web: `app-7KPCM3RC.js` → `app-IRMQ5AMO.js`.
- Chunk da tela de acessos: `AccessAdmin-MRI5ZM6N.js`.
- `web-cutover.sh`: `CUTOVER_EXIT=0`.
- `index.html` servido: SHA-256 `CC61F17D…2AC53` (valor abreviado como informado).
- CSP inalterada: SHA-256 `6271A532…2EB2` (valor abreviado como informado).
- API (`c92bf2d`) e banco sem mudança; o reteste do Testador confirmou entry
  `app-IRMQ5AMO.js` e chunk `AccessAdmin-MRI5ZM6N.js` em
  https://hml.amparius.com.

## Rollback

Comando: `bash /opt/amparius-staging-releases/detalhe-usuario-3525462/web-cutover.sh rollback`.
**Não executado.**

## Não provado

Os itens não provados do teste em hml estão em
`docs/qa/hml-reteste-invite-no-group-36666e0-2026-12-10.md` (leitor de tela real,
pop-in com carregamento lento, fail-open real sem cache, ativação do código
reenviado, reavaliação do botão com grupo atribuído em outra aba, CSP do carregamento
inicial e largura estreita).
