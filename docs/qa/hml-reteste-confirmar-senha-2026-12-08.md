# Reteste em hml — “Confirmar nova senha” no reset administrativo (web `b49c176`)

**Data:** 08/12/2026, 09:25–09:35 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `b49c176` — bundle carregado `app-FJC4TBYV.js` (o anterior era `app-L3LWDLDT.js`)
**API/Caddy:** inalterados conforme o briefing (build de API anterior, `b73b3ac`)
**Fatia:** cartão Trello `SgsIiS8e` — campo “Confirmar nova senha” no modal “Redefinir senha” (Cadastros > Usuários)
**Conta usada:** usuário de teste ativo `teste.fatia3.0712@example.com` (não é o owner); senha final registrada apenas em `d:/dados_hml_amparius.txt`
**Método:** navegador real, tudo pela UI, com contagem de requisições instrumentada na própria página; nenhuma senha ou token reproduzido neste parecer.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** O campo de confirmação existe e funciona: divergência bloqueia sem POST, a política de senha bloqueia os três casos inválidos com foco correto, o envio válido gera **1 POST** com corpo contendo **somente `password` e `version`**, e a sessão antiga é revogada. Duas ressalvas não bloqueantes: o modal **não fecha sozinho** após o sucesso (permanece aberto com “Alteração salva.”) e, no locale **es-419**, os textos estáticos do modal continuam em português enquanto as mensagens de validação/sucesso aparecem em espanhol.

### Resultado por cenário

| # | Cenário | Veredito | Evidência principal |
| --- | --- | --- | --- |
| 1 | Modal mostra “Nova senha” e “Confirmar nova senha” | **APROVADO** | Modal “Redefinir senha de Teste Fatia3 AbaA” com dois campos `password` e `password_confirmation`, ambos `required` e `autocomplete="new-password"`. |
| 2 | Senhas diferentes: bloqueia, mensagem exata, foco na confirmação, 0 POST, mensagem some ao digitar | **APROVADO** | Mensagem **“As senhas não conferem. Digite a mesma senha nos dois campos.”** (`role=alert`), foco em `password_confirmation`, **0** POST em `/reset-password`; ao digitar, a mensagem desapareceu e a contagem continuou **0**. |
| 3 | Senha fora da regra: bloqueia, mensagem exata, foco em “Nova senha”, 0 POST | **APROVADO** | Testados `abc` (curta), `abcdef` (só letras) e `123456` (só números): os três exibiram **“Informe uma senha com pelo menos 6 caracteres, contendo letras e números”**, foco em `password`, **0** POST. |
| 4 | Senhas iguais e válidas: 1 POST, 200, modal fecha, sucesso; duplo clique = 1 POST; corpo só `password` e `version` | **APROVADO COM RESSALVA** | **1 POST** e **200**; corpo `{"password":"…","version":5}` (sem confirmação); “Alteração salva.”. Duplo clique síncrono no segundo reset: **1 POST** (`version: 6`), **200**. Ressalva: o modal **permaneceu aberto** — não fechou sozinho. Reenviar do mesmo modal após o sucesso usou `version: 7` e deu **200** (versão atualizada, sem 409). |
| 5 | Após o reset: sessão antiga revogada (401) e login com a nova senha funciona | **APROVADO** | Refresh da sessão aberta antes do reset → **401 `REFRESH_INVALID`**; recarregar a aba caiu no **login**; senha anterior → **401 `INVALID_CREDENTIALS`**; senha nova → **200** com token. |
| 6 | Escape fecha e devolve o foco; reabrir mostra campos limpos | **APROVADO** | `Esc` fechou (0 diálogos) e o foco voltou ao botão **“Redefinir senha”**; ao reabrir, os dois campos estavam vazios. |
| 7 | Rótulos associados, tabulação lógica, sem violação de CSP | **APROVADO** | `input.labels` = “Nova senha” e “Confirmar nova senha”; Tab: Nova senha → Confirmar nova senha → “Salvar nova senha”; **0** eventos `securitypolicyviolation` em todos os resets e na troca de idioma. |
| 8 | pt-BR (e es-419 se houver seletor) | **APROVADO COM RESSALVA** | pt-BR: textos e mensagens corretos. es-419: o seletor existe (Configurações > Idioma > “Español (Latinoamérica)”) e as mensagens aparecem traduzidas (“Las contraseñas no coinciden…”, “Ingresa una contraseña…”, “Cambio guardado.”), mas o heading, os rótulos, o aviso e o botão do modal continuam em português. |

---

## 2. Achados de teste

### 1. BAIXO — modal não fecha sozinho após o reset bem-sucedido

- **Tela/rota:** `#/cadastros/usuarios` → “Redefinir senha de …”.
- **Passos:** abrir o modal, preencher “Nova senha” e “Confirmar nova senha” com o mesmo valor válido, clicar em “Salvar nova senha”.
- **Esperado (critério 4):** 1 POST, 200, **modal fecha**, feedback de sucesso.
- **Obtido:** 1 POST, 200 e “Alteração salva.”, mas o modal **continua aberto** com os campos limpos; fecha apenas por “Fechar” (X ou rodapé) ou `Esc`. O mesmo modal mantém a mensagem de sucesso visível enquanto se digita uma nova senha, até o próximo envio.
- **Agravante verificado:** não há efeito colateral de versão — após o sucesso, o modal passou a usar a versão atualizada e um novo envio no mesmo modal deu **200**, não 409.
- **Impacto:** um clique extra; não bloqueia, não duplica e não perde dado.

### 2. MÉDIO — textos estáticos do modal de reset não acompanham o locale es-419

- **Tela/rota:** Configurações > Idioma > “Español (Latinoamérica)”; depois `#/cadastros/usuarios` → “Redefinir senha”.
- **Passos:** trocar o idioma para espanhol, abrir o modal e provocar uma divergência de senhas.
- **Esperado:** modal no idioma escolhido, como o restante da navegação (“Inicio”, “Finanzas”, “Configuración”, “Cerrar sesión”) e as próprias mensagens (“Las contraseñas no coinciden…”, “Cambio guardado.”).
- **Obtido:** heading “Redefinir senha de …”, aviso “As sessões do usuário serão encerradas após a redefinição.”, rótulos “Nova senha”/“Confirmar nova senha”, botão “Salvar nova senha” e “Fechar” **em português**, misturados com mensagens em espanhol no mesmo modal. A lista também mantém “Redefinir senha” em português, embora “Revocar sesiones” e “Reenviar invitación” estejam traduzidos.
- **Impacto:** usuário hispanofalante opera a ação principal em outro idioma; não bloqueia o fluxo pt-BR.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Reset → autenticação:** o reset revoga a família de refresh na hora (401 `REFRESH_INVALID`), a senha anterior deixa de autenticar (401) e a nova entra (200), coerente com o contrato `identity-rbac-admin-v1.md` (“Sucesso revoga imediatamente todas as sessões”).
- **Lista → versão otimista → reset:** o `version` lido na lista (5) foi enviado no primeiro reset; a resposta devolveu `version: 6`; o envio seguinte usou 6 e depois 7, sempre 200 — a versão é atualizada após o sucesso, sem 409 espúrio.
- **Idioma → mensagens:** a troca de locale em Configurações reflete nas mensagens de validação e de sucesso do modal (es-419), mas não nos textos estáticos — correlação parcial (achado 2).

**Não provado:**
- Auditoria do reset (evento/trilha) não foi inspecionada nesta rodada.
- Correlação com usuário `disabled` (o reset é oferecido pela UI também para inativo; não exercitado).

---

## 4. Performance e otimizações

- Abrir o modal **não gera requisição**: ele usa os dados já carregados da lista.
- Quatro resets bem-sucedidos: **251 ms, 294 ms, 427 ms e 654 ms** (Performance Resource Timing), resposta codificada de **356 B** (~656 B com cabeçalhos), corpo de requisição de ~40 B. Nenhum 429.
- O estado “Salvando…” aparece só durante a requisição; não houve spinner longo nem requisição repetida.
- Sugestões: nenhuma otimização necessária para este fluxo. Se o modal passar a fechar no sucesso, usar um toast/toast-region para o feedback, preservando a trava de duplo envio já existente (provada: 1 POST no duplo clique).

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Fechar o modal automaticamente após o sucesso (ou decidir e documentar que ele permanece aberto) | Baixo | Um clique extra e feedback preso ao modal | Não |
| 2 | Traduzir os textos estáticos do modal (heading, rótulos, aviso, botão, “Fechar”) para es-419 e pt-PT quando ativos | Médio | Usuário hispanofalante vê a ação principal em português | Não (para pt-BR) |
| 3 | Guia do usuário citar os dois campos e a mensagem de divergência | Baixo | Suporte sem o texto exato que o usuário vê | Não |
| 4 | Exercitar 429/503 reais e leitor de tela/responsividade (herdado da rodada anterior) | Baixo | Estados de erro e acessibilidade não provados | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/userguide/erp-acessos-usuarios.md` (linhas 62–65) | Diz apenas “informe a nova senha e confirme”; não nomeia **“Confirmar nova senha”** nem a mensagem “As senhas não conferem…”. | Atualizar o passo e citar a mensagem exata. |
| DOC INCOMPLETA | `docs/contracts/i18n-v1.md` (cobertura de chaves, linhas 185–190; fallback `es-419 → pt-BR`, linha 17) | O contrato admite fallback documentado, mas o modal mistura português (textos estáticos) e espanhol (mensagens) na mesma tela; não há evidência de chaves es-419 para os textos novos. | Decidir: criar as chaves es-419 do modal ou registrar o fallback explicitamente; alinhar com a cobertura de chaves. |
| DOC OK | `docs/contracts/identity-rbac-admin-v1.md` (linhas 264–277) | Corpo documentado `{"password":"...","version":1}` e revogação de sessões batem com o observado; confirmação é só de cliente, não muda o contrato. | Nenhuma ação. |

> Observação: os arquivos de `docs/userguide/` já estavam modificados na árvore de trabalho por outro bot; esta leitura foi somente para conferência, sem edição.

---

## 7. Não testado ou não provado

- **pt-PT:** o seletor oferece apenas pt-BR e es-419; pt-PT não foi exercitado.
- **Enter** dentro dos campos para submeter (foi testado clique e duplo clique).
- **Leitor de tela, zoom e largura estreita** do modal.
- **429/503 reais** e queda de rede no meio do reset.
- **Trilha de auditoria** do reset e comportamento com usuário `disabled`.
- **Paste/autofill** no campo de confirmação (o `autocomplete=new-password` está presente).
- A senha final do usuário de teste foi registrada no arquivo local; a conta usada é ativa e recuperável pelo administrador.

**Dados de teste:** 4 resets no usuário `teste.fatia3.0712@example.com` (versões 5→6→7→8); senha final conhecida apenas no arquivo local. Nenhum dado de outro tenant foi acessado.
