# Plano — AUTH-01D.2: tela de login do painel SaaS (control plane)

Status: **PROPOSTA** em 30/11/2026, aguardando confirmação de prioridade de
Ronaldo. Nenhum código é escrito por este plano; é desenho de fatia de
implementação, no mesmo espírito do `docs/qa/relay-saas-chaos-plan.md`.
Deriva do ADR 0048 (§9, Fatia AUTH-01D) e da emenda de 30/11/2026 no mesmo
ADR (branch `docs/auth-mvp-login-simples`, PR #121), que reafirmou: no
MVP/homologação, login simples usuário+senha (sem TOTP) é aceito também
para `platform_admin`, atrás da flag `AUTH_PLATFORM_PASSWORD_ONLY_MVP`
(desligada por padrão, fail-closed em `APP_ENV=production`).

## Objetivo

Entregar a tela de login do painel SaaS (`manager.amparius.com`,
`/admin/v1/auth/login`) para uso em homologação, consumindo o contrato já
ativo (`docs/contracts/auth-login-v1.md`) exatamente como está hoje em hml
— **sem** adicionar ou simular campo de TOTP, porque o ADR 0048 §9 (emenda
de 30/11/2026) manda que a válvula de MVP seja só de ambiente/config no
backend, nunca uma UI que finja MFA. Esta fatia é equivalente, em escopo,
a AUTH-01D.1 (login web do cliente, já publicada), mas para o painel de
`platform_admin`.

## Fora de escopo deste plano

- TOTP/MFA: **nenhuma dependência**. Quando TOTP for implementado (gatilho:
  antes de qualquer cliente real/produção, ADR 0048 §9 + emenda), a tela
  ganha o campo em fatia própria — não faz parte desta entrega.
- Implementar a flag `AUTH_PLATFORM_PASSWORD_ONLY_MVP`, a correção das
  Lacunas A/B/C do ADR 0048, ou qualquer mudança de backend: são
  dependências externas, listadas abaixo, não trabalho desta fatia.
- Copiar código, layout ou textos de outro ERP/produto: a tela segue o
  design system e os textos já definidos em
  `docs/design/auth-01d-telas-login.md` (adaptados do painel de cliente
  para o painel de plataforma), nunca uma referência externa.
- Cliente desktop (AUTH-01D.4) e i18n completo (AUTH-01D.5): fora.

## Escopo

Tela de login do painel SaaS (`/admin` no cliente web), estados de erro,
ciclo de sessão (armazenamento de token, refresh silencioso, logout) e
guarda de rota protegida — mesmo padrão de AUTH-01D.1, aplicado ao
`platform_admin` e ao endpoint `/admin/v1/auth/*`. A tela assume que o
backend responde com sucesso em homologação (flag ligada, conforme a
emenda do ADR 0048) e, fora dessa condição, trata o `503` existente como
mais um estado de erro conhecido (ver item 8 abaixo) — nunca como falha
inesperada.

## Dependências e lacunas conhecidas (bloqueiam ou afetam esta fatia)

1. **Flag `AUTH_PLATFORM_PASSWORD_ONLY_MVP` (ADR 0048, emenda 30/11/2026).**
   Sem ela ligada em homologação, `/admin/v1/auth/login` responde `503` e a
   tela não tem o que exercitar fim a fim — só o estado de erro (item 8).
   Implementação é do backend (AUTH-01B.x), fora desta fatia.
2. **Lacuna A do ADR 0048 (invalidação de `credential_token` anterior +
   checagem de `status` do usuário no bootstrap).** Não bloqueia a tela de
   login em si (login não usa `credential_token`), mas bloqueia qualquer
   fluxo de bootstrap/primeiro-acesso de `platform_admin` que dependa do
   mesmo mecanismo — relevante se esta fatia também cobrir a tela de
   "defina sua senha" do primeiro admin de plataforma.
3. **Lacuna B do ADR 0048 (log `http_request` sem `path`).** Sem isso, não
   há como auditar por log as chamadas a `/admin/v1/auth/login` em
   homologação — relevante para o QA validar a fatia, não bloqueante para
   o código da tela.
4. **HSTS.** Confirmar que `manager.amparius.com` em homologação serve com
   `Strict-Transport-Security` antes de publicar a tela de login real
   (login por senha sobre HTTPS sem HSTS é superfície de downgrade) — a
   confirmar com o Especialista de CI/CD e Deploy; se ausente, é
   pré-requisito de infraestrutura, não desta fatia de UI.
5. **Contrato `docs/contracts/auth-login-v1.md`.** Já implementado e ativo
   em hml (AUTH-01B/C) — sem mudança de contrato necessária para esta
   fatia; só o `platform_admin` usa `/admin/v1/*` em vez de `/v1/*`.

## Mecanismo

- Reaproveita o mesmo padrão de cliente HTTP, armazenamento de token e
  guarda de rota já implementados em AUTH-01D.1 (`feat/auth-01d1-login-web`,
  commit `319875c`) — mesma lib/hook de sessão, apontando para
  `/admin/v1/auth/*` em vez de `/v1/auth/*`, sem `companyId` (não existe
  conceito de empresa para `platform_admin`, ADR 0040 decisão 1).
- Nenhum novo endpoint, nenhuma nova tabela, nenhuma mudança de backend.
- A tela nunca grava o token de acesso/refresh em log, em query string ou
  em qualquer lugar fora do armazenamento de sessão do cliente (mesmo
  princípio do ADR 0048 §4/§11).

## Critérios de aceite testáveis

1. Login com e-mail/senha corretos (ambiente de homologação, flag ligada)
   autentica e redireciona ao painel; token de acesso/refresh fica só no
   armazenamento de sessão do cliente, nunca na URL nem em log do
   navegador.
2. Senha errada ou e-mail inexistente mostram a **mesma** mensagem
   genérica de credencial inválida (401) — a tela nunca distingue os dois
   casos, preservando a anti-enumeração do ADR 0048 §5/§9.
3. 5 tentativas inválidas em 15 minutos: a 6ª tentativa (mesmo com senha
   certa) mostra o estado "conta bloqueada", sem revelar o tempo restante
   exato além do que o contrato já expõe.
4. Sessão válida mantém o usuário autenticado entre recarregamentos da
   página (refresh silencioso via `/admin/v1/auth/refresh`); expiração do
   refresh token leva à tela de login sem erro não tratado.
5. Logout chama `/admin/v1/auth/logout`, limpa o armazenamento local de
   sessão e a guarda de rota protegida redireciona qualquer rota do painel
   para a tela de login em seguida.
6. Toda chamada ao backend desta tela carrega o contexto de autenticação
   exigido pelo servidor (nenhuma chamada a rota protegida sem token) —
   verificável por teste de integração/E2E que intercepta as requisições.
7. Nenhuma captura de tela, log de console ou requisição de rede desta
   tela, em qualquer estado (sucesso, erro, bloqueio), expõe o token crú,
   a senha digitada ou mais informação do que o contrato já retorna —
   verificável por revisão do payload de cada chamada no teste E2E.
8. Com a flag `AUTH_PLATFORM_PASSWORD_ONLY_MVP` desligada (ou em
   `APP_ENV=production`), a tela trata o `503` de
   `/admin/v1/auth/login` como estado de "login de plataforma
   indisponível" — mensagem clara, sem tela em branco nem erro genérico de
   rede, sem expor que TOTP é a causa específica.
9. Nenhum teste ou tela desta fatia assume, simula ou envia campo de TOTP
   — confirmável por revisão de código (nenhuma referência a TOTP no
   formulário ou no contrato consumido).

## O que NÃO fazer

- Não implementar TOTP, nem um placeholder de TOTP "desligado" na UI.
- Não copiar componente, fluxo ou texto de login de outro ERP/produto —
  seguir só `docs/design/auth-01d-telas-login.md` e o design system do
  Amparius.
- Não alterar backend, contrato ou migration nesta fatia.
- Não publicar a tela em produção antes de HSTS confirmado e da flag de
  MVP corrigida/removida conforme o gatilho do ADR 0048 §9.

## Verificação (quando implementada)

Suite de teste E2E/integração do cliente web cobrindo os 9 critérios de
aceite acima, com o backend hml real ou um mock de contrato equivalente a
`docs/contracts/auth-login-v1.md` para os estados 2, 3 e 8 (mais fáceis de
reproduzir deterministicamente com mock do que contra o backend real).
