# Parecer do Analista — fechamento da fatia "primeira empresa" (#260), 10/12/2026

API `ede85fe`, web `app-J3XWHUGK.js` em hml. Sem commit.

## Veredito: **ENTREGUE COM RESSALVAS** (fatia). A #260 inteira segue aberta.

1. **Fatia entregue:** sim. Provado em hml (Testador, `hml-260-pendencias-ede85fe-2026-12-10.md`): teclado aprovado; duplo envio = 1 POST/1 empresa; reenvio de matriz = 409 `COMPANY_ALREADY_REGISTERED` com 1 empresa; usuário só com `context:read` não vê formulário e gera 0 POST; 0 5xx/CSP/JS. Local: `node scripts/help/build.mjs --check` → `HELP_OK: 32 páginas` (rodado por mim agora).
2. **`company.no_permission` vs `company.needs_admin`: não bloqueia; é débito P3.** Fato (código, `CompanySettings.jsx:430,447-450`): `no_permission` aparece sem `company:read`; `needs_admin` só com leitura sem escrita. O comportamento de segurança (sem form, sem POST) está provado; falta só a cópia exata de `needs_admin`, hoje coberta apenas por leitura de código. O critério textual da #260 ("A empresa ainda não foi cadastrada. Peça a um administrador…") **não foi provado em hml**: registrar como **não provado**, não como aprovado. Issue sugerida: "Provar `company.needs_admin` em hml" — criar usuário com `identity.company:read` sem `:write` em tenant sem empresa; aceite: mensagem exata, 0 form, 0 POST, 0 5xx. Substitui o débito P2 do quadro `financeiro-260-debitos` (rebaixar para P3 com o parecer atual).
3. **Outros bloqueios:** nenhum para a fatia. Para o commit dos docs:
   - Alterações não versionadas coerentes (guia, `help-coverage.json`, `index-version.txt`, `screens.js`); commitar juntos (o gate passa só com os quatro).
   - **Pendência P3/P2 de integração:** a linha `erp.settings.company` em `screens.js` só vale como ajuda contextual quando o Frontend ligar o `screenId` à tela; sem isso, o guia existe mas não abre pela tela. Não bloqueia o commit.
   - Débitos abertos, sem bloquear: responsividade (P3, só inferência de código), #292 (FIN-UI-00c, P3), #293 (FIN-UI-00d, P2), observabilidade do limitador.
   - Runbook de saneamento: P2 de ROLLBACK corrigido em `312b62f` (branch local `docs/hml-inventario-empresas-saneamento`), **não verifiquei** esse commit; fora da fatia.
   - Só pt-BR: textos todos via catálogo `company.pt-BR.json`, guia com `locale: pt-BR`; es-419 sem tradução da aba é futuro, não débito.

## NEEDS EVIDENCE
- `company.needs_admin` em hml (usuário read sem write) — não provado; origem: Testador, após criação do perfil.
- Ligação `screenId` → tela Empresa — não verificada em runtime.
