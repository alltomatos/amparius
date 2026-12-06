# Parecer — libera POST /v1/auth/bootstrap/complete no Caddy de hml

Commit local `4206237945873a40d5a3bb15cd13c7da8bf09851`, branch
`fix/hml-bootstrap-complete`, worktree `D:\dev\amparius-hml-bootstrap-complete`.
Só leitura, sem deploy.

**Veredito: APROVADO.**

## Diff

`deploy/staging/Caddyfile:51`, uma linha, dentro do bloco `@auth_post`
(método `POST`, corpo máx. 4 KB, já aplicado a login/refresh/logout):

```
- path_regexp ^/v1/auth/(login|refresh|logout)$
+ path_regexp ^/v1/auth/(login|refresh|logout|bootstrap/complete)$
```

Nenhuma outra linha do Caddyfile muda. O handler `@dslash` (bloqueio de `//`)
e o `handle { respond 404 }` final de `hml.amparius.com` continuam
encapsulando a rota — não há bloco `/_dev` em nenhum lugar do arquivo (já era
404 por padrão antes e depois do diff).

## O que verifiquei por conta própria

- **Backend já expõe a rota como pública** (`login_http.go:35`,
  `PublicLoginRoutes`): `POST /v1/auth/bootstrap/complete` existia no backend
  antes deste diff; só a borda do Caddy de hml bloqueava. O diff não cria
  rota nova no Go, só destrava o encaminhamento.
- **Token obrigatório e opaco de 256 bits** (`token.go:10-24`):
  `generateOpaqueToken` usa `crypto/rand`, 32 bytes, e só o hash SHA-256
  (`hashOpaqueToken`) é persistido — o valor bruto nunca fica no banco. Sem
  rate limit dedicado nesta rota (`clientIPFrom`/rate-limit em memória só
  existe para `login`, `login_http.go:28,96,375-383`), mas a entropia do
  token (2^256) torna força bruta pela rede impraticável mesmo sem limite —
  diferente de senha/e-mail, onde o rate limit de login existe por bom motivo.
- **Consumo atômico e de uso único** (`credentials.go:198-226`): a função de
  banco `identity.complete_credential` resolve e consome o token na mesma
  transação, eliminando corrida entre checar e usar; erros diferenciam
  "não encontrado"/"finalidade divergente" (ambos mapeados para
  `ErrCredentialTokenNotFound`), "já consumido" e "expirado" — mensagens de
  erro distintas por estado (pré-existentes, iguais para `recovery/complete`,
  não introduzidas por este diff) são um sinal de enumeração mínimo: só
  confirmam se *aquele token opaco específico* existe, não enumeram contas,
  e-mails ou senhas.
- **Permissão efetiva reconferida na ativação** (`login_service.go:500-513`):
  mesmo com token válido, `CompleteBootstrap` exige `companyAllowed` e
  `HasAnyEffectivePermissionInCompany` antes de emitir sessão — não é
  possível "ativar conta e sair logado" sem vínculo/permissão na empresa
  (ADR 0056 §4, já coberto pelo rework #146).
- **Corpo limitado a 4 KB** na borda, igual a login/refresh/logout — mesma
  superfície de DoS/abuso de payload que as demais rotas públicas.
- **`caddy validate` e os 404 reportados pelo CI/CD não foram reexecutados
  por mim** (sem acesso à VPS de hml nesta revisão) — aceito o relato como
  plausível dado que o diff é mecânico (uma alternativa no regex existente),
  mas não é prova própria.

## Pendências / não verificado

- Não reexecutei `caddy validate` nem bati nos métodos/sufixos/host
  alternativo citados pelo CI/CD — meu nível não toca a VPS.
- Ausência de rate limit dedicado em `bootstrap/complete` (e em
  `recovery/complete`) não é um risco novo deste diff — é uma característica
  pré-existente da rota no backend, só agora alcançável via hml. Fica
  registrado como observação, não como bloqueio: a defesa real é a entropia
  do token, não um limite de tentativas.

## Resumo para o Líder

Diff de uma linha, mecânico, dentro do padrão já aplicado a login/refresh/
logout (POST, 4 KB, mesmo bloco). A rota já existia no backend com token
opaco de 256 bits, consumo atômico de uso único e reconferência de permissão
antes de emitir sessão — a mudança só deixa de bloquear na borda algo que já
era seguro no backend. `/_dev` continua 404 por padrão (nunca teve rota
própria). Sem acesso à VPS, não reexecutei `caddy validate`; o relato do
CI/CD é plausível dado o tamanho do diff, mas não é prova própria.
