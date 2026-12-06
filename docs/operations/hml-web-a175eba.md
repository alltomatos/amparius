# Publicação em hml do client web `a175eba` — pt-BR, 429, aprovação e tooltip

Estado: **publicado em `hml.amparius.com`** com o client web `a175eba`
(PR #200), bundles `app-QWOOCZTS.js` e `financeiro-KXDPTGE5.js`. A API **não
mudou**: continua `staging-78cf07d`. Produção (`app.amparius.com`) não foi
tocada.

Borda: Caddy ativo inalterado, SHA-256
`239b535a730de4881b0cfc01db1c39cf1d1e075c3e7742891e130c32a4731bdc`.

Rollback preservado em
`/opt/amparius-staging-releases/web-a175eba.PwdxKC6/web.previous`; **não
executado**.

Referências: [parecer do PR #200](../qa/fin-title-detail-i18n-ux-pr200-parecer.md)
(APROVADO) e [homologação](../qa/hml-web-a175eba-parecer-2026-12-06.md)
(APROVADO COM RESSALVAS).

## 1. Publicação

| Item | Valor |
| --- | --- |
| Commit em main | `a175eba` (merge do PR #200) |
| Bundle do shell | `app-QWOOCZTS.js` — SHA-256 `1f804634…2d7b` |
| Bundle financeiro | `financeiro-KXDPTGE5.js` — SHA-256 `20294fe5…acde` |
| HTML | SHA-256 `a900010057d6…e45f` |
| API | `staging-78cf07d`, inalterada |
| Rollback | `web-a175eba.PwdxKC6/web.previous`, preservado e não executado |

## 2. Aceite em hml (Testador)

| Item | Resultado |
| --- | --- |
| pt-BR no shell, Caixa e Parcelas | passou; nenhum bundle pt-PT carregado |
| Preferência antiga pt-PT | normalizada para pt-BR no cliente |
| 429 | mostra "Muitas solicitações. Tente novamente em N s." e mantém a sessão |
| Recarregar com aviso de aprovação | `approval_id` restaurado na mesma aba após novo login |
| Tooltip do botão bloqueado | visível por mouse e teclado; nenhum diálogo ao clicar |
| Rota direta sem `finance:read` | "Você não tem permissão para ver este título" |
| `GET /settlements` autenticado | 200 com histórico |

## 3. Ressalvas registradas

1. O aviso de 429 é estático, não some sozinho e sobrepõe o topo do menu.
2. A preferência pt-PT antiga continua gravada no servidor (`GET /ui-preference`);
   o web normaliza, mas outro cliente que leia o valor cru pode continuar em pt-PT.
3. Recarregar ainda desloga antes de restaurar o aviso e o `approval_id`.
4. O tooltip cobre o cabeçalho "Ações" da tabela.
5. O `sessionStorage` de aprovações não é limpo no logout nem na troca de tenant;
   a chave é escopada por tenant/empresa/usuário, sem vazamento entre identidades.

## 4. Rollback (não executado)

O diretório `web-a175eba.PwdxKC6/web.previous` guarda a versão anterior do web.
O rollback não foi executado.
