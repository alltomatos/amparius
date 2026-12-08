# Parecer QA — tradução es-419 do detalhe de usuário (status e fechar do modal)

- **Repo:** worktree `D:\dev\amparius-web-i18n-detail`. Branch
  `feat/web-detail-es-419`, commit `31889ff` (base `713c240`, que já contém
  `3525462` — tela de detalhe já aprovada com ressalvas), 1 commit sobre a
  base, branch publicada (`origin` em `31889ff`, HEAD remoto confirmado).
  Cartão Trello `my8u1Bx5`. Só leitura, sem commit meu, sem merge, sem deploy.
- **Escopo (confirmado por `git diff --stat`):** 5 arquivos, +56/−5 —
  `src/components/ui/dialog.jsx` (+2/−1), `src/modules/configuracoes/AccessAdmin.jsx`
  (+10/−2), `access-lifecycle.pt-BR.json` (+6), `access-lifecycle.es-419.json`
  (+6), `tests/access-admin.test.jsx` (+30). Nada fora disso.
  `git diff --check` limpo.

## Veredito: APROVADO COM RESSALVAS

Pode ser publicado em hml via CI/CD. Nenhuma ressalva bloqueia o apply; a
pendência real de prova é renderização em navegador em es-419 (Testador).
Ressalva de produto: a tela passa a ficar **parcialmente** traduzida em es-419
(status e fechar em espanhol, restante em português) — ver §8, lacuna 1.

## 1. Status traduzido por chave de catálogo (lista, filtro e detalhe)

`statusLabel` (`AccessAdmin.jsx:479-487`) trocou os literais por
`t("access.status.active|inactive|suspended|pending_auth")`, manteve
`disabled` em `t("access.disabled")` (chave pré-existente) e o fallback em
`t("access.status.unknown")`. Os três pontos de uso continuam sendo os mesmos:

- lista: `statusLabel(user.status, t)` (`:463`, badge por linha);
- filtro: `statusLabel(value, t)` dentro do `<option>` (`:427`) — o `value`
  do option continua sendo o código cru (`user.status`), então a filtragem
  (`:404`) não muda; só o rótulo exibido;
- detalhe: `statusLabel(detail.status, t)` (`:360`).

Em pt-BR os 5 valores do catálogo novo são **byte-idênticos** aos literais
antigos ("Ativo", "Inativo", "Suspenso", "Aguardando ativação",
"Indisponível") — sem mudança visual. Em es-419: "Activo", "Inactivo",
"Suspendido", "Pendiente de activación", "No disponible". Termos neutros,
adequados a es-419.

Paridade dos catálogos: 67 chaves em pt-BR e 67 em es-419, nenhuma exclusiva
de um lado (conferi lendo os JSONs e por contagem de propriedades). O teste
`tests/i18n-catalog.test.mjs` ("os catálogos do RBAC têm as mesmas chaves e
parâmetros") automatiza isso e roda no `npm test`.

## 2. `closeLabel` no `DialogContent` compartilhado

`dialog.jsx:76` adiciona `closeLabel = "Fechar"` e usa no `sr-only`
(`:98`). O `closeLabel` é desestruturado, portanto **não** é repassado ao DOM
via `{...props}`; o único consumidor afetado é quem passa a prop.
`AccessAdmin.jsx:158` passa `closeLabel={t("access.close")}` no `Modal` do
módulo, que é o mesmo usado pelo detalhe (`UserDetailModal` → `Modal`), pelos
modais de vínculo e de edição. Em es-419 o botão X passa a se chamar
"Cerrar" (pt-BR: "Fechar", inalterado).

Outros usos de `DialogContent` não foram tocados e não regridem:
`ApprovalQueue.jsx:233` e `SettlementDialog.jsx:89` usam
`showCloseButton={false}` (não há botão); `CashDialogs.jsx:129/269/432` não
passam a prop e continuam com o default "Fechar" — ver lacuna 2.

## 3. Regressão em pt-BR

Suíte completa verde (números em §6). O teste pt-BR pré-existente que abre o
detalhe e afirma `dialog.getByText("Ativo")`
(`access-admin.test.jsx:432`) continua passando sem alteração — é a prova de
que a troca por catálogo não mudou o pt-BR. Nenhum teste antigo precisou ser
editado (o diff só acrescenta um teste).

## 4. Qualidade do teste de regressão es-419

Teste novo (`access-admin.test.jsx:470-497`) renderiza com
`Language.Provider locale="es-419"`, lista 3 usuários (active, pending_auth,
inactive), abre o detalhe e afirma: "Activo"/"Pendiente de activación"/
"Inactivo" visíveis, ausência de "Ativo" e "Aguardando ativação", botão
"Cerrar" no diálogo e ausência de botão "Fechar".

**Provei que o teste pega a regressão por mutação** (arquivos restaurados
depois; árvore limpa, `git status` vazio):

- Mutação A — `statusLabel` volta a ter `active: "Ativo"` e
  `pending_auth: "Aguardando ativação"` → teste **falha** (`:487`);
- Mutação B — removo `closeLabel={t("access.close")}` do `Modal` → teste
  **falha** (`:495`).

Ou seja, os dois retornos que o cartão pedia para travar ("Ativo"/"Fechar")
estão de fato travados.

Lacuna pequena de cobertura: o teste não exercita `suspended` e `disabled` em
es-419, nem o rótulo traduzido do `<select>` de filtro (mesma função
`statusLabel`, risco baixo), e não há asserção do "Fechar" em pt-BR dentro do
`AccessAdmin` (o `help-ui.test.jsx:39` cobre outro diálogo).

## 5. Bundle, CSP e ajuda

- Gate de bundle: **OK** — `app 29.4/30.0`, `home-app 39.7/40.0`,
  `ativacao 31.5/33.0`, `ajuda 3.8/6.0`, `financeiro 87.0/90.0`,
  CSS 8.9/11.0 KB. Idêntico ao build da base que aprovei no `3525462`
  (`app 29.4/30.0` etc.) — sem regressão de tamanho.
- CSP: `sha256-441zG27rExd4/il+NvIqyL8zFx5XmyNQtE381kSkUJk=`
  (`@radix-ui/react-select@2.4.1`) — mesmo hash dos builds anteriores; o diff
  não introduz dependência nem estilo inline novo.
- `help:check`: `HELP_OK: 31 páginas, índice 3920 bytes gzip, desktop
  validado pelo manifesto`.

## 6. Testes reexecutados (local, sem CI)

- `npx vitest run tests/access-admin.test.jsx` → **36/36** (16,2 s).
- `npm test` (check-ui-imports + node --test + vitest) → node **52/52**,
  vitest **18 arquivos / 203/203**, exit 0.
- `npm run build` → Done + **Gate de bundle: OK** (números em §5).
- `npm run help:check` → **HELP_OK**.
- Mutação A e B → falha esperada (evidência em §4); árvore restaurada limpa.

Bate com o relato do autor (36 / 203+52 / gate OK / HELP_OK 31).

## 7. Publicação

Branch já publicada (`origin/feat/web-detail-es-419` = `31889ff`). Nada no
diff impede publicar em hml pelo CI/CD; o gate local está verde e não há
migração, contrato de API nem mudança de dependência. A CI do GitHub não é
gate deste repositório (decisão do Ronaldo, 06/12/2026) — apenas informo que
o commit está no remoto.

## 8. Lacunas (não bloqueantes)

1. **Tradução parcial da tela em es-419.** Vários textos do módulo continuam
   fixos em pt-BR e aparecem misturados com status em espanhol. Os que estão
   no caminho tocado pelo cartão:
   - estados vazios/avisos da lista: "Nenhum usuário corresponde aos filtros." /
     "Nenhum usuário cadastrado." (`:446`), "Verificando vínculos nesta
     página…" (`:442`), "Alguns vínculos desta página não puderam ser
     verificados…" (`:444`), "A busca abrange os 200 usuários…" (`:445`),
     "A listagem de usuários exige permissão de leitura de usuários." (`:389`);
   - busca e filtro: `<label>Buscar usuários` (`:415`),
     `<label>Departamento nesta página` (`:430`), texto de ajuda do filtro
     (`:439`);
   - paginação: aria-label "Páginas de usuários", "Página X de Y",
     "Próxima" (`:471-474`);
   - vínculos e edição: aria-label "Gerenciar vínculos de …" (`:466`),
     "Nenhum vínculo cadastrado." (`:499`), "Departamento do vínculo",
     "Empresa do vínculo", "Empresa do vínculo existente" (`:501-515`),
     "Editar usuário" / "Editar …" (`:611`), "As sessões do usuário serão
     encerradas após a redefinição." (`:619`);
   - grupos/permissões: "Usuários", "Seções de Cadastros", "Nenhum grupo
     corresponde à busca.", "Salvar permissões", "Remover permissão",
     "Permissões do grupo", "Adicionar permissão" etc. (`:146-300`).
   Recomendo abrir um cartão de "i18n da tela de Cadastros/Acessos" com as
   chaves acima, para não deixar a tela misturada por muito tempo. Não é
   regressão deste commit (tudo já era pt-BR), mas fica mais visível agora.
2. **Fechar do Dialog em outras telas localizadas.** Pelo desenho atual, toda
   tela localizada que usa o `DialogContent` com botão X e não passa
   `closeLabel` continua anunciando "Fechar" em pt-BR. Hoje o caso concreto é
   `CashDialogs.jsx` (financeiro, que tem catálogo es-419). Recomendação:
   passar `closeLabel={t("finance.dialog.close")}`? Não — `finance.dialog.close`
   é "Cerrar caja" (fechar caixa), nome semântico errado. O certo é uma chave
   própria de "fechar diálogo" (ex. `shell.close`), ou o `DialogContent`
   resolver o rótulo pelo catálogo compartilhado em vez de default fixo.
   Fora do escopo deste cartão; registro para não se perder.
3. **Cobertura es-419 incompleta** (suspended/disabled/filtro) e ausência de
   asserção "Fechar" pt-BR no `AccessAdmin` — risco baixo, mesma função.
4. **Status desconhecido** ainda exibe o código cru quando não é nulo
   (`status ?? t("access.status.unknown")`) — comportamento pré-existente,
   inalterado por este diff.

## 9. Não provado (fica para o Testador em hml)

- Renderização real em navegador com locale es-419 (status "Activo" na lista,
  no filtro e no detalhe; botão X anunciado "Cerrar").
- Troca de idioma em runtime sem recarregar a página refletindo no modal.
- Foco inicial e retorno de foco/Escape no detalhe em es-419 (o teste cobre em
  jsdom para o fluxo pt-BR e o teste es-419 abre o diálogo, mas não verifica
  foco).
- Conferência visual de que não há mistura inesperada além das lacunas de §8.1.

## 10. Resumo executivo

Correção enxuta e correta: 1 commit, 5 arquivos, sem tocar contrato, API,
dependência ou build. Os dois pontos do cartão (status e fechar) estão
traduzidos por catálogo com paridade automatizada e **provados por mutação**.
pt-BR e os demais diálogos não regridem; gate de bundle, CSP e ajuda verdes.
Aprovo para publicação em hml com as lacunas de §8 registradas — a principal é
que a tela inteira de Cadastros/Acessos ainda não está em es-419.
