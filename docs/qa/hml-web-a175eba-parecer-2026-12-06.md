# Homologação em hml — web a175eba (PR #200): pt-BR, 429, aprovação, tooltip, 403 e settlements

**Data:** 06/12/2026, 19:48–20:10 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `a175eba` (PR #200), bundles `app-QWOOCZTS.js` e `financeiro-KXDPTGE5.js`
**API:** `staging-78cf07d`
**Contas:** operador `ronaldo@amparius.com` (`finance:read` + `finance:write`), empresa Amparius Funerária Homologação; aprovador `aprovador.homolog0612@example.com` (sem `finance:write`/`finance:read`) para o 403.
**Método:** navegador real; dados de teste criados em hml. Nenhum segredo reproduzido.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** Os seis itens passaram. As ressalvas são de acabamento (aviso de 429 estático/sobreposto, preferência antiga pt-PT não migrada no servidor, recarregar ainda desloga antes de restaurar o aviso e o guia desatualizado sobre o `approval_id`), sem bloquear a entrega.

| # | Item | Veredito | Evidência principal |
| --- | --- | --- | --- |
| 1 | pt-BR no shell, Caixa e Parcelas, sem pt-PT, com preferência antiga pt-PT | **APROVADO** | `lang=pt-BR`; só `app-QWOOCZTS.js` e `financeiro-KXDPTGE5.js` (nenhum `pt-PT-*.js`); “Financeiro”, “Sair”, “Parcelas”, “Situação”, “Baixado”, “Registrar movimento”; `GET /ui-preference` ainda devolve `locale: pt-PT` (04/12) e o `localStorage` foi forçado a `pt-PT` — a tela continuou pt-BR |
| 2 | 429 mostra Retry-After e não desloga | **APROVADO** | 135 GETs a `/v1/finance/titles` → 119×200 + 16×429; a lista pela UI mostrou “Muitas solicitações. Tente novamente em 17 s.” e continuou logada (e-mail e “Sair” visíveis); após ~20 s, “Tentar novamente” carregou a lista |
| 3 | Recarregar mantém aviso e approval_id | **APROVADO** | AP `01a24d8d-f8b5-79fa-aa4a-c6bc468a9e62`: baixa de R$ 800,00 → `approval_id 01a24d8e-55da-7bf1-aa16-4268ca40abfb`; recarregar + login restaurou a rota e o mesmo aviso/ID, botão “Repetir baixa” |
| 4 | Tooltip do botão bloqueado por mouse e teclado | **APROVADO** | Título pago `01a24d62-ff6a-7e9f-9124-061f60caa2a2`: hover → tooltip visível (`opacity 1`, “Parcela sem saldo”); foco por teclado → visível; clique → **0** diálogos |
| 5 | Rota direta sem `finance:read` mostra a mensagem específica | **APROVADO** | Aprovador em `#/m/financeiro/parcelas?id=01a24d62-...`: “Você não tem permissão para ver este título” + “Como obter acesso”, sem tabela |
| 6 | GET /settlements autenticado (200) | **APROVADO** | Conta `ronaldo@amparius.com` (Amparius Funerária Homologação), título `01a24d62-ff6a-7e9f-9124-061f60caa2a2`: **200**, 3 itens; primeiro `payment_id 01a24d65-04ad-70fd-80a1-21225c1f6db3`, `method pix`, `reference COMP-1234` |

---

## 2. Achados

### 1. BAIXO — aviso de 429 é estático, sobrepõe o topo e não some sozinho
- **Tela:** lista “Parcelas” após o 429.
- **Obtido:** “Muitas solicitações. Tente novamente em 17 s.” fica fixo no topo, cobre parte do menu (“Cadastros” aparece cortado) e continua com “17 s” mesmo depois da janela; só sai em “Fechar”.
- **Esperado:** contagem regressiva ou sumiço ao expirar, sem cobrir a navegação.
- **Impacto:** o prazo mostrado envelhece e o usuário pode achar que ainda está bloqueado. O requisito (mostrar o Retry-After e não deslogar) foi atendido.

### 2. BAIXO — preferência antiga pt-PT continua gravada no servidor
- **Evidência:** `GET /v1/users/me/ui-preference` → `{"locale":"pt-PT","navMode":"top","updatedAt":"2026-12-04T19:37:40Z"}`.
- **Obtido:** o web normaliza para pt-BR e ignora o `localStorage` `amparius.locale=pt-PT`; a preferência no servidor não é migrada.
- **Impacto:** outro cliente que leia a preferência sem normalizar pode continuar em pt-PT. Para o web, o comportamento está correto.

### 3. BAIXO — recarregar ainda desloga antes de restaurar o aviso
- **Passos:** aviso de aprovação visível → recarregar a página → tela de login → entrar.
- **Obtido:** depois do login a rota e o aviso/`approval_id` voltam corretamente (sessionStorage), mas o operador precisa entrar de novo.
- **Impacto:** atrito; a persistência em si está correta e é o que o item 3 pedia.

### 4. BAIXO — tooltip aparece sobre o cabeçalho “Ações”
- **Tela:** parcela sem saldo.
- **Obtido:** o tooltip “Parcela sem saldo” fica acima do botão e cobre o rótulo da coluna. Funciona por mouse e foco, mas o posicionamento encobre o cabeçalho.

---

## 3. Correlação entre módulos

- **Localização ↔ telas:** o shell, Caixa e Parcelas agora compartilham pt-BR; o locale pt-PT foi removido do catálogo, e a preferência antiga é normalizada no cliente.
- **429 ↔ lista/detalhe:** o 429 de qualquer rota dispara um único aviso global; a lista mantém o erro local com “Tentar novamente” e a sessão permanece.
- **Aprovação ↔ detalhe ↔ reload:** o `approval_id` gerado no detalhe é guardado por tenant/empresa/usuário/título em `sessionStorage` e reaparece após recarregar e entrar de novo.
- **Permissão ↔ rota direta:** sem `finance:read`, a rota do título mostra a mensagem específica (não a tabela e não o genérico de módulo).
- **Settlements ↔ borda:** a leitura autenticada de `/settlements` responde 200 na conta de teste (a falha 401/403 do CI/CD não se reproduz aqui).

---

## 4. Performance observada

- Rajada de 135 GETs paralelos a `/v1/finance/titles?limit=1`: **119×200 + 16×429**; `Retry-After` de **17 s**.
- Após ~20 s, “Tentar novamente” recarregou a lista (10 títulos) sem novo 429.
- O aviso global aparece uma vez por resposta 429; nenhuma requisição repetida em loop e nenhum logout.
- Sem 5xx inesperado e sem travamento perceptível.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Fila/tela de aprovação e decisão pelo segundo usuário | Alto | O `approval_id` é gerado, mas ninguém aprova pelo web | Sim para o módulo |
| 2 | Persistir o pedido de aprovação além da aba (outra aba/outro dispositivo) | Médio | `sessionStorage` some em nova aba/dispositivo; o operador perde o ID | Não |
| 3 | Aviso de 429 com contagem/auto-dismiss e sem cobrir o menu | Baixo | Prazo envelhece e atrapalha a navegação | Não |
| 4 | Migrar/normalizar a preferência pt-PT no servidor | Baixo | Outros clientes podem continuar em pt-PT | Não |
| 5 | Atualizar o guia sobre o `approval_id` persistido, 429 e rótulo “Baixado” | Baixo | Guia contradiz a tela | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/userguide/erp-financeiro-parcelas.md` | Diz “O identificador não persiste ao recarregar a página”; em `a175eba` ele **persiste** (após login) | Atualizar o guia |
| DOC AUSENTE | Mesmo guia | Não descreve o aviso global de 429 (“Muitas solicitações…”) nem o Retry-After | Acrescentar estado de erro 429 |
| DOC DESATUALIZADA | Mesmo guia, tabela de campos | Situação da lista descrita como “Pago”; a lista mostra **“Baixado”** (o detalhe mostra “Pago”) | Alinhar o vocabulário |
| DOC DESATUALIZADA | `docs/userguide/erp-financeiro-parcelas.md` | Não menciona o tooltip “Parcela sem saldo” por mouse/foco | Acrescentar |

---

## 7. Não testado ou não provado

- 429 em outras rotas (login, caixa, settlements) e o comportamento do aviso antes de autenticar.
- Persistência do `approval_id` em **outra aba** ou outro dispositivo (só a mesma aba/recarga).
- Decisão da aprovação por segundo usuário e retomada com o mesmo ID (fila não existe no web).
- Preferência pt-PT em outro cliente (mobile/outro app).
- Leitor de tela e navegação completa por teclado além do foco no botão bloqueado.
- Recuperação do 429 sem clicar em “Tentar novamente” (só com o clique).

**Limitação de execução:** a conexão do navegador caiu algumas vezes (timeout/ECONNRESET). Conferi o estado antes de repetir; as leituras GET foram repetidas com segurança; nenhuma ação de escrita foi repetida.

---

## 8. Capturas

- Shell/Caixa em pt-BR com o aviso de 429: `screenshot-1796597939848.png`
- Aviso “Muitas solicitações… 17 s” e lista com “Tentar novamente”: `screenshot-1796597778512.png`
- Aprovação com `approval_id` após recarregar: `screenshot-1796597540766.png`
- Tooltip “Parcela sem saldo” visível: `screenshot-1796597613108.png`
- 403 específico do título (aprovador): `screenshot-1796597649755.png`

Todas em `C:\Users\ronaldo\.agent-browser\tmp\screenshots\` e exibidas inline nesta conversa.
