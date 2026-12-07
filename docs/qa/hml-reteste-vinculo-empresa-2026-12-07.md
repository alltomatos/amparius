# Reteste em hml — FATIA 1: vínculo usuário↔empresa explícito (API `staging-e50bc68`)

**Data:** 07/12/2026, 15:18–15:55 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**API:** `staging-e50bc68` (main `e50bc68`, fatia 1 do vínculo usuário-empresa)
**Web:** `61ce8f7` (inalterado)
**Tenant:** `01a22c81-1252-7e43-bb12-d82b415917f4`
**Empresas:** original `01a22c81-126f-79fd-b311-35eedbce124c` (Amparius Funerária Homologação) e Filial `01a251b9-ea82-73f7-b753-07952b798226` (Amparius Filial Homologação)
**Contas:** owner `ronaldo@amparius.com` (`01a22c81-128b-7000-aa5b-966cbcf7d264`); usuário de teste `teste.filial0712@example.com` (`01a251cb-24cf-7077-b706-e3afbb02ed19`); aprovador `aprovador.homolog0612@example.com`.
**Método:** navegador real; vínculo explícito provado com usuário de teste separado; vínculo do owner restaurado pelo CI/CD e verificado por mim. Nenhuma senha reproduzida.

---

## 1. Veredito final

**APROVADO COM RESSALVAS.** O vínculo explícito por empresa funciona (teste com usuário restrito à Filial), o owner opera nas **duas** empresas com vínculo global, o `403 COMPANY_NOT_ALLOWED` foi **provado** para empresa inexistente e o aprovador permaneceu inalterado.

Ressalvas (não bloqueiam o backend da fatia, mas bloqueiam o aceite de tela/produto): a UI ainda não oferece empresa explícita no vínculo; mover o último vínculo global do owner o deixa sem empresa (achado de produto); a lista de caixa é tenant-wide; grupo sem `context:read` deixa o seletor vazio; e a ordem de checagem faz o código de erro depender da cobertura do chamador.

---

## 2. Resultado do passo pendente (owner global + 403)

| Verificação | Resultado | Evidência |
| --- | --- | --- |
| Owner restaurado com vínculo global | **OK** | `GET /v1/identity/users/{uid}/groups` → `[{group: owner, companyId: null}]`; `GET /v1/companies` → **200** com os 2 ids; login e tela “Escolha a empresa” com as duas |
| Owner opera na empresa **original** | **OK** | Entrou pela original; 4 módulos; **sem `NO_PERMISSION`**; `/v1/auth/*` 200 |
| Owner opera na **Filial** | **OK** | Troca no seletor → Filial; 4 módulos; `POST /v1/auth/refresh` 200; sem 403 |
| `PUT` com `companyId` **inexistente** | **403 `COMPANY_NOT_ALLOWED`** | Corpo: `{"code":"COMPANY_NOT_ALLOWED","message":"empresa não pertence ao tenant"}`; nenhuma escrita |
| Vínculo parcial após o PUT inválido | **Nenhum** | Antes e depois: `[{group: owner, companyId: null}]` |
| Empresa de **outro tenant** | **NÃO PROVADO** | Não tenho UUID de outro tenant em hml; o caminho é o mesmo (`EXISTS ... tenant_id`) do inexistente — inferência, não prova |
| Aprovador inalterado | **OK** | 1 empresa; `GET /v1/companies` 200; fila com **8 pendências**; sem 403 |

---

## 3. Resultado por passo (roteiro final)

| # | Passo | Resultado | Evidência |
| --- | --- | --- | --- |
| 1 | Vínculo explícito com a Filial | **APROVADO com usuário de teste** | Grupo `DEMO Filial 0712` (`finance:read` + `context:read`, “Empresa ativa” = Filial); usuário `teste.filial0712@example.com` criado pela UI com esse grupo e “Empresa ativa” (Filial); ativação via `POST /v1/auth/bootstrap/complete` → 200; login 200; `GET /v1/companies` **200 com 1 empresa (Filial)**; seletor só com a Filial |
| 2 | Trocar para a Filial e usar o Financeiro | **APROVADO** | Usuário de teste na Filial com Financeiro; owner na Filial e na original, ambos 200 |
| 3 | Aprovador inalterado | **APROVADO** | 1 empresa, fila com 8 pendências |
| 4 | GAP da UI + prova por API | **CUMPRIDO** | UI só oferece “Empresa ativa”/“Todo o tenant”; o teste usou a Filial como ativa; o vínculo do owner à Filial foi por API na rodada anterior |
| 5 | Empresa inexistente → 403 `COMPANY_NOT_ALLOWED` | **APROVADO** | 403 `COMPANY_NOT_ALLOWED` (“empresa não pertence ao tenant”), sem vínculo parcial |
| 6 | Pedido na Filial / isolamento na fila | **PARCIAL** | Fila da Filial vazia com filtro ligado; “Ver de todas as empresas” mostra os 8 da original. Criação de pedido na Filial não provada (sem tela de título) |

---

## 4. Ações executadas (UI × API)

1. **Usuário de teste (UI):** grupo `DEMO Filial 0712` (`demo_filial_0712`) com `finance:read` e `context:read` em “Empresa ativa” (Filial), alcance “Todos os registros” (v3); usuário `teste.filial0712@example.com` com esse grupo e empresa “Empresa ativa” (Filial); código de ativação devolvido pela UI.
2. **Ativação (API, por não existir tela):** `POST /v1/auth/bootstrap/complete` com token + senha + `companyId` da Filial → **200**.
3. **Restauração do owner:** feita pelo **CI/CD** (`Proprietario`, `company_id = NULL`), conforme relato; **verificada por mim** via `GET groups` e `GET /v1/companies` (2 empresas).
4. **403:** `PUT /v1/identity/users/{uid}/groups/{ownerGroup}` com `companyId = 00000000-0000-7000-8000-000000000000` → **403 `COMPANY_NOT_ALLOWED`**; grupos inalterados.
5. **Navegação:** owner entrou pela original e trocou para a Filial; sem `NO_PERMISSION` em nenhuma.

---

## 5. Achados

### 1. CRÍTICO (produto, registrado; não corrigido) — mover o último vínculo global do owner o deixa sem empresa

- **Passos:** owner com `owner · Todo o tenant`; PUT/“Salvar vínculo” com `companyId` da Filial; tentar a original.
- **Obtido:** o vínculo global é **movido** (PK `(tenant,user,group)`); refresh para a original → **403 `NO_PERMISSION`**; a UI mostra o código cru. O owner não consegue reverter pela UI (sem cobertura global).
- **Regra proposta (decisão do Líder, a validar com Arquiteto/Analista):**
  1. **Bloquear ou avisar** a troca do último vínculo global de um `owner` (ou de qualquer usuário com o único acesso global).
  2. **Incluir `company_id` na PK** do vínculo, permitindo o mesmo grupo em empresas diferentes (global + Filial) sem mover o global.
- **Impacto:** um grupo com matriz e filial pode perder o administrador ao “vincular” a filial; recuperação exige banco/control plane.

### 2. MÉDIO — a UI não oferece empresa explícita no vínculo

- **Telas:** “Criar usuário” e “Gerenciar vínculos” → “Empresa do vínculo”: só “Empresa ativa”/“Todo o tenant”.
- **Consequência:** vincular a empresa que não é a ativa só por API; o teste contornou ativando a Filial.

### 3. MÉDIO/ALTO — leitura de caixa/títulos é tenant-wide com a Filial ativa

- **Observado:** token da Filial; `GET /v1/finance/cash-sessions` devolveu sessões da original; `GET /v1/finance/titles` devolveu títulos da original. **Títulos são documentados tenant-wide**; o contrato de caixa diz “empresa do principal”, mas o GET não filtra. Pontos de caixa são por empresa.
- **Decisão necessária:** filtrar caixa por empresa ou documentar tenant-wide como títulos.

### 4. MÉDIO — grupo sem `context:read` deixa o seletor de empresa vazio

- **Obtido:** usuário de teste com `finance:read` apenas: login 200 e Financeiro, mas `GET /v1/companies` 403 e seletor vazio, sem explicação. Com `context:read`, 200 e seletor com a Filial.

### 5. BAIXO — ordem de checagem faz o código de erro depender da cobertura do chamador

- **Observado:** com o owner restrito (sem cobertura global), o PUT para empresa inexistente respondeu `PERMISSION_ESCALATION`; com o owner global, respondeu `COMPANY_NOT_ALLOWED`. O contrato espera este último sempre.
- **Impacto:** um operador sem cobertura recebe o código errado; não há vínculo parcial.

### 6. BAIXO — coluna “Empresa” da fila mostra o UUID até a consulta de nomes resolver

- **Observado** na primeira renderização; depois exibe o nome.

---

## 6. Correlação entre módulos

**Funciona (provado):**
- Vínculo explícito → login/empresa: usuário de teste restrito à Filial (1 empresa) e owner global (2 empresas), ambos com Financeiro.
- Aprovações → empresa: fila da Filial vazia com filtro ligado; “Ver de todas as empresas” mostra os 8 da original.
- Pontos de caixa → empresa: a Filial só vê o próprio `legacy`.
- Aprovador ↗ vínculo: inalterado.

**Quebrado/ambíguo (provado):**
- Caixa → empresa: lista de sessões não filtra.
- Vínculo global do owner → Filial: lockout da original (achado de produto).
- Grupo sem `context:read` → seletor vazio + 403 em `/v1/companies`.

**Não provado:**
- Empresa de outro tenant (sem UUID); criação de pedido na Filial; decisão por aprovador da Filial; isolamento entre tenants.

---

## 7. O que falta para a fatia ficar pronta

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Bloquear/avisar a troca do último vínculo global do owner; PK com `company_id` | Crítico | Lockout do administrador em produção | Sim (produto) |
| 2 | Seletor de empresa explícita nas telas de usuário/vínculo | Médio | Operador não vincula outra empresa pela UI | Sim para o aceite de tela |
| 3 | Filtrar caixa por empresa ou documentar tenant-wide | Médio/Alto | Exposição entre empresas | Sim para multiempresa |
| 4 | Documentar/validar `context:read` no grupo de filial | Médio | Seletor vazio sem explicação | Não |
| 5 | Validar empresa antes da escalada (código sempre `COMPANY_NOT_ALLOWED`) | Baixo | Código de erro depende da cobertura | Não |
| 6 | Estado de carregamento na coluna “Empresa” | Baixo | UUID transitório | Não |

---

## 8. Gaps e documentação

| Tipo | Documento/trecho | O que foi visto | Ação |
| --- | --- | --- | --- |
| DOC DESATUALIZADA | `docs/contracts/identity-rbac-admin-v1.md` §Escopo | O código só devolve `COMPANY_NOT_ALLOWED` se o chamador tiver cobertura global; sem ela vem `PERMISSION_ESCALATION` | Corrigir a ordem ou documentar a dependência |
| GAP | `docs/contracts/finance-cash-sessions-v2.md` §Sessões | `GET /cash-sessions` devolve sessões de outra empresa | Declarar tenant-wide (como títulos) ou filtrar |
| DOC AUSENTE | `docs/userguide/erp-acessos-usuario-vinculos.md` | Não descreve escolher empresa, mover vínculo global nem `context:read` | Atualizar com a tela real |
| DOC AUSENTE | `docs/userguide/` | Sem página da tela “Escolha a empresa” e da ativação por código | Criar |
| DOC DESATUALIZADA | `docs/qa/matrizes-rbac-financeiro-2026-12-07.md` | Antes do teste, a UI não oferecia empresa; agora o fluxo com a Filial ativa funciona | Atualizar a matriz |

---

## 9. Não testado ou não provado

- Empresa de **outro tenant** (não há UUID; o caminho é o mesmo do inexistente — inferência).
- Criação de pedido na Filial e decisão por um aprovador da Filial.
- Tela de ativação com UI e remoção do convite: **não estão no web 61ce8f7** (decisão do Ronaldo ainda não publicada).
- Acessibilidade/responsividade da tela “Escolha a empresa”.
- Regressão funcional ampla da empresa original após a restauração (só o acesso e o Financeiro foram conferidos).

---

## 10. Evidências e dados

- Owner restaurado: `GET groups` → `[{owner, null}]`; `GET /v1/companies` → 200 com `01a22c81-126f…` e `01a251b9-ea82…`; original com 4 módulos; Filial com 4 módulos; sem `NO_PERMISSION`.
- `PUT` inválido: **403 `COMPANY_NOT_ALLOWED`** — `{"code":"COMPANY_NOT_ALLOWED","message":"empresa não pertence ao tenant"}`; grupos antes/depois iguais (sem vínculo parcial).
- Usuário de teste: criação 200; bootstrap 200; login 200; `GET /v1/companies` 200 com 1 empresa (Filial); seletor com a Filial; Financeiro.
- Aprovador: 1 empresa; fila com 8 pendências.
- Grupo de teste: `DEMO Filial 0712` v3 (`finance:read`, `context:read`, “Empresa ativa”).
- Capturas: `screenshot-1796668003289.png` (código `NO_PERMISSION` antes da restauração) e capturas da fila/tela “Escolha a empresa” de 07/12.
- Credenciais do usuário de teste registradas apenas em `d:/dados_hml_amparius.txt`.

**Conclusão para o Líder:** o passo pendente está **fechado**; a fatia 1 fica **APROVADA COM RESSALVAS** (backend e vínculo explícito OK; restam UI de empresa, regra do último vínculo global, escopo de caixa e `context:read`).
