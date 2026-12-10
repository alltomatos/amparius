# Parecer final — #260 (primeira empresa) em hml — API `ede85fe`, web `app-J3XWHUGK.js`

**Veredito: a jornada da primeira empresa está CONCLUÍDA e aprovada com ressalvas. A issue #260 como escrita NÃO está concluída.** Faltam critérios de escopo explícito (certificado, logomarca, ADR formal, guia pt-BR). Recomendo fechar a fatia "primeira empresa" (A/A2/saneamento) e manter a #260 aberta, ou dividi-la, para o restante. Idioma: só pt-BR agora; es-419 e outros ficam como item futuro, sem peso neste parecer.

Base: li o parecer do Testador (`hml-260-empresa-ede85fe-2026-12-10.md`), o meu parecer do limitador (`issue260-ratelimit-restricted-f1f6efb-parecer.md`), o runbook `hml-inventario-empresas-saneamento.md` (§7.1, smoke de API do CI/CD), a issue (`gh issue view 260`) e `identity-company-v1.md` (seção "Fora de escopo"). Não reexecutei testes nem naveguei em hml nesta revisão; os resultados abaixo são das evidências citadas (fato registrado por terceiros, não reproduzido por mim agora). Sem commit.

## 1. Critérios da #260 x evidência

| Critério | Estado | Evidência |
| --- | --- | --- |
| Tenant sem CNPJ; gestor cadastra matriz e depois filiais; duplicidade, autorização, isolamento | **Provado** | Testador: cenários 1–6 (CNPJ inválido, duplo envio = 1 POST/201, filial mesma raiz 201, outra raiz 400, T×U isolados). CI/CD: isolamento A×B 404 nos dois sentidos. |
| Redirecionar a Configurações > Empresa no primeiro login | **Provado** | Testador cenário 1; mensagem "Cadastre a empresa matriz…". |
| Bloqueio de todos os módulos, inclusive na API; liberar após revalidação | **Provado** | UI: hash revertido por URL. API: `GET /v1/finance/titles` 409 `TENANT_COMPANY_NOT_REGISTERED`, 200 após promoção (CI/CD, limitador ligado, `X-Ratelimit-Limit: 600`). |
| Tenant já existente sem empresa, recarga e novo login | **Provado** | F5 mantém sessão (cenário 4); U sem empresa cai em Empresa após login. |
| Mensagem para quem não tem permissão ("A empresa ainda não foi cadastrada. Peça a um administrador…") | **Não provado em hml** | Nenhuma das evidências exercita usuário sem permissão num tenant sem empresa. |
| Regressão em tenants configurados | **Provado** | Cenário 7 (Amparius Homologação vai a `#/home`). |
| Saneamento de hml e reexecução sem duplicar | **Provado com ressalvas** | Parecer `hml-saneamento-cnpj-37e0c18-parecer.md` (P2/P3 operacionais do runbook). Reexecução idempotente sem duplicar: não vi evidência explícita pós-publicação. |
| Limitador com sessão restrita | **Corrigido e provado** | `f1f6efb`: 503 eliminado; smoke de API com limitador ligado. |
| ADR formal empresa/estabelecimento | **Pendente** | Contrato lista como "#260-C" (ADRs 0062–0064 existem, mas tratam matriz apta, sessão restrita e trilha). |
| Upload/validação de certificado de teste, cofre | **Pendente** | Contrato: "Cofre de certificado digital" fora de escopo. Sem evidência de implementação. |
| Logomarca | **Pendente** | Idem. |
| Guia pt-BR com chaves i18n | **Pendente** | Não existe guia de Configurações > Empresa (Testador §13). |

## 2. Ressalvas do Testador: classificação

| # | Ressalva | Classe | Prioridade | Issue sugerida |
| --- | --- | --- | --- | --- |
| 1 | Mensagem genérica de raiz da filial após reload | **Débito** (UX). O servidor recusa com 400 e nada é gravado; sem risco de dados. | P3 | "FIN-UI-00c: validar raiz da filial no cliente após reload". Critério: depois do F5, filial de raiz diferente mostra "A raiz do CNPJ da filial deve ser igual à raiz da matriz." sem POST; a máscara do card não muda. |
| 2 | Lista de filiais indisponível | **Débito de produto, P2**. Não bloqueia a primeira empresa, mas o critério fala em "filiais" e sem listagem o gestor não confere o que cadastrou. A tela já informa a limitação. | P2 | "FIN-UI-00d: listar filiais da empresa (GET + tabela)". Critério: lista isolada por tenant/empresa, vazia/erro/carregando, teste de RLS com dois tenants. |
| 3 | Falta guia do usuário | **Bloqueia o fechamento da #260** (o critério de aceite exige guia pt-BR com chaves i18n), **não** bloqueia a operação em hml. | P2 | Tarefa para Documentação/Userguide dentro da própria #260. Critério: página em `docs/userguide/` com textos observados, bloqueio de módulos, promoção sem novo login, limitação da lista de filiais, gate de ajuda local `HELP_OK`. |

Chaves i18n: exigir hoje apenas pt-BR, com chaves já estruturadas para idiomas futuros (nenhum texto fixo fora do catálogo). Outros idiomas: **item futuro**, sem débito agora.

## 3. O que ainda não foi provado

- **Rate limit real em navegador / volume e 429:** o limitador foi provado por teste com roteador real e smoke de API. Em navegador não houve volume. **Não bloqueia**: o risco que existia (503 na sessão restrita) está corrigido e testado, e a cota é a mesma por `tenant:user`. Registrar como débito baixo de observabilidade.
- **Responsividade, teclado e leitor de tela:** não provados. **Não bloqueia** hml; **bloqueia o aceite final de UI** se a Frente de Design exigir. P3, a verificar com o Testador em viewport estreita.
- **Usuário sem permissão num tenant sem empresa:** não provado (ver §1). P2, recomendo teste antes de fechar a #260, pois é critério textual.
- **Reexecução do saneamento sem duplicar matriz** pós-publicação, e persistência direta no PostgreSQL de hml: não provados por esta revisão.
- **Versão da API por endpoint:** só informada (`/version` interno).

## 4. Riscos residuais

1. **Escopo da #260 mal interpretado como pronto** e liberar o Financeiro por CNPJ sem certificado/ADR. Mitigação: fechar apenas a fatia e manter o restante rastreado.
2. **Runbook de saneamento** com P2 (execução literal do §5 desfaz a escrita por causa do `ROLLBACK` do inventário) e P3 do parecer `37e0c18` ainda sem confirmação de correção.
3. **Sessão restrita:** o limitador compartilha a cota com a sessão normal; em abuso, um usuário restrito consome a cota do mesmo `tenant:user`. Baixo.
4. **Mensagem de raiz da filial** inconsistente entre sessões: UX, não segurança.
5. **Idiomas futuros:** textos do guia e da tela devem nascer em catálogo para evitar retrabalho; sem ação agora.

## 5. Demandas acionáveis (sugeridas ao Líder)

1. **Documentação/Userguide:** guia "Configurações > Empresa" pt-BR com chaves i18n e `HELP_OK` local. Dependência: nenhuma.
2. **Testador (pequeno reteste):** usuário sem permissão em tenant sem empresa mostra a mensagem do critério; viewport estreita e teclado básicos na tela Empresa.
3. **Engenheiro Frontend:** FIN-UI-00c (raiz da filial após reload).
4. **Engenheiro Go + Frontend:** FIN-UI-00d (lista de filiais).
5. **Decisão do Líder:** manter #260 aberta para certificado/logomarca/ADR (#260-C/D) ou dividir em issues próprias. Default: dividir, e comentar na #260 o que ficou entregue.

## NEEDS INPUT

- Líder: confirmar a divisão da #260 (default acima) e se o reteste do §5.2 é exigido antes de marcar a fatia como entregue.
- NEEDS EVIDENCE: prova de usuário sem permissão (§3) e reexecução do saneamento sem duplicar.

Nada foi mesclado, publicado ou commitado por esta revisão.
