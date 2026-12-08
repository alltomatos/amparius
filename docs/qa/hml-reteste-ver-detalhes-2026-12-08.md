# Reteste em hml — “Ver detalhes” do usuário (web `3525462` + API `c92bf2d`)

**Data:** 08/12/2026, 14:52–15:04 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `3525462` — bundle carregado `app-VZKYIBZQ.js` (o anterior era `app-FJC4TBYV.js`)
**API:** `c92bf2d` (conforme briefing); borda Caddy `15488042…df59`, upstream `18083`
**Cartões:** Trello `H9LmIIHA` e `KicFpqpU`
**Contas:** owner `ronaldo@amparius.com`; usuário ativo `teste.fatia3.0712@example.com`; usuários criados pela UI: `detalhe.semgrupo.0812@example.com` (sem grupos, pendente) e `ativacao.detalhe.0812@example.com` (grupo DEMO Aprovador Fila 0712, ativo).
**Método:** navegador real, tudo pela UI, com instrumentação de rede na própria página (método, URL, status, duração e corpo); nenhuma senha ou token reproduzido neste parecer.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** O botão “Ver detalhes” existe em todas as 30 linhas, com nome acessível “Ver detalhes de …”; a primeira abertura faz **1 GET** ao detalhe com **200** e mostra nome, e-mail, status, versão e grupos com a empresa de cada vínculo (global → “Todas as empresas”; empresa → nome); usuário sem grupos mostra estado vazio; não há vazamento entre aberturas; foco/Escape corretos; 404 mostra “Recarregar a lista” e recupera; não há chamada ao seletor de empresa ao abrir; logout→login sem reload mantém o seletor correto; e listar/editar/resetar/ativar seguem funcionando, sem violações de CSP.

Ressalvas não bloqueantes: em reaberturas sem mutação local o detalhe vem de cache (0 GET; pode ficar velho se outro usuário alterar em outra aba); no locale es-419 o **valor** do status (“Ativo”) e o botão “Fechar” continuam em português, embora título, rótulos e “Todas las empresas” estejam traduzidos; e usuário criado sem grupos não conclui a ativação (403 “Empresa indisponível”, coerente com o contrato, mas sem aviso na criação).

### Resultado por cenário

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | “Ver detalhes” em cada linha, nome acessível “Ver detalhes de …” | **APROVADO** | 30 usuários em 3 páginas (12 + 12 + 6); **todas** as linhas com botão `Ver detalhes de <nome>` (`aria-expanded=false`). |
| 2 | Abrir: 1 GET com 200; nome, e-mail, status, versão e grupos com a empresa | **APROVADO** | `GET /v1/identity/users/01a25257…` **200**, **143 ms**, corpo 356 B, sem hash/token. Modal: Nome “Teste Fatia3 AbaA”, E-mail, Status **Ativo**, Versão **9**, “DEMO Aprovador Fila 0712 · **Amparius Funerária Homologação**”. Owner (vínculo global): “Proprietario · **Todas as empresas**”. Filial: “DEMO Filial 0712 · **Amparius Filial Homologação**”. Multi: dois grupos, cada um com sua empresa. |
| 3 | Usuário sem grupos: estado vazio e `groups: []` | **APROVADO** | Detalhe de `detalhe.semgrupo.0812@example.com`: corpo `"groups":[]`; tela “Grupos / **Sem grupos vinculados.**”; status “Aguardando ativação”. |
| 4 | Abrir dois usuários em sequência sem vazar o primeiro | **APROVADO** | Sequência sem grupo → filial → multi: cada modal mostrou apenas os dados do usuário clicado; nenhum nome/e-mail anterior no texto; “Carregando detalhes…” entre aberturas. |
| 5 | Foco entra no diálogo; Escape fecha e devolve o foco à linha | **APROVADO** | Ao abrir, foco no botão “Fechar” dentro do diálogo; `Esc` fechou (0 diálogos) e o foco voltou ao botão `Ver detalhes de Teste Fatia3 AbaA`. |
| 6 | 404 mostra “Recarregar a lista”; 403 sem permissão | **APROVADO (404) / NÃO PROVADO (403)** | 404: uma requisição de detalhe foi reescrita para um UUID inexistente; API **404 `USER_NOT_FOUND`** e tela “Usuário não encontrado. A lista pode estar desatualizada; recarregue-a.” com **Recarregar a lista**, **Tentar novamente** e **Fechar**; ao clicar, a lista recarregou e o detalhe voltou **200**. 403: a rota exige `identity.user:read`, a mesma da listagem; sem essa permissão a tela não chega ao botão — ver “Não provado”. |
| 7 | Sem chamada nova ao seletor de empresa ao abrir; logout→login sem reload | **APROVADO** | Zero requisições a qualquer endpoint de empresa durante as aberturas. Logout e login na mesma aba sem reload (1 entrada de navegação): seletor mostrou as 2 empresas corretas e o detalhe abriu **200**. |
| 8 | Regressão: listar, editar nome, reset com confirmação, ativação; CSP | **APROVADO** | Lista 200; edição de nome **200** e card atualizado; reset **1 POST 200**, sessão revogada (refresh **401**), senha antiga **401** e nova **200**; ativação com grupo **200** e login automático; **0** violações de CSP. |
| 9 | pt-BR e es-419 nos textos do detalhe | **APROVADO COM RESSALVA** | pt-BR completo. es-419: “Detalles de…”, “Nombre”, “Correo electrónico”, “Estado”, “Versión”, “Grupos”, “Todas las empresas”; mas o valor do status continua **“Ativo”** e o botão **“Fechar”** segue em português. |

---

## 2. Achados de teste

### 1. BAIXO — reabrir o mesmo usuário sem mutação local não refaz o GET (cache)

- **Tela/rota:** `#/cadastros/usuarios` → “Ver detalhes”.
- **Passos:** abrir “Teste Filial 0712” (1 GET), fechar, reabrir (0 GET).
- **Esperado (brief):** 1 GET por abertura.
- **Obtido:** 1 GET na primeira abertura; reaberturas usam cache e não consultam a API. Uma mutação local invalida: após editar o nome, a abertura seguinte fez novo GET e mostrou nome e **versão 2** atualizados.
- **Impacto:** se outro administrador alterar o usuário em outra aba/sessão, o detalhe reaberto pode mostrar status/versão antigos até logout ou recarga da lista. Não bloqueia; a leitura é informativa.

### 2. BAIXO — es-419 incompleto no detalhe (valor do status e “Fechar”)

- **Tela/rota:** Configurações > Idioma > “Español (Latinoamérica)”; `#/cadastros/usuarios` → detalhe.
- **Esperado:** todo o texto do detalhe no idioma escolhido.
- **Obtido:** título, rótulos e “Todas las empresas” em espanhol; **“Ativo”** (valor do status) e **“Fechar”** (botão) permanecem em português. A lista também mantém “Redefinir senha” e “Gerenciar vínculos” em português (fora desta fatia).
- **Impacto:** mistura de idiomas para usuário hispanofalante; não bloqueia.

### 3. BAIXO — usuário criado sem grupos recebe convite que não conclui a ativação

- **Tela/rota:** Criar usuário sem marcar grupos → link de ativação → “Ativar conta”.
- **Esperado:** ativação conclui ou a criação avisa que é preciso um grupo.
- **Obtido:** `POST /v1/auth/bootstrap/complete` **403** e tela “**Empresa indisponível** / Peça a quem administra o sistema para verificar seu acesso e abra o link novamente.” É coerente com o contrato (sem permissão efetiva na empresa → `NO_PERMISSION`), mas a criação não alerta que o convite será inutilizável até haver vínculo. Com grupo, a ativação deu **200** e login automático.
- **Impacto:** convite perdido até o administrador vincular um grupo e reenviar; a mensagem orienta o usuário, mas não o administrador no momento da criação.

### 4. Observação — a lista não se atualiza sozinha entre abas

- Após ativar um usuário em outra aba, o card na lista do administrador continuou “Aguardando ativação”; o detalhe (busca nova) mostrou **Ativo** e versão 1. Recarregar a lista corrige. Não é defeito desta fatia, mas explica divergência momentânea entre card e detalhe.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Criação → ativação → detalhe:** usuário criado com grupo foi ativado pelo link (`bootstrap/complete` 200, login automático) e o detalhe passou a mostrar `status: active` e o grupo com a empresa.
- **Edição → detalhe:** editar o nome invalidou o cache e a abertura seguinte trouxe nome e `version` novos, sem ação manual.
- **Reset → autenticação:** reset com confirmação revogou a sessão (refresh 401) e a senha antiga deixou de autenticar (401); a nova entrou (200).
- **Detalhe → permissões:** corpo sem `password_hash`/token; grupos com `companyId: null` renderizados como “Todas as empresas”.

**Não provado:**
- 403 no detalhe sem `identity.user:read` (mesma permissão da lista; não há usuário somente-leitura com credencial sem mexer em fixture de outro teste).
- Atualização do detalhe quando a alteração acontece em outra aba/sessão (cache local).

---

## 4. Performance e otimizações

- 13 chamadas de detalhe observadas; as **200** ficaram entre **138 ms e 315 ms** (mediana ~150 ms), com corpo de **192–517 B**; o 404 forçado levou **184 ms** e 119 B. Nenhum 5xx.
- Abrir o modal mostra “Carregando detalhes…” apenas durante a chamada; sem spinner longo.
- **Zero** requisições ao seletor de empresa durante as aberturas — o dado vem da sessão/login.
- Reaberturas usam cache (0 requisição), o que reduz tráfego; se o produto quiser garantir versão vigente, invalidar ao abrir ou ao focar a janela resolveria sem custo perceptível.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Invalidar/atualizar o detalhe ao reabrir ou ao voltar o foco, para não exibir status/versão antigos de outra aba | Baixo | Administrador pode decidir com dado velho | Não |
| 2 | Traduzir o valor do status e o botão “Fechar” no es-419 (e revisar “Redefinir senha”/“Gerenciar vínculos” da lista) | Baixo | Mistura de idiomas | Não |
| 3 | Avisar na criação de usuário sem grupo de que a ativação só funciona após vínculo | Baixo | Convite inutilizável até correção | Não |
| 4 | Provar 403 do detalhe e os fallbacks “Empresa ativa”/“Outra empresa” | Baixo | Cobertura incompleta | Não |
| 5 | Acessibilidade (leitor de tela), responsividade estreita e zoom no modal | Baixo | Não avaliado nesta rodada | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC AUSENTE | `docs/userguide/erp-acessos-usuarios.md` | O guia lista “Editar”, “Redefinir”, “Gerenciar vínculos” etc., mas **não descreve “Ver detalhes”**: campos exibidos, empresa por vínculo, “Todas as empresas”, estado “Sem grupos vinculados.” e o erro com “Recarregar a lista”. | Acrescentar a ação e os estados. |
| DOC OK | `docs/contracts/identity-rbac-admin-v1.md` (l. 184–198) | Contrato descreve a rota, campos, `companyId: null` = todo o tenant, `404 USER_NOT_FOUND` para inexistente/outro tenant e `403` sem permissão; o observado confere (o 403 não foi exercitado). | Nenhuma ação. |
| DOC INCOMPLETA | `docs/contracts/i18n-v1.md` (cobertura/fallback) | O detalhe traduz rótulos, mas não o valor do status nem o botão “Fechar”; não há evidência de chave es-419 para esses textos. | Criar as chaves ou registrar o fallback; alinhar a cobertura. |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 7. Não testado ou não provado

- **403 no detalhe** sem `identity.user:read`: a permissão é a mesma da listagem, então sem ela a tela não exibe o botão; não havia usuário somente-leitura com credencial e não alterei fixtures de outros testes.
- **Fallbacks “Empresa ativa”/“Outra empresa”**: só existem empresas conhecidas no tenant A (matriz e filial); não foi possível criar vínculo para empresa fora do seletor.
- **404 por usuário realmente removido**: usei reescrita de uma requisição para UUID inexistente (instrumentação de rede), não exclusão real.
- **Cache entre abas/sessões**: a invalidação foi provada só para mutação na mesma sessão.
- **Leitor de tela, responsividade estreita, zoom** do modal.
- **pt-PT**: o seletor oferece pt-BR e es-419 apenas.

**Dados de teste:** usuário sem grupos `detalhe.semgrupo.0812@example.com` (pendente) e usuário ativado `ativacao.detalhe.0812@example.com`; senha final do usuário habitual e códigos de ativação registrados apenas em `d:/dados_hml_amparius.txt`.
