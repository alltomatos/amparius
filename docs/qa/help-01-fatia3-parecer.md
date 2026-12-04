# Parecer — HELP-01, fatia 3 (design da ajuda contextual), contra ADR 0057

**Veredito: APROVADO.** Revisão por inspeção direta do repositório (sem
commit), contra `docs/adr/0057-ajuda-contextual.md` (§3 formato, §5/§6
entitlement, §7 IA, AC-09/AC-16/AC-18), `docs/design/entitlement-ux.md` e o
ADR 0008 (RF-114).

## 1. Botão "?" em tela e modal, nas 3 apps

`docs/design/ajuda-contextual-ux.md` §1 confere com o ADR linha a linha:
painel lateral 400 px em ≥ 960 px / tela cheia em < 960 px (ADR:472, igual);
`F1` como atalho (ADR:469); `aria-label` do catálogo i18n, nunca hardcoded
(regra comum §1); modal com `help_id` próprio, nunca herdado da tela (ADR
lacuna 1, recomendação "ícone `?` à esquerda do fechar" seguida). O requisito
"não descarta formulário em edição" está nos critérios de aceite e no próprio
SVG `12-ajuda-botao-modal.svg`. Nenhuma contradição encontrada.

## 2. Página `/ajuda/:help_id`

§2 do design reproduz as 8 seções do ADR §3 na mesma ordem fixa (Propósito,
Quando usar, Campos, Ações, Estados, Erros, Permissões, Telas relacionadas),
mais versão/data e `related` — igual ao `index.json`/frontmatter definidos no
ADR. Critério "troca de conteúdo sem fechar/reabrir o painel" é coerente com
o AC do ADR sobre navegação entre `related` sem mudar de rota.

## 3. Estados

Os cinco estados do mockup 13 (carregando, `HELP_NOT_FOUND`, offline/catálogo
embutido, stale, locale ausente) batem exatamente com os códigos e o
comportamento do ADR:
- `HELP_NOT_FOUND` (ADR:560,573) — "nunca afirma que a função não existe" é
  mais conservador que o ADR, sem contradizer.
- Offline/catálogo embutido e fail-open — coerente com ADR:752-755,812
  (`HELP_UNAVAILABLE` nunca derruba o processo; ajuda não é caminho crítico).
- `stale` com limiar de 7 dias — reaproveita literalmente a recomendação do
  próprio arquiteto (ADR:1152, "lacuna aberta", não decisão fechada); o
  design a adota como default, o que o próprio documento declara em "O que
  não foi validado" (não é apresentado como decisão já fechada com Ronaldo).
- `localeFallback`/pt-BR, nunca 404 por tradução — igual a ADR:237,549,767,851.

Os orçamentos de tempo (300 ms para abrir, 150 ms para o esqueleto) são novos
e não aparecem no ADR — não contradizem nada, são detalhe de UX adicional.

## 4. Integração com IA

O formato de citação `"Fonte: \`help_id\` vN"` no mockup 15 e no texto é
idêntico ao exemplo do ADR (`"Fonte: \`erp-acessos-usuario-vinculos\` v1."`,
ADR:636) via `get_help`. "IA desligada sem internet, sem LLM, sem consumo de
cota" cita corretamente RF-114/ADR 0008 — confirmado no próprio ADR 0008 §5
("Offline... o assistente fica desabilitado: só dicas/textos fixos
pré-computados, sem LLM e sem consumo de cota"), texto quase literal.
Nenhuma menção a RAG/embeddings (que o ADR 0057 explicitamente rejeita,
linha 915) — consistente.

## 5. T1/T2 de entitlement

§5 do design usa exatamente a nomenclatura e o comportamento do próprio ADR
0057 (não do `entitlement-ux.md`, que numera T1/T2/T3 de forma diferente para
as camadas de bloqueio — isso é esperado, pois o ADR 0057 já redefine T1/T2
só para o recorte de ajuda, nas linhas 483-489 e no AC-09):
- T1 (item fora do menu): sem tela, sem botão de ajuda — igual a ADR:483-485
  e AC-09.
- T2 (`shell.module.forbidden` / diálogo/toast): link "Como obter acesso" →
  `entitlement-modulo-bloqueado`, sobreposto, sem navegar, sem descartar
  estado — igual a ADR:486-489 e AC-09 ("sem perder o trabalho").
Nenhuma tela persistente nova é inventada: a página de destino já existe no
manifesto (`help-coverage.json`, `status: published`, verificada no parecer
da fatia 2). Coerente com a lacuna aberta nº 2 do ADR ("recomendo manter a
página... acessível pelo link do T2 e pelo centro de ajuda; no T1 não há tela
nem botão").

## 6. Critérios Given/When/Then

Todos os 10 GWT do design (§1 a §5) são verificáveis por teste de componente
ou E2E (foco, tempo, estado, navegação) e não introduzem nenhum critério
contraditório aos ACs numerados do ADR (AC-08/AC-09/AC-16/AC-18 e os de §6).
Nenhum GWT depende de código ainda não escrito nesta fatia além do que o
próprio ADR já prevê para HELP-01C/D.

## 7. SVGs e galeria

```
for f in docs/design/mockups/1{1,2,3,4,5,6,7}-*.svg; do
  python3 -c "import xml.dom.minidom as m; m.parse('$f')" && echo OK $f
done
```
Os 7 arquivos (`11` a `17`) são XML válido. `MOCKUPS.md` e
`docs/design/mockups/index.html` foram atualizados com entradas e links para
os 7 novos SVGs; busquei por `href="N-*.svg"` na galeria contra os arquivos
em disco — nenhum link quebrado. Os `help_id`s citados no texto dos SVGs
(`cliente-revisao-conflito`, `entitlement-modulo-bloqueado`,
`erp-financeiro-caixa-fechar`, `erp-financeiro-parcelas`,
`erp-acessos-usuario-convidar`, `erp-acessos-usuario-vinculos`,
`cliente-atendimento-funeral`) existem todos em `docs/design/help-coverage.json`
(conferido na revisão da fatia 2). Textos em pt-BR; único CNPJ é o fictício
`00.000.000/0001-00`; "alíquota/CST/NCM/CFOP" aparece só na frase de
restrição ("nenhum valor fiscal... como afirmação"), não como dado exibido —
sem PII real, sem valor fiscal afirmado.

## 8. Telas/componentes assumidos que não existem no código

O próprio documento já declara, em "O que não foi validado nesta fatia", que
é só desenho, sem código/gerador alterado, e que os defaults seguem o ADR
(revisáveis). Pontos que dependem de código futuro (HELP-01B/C/D/E) e que o
design corretamente não trata como já implementado:
- Botão "?" nas 3 apps, painel/rota profunda, catálogo embutido no relay e
  ferramenta `get_help` — todos listados no próprio ADR como fatias
  posteriores (HELP-01B a E); o design não afirma que já existem.
- O diálogo/toast T2 (além do painel `shell.module.forbidden`, que já
  existe) é citado no próprio ADR como "futuro" (linha 486) — o design herda
  a mesma ressalva, sem inventar uma tela nova.
Nenhuma tela ou componente é apresentado como já funcionando quando não
está; o gap conhecido do `SetupApp` (desktop, sem `helpId`, achado 6.1 do
parecer da fatia 2) não é mencionado neste design, mas também não é
contradito — o mockup 17 (desktop) trata apenas do botão "Ajuda" genérico em
janela/diálogo, não da tela de bootstrap. Fica como a mesma dívida já aberta
na fatia 2, não um achado novo.

## Como verificar

```bash
# validação XML dos 7 SVGs
for f in docs/design/mockups/1{1,2,3,4,5,6,7}-*.svg; do
  python3 -c "import xml.dom.minidom as m; m.parse('$f')" && echo OK $f; done

# links da galeria
grep -oE 'href="[0-9]+-[a-z0-9-]+\.svg"' docs/design/mockups/index.html \
  | sed 's/href="//;s/"//' \
  | while read f; do [ -f "docs/design/mockups/$f" ] || echo "MISSING: $f"; done

# fiscal/PII
grep -rniE "cst|ncm|cfop|al[ií]quota" docs/design/mockups/1{1,2,3,4,5,6,7}-*.svg docs/design/ajuda-contextual-ux.md
grep -rnoE "[0-9]{2}\.[0-9]{3}\.[0-9]{3}/[0-9]{4}-[0-9]{2}" docs/design/mockups/1{1,2,3,4,5,6,7}-*.svg docs/design/ajuda-contextual-ux.md | grep -v "00.000.000/0001-00"

# consistência T1/T2 e citação de IA com o ADR
grep -n "T1 — item\|T2 — operação\|Fonte:\`" docs/adr/0057-ajuda-contextual.md
```

## Pendências

Nenhuma bloqueante. Mantém-se a dívida já aberta na fatia 2 (`SetupApp` sem
`helpId`; 7 páginas legadas sem prazo) — este design não a agrava nem a
resolve. Recomendação não bloqueante: quando a fatia de código (HELP-01C)
chegar, confirmar que os orçamentos de tempo (300 ms/150 ms) do design,
ainda não presentes no ADR, sejam formalizados ali ou descartados
explicitamente, para não virarem "critério informal" permanente.
