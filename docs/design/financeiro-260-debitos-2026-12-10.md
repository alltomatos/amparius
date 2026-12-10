# #260 — débitos e itens futuros após a fatia "primeira empresa" (10/12/2026)

Fonte: `docs/qa/hml-260-empresa-ede85fe-2026-12-10.md` (Testador) e
`docs/qa/issue260-parecer-final-primeira-empresa-ede85fe-2026-12-10.md`
(Analista). Estado: API `ede85fe`, Goose 72, web `app-J3XWHUGK.js` em hml.
Fatia "primeira empresa" concluída com ressalvas; a #260 inteira segue aberta
(certificado, logomarca, ADR empresa/estabelecimento).

| Id | Item | Prioridade | Critério de aceite |
|---|---|---|---|
| FIN-UI-00c | Mensagem específica de raiz da filial após recarregar a página (hoje cai na mensagem genérica do servidor; nada é gravado) | P3 | Após F5, filial de raiz diferente mostra "A raiz do CNPJ da filial deve ser igual à raiz da matriz." sem POST; a máscara do cartão não muda |
| FIN-UI-00d | Listagem de filiais da empresa (GET + tabela) | P2 | Lista isolada por tenant/empresa; estados vazio, erro e carregando; teste de RLS com dois tenants; atualizar o guia `erp-configuracoes-empresa` |
| Reteste: usuário sem permissão | Provar em hml a mensagem "A empresa ainda não foi cadastrada. Peça a um administrador…" para usuário sem permissão em tenant sem empresa (chave `company.needs_admin`; issue #294) | P3 | Evidência do Testador (critério textual da #260); rebaixado de P2 para P3 pelo parecer de fechamento |
| Reteste: responsividade e teclado | Tela Empresa em viewport estreita, navegação por teclado e leitor de tela | P3 | Evidência do Testador |
| Observabilidade do limitador | Volume e 429 em navegador não exercitados | baixo | Só se o Líder exigir |
| Futuro (não é débito) | i18n es-419 e outros idiomas | — | Só pt-BR agora; ver abaixo |

## Idiomas: decisão do Ronaldo (10/12/2026)

Somente pt-BR por enquanto, com estrutura pronta para outros idiomas depois.

- **Tela:** nenhum texto fixo fora do catálogo
  `web/staging/app/src/modules/configuracoes/company.pt-BR.json` (chaves
  `company.*`).
- **Guia:** `docs/userguide/erp-configuracoes-empresa.md` (`locale: pt-BR`).
  Para um idioma novo, criar a página irmã com o mesmo `help_id`/`screen_id` e o
  novo `locale`, citando as mesmas chaves do catálogo; o gate `HELP_OK` já
  valida `LOCALE_INCOMPLETE`.
- Existe `es-419.json` no cliente, mas a aba Empresa não tem tradução: é item
  futuro, sem peso agora.

## Pendências de integração do guia

- O registro `web/staging/app/src/screens.js` ganhou a linha
  `erp.settings.company` → `erp-configuracoes-empresa`. O Engenheiro Frontend
  deve ligar esse `screenId` à tela Empresa (ajuda contextual).
