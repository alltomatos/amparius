# Publicação do Caixa no client web em homologação

Estado: **publicado em 01/12/2026**, somente em `hml.amparius.com`, e
**verificado por API autenticada ponta a ponta** no mesmo dia. Este runbook
registra o build, o estacionamento da borda, as rotas abertas, a validação, o
rollback e o que segue pendente.

Revisão de 01/12/2026 (commit posterior a `1358de7`): substitui o bloco de
rollback que destruía o container no ar, acrescenta o passo de estacionamento,
corrige os números medidos em `9c2b0a5` (antes estavam os de `bfb2e00`),
registra as três ressalvas, a validação ponta a ponta e as pendências
atualizadas.

## O que está no ar

| Item | Valor |
| --- | --- |
| Client web | `9c2b0a5` — branch `ops/hml-caixa-front`, merge de `423d6f7` sobre a borda `bfb2e00` |
| Superfície | `https://hml.amparius.com/` (raiz); `/app` responde `308` para `/` |
| Prévia | `/etc/amparius-staging/preview-9c2b0a5` |
| Entry point | `app-N6GTUDVI.js` e `app-ea4a64836edb.css` (anterior: `app-EGFRR7JX.js`) |
| API | imagem `amparius-api:staging-290d15d` (ID abreviado `sha256:a16e4980…4c03`), com a tag `amparius-api:staging-28c2f24`; código de referência `28c2f24` |
| Borda | container `amparius-staging-https`, montando `/etc/amparius-staging/Caddyfile.bfb2e00` |
| Rollback do edge | container `amparius-staging-https-pre-9c2b0a5` — prévia `preview-bfb2e00`, entry `app-EGFRR7JX.js` |
| Migração | nenhuma nova nesta publicação |

`bfb2e00` e `9c2b0a5` têm o mesmo `deploy/staging/Caddyfile` (blob git
`1f7b1ad4`, SHA-256 `ab163f7b4c99ef15b7828ff84bac03d509c513b593a7b919df924ca81a5be336`),
por isso **não existe `Caddyfile.9c2b0a5`**: o container publicado monta o
arquivo de `bfb2e00`. Não crie um por convenção; descubra o caminho no
`docker inspect` do próprio container.

## Build e números medidos

```sh
cd web/staging/app
npm ci
npm test          # 42 testes Node + 100 Vitest em 11 arquivos
npm run build
cd ../../..
sh deploy/staging/prepare-preview.sh /etc/amparius-staging/preview-9c2b0a5
```

`prepare-preview.sh` exige diretório de destino inexistente e `web/staging/app/dist`
construído. O build escolhe os nomes pelo hash do conteúdo: não reaproveite o
nome de um chunk de outra publicação.

Medição de 01/12/2026 no checkout de `9c2b0a5` (`npm test` executado nesta
revisão: 42/42 Node e 100/100 Vitest em 11 arquivos; números do
`bundle-report.json` do build):

| Fluxo | Gzip medido / teto (KB decimais) |
| --- | --- |
| app (JS) | 28,1 / 30 |
| home-app (JS) | 35,9 / 40 |
| financeiro (JS) | 71,4 / 90 |
| CSS | 8,1 / 11 |

A margem do fluxo `app` é a mais apertada (1,9 KB). Um componente novo no
caminho de entrada pode estourar o teto e falhar o build; ajuste o código ou
o orçamento com ADR, nunca o número na mão.

## Publicação e estacionamento

O container que está no ar **nunca** é removido durante a publicação. O nome
dele precisa ser liberado antes de o novo assumir, porque os dois disputam a
porta 443 em `--network host`, e o estado anterior precisa continuar existindo
como alvo de rollback.

Os valores abaixo são os desta publicação (`9c2b0a5` sobre `bfb2e00`). Numa
próxima, troque `sha`, os nomes de bundle e os caminhos da prévia; a sequência
não muda.

1. Construa e empacote a prévia (§ anterior) e valide o Caddyfile que o novo
   container vai montar:

   ```sh
   image=caddy@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0
   docker run --rm --network none \
     -v /etc/amparius-staging/Caddyfile.bfb2e00:/etc/caddy/Caddyfile:ro \
     "$image" caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
   ```

2. Crie o container novo com **nome temporário**, sem tocar no live e sem
   subir junto:

   ```sh
   live=amparius-staging-https
   sha=9c2b0a5
   novo=amparius-staging-https-$sha
   anterior=amparius-staging-https-pre-$sha

   test -z "$(docker ps -a -q -f name=^${novo}$)" || { echo "nome $novo ocupado"; exit 1; }
   test -z "$(docker ps -a -q -f name=^${anterior}$)" || { echo "nome $anterior ocupado"; exit 1; }

   docker create --name "$novo" --restart unless-stopped --network host \
     -v /etc/amparius-staging/Caddyfile.bfb2e00:/etc/caddy/Caddyfile:ro \
     -v /etc/amparius-staging/preview-9c2b0a5:/srv/amparius-preview:ro \
     -v amparius-staging-caddy-data:/data \
     -v amparius-staging-caddy-config:/config \
     "$image"
   ```

   Use `docker create`, não `docker run -d`: em `--network host` o container
   novo tentaria tomar a porta 443 antes da troca. Confira o conteúdo antes de
   promover, com o `check_previa` do runbook do edge (seção Rollback) definido
   na mesma sessão:

   ```sh
   check_previa "$novo" app-N6GTUDVI.js \
     ab163f7b4c99ef15b7828ff84bac03d509c513b593a7b919df924ca81a5be336 || exit 1
   ```

3. Estacione o live e promova o novo. A ordem é obrigatória: parar, renomear o
   que estava no ar para `pre-<sha novo>` (esse passa a ser o alvo do
   rollback), renomear o novo para `live` e iniciar.

   ```sh
   check_previa "$live" app-EGFRR7JX.js \
     ab163f7b4c99ef15b7828ff84bac03d509c513b593a7b919df924ca81a5be336 || exit 1

   docker stop "$live"
   docker rename "$live" "$anterior"   # preserva o estado anterior
   docker rename "$novo" "$live"
   docker start "$live"
   ```

   `docker rm` não aparece neste fluxo. Remover o container parado destrói o
   material de rollback e é o erro que obriga a recriar a borda do zero.

4. Valide o resultado. `docker start` retorna `0` mesmo quando o Caddy morre
   em seguida; a prova é o status e o bundle servido:

   ```sh
   docker inspect -f '{{.State.Status}}' "$live"        # running
   docker logs --tail 20 "$live" 2>&1
   curl -fsS https://hml.amparius.com/healthz
   curl -fsS https://hml.amparius.com/readyz
   curl -fsS https://hml.amparius.com/ | grep -o 'app-[A-Z0-9]*\.js'   # app-N6GTUDVI.js
   ```

Se o status não for `running`, não anuncie a publicação como concluída: siga
a recuperação do runbook do edge antes de tentar de novo.

## Rotas e verificação da borda

| Método | Caminho sob `/v1/finance` | Sem token |
| --- | --- | --- |
| POST | `/cash-sessions` | 401 |
| POST | `/cash-movements` | 401 |
| POST | `/cash-sessions/{uuid}/close` | 401 |
| GET | `/cash-sessions/{uuid}` | 401 |
| GET | `/cash-sessions/{uuid}/movements` | 401 |
| GET | `/cash-sessions/{uuid}/reconciliation` | 401 |

O Caddy aceita métodos e caminhos exatos, valida o formato UUID por expressão
regular, limita o corpo dos POSTs a 4 KB e aplica `Cache-Control: no-store` às
respostas encaminhadas. A listagem de sessões por GET continua disponível.

Verificação pública registrada pelo Analista: corpo de 5 KB retornou `413`;
pagamentos, POST em títulos, `/_dev`, UUID inválido, PUT/DELETE nas rotas de
caixa e o caminho com `//v1` retornaram `404`.

```sh
curl -sSI https://hml.amparius.com/app
curl -sSI https://hml.amparius.com/
curl -sS https://hml.amparius.com/ | grep -E 'app-N6GTUDVI.js|app-ea4a64836edb.css'
curl -sS -D - -o /dev/null https://hml.amparius.com/v1/finance/cash-sessions
```

Foram abertas seis rotas novas. O client usa cinco: o detalhe já entrega a
conciliação e a tela não chama `/reconciliation`. O débito de limpeza está na
ressalva 3.

## Validação ponta a ponta de 01/12/2026

Relatório completo, com ids e latências:
[`docs/qa/fin-02a-caixa-hml-e2e-2026-12-01.md`](../qa/fin-02a-caixa-hml-e2e-2026-12-01.md).
Método: apenas API pública da borda, sem `/_dev` e sem SQL.

| Passo | Resultado |
| --- | --- |
| Login do dono | 200, token não exposto |
| Abertura (`opening_amount_cents=10000`) | 201, `open`, `opened_by_name` preenchido |
| Entrada de 2500 e saída de 500 | 201 e 201; dois movimentos na listagem |
| Esperado antes de fechar | 12000 |
| Fechamento com contagem 11500 | 200; `expected=12000`, `counted=11500`, `difference=−500` |
| Replay de abertura, movimento e fechamento | mesmo registro, sem duplicar |
| Mesma chave com corpo diferente | 409 `IDEMPOTENCY_CONFLICT` |
| Fechar de novo ou movimentar sessão fechada | 409 `CASH_SESSION_ALREADY_CLOSED` |
| Segunda abertura com caixa aberto | 409 `CASH_SESSION_ALREADY_OPEN` |
| UUID inexistente | 404 `FINANCE_REFERENCE_NOT_FOUND` |

Latência cliente → borda (inclui rede; não é medição no servidor): lista p50
154 ms / p95 168 ms; detalhe p50 142 ms / p95 170 ms, dentro da meta de leitura
do PRD (p95 < 200 ms), com pouca margem.

**Não verificado:** `403 CASH_SESSION_NOT_OPENER` exige um segundo usuário do
mesmo tenant; não havia credencial e criar usuário é proibido. O código existe
no build de hml, mas segue sem prova de runtime. A validação também é toda por
API: a conferência visual das telas no navegador não faz parte deste relatório.

## Ressalvas

### 1. Nenhum commit único reproduz a homologação

O client e a API foram publicados de ramos diferentes:

- client `9c2b0a5` = borda `bfb2e00` + `423d6f7` (fatia do Caixa no client);
- API `28c2f24` = `01ce119` + `b75663f` (quem abriu opera e `opened_by_name`),
  na branch `ops/hml-caixa-opener-int`.

`28c2f24` não está contido em `9c2b0a5` nem na `main` (`0dcf21a`): é o
merge de `b75663f` (cadeia `b726467` → `1e38eb6`, a regra de quem abriu
opera) com `01ce119` (party_name em hml). `9c2b0a5` também não está na `main`.
A imagem em execução foi construída de `290d15d`, com o mesmo código Go de
`28c2f24`, e recebeu a tag `staging-28c2f24` sem reimplantação. A separação é
deliberada: a fatia do client e a fatia da API seguiram em PRs distintos.

O que cada parte carrega: o **client** (`9c2b0a5`) traz a aba Caixa, exibe
`opened_by_name` e traduz o bloqueio de quem não abriu a sessão; a **API**
(`28c2f24`) traz a regra "quem abriu opera", o preenchimento de
`opened_by_name` e o `403 CASH_SESSION_NOT_OPENER`.

Consequência para quem for reproduzir ou investigar: `git checkout 9c2b0a5`
mostra a tela do Caixa, mas não a regra de quem abriu opera; `28c2f24` mostra a
API com a regra, mas não o bundle publicado. A homologação só é reproduzida
combinando os dois. Registre qual lado está em análise antes de comparar
comportamento.

### 2. A conferência do pacote é por conteúdo, não por nome de chunk

O hash no nome do arquivo vem do conteúdo e muda a cada build
(`financeiro-XLYCSIR4.js` é só o nome desta publicação). Comparar nomes de
chunk entre builds diferentes não prova nada. Confira o que o `index.html`
aponta e o conteúdo do arquivo:

```sh
preview=/etc/amparius-staging/preview-9c2b0a5
grep -o 'app-[A-Z0-9]*\.js' "$preview/app/index.html"
sha256sum "$preview/app/dist/app-N6GTUDVI.js"
```

O `check_previa` faz a mesma prova pelo bind do container. Use-o antes de
qualquer `stop`, inclusive ao comparar uma prévia reconstruída: uma
reconstrução limpa do mesmo commit deve gerar o mesmo hash de conteúdo; se
mudar, o build não é o mesmo e não deve ser publicado.

### 3. `GET .../reconciliation` está aberta na borda sem uso pelo client

A rota está no matcher `@cash_read` e responde `401` sem token, mas o client
não a chama: usa `GET /cash-sessions/{uuid}`, que já devolve a conciliação.
Isso é débito de limpeza, não requisito da tela. O encaminhamento é remover a
rota da borda (e do contrato público) ou registrar por escrito por que ela
permanece publicada. Enquanto a decisão não for tomada, não trate a rota como
contrato estável do client.

## Rollback

O rollback do Caixa é o **rollback do edge**. O procedimento completo — com
pré-checagens, prova de conteúdo, estacionamento, reversão e recuperação —
está em [`docs/operations/hml-edge-rollback.md`](hml-edge-rollback.md)
(branch `ops/hml-edge-rollback`; enquanto o merge não acontece, leia pelo
[arquivo publicado nessa branch](https://github.com/alltomatos/amparius/blob/ops/hml-edge-rollback/docs/operations/hml-edge-rollback.md)).
Siga o runbook; não repita comandos de memória.

Estado desta publicação:

| Item | Valor |
| --- | --- |
| Live | `amparius-staging-https` — prévia `preview-9c2b0a5`, entry `app-N6GTUDVI.js` |
| Alvo do rollback | `amparius-staging-https-pre-9c2b0a5` — prévia `preview-bfb2e00`, entry `app-EGFRR7JX.js` |
| Estacionamento | `amparius-staging-https-pos-9c2b0a5` (criado no primeiro rollback; hoje não existe) |
| Caddyfile montado | `/etc/amparius-staging/Caddyfile.bfb2e00`, blob git `1f7b1ad4`, SHA-256 `ab163f7b4c99ef15b7828ff84bac03d509c513b593a7b919df924ca81a5be336` |

Obrigatório no rollback, sem exceção:

1. `check_previa` no alvo **antes** do `stop`, provando bind, `index.html` e
   SHA-256 do Caddyfile;
2. `stop` → estacionar o live em `pos-9c2b0a5` → renomear `pre-9c2b0a5` para
   `live` → `start`;
3. validação final: status `running` e HTML servido com `app-EGFRR7JX.js`.
   `docker start` sozinho não prova nada.

> **Não use** o bloco antigo deste runbook (`docker stop`, `docker rm`,
> `docker rename ...-pre-bfb2e00`). Ele destrói o container no ar e promove o
> estado de `01ce119` (rollback de duas versões); além disso,
> `amparius-staging-https-pre-bfb2e00` já pertence a outro container e o
> `rename` falha, deixando o operador na versão anterior achando que reverteu.
> O procedimento correto está no runbook do edge, seção "Reverter o rollback".

O rollback da API (imagem anterior `amparius-api:staging-previous-01ce119`,
`API_IMAGE` no `.env` do Compose) também está no runbook do edge. Reverter só
um dos lados tem consequência conhecida: o client de `bfb2e00` não traduz
`403 CASH_SESSION_NOT_OPENER`, e o client de `9c2b0a5` espera
`opened_by_name`. Registre qual lado foi revertido e por quê na ocorrência.

O banco é forward-only: nenhum passo de rollback desfaz migração. A carga
fictícia é independente da borda; o demo-seed `b6644df` já foi aplicado e o
rollback dele está em `/root/amparius-seed-rollback.sh`.

## Pendências

- **Contrato atrás da homologação.** hml roda a imagem
  `amparius-api:staging-290d15d`, com a tag `staging-28c2f24`. A história dela
  contém `b726467` e `1e38eb6` (regra de quem abriu opera) e `b75663f`
  (documentação), nenhum deles na `main` (`0dcf21a`). O
  contrato em
  [`docs/contracts/finance-cash-sessions-v1.md`](../contracts/finance-cash-sessions-v1.md)
  ainda não descreve `opened_by_name` nem `CASH_SESSION_NOT_OPENER`. Os PRs
  [#133](https://github.com/alltomatos/amparius/pull/133),
  [#134](https://github.com/alltomatos/amparius/pull/134) e
  [#135](https://github.com/alltomatos/amparius/pull/135) seguem abertos, sem
  merge; a decisão é do Ronaldo.
- **Senha inicial do owner de hml** precisa ser trocada. O valor não é
  registrado em documentação, chat ou log.
- **Rota de conciliação** aberta sem uso pelo client: remover da borda ou
  documentar a permanência (ressalva 3).
- **`403 CASH_SESSION_NOT_OPENER` sem prova de runtime**: exige segundo usuário
  do mesmo tenant; a política é não criar usuário para teste.
- **Guia do usuário atrás da regra.** O
  [guia de caixa](../userguide/caixa-sessoes-e-conciliacao.md) ainda não
  descreve que só quem abriu a sessão pode movimentar e fechar, nem o código
  `CASH_SESSION_NOT_OPENER`. Atualize o guia junto com o contrato, na mesma
  decisão que fechar os PRs.
- **Conferência visual no navegador** não faz parte do e2e, que foi por API. Se
  for exigida como aceite, registre-a em evidência própria.

[Publicação inicial](hml-app-publicacao.md) ·
[Rollback do edge](https://github.com/alltomatos/amparius/blob/ops/hml-edge-rollback/docs/operations/hml-edge-rollback.md) ·
[ADR 0052](../adr/0052-shadcn-tailwind-preact-compat.md) ·
[Guia de caixa](../userguide/caixa-sessoes-e-conciliacao.md)
