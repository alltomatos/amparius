# Homologação em hml — detalhe e baixa de título AR/AP (client web 3b87ee7)

**Data:** 06/12/2026, 19:02–19:25 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `3b87ee7` (PR #197), bundle `financeiro-F7EX4XY6.js`
**API:** `staging-78cf07d`
**Empresa:** Amparius Funerária Homologação
**Perfis:** operador `ronaldo@amparius.com` (`finance:read` + `finance:write`); aprovador `aprovador.homolog0612@example.com` (sem `finance:write`) para o 403.
**Método:** navegador real, rota direta `#/m/financeiro/parcelas?id=<uuid>`; dados de teste criados por API autenticada na própria sessão (a tela não cria título). Capturas inline nesta conversa; caminhos locais ao final.

---

## 1. Veredito

**APROVADO COM RESSALVAS (funcional).**

A tela nova funciona ponta a ponta: cabeçalho, parcelas, histórico, baixa parcial e total, mensagem de sobrepagamento em pt-BR, duplo clique sem duplicar, aviso de aprovação acima do teto, vínculo com caixa, paginação do histórico, foco/Escape, link da lista e estado de título inexistente. Nenhum bloqueio funcional foi encontrado.

Ressalvas: **o item 12 (textos em pt-BR, sem pt-PT) não está atendido** — o shell continua em pt-PT (“Prestações”, “Terminar sessão”, bundle `pt-PT`); o item 7 foi provado só no nível “usuário sem acesso não vê”, não no estado “read-only com botão desabilitado”; e o item 11 não tem tela de aprovação para regredir. O `approval_id` do aviso de teto não persiste ao recarregar.

---

## 2. Resultado dos 12 itens

| # | Item | Resultado | Evidência |
| --- | --- | --- | --- |
| 1 | Detalhe AR e AP: cabeçalho, parcelas, histórico com method/reference | **PASSOU** | AR `01a24d62…`: “A receber”, “Aberto”, “Sem parte vinculada”, vencimento 18/12/2026, total R$ 1.200,00, pago R$ 0,00, saldo R$ 1.200,00; 2 parcelas com “Baixar parcela”. AP `01a24d63…`: “A pagar”, R$ 800,00, 1 parcela. Histórico com Data/Parcela/Valor/Forma/Referência/Conta/Sessão de caixa |
| 2 | Baixa parcial AR com forma e referência; saldo/histórico atualizam | **PASSOU** | R$ 300,00, Pix, “COMP-1234” → toast “Baixa registrada”; título “Parcialmente pago”, pago R$ 300,00, saldo R$ 900,00; parcela 1 “Parcialmente pago” R$ 300,00/R$ 400,00; histórico com 1 linha Pix/COMP-1234 |
| 3 | Baixa total | **PASSOU** | R$ 400,00 (saldo restante), Dinheiro, “DIN-400” → parcela 1 “Pago” R$ 700,00/R$ 0,00; depois parcela 2 R$ 500,00 → título “Pago” R$ 1.200,00/R$ 0,00 |
| 4 | Sobrepagamento → 409 FINANCE_CONFLICT em pt-BR | **PASSOU** | R$ 500,00 sobre saldo R$ 400,00 → formulário **não fecha**, mensagem “Esse valor é maior do que o saldo da parcela. Saldo atual: R$ 400,00.” |
| 5 | Duplo clique no confirmar gera uma só baixa | **PASSOU** | Dois `click()` síncronos em “Confirmar baixa” na parcela 2 → **uma** linha nova no histórico (3 no total) e título pago; sem duplicata |
| 6 | AP acima do teto → APPROVAL_REQUIRED com aviso | **PASSOU** | AP R$ 800,00 → aviso “Esta baixa está acima do teto de aprovação. Outro usuário precisa aprovar…”, `Pedido de aprovação: 01a24d68-e4e5-7017-b76e-82d562374796`, parcela continua “Aberto” e histórico vazio |
| 7 | Usuário sem `finance:write` não vê / não baixa (403) | **PARCIAL** | Aprovador na rota direta: “Este módulo não está disponível para seu acesso nesta empresa.” + “Como obter acesso”; não vê parcelas nem botão. Não foi provado o estado “tem `finance:read` e não tem `write`” (botão desabilitado com explicação), porque não há usuário só-leitura em hml |
| 8 | Vínculo opcional à sessão de caixa aberta do usuário | **PASSOU** | Com forma “Dinheiro” aparece “Vincular à minha sessão de caixa aberta” já marcado; baixa de R$ 400,00 gravou a sessão e o histórico mostra o link `01a24d63…` |
| 9 | Paginação do histórico | **PASSOU** | Título com 31 baixas: `GET settlements?limit=20&offset=0`, 20 linhas + botão “Carregar mais”; ao clicar, 31 linhas, sem duplicar, botão desaparece |
| 10 | Foco/Escape no modal | **PASSOU** | Ao abrir, foco no campo “Valor a baixar”; `Esc` fecha e devolve o foco ao botão “Baixar parcela” |
| 11 | Regressão: Caixa, Parcelas (lista) e Aprovação | **PARCIAL** | Caixa carrega e abre sessões; lista “Prestações” carrega e as descrições agora são link para o detalhe; “Voltar” retorna à lista. **Não há tela de Aprovação** para regredir; o próprio aviso diz “A fila de aprovações ainda não está disponível no client web.” |
| 12 | Textos em pt-BR (sem pt-PT) | **FALHOU** | O shell carrega `/dist/pt-PT-FYCPRLKR.js` e `/dist/finance.pt-PT-LT5ZFNVF.js`; abas “Prestações”, botão “Terminar sessão”, “Registar movimento” (caixa). A tela nova em si usa pt-BR (“Histórico de baixas”, “Baixar parcela”, “Baixa registrada”) |

**Extra (não pedido):** id inexistente → “Título não encontrado” com “Voltar para a lista de títulos” (bom; não mostra tela vazia).

---

## 3. Achados

### 1. MÉDIO — pt-PT residual no shell e em telas vizinhas (item 12)
- **Tela/rota:** `#/m/financeiro/parcelas` e `#/m/financeiro` (caixa).
- **Esperado:** textos em pt-BR, sem pt-PT.
- **Obtido:** bundles `pt-PT`; “Prestações” (pt-BR: “Parcelas”), “Terminar sessão” (pt-BR: “Sair”), “Registar movimento” (pt-BR: “Registrar”). A tela de detalhe nova está em pt-BR.
- **Impacto:** mistura de idiomas na mesma jornada; o guia em pt-BR não bate com a aba. Já era achado da auditoria de 06/12; a fatia não o resolveu.
- **Ação:** trocar o locale do client web para pt-BR (ou corrigir os rótulos compartilhados).

### 2. MÉDIO — `approval_id` do teto não persiste ao sair/recarregar
- **Tela/rota:** detalhe AP acima do teto.
- **Passos:** baixar R$ 800,00 em AP de R$ 800,00; ver o aviso com `approval_id`; navegar para outro título e voltar (ou recarregar).
- **Esperado (desenho §6.4):** o usuário repete a baixa manualmente **com o mesmo `approval_id`** depois da decisão.
- **Obtido:** o aviso e o `approval_id` desaparecem; a parcela volta a “Aberto” com “Baixar parcela” e nenhum lugar mostra o pedido pendente.
- **Impacto:** o operador perde o identificador e, se repetir, cria outro pedido de aprovação (inferido; não testado). A fila de aprovações não existe no web.
- **Ação:** persistir/mostrar o pedido pendente no título ou oferecer cópia/atalho do `approval_id`.

### 3. BAIXO/MÉDIO — botão “Baixar parcela” desabilitado sem explicação visível
- **Tela/rota:** parcela com saldo zero.
- **Esperado (desenho AC4):** tooltip “Parcela sem saldo”.
- **Obtido:** botão desabilitado; `aria-description="Parcela sem saldo"` existe (bom para leitor de tela), mas **nenhum tooltip visível** aparece ao passar o mouse (o botão tem `disabled:pointer-events-none`).
- **Impacto:** usuário vidente vê um botão apagado sem saber por quê.

### 4. BAIXO — 403 mostra a mensagem genérica do módulo, não a página “sem permissão para ver este título”
- **Tela/rota:** rota direta com o aprovador, que não tem `finance:read`/empresa.
- **Esperado (desenho §6.6):** “Você não tem permissão para ver este título”.
- **Obtido:** “Este módulo não está disponível para seu acesso nesta empresa.” + “Como obter acesso”.
- **Impacto:** mensagem não distingue falta de permissão de módulo indisponível; o caso “read-only com botão desabilitado” (AC2) não foi provado.

### 5. BAIXO — título legado “Pago” sem histórico
- **Tela/rota:** título `#30` (`b511f1d9…`), “Pago”, “Nenhuma baixa registrada ainda”.
- **Impacto:** dado de demonstração incoerente (pagamento antigo sem settlement). Não é defeito da tela nova; confunde a homologação.

---

## 4. Correlação entre módulos

**Funciona (provado):**
- Lista “Prestações” → link da descrição → detalhe do título → “Voltar” para a lista.
- Detalhe → baixa → status do título e da parcela → lista (o título aparece “Pago” após a baixa).
- Baixa em dinheiro → sessão de caixa aberta do usuário (checkbox e link no histórico); a sessão existia e foi usada.
- AP acima do teto → `APPROVAL_REQUIRED` → nenhum settlement e saldo intacto.
- Caixa (regressão) continua abrindo e listando sessões.

**Quebrado/ausente:**
- Aprovação: não há tela/fila no web; o aviso só informa que não está disponível.
- `approval_id` não é consultável depois do aviso.
- pt-PT no shell e em caixa.

---

## 5. Performance observada

| Operação | Requisições | Tempo | Payload |
| --- | --- | --- | --- |
| Abrir detalhe (título + parcelas + histórico) | 3 GET em paralelo | 154–358 ms | 612 B + 515 B + 313 B (histórico vazio) |
| Histórico com 20 linhas | 1 GET | 358 ms | 14,5 KB |
| Baixa (POST /payments) | 1 POST | < 1 s percebido; sem 429 | — |
| Lista de títulos (10 linhas) | 1 GET | ~130–160 ms | ~3–4 KB |

Sem spinner de página cheia; sem 5xx inesperado; sem 429. O histórico de 20 linhas em 14,5 KB é aceitável; “Carregar mais” evita payload maior.

---

## 6. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | pt-BR no shell (abas, sessão, caixa) | Médio | Mistura de idiomas; guia não bate | Não para a tela; sim para o critério 12 |
| 2 | Persistir/mostrar `approval_id` e o pedido pendente | Médio | Perde-se o pedido; risco de duplicar aprovação | Não |
| 3 | Fila/tela de aprovação | Alto | Aprovador não decide pelo web (achado 4 da auditoria) | Sim para o módulo |
| 4 | Tooltip visível em botão desabilitado | Baixo | Usuário não entende o bloqueio | Não |
| 5 | Página de 403 específica do título | Baixo | Mensagem genérica | Não |
| 6 | Guia do usuário da tela de detalhe/baixa | Médio | Suporte não documenta o fluxo | Não |
| 7 | Corrigir dados de demonstração “Pago sem baixa” | Baixo | Homologação confusa | Não |
| 8 | Estado read-only (botão desabilitado) testável | Médio | Não há usuário só-leitura para provar AC2 | Não |

---

## 7. Gaps e atualizações de documentação

| Tipo | Documento | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/userguide/erp-financeiro-parcelas.md` | Diz “tabela **somente leitura**” e “Não há ação de abrir, editar, baixar ou cancelar título nesta versão” | Atualizar: a lista agora linka para o detalhe e a baixa existe |
| DOC AUSENTE | `docs/userguide/` | Não há guia da tela de detalhe/baixa (campos, estados, 409, APPROVAL_REQUIRED, caixa) | Criar guia com o fluxo real |
| DOC DESATUALIZADA | `docs/design/fin-title-detail-settlement-screen.md` | Status “rascunho para revisão (sem código)” | Marcar como implementado e registrar as diferenças (403, aviso de aprovação, tooltip) |
| GAP | Desenho AC2/AC4 | Read-only com botão desabilitado e tooltip “Parcela sem saldo” | Implementar/testar ou ajustar o desenho |
| GAP | Desenho §6.6 | Página de 403 específica do título | Implementar ou decidir que a mensagem de módulo basta |

---

## 8. Não testado ou não provado

- Usuário com `finance:read` sem `finance:write`: botão desabilitado com tooltip (não existe usuário só-leitura em hml).
- Fila/tela de aprovação e decisão por segundo usuário (não existe no web).
- `approval_id` após decisão e retomada da baixa com o mesmo id (não exercitado).
- 404 de título de **outro tenant** (só id inexistente; sem credencial de segundo tenant).
- Offline e banner “Sem conexão” (não exercitado).
- Falha 503 só no histórico com “Tentar novamente” (não exercitado).
- Desmarcar o vínculo com o caixa antes de enviar (só o estado marcado foi usado).
- Duas requisições **simultâneas** com a mesma `Idempotency-Key` (o duplo clique síncrono gerou uma; corrida de rede não).
- Paginação acima de 31 baixas (o “Carregar mais” foi provado com 31).
- Acessibilidade completa (leitor de tela, ordem de tabulação inteira) e responsividade em largura estreita.
- O 403 do aprovador prova “não vê”; não prova a mensagem específica de título.

**Limitação de execução:** a conexão do navegador caiu algumas vezes (timeout/ECONNRESET). Depois de cada queda conferi o estado antes de repetir; uma abertura de caixa interrompida havia sido concluída e foi usada; um roteiro de AP interrompido não criou nada e foi refeito. Nenhuma ação foi repetida às cegas.

---

## 9. Capturas

- Detalhe AR inicial: `C:\Users\ronaldo\.agent-browser\tmp\screenshots\screenshot-1796594775154.png`
- AR após baixa parcial (R$ 300,00 Pix): `screenshot-1796594802899.png`
- Sobrepagamento com mensagem de saldo: `screenshot-1796594829785.png`
- AP acima do teto com `approval_id`: `screenshot-1796594966008.png`
- Vínculo com sessão de caixa (Dinheiro): `screenshot-1796595402355.png`
- Histórico com 20 linhas + “Carregar mais”: `screenshot-1796595414387.png`

Todas foram exibidas inline nesta conversa.
