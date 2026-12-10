# Parecer — PR #255 (df8beab): "Reenviar convite" bloqueado para pendente sem grupo

Data: 10/12/2026 · Cartões T432VKLn + HNqs8iAI · Revisor: Analista de Sistemas

## Veredito: APROVADO COM RESSALVAS. Merge e publicação em hml liberados. Sem P1, sem P2.

## Evidências
1. **Escopo**: `git diff origin/main` = 4 arquivos (+59/−7): AccessAdmin.jsx, access-lifecycle pt-BR/es-419, access-lifecycle.test.jsx. Sem contrato, CSP, dependência ou budgets. (Contra `main` local o diff é maior só porque a branch local está atrás de origin/main.)
2. **Testes locais (npm ci)**: `node --test web/staging/*.test.mjs` 137/137; app `npm test` 62 node + 263 Vitest (26 arquivos); `npm run build` gate OK, app 29,9/30,0 (folga 0,1 KB), home-app 40,7/41,0; `npm run help:check` HELP_OK 31 páginas.
3. **Mutações** (access-lifecycle.test.jsx, arquivo restaurado após cada uma; árvore limpa):
   - M1 remove o bloqueio → 2 falhas (pt-BR, es-419) — pega.
   - M2 bloqueia também com grupo → 3 falhas (teste do pendente com grupo, fluxo de confirmação, conflito) — pega.
   - M3 remove o ramo bloqueado (botão sempre abre modal) → 2 falhas — pega.
   - M5 não aguarda o detalhe (mostra botão durante carga) → 2 falhas — pega.
   - M4 fail-closed em erro/sem lista → **19/19 passam**: o comportamento de falha da consulta não é coberto por teste (P3).
4. **Pendente com grupo**: teste novo confirma 1 único POST em `/v1/identity/users/account/resend-invite`, sem aria-disabled/describedby, e token exibido.
5. **Sem grupo**: botão focável, `aria-disabled="true"`, descrição acessível = motivo textual visível, nenhum diálogo, 0 escritas por clique (teste permanente). Enter e Espaço: verifiquei com teste descartável (foco no botão, Enter + Espaço → sem diálogo, 0 POST); o botão não tem handler. Não ficou como teste permanente.
6. **Fail-open**: `blocked` só é true se a consulta teve sucesso e `groups` é array vazio. Erro, ou resposta sem lista, mantém o botão ativo. **Aceitável (não é P2)**: o backend continua sendo a barreira (hoje o reenvio sem grupo apenas emite token que não ativa, ADR 0056 §4), o dano é só um código inútil, e a resposta do detalhe sempre traz `groups` (`accessUserResponse` em rbac_admin_http.go:221, array não nulo). Fail-closed travaria a ação por falha transitória de rede. Recomendo registrar como decisão.
7. **Paridade**: pt-BR "Usuário sem grupo. Atribua um grupo antes de reenviar o convite." / es-419 "Usuario sin grupo. Asigne un grupo antes de reenviar la invitación." (usted, imperativo formal). Chaves 1:1; ambos os idiomas testados.

## Achados
- **P3-1**: sem teste para falha/ausência de `groups` (M4 passa). Sugestão: teste que fixa o fail-open explicitamente.
- **P3-2**: Enter/Espaço sem teste permanente (só clique).
- **P3-3**: enquanto o detalhe carrega, o botão "Reenviar convite" some (evita clique antes da decisão); em lista longa pode haver leve "pop-in" e uma consulta de detalhe por linha pendente (cache compartilhado com a chave do detalhe existente). Não medi impacto.
- **P3-4**: o bloqueio só orienta; se o grupo for atribuído em outra aba, depende de invalidação do cache para o botão reativar (não provado).

## Não provado
- Fluxo real em hml (browser), leitor de tela real (apenas assertivas de acessibilidade do testing-library).
- Se `groups` do detalhe inclui grupos arquivados/de outra empresa (usuário só com grupo arquivado seria tratado como "com grupo").
- Reativação do botão após atribuir grupo sem recarregar.
- CI do GitHub: não consultada (não é gate).

## Cenários para o Testador (hml)
1. Pendente sem grupo: botão focável, motivo visível/anunciado, clique/Enter/Espaço sem diálogo nem POST (aba Rede).
2. Pendente com grupo: confirmar → 1 POST, código de ativação exibido.
3. Atribuir grupo ao pendente e voltar à lista (com e sem reload): botão volta a funcionar.
4. Alternar es-419: texto do motivo.
5. Falha do detalhe (bloquear a rota em DevTools): botão permanece ativo (fail-open).
6. Usuário ativo/desativado: sem botão de reenvio, sem consulta extra de detalhe.

NEEDS INPUT: nenhum. Sem commit/merge/deploy feitos por mim.
