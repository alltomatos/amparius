# Homologação hml — web 77e49ec (Caixa por finance:write + erro do seletor de empresa)

- Data/hora: 16/12/2026, ~09:14–09:20 (America/Sao_Paulo) | URL: https://hml.amparius.com/#/m/financeiro
- Asset verificado no DOM: `dist/app-MPAPOXCX.js` e `dist/app-7592d58e95d5.css` (bate com o esperado; sha256 não verificado, só nome do arquivo).
- Tenant 01a24a90 (DEMO Smoke 186). Prints em `docs/qa/evidencias/77e49ec/`.

## Veredito: APROVADO COM RESSALVAS (baixas)

## 1) testador.ficticio326 (finance:write via grupo, sem context:read) — PROVADO
- "Abrir caixa" habilitado (`disabled=false`), sem texto "somente leitura" (t02).
- Abri sessão (ponto FICTICIO Smoke 186 Caixa, R$ 15,00): toast "Sessão de caixa aberta.", linha nova 16/12/2026 09:15, operador FICTICIO Testador 326, esperado R$ 15,00 (t03). Escrita funciona.
- Cabeçalho: texto vermelho "Sem permissão para listar as empresas da sua conta." uma única vez, sem select vazio, sem toast "Não foi possível trocar de empresa" (t01, t04).
- Sem loop: 1 única chamada `GET /v1/companies?limit=50` → 403 (esperado) por carga.
- Recarregar (F5): estado mantido (alerta único, botão habilitado, sessão listada) (t04).
- Erros JS / violações CSP capturados por listener: 0.

## 2) demo-smoke-186-owner — PROVADO (parcial)
- Login ok; seletor "Trocar de empresa" exibe "DEMO Smoke 186 Empresa"; 4 módulos; Caixa com "Abrir caixa" habilitado, sem regressão visual (t05, t06); reload mantém. 0 erro JS/CSP.
- NÃO PROVADO: troca efetiva de empresa — o owner só tem 1 empresa no seletor (1 opção). Para provar é preciso um usuário com 2 empresas nesse web (ex.: `teste.uimulti0712` no tenant Funerária Homologação, já usado na #271).

## Ressalvas
1. (baixa, observado) Após recarregar, o e-mail do usuário some do cabeçalho do testador (aparece antes do reload; só o alerta fica). Pode ser intencional; confirmar.
2. (baixa) Contas de teste ficaram com sessão de caixa aberta (R$ 15,00, testador) — dado de teste, não apagado.
3. Console do navegador não inspecionado diretamente; usei listeners de error/CSP e a lista de falhas de rede.

## Divergências publicado x esperado
Nenhuma no texto do alerta ("Sem permissão para listar as empresas da sua conta.").

---
## Complemento (16/12/2026, ~09:20 America/Sao_Paulo) — troca de empresa com 2 empresas

Usuário `teste.uimulti0712@example.com` (senha fora do parecer). Prints t07–t10.

### Troca de empresa — PROVADO
- Login → tela "Escolha a empresa" com 2 opções (Funerária Homologação / Filial Homologação) → entrou na Funerária (t07: seletor com as 2 empresas e e-mail no cabeçalho).
- Financeiro > Caixa na Funerária: 10 sessões carregadas (t08).
- Troca para Filial: seletor passou a "Amparius Filial Homologação", Caixa recarregou (nova chamada `cash-sessions?limit=10` → 200) (t09). Volta para Funerária: idem, 200.
- Sem toast "Não foi possível trocar de empresa", sem mensagem de permissão de carga, `companies?limit=50` → 200. Erros JS/CSP: 0 (listeners). Reload na Filial manteve a Filial como ativa (t10).
- Neste usuário "Abrir caixa" fica desabilitado com a mensagem "Seu perfil tem acesso de leitura ao financeiro. Abrir caixa exige a permissão finance:write." — correto: ele só tem leitura (não é regressão).

### Observação (hipótese, não provada)
As primeiras linhas do Caixa são idênticas na Funerária e na Filial (mesmas 10 sessões). Pode ser que sessões de caixa sejam por tenant e não por empresa; não investiguei. Para o Líder decidir se é esperado.

### Dúvida do e-mail no cabeçalho — RESPOSTA
- Após recarregar (F5) some **só o e-mail**; logo/"Amparius", abas de módulos, seletor de empresa (com a empresa ativa preservada) e "Sair" continuam. Não há nome/avatar de usuário no cabeçalho para sumir.
- Reproduzido nos 3 usuários: testador326 (t01 com e-mail → t04 sem), owner demo-smoke-186 e teste.uimulti0712 (t07 → t10). Ou seja, não é específico do testador nem de usuário com 1 empresa. Severidade baixa (cosmético). Causa não investigada.

## Veredito final: APROVADO COM RESSALVAS (baixas)
Ressalvas: (1) e-mail do cabeçalho some após reload em todos os usuários; (2) hipótese de Caixa idêntico entre empresas; (3) console do navegador inspecionado só por listeners/rede; sha256 do asset não conferido (só o nome `app-MPAPOXCX.js`).
Lacuna anterior (troca de empresa) agora PROVADA.
