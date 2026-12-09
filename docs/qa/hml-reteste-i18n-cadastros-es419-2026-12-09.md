# Reteste em hml — i18n es-419 de Dados mestres/Acessos (web `1a86fa2`, API `c92bf2d`)

**Data:** 09/12/2026, 08:25–08:42 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `1a86fa2` — entry **`app-Z7C6A56W.js`**; chunk de Acessos `AccessAdmin-NTWQHSYP.js`
**API:** `c92bf2d` (conforme briefing)
**Cartão:** `g6EWmiHx` — i18n es-419 de Cadastros e Acessos
**Contas:** owner `ronaldo@amparius.com` (2 empresas); usuário sem leitura `ficticio-4525814de2-sem-leitura@example.invalid` (para o 403)
**Método:** navegador real, tudo pela UI; rede e CSP instrumentados; nenhuma senha ou token reproduzido.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** A tradução de Dados mestres/Acessos está completa nas telas pedidas: módulo/seções, lista de usuários, status, filtros, paginação, estados vazios, detalhe/criação/edição de usuário, grupos, detalhe/criação de grupo, matriz de permissões, vínculos, redefinição de senha e os erros específicos (403 de leitura e 409 de conflito) aparecem em espanhol, no tratamento **usted** (“Seleccione”, “Escriba”, “Ingrese”, “Revise”); nenhum texto de interface em pt-BR foi encontrado nessas telas.

Ressalvas: a **validação nativa do navegador** em campos obrigatórios exibe **“Preencha este campo.”** (pt-BR do navegador) em es-419 — visível ao enviar formulários vazios; e, no **Financeiro** (fora do escopo declarado do cartão, mas percorrido no roteiro), o diálogo “Abrir caja” ainda tem rótulos em pt-BR (“Ponto de caixa”, “Selecione um ponto”) e a tela de Aprovações está inteira em pt-BR — o botão de fechar desses diálogos, porém, está correto (“Cerrar”).

### Resultado por cenário

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Entry servido | **APROVADO** | Antes do login, `performance` carregou **`app-Z7C6A56W.js`**; após abrir Acessos, `AccessAdmin-NTWQHSYP.js`. |
| 2 | Troca para es-419 em runtime (sem reload) e com reload | **APROVADO** | pt→es sem reload (`navigation = 1`): menu virou **Finanzas / Datos maestros / Configuración**, botão **Cerrar sesión**, `html lang="es-419"`. Após recarregar, a sessão cai no login (débito conhecido) e a tela de login está em pt-BR; ao entrar de novo, o es-419 **persistiu** (Datos maestros/Cerrar sesión). |
| 3 | Dados mestres: usuários, grupos, detalhes, criação, permissões, vínculos, reset, filtros, paginação, vazios | **APROVADO** | Lista: **Crear usuario, Buscar usuarios, Estado, Todos, Pendiente de activación, Activo, Desactivado, Departamento en esta página, Ver detalles, Editar usuario, Reenviar invitación, Revocar sesiones, Gestionar asignaciones, Redefinir contraseña, Desactivar usuario**; vazio **“Ningún usuario coincide con los filtros.”**; paginação **“Página 1 de 3 / Anterior / Siguiente”**. Grupos: **Buscar grupos, Crear grupo, Grupo del sistema, Usuarios asignados: total no disponible, Editar grupo, Archivar grupo, Eliminar grupo**; vazio **“Ningún grupo coincide con la búsqueda.”**. Detalhe de grupo: **Nombre del grupo, Guardar nombre, Permisos del grupo, Permiso N, Módulo, Acción, Empresa, Toda la organización, Empresa activa, Alcance: Todos los registros, Quitar, Agregar permiso, Guardar permisos**. Criar grupo: **Código, Nombre, Guardar grupo**. Detalhe de usuário: **Nombre, Correo electrónico, Estado, Versión, Grupos, Sin grupos vinculados, Cerrar**. Criar usuário: **Grupos iniciales (al menos uno), Empresa de la asignación, Empresa activa, Toda la organización**; aviso **“Sin grupo, el usuario no podrá activar el acceso. Seleccione al menos un grupo.”** (usted), foco no 1º grupo. Reset: **Nueva contraseña, Confirmar nueva contraseña, Guardar nueva contraseña**; erros **“Las contraseñas no coinciden. Escriba la misma contraseña en ambos campos.”** e **“Ingrese una contraseña de al menos 6 caracteres que contenga letras y números”**. Vínculos: **Departamento de la asignación, Seleccione un departamento, Empresa activa, Quitar asignación**. Editar: **Nombre, Guardar nombre, Cerrar**. |
| 4 | Erros 403/409 | **APROVADO (mensagens específicas)** | 403 de leitura (usuário sem read): **“La lista de usuarios requiere permiso de lectura de usuarios.”**. 403 de módulo: **“No tiene acceso a este módulo en esta empresa. / Cómo obtener acceso”**. 409 de edição em duas abas: **“Los datos cambiaron. Revise la versión actual y confirme nuevamente.”** + **Actualizar datos / Cerrar**. O texto genérico **“403 — Acceso denegado.”** existe no catálogo (verificado no chunk), mas não foi renderizado nas telas alcançadas — ver “Não provado”. |
| 5 | 3 diálogos do Caixa/Financeiro e botão “Cerrar” | **APROVADO (fechar) / RESSALVA (textos)** | **Abrir caja**: X **“Cerrar”**; porém rótulos **“Ponto de caixa”**, **“Selecione um ponto”** e sufixo **“caixa já aberto”** em pt-BR. **Cerrar caja**: todo em espanhol, X **“Cerrar”**. **Registrar movimiento**: todo em espanhol, X **“Cerrar”**. |
| 6 | Regressão pt-BR | **APROVADO** | Voltou a **Cadastros / Usuários / Criar usuário / Buscar usuários / Status / Todos / Aguardando ativação / Ativo / Desativado**; detalhe com **Fechar**; 403 de leitura em pt: **“A listagem de usuários exige permissão de leitura de usuários.”**; diálogo de caixa com X **“Fechar”**. CSP **0** violações; sem 4xx/5xx inesperados (só o 409 intencional e os 403 provocados). |

---

## 2. Achados de teste

### 1. MÉDIO — validação nativa em pt-BR nos formulários em es-419

- **Tela/rota:** `#/cadastros/usuarios` → “Crear usuario”; `#/cadastros/grupos` → “Crear grupo”.
- **Passos:** com o app em es-419, abrir o formulário, deixar os campos obrigatórios vazios e enviar.
- **Esperado:** mensagem em espanhol (usted), como o restante do formulário.
- **Obtido:** o navegador mostra **“Preencha este campo.”** (idioma do navegador, pt-BR); foco vai para o primeiro campo inválido. `validationMessage` = “Preencha este campo.” em `name`, `email`, `code`.
- **Impacto:** texto pt-BR visível em es-419 justamente no estado de erro; quebra o critério de aceite. Recomendação: validação própria/localizada (ou `setCustomValidity`), em vez de depender da mensagem nativa.

### 2. MÉDIO (fora do escopo do cartão) — Financeiro ainda tem pt-BR em es-419

- **Tela/rota:** Financeiro → Caja/sesiones → “Abrir caja”; Financeiro → Aprovações.
- **Observado:** “Abrir caja” tem **“Ponto de caixa”**, **“Selecione um ponto”** e a opção com sufixo **“caixa já aberto”**; a tela **Aprovações** está inteira em pt-BR (“Aprovações financeiras”, “Pendentes”, “Ver detalhe”, “Aprovar”, “Rejeitar”, “Você solicitou este pedido…”) e a página de detalhe idem. O botão X dos três diálogos do caixa está correto (“Cerrar”).
- **Impacto:** o Financeiro não está no escopo declarado de `g6EWmiHx` (Cadastros/Acessos), mas é visível no roteiro e precisa de cartão próprio.

### 3. BAIXO (fora do escopo) — mensagem transitória de idioma atrasa um locale

- Ao trocar para es-419, aparece **“Salvando idioma…”** (pt); ao voltar para pt-BR, aparece **“Guardando el idioma…”** (es). O restante da tela já está no idioma novo. Configurações, não Cadastros.

### 4. Observação — reload desloga e tela de login é pt-BR

- Recarregar com sessão ativa leva ao login (débito conhecido “reload desloga”); a tela de login está em pt-BR. Após novo login, o es-419 persiste. Fora do escopo de Acessos.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Acessos → idioma:** a troca em runtime reflete em lista, filtros, detalhes, modais e mensagens de erro de Acessos, sem reload.
- **Acessos → permissões:** o 403 de leitura e o 403 de módulo têm mensagens específicas traduzidas; o 409 de concorrência também.
- **Caixa → idioma:** “Cerrar caja” e “Registrar movimiento” estão integralmente em espanhol; “Abrir caja” tem resíduos em pt-BR.

**Não provado:**
- O texto genérico **“403 — Acceso denegado.”** não foi exibido; os 403 reais usaram mensagens específicas.
- Os diálogos de arquivar/excluir grupo não foram abertos (evitaria alterar dados).

---

## 4. Performance e otimizações

- Sessão es-419: **105 requisições**, **0** violações de CSP e **1** 4xx intencional (409 de conflito); nenhum 5xx.
- Fase pt-BR: 4 requisições, **0** 4xx/5xx e **0** violações de CSP.
- Troca de idioma sem reload (`navigation = 1`) e sem lentidão perceptível; listas e modais responderam normalmente.
- Nenhuma otimização necessária para esta correção.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Mensagens de validação localizadas (não nativas) em es-419 | Médio | Texto pt-BR no estado de erro | Não, mas quebra o critério |
| 2 | Traduzir Financeiro (Aprovações e rótulos de “Abrir caja”) | Médio | Módulo misto em es-419 | Não — fora de `g6EWmiHx` |
| 3 | Traduzir a tela de login e a mensagem “Salvando/Guardando idioma” | Baixo | Textos pt/es trocados na borda | Não |
| 4 | Registrar no contrato i18n o tratamento formal “usted” para es-419 | Baixo | Decisão não documentada | Não |
| 5 | Provar o estado genérico “403 — Acceso denegado.” | Baixo | Cobertura do erro genérico | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC AUSENTE | `docs/contracts/i18n-v1.md` | Define es-419 como espanhol neutro latino-americano, mas não registra a decisão de tratamento **usted** usada nas telas. | Acrescentar a regra de tratamento formal. |
| DOC OK | `docs/userguide/` (pt-BR) | Guias continuam em pt-BR e descrevem “Cadastros/Usuários”; coerente para o usuário pt-BR. Não há guia es-419 ainda. | Nenhuma ação neste cartão. |
| DOC OK | `docs/contracts/identity-rbac-admin-v1.md` | Contrato inalterado; a correção é de catálogo de mensagens. | Nenhuma ação. |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 7. Não testado ou não provado

- **“403 — Acceso denegado.” / “403 — Acesso negado.” genéricos**: presentes no catálogo, não renderizados nos fluxos alcançados; os 403 reais têm mensagens específicas.
- **Diálogos de arquivar/excluir grupo**: não abertos para não alterar dados.
- **Criação efetiva de grupo** e **envio válido de reset** não foram usados para criar dados novos nesta rodada (o reset válido foi feito no usuário de teste sem leitura).
- **Leitor de tela real**, responsividade estreita e zoom.
- **429/503** reais (nenhum 5xx ocorreu).
- **Login em es-419**: a tela de login permaneceu em pt-BR após reload; não é escopo de Acessos.

**Dados de teste:** senha do usuário `ficticio-4525814de2-sem-leitura@example.invalid` redefinida pela UI para testar o 403 de leitura; registrada apenas em `d:/dados_hml_amparius.txt`. Nenhum grupo/usuário novo foi criado.
