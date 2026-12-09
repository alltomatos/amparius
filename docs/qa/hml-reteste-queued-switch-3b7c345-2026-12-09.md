# Reteste em hml — troca de empresa enfileirada (web `3b7c345`, API `c92bf2d`)

**Data:** 09/12/2026, 13:48–13:58 (America/Fortaleza)
**Ambiente:** https://hml.amparius.com
**Web:** `3b7c345` (PR #229, cartão `9qdVmH9Q`) — entry **`app-MMWPD34H.js`** (inalterado) + clássicos da raiz
**API:** `c92bf2d`
**Referência:** `docs/qa/pr229-queued-switch-4d52ffa-parecer.md`
**Contas:** owner `ronaldo@amparius.com` (2 empresas) e `tenant-b.admin@hml.amparius.com` (B, outro tenant)
**Método:** navegador real; latência do `POST /v1/auth/refresh` instrumentada no `fetch`; rede, CSP e erros de JS monitorados. Nenhuma senha ou token reproduzido.

---

## 1. Veredito

**APROVADO COM RESSALVAS.** O hash do clássico confere (**`auth-session.js` = `c0fcd1021872880c361a6f5cb0ed9010ccc4c07af29133e65b9897dd1649ee45`**), o entry e o `client-api.js` (`41b635d0…`) estão corretos. Na corrida principal (troca de A com refresh atrasado, Sair e login B antes da resposta), **B manteve a empresa e a sessão**, sem “SESSION_CLOSED”/“REFRESH_INVALID” na tela. A fila normal na mesma sessão (duas trocas seguidas) funcionou e terminou na empresa pedida. Regressões de troca, Sair, expiração (Acessos e Aprovações) e senha errada passaram, sem 5xx/CSP/erro JS.

Ressalva de cobertura: na variante de **duas trocas** em A, a segunda seleção **não gerou um segundo `POST /auth/refresh`** enquanto a primeira estava pendente — a UI coalesceu a intenção; B ficou intacto, mas a corrida com **duas requisições em voo** não foi reproduzida.

### Resultado por cenário

| # | Cenário | Veredito | Evidência |
| --- | --- | --- | --- |
| 1 | Troca em A + Sair + login B antes da resposta do refresh | **APROVADO** | Refresh de A atrasado **12 s**; Sair e login B antes; refresh concluiu **depois** do login B. B permaneceu em **“Empresa Tenant B Teste”**, com token, `#/home`, **sem** códigos crus e sem alertas; CSP/erros 0. |
| 2 | Duas trocas em A + Sair + login B | **APROVADO (B intacto) / ressalva de reprodução** | Duas seleções (Filial→matriz) com 6 s de latência: só **1** refresh partiu; Sair e login B; B manteve a empresa e a sessão, sem códigos crus. A segunda seleção não gerou segundo request — ver “Não provado”. |
| 3 | Fila normal na mesma sessão (duas trocas, sem logout) | **APROVADO** | Duas trocas seguidas (Filial e depois matriz): refresh **200** nas duas, seletor terminou em **Amparius Funerária Homologação** (a última pedida), sem alertas. |
| 4 | Regressões | **APROVADO** | Troca normal 200; Sair volta ao login; expiração por 401 em **Acessos** (detalhe de usuário) e **Aprovações** → login com **“Sessão expirada. Entre novamente.”**, e-mail preenchido, token limpo; senha errada em login limpo só **“E-mail ou senha incorretos.”**; **0** 5xx, **0** CSP, **0** erro JS observados. |

---

## 2. Achados de teste

### 1. BAIXO / cobertura — a variante de “duas trocas em voo” não foi reproduzida

- **Passos:** em A, selecionar Filial e, antes da resposta, selecionar matriz; depois Sair e login B.
- **Obtido:** só **um** `POST /auth/refresh` foi disparado; a segunda seleção alterou o seletor, mas foi coalescida/ignorada enquanto a primeira estava pendente. B ficou intacto.
- **Impacto na cobertura:** a corrida com duas requisições de refresh em voo (a que o Analista reproduziu) não foi exercitada nesta UI; o resultado “B intacto” foi provado apenas com uma requisição em voo.

### 2. Observação — “fila normal” funciona

- Duas trocas sequenciais, com a primeira concluída, geram dois refresh 200 e terminam na empresa da última seleção; não há erro nem volta à empresa anterior.

---

## 3. Correlação entre módulos

**Funciona (provado):**
- **Troca → sessão:** refresh atrasado de A não altera a empresa nem a sessão de B; nenhum código cru aparece.
- **Fila normal:** duas trocas na mesma sessão são aplicadas em ordem, com o contexto final correto.
- **Sessão → login:** expiração em Acessos e Aprovações leva ao login com mensagem, e-mail e limpeza.
- **Login:** senha errada não dispara expiração.
- **Sair/troca:** normais.

**Não provado:**
- Duas requisições de refresh efetivamente em voo no momento do logout/login B.

---

## 4. Performance e otimizações

- Refresh de troca: 200; com 12 s de latência simulada, a UI não travou e B não foi afetado.
- Duas trocas normais: dois refresh 200, sem lentidão perceptível.
- Expiração: redirecionamento imediato ao login.
- Sem 5xx/CSP/erro JS.
- Nenhuma otimização necessária.

---

## 5. O que falta para o módulo ficar pronto

| # | Falta | Severidade | Impacto | Bloqueante? |
| --- | --- | --- | --- | --- |
| 1 | Reproduzir a corrida com duas requisições de refresh em voo (UI ou harness) | Baixo | Cobertura da variante do Analista | Não |
| 2 | Definir/documentar o comportamento de segunda seleção durante troca em andamento (coalescer × enfileirar) | Baixo | Pode confundir quem troca duas vezes rápido | Não |
| 3 | Latência real de rede (a simulação foi instrumentada) | Baixo | Cobertura de tempo real | Não |

---

## 6. Gaps e atualizações de documentação

| Tipo | Documento/trecho | O que foi visto | Ação sugerida |
| --- | --- | --- | --- |
| DOC OK | `docs/qa/pr229-queued-switch-4d52ffa-parecer.md` | O comportamento observado (B intacto, sem códigos crus) confere com o fix descrito; a variante exata de duas requisições em voo não foi reproduzida. | Nenhuma ação. |
| DOC AUSENTE | `docs/userguide/client-web-navegacao-modulos.md` | Não descreve o que acontece ao trocar de empresa duas vezes seguidas (fila/coalescência). | Acrescentar uma linha sobre a fila normal. |

> Leitura apenas para conferência; nenhum arquivo de documentação foi editado.

---

## 7. Não testado ou não provado

- **Duas requisições de refresh em voo** simultaneamente no logout/login B (a segunda seleção não gerou request).
- **Latência de rede real** — o atraso de 12 s/6 s foi instrumentado no `fetch`.
- **Uma sessão B com 2+ empresas** para observar troca de empresa em B (B tem uma empresa).
- **429/503**, leitor de tela e responsividade estreita.

**Dados de teste:** nenhuma conta nova; usadas as contas existentes. Nenhuma senha foi alterada nesta rodada.
