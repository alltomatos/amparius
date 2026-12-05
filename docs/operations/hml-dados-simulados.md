# HML — dados simulados e situações de teste

Decisão de Ronaldo em 05/12/2026, válida para **hml.amparius.com**
(homologação). Vale também para `manager.amparius.com` quando o cenário for do
painel, desde que as mesmas regras sejam seguidas.

## Regra

Em hml é **permitido criar situações simuladas e dados de teste** para
validações (smoke, QA, demonstração, ensaio de escrita), **sem obrigação de
apagá-los depois**. O objetivo é validar o produto sem exigir limpeza a cada
rodada.

O que continua obrigatório:

1. **Identificação inequívoca de dado sintético.** Nomes, descrições, títulos,
   contratos e planos criados para teste levam prefixo `FICTICIO` ou `DEMO`
   (por exemplo `FICTICIO — Funerária Exemplo`).
2. **Nenhum dado real.** Sem CPF, CNPJ, e-mail, telefone, endereço ou nome de
   pessoa real. Exemplos usam "Funerária Exemplo" e CNPJ
   00.000.000/0001-00.
3. **Sem `/_dev`.** A criação usa as rotas normais do produto, autenticadas;
   não se reativa a superfície de desenvolvimento em hml.
4. **Sem segredo exposto.** Credenciais, tokens e chaves não aparecem em
   descrição de cartão, log, documento, captura ou chat. Acesso à VPS e ao
   `.env` fica com o Especialista CI/CD e Deploy.
5. **Sem alteração de schema ou de imagem.** Dados simulados não justificam
   migration, alteração de DDL, rebuild de imagem ou mudança de configuração
   de infraestrutura. Schema e imagem seguem o commit publicado e o goose
   vigente.
6. **Sem efeito colateral em licença ou cobrança real.** Cenário simulado não
   concede entitlement a tenant de cliente real nem mexe em cota de produção.

## Quem opera

- **Somente o Especialista CI/CD e Deploy opera a VPS e o banco de hml.** Ele
  executa a criação, o smoke de escrita e qualquer remoção.
- **Analista de Sistemas e QA de Contrato e E2E** não acessam a VPS: pedem o
  cenário ao CI/CD, com o que precisa ser validado e o resultado esperado.
- **Documentação e Userguide** registra no Trello e nos docs de operação o que
  foi criado, quando o CI/CD informar — nunca por conta própria.

## Retenção

- Não é obrigatório apagar os dados após o teste. Eles podem permanecer em hml
  enquanto forem úteis para revalidação, demonstração ou regressão manual.
- Quando a remoção for necessária (por exemplo, colidir com um cenário novo),
  o CI/CD remove somente o que ele mesmo criou e registra o que removeu.
- Dado que não pode ser identificado como sintético é tratado como suspeito:
  não é removido em massa; o CI/CD investiga e informa.

## Registro

Quando o CI/CD criar um cenário, a Documentação registra:

- data e responsável pela criação;
- prefixo usado (`FICTICIO`/`DEMO`) e identificadores opacos dos registros;
- o que o cenário permite validar;
- se foi mantido ou removido, e por quê.

Sem esse informe, nada é registrado como criado. O Trello é espelho; a fonte é
o relato do CI/CD e o estado real de hml.

## Fluxo para pedir um cenário

1. Analista ou QA descreve o cenário e o critério de aceite ao CI/CD.
2. CI/CD cria em hml com prefixo sintético, nas rotas normais.
3. CI/CD informa o que criou (sem segredo e sem PII).
4. Documentação registra no cartão e, quando aplicável, neste documento.
5. O cenário pode ficar para revalidação; a limpeza é opcional.

## Exemplos

Permitido:

- `FICTICIO — Funerária Exemplo`, CNPJ 00.000.000/0001-00, contrato
  `FICTICIO contrato 001`, plano `DEMO plano essencial`.
- Título `FICTICIO — parcela 1/3`, valor fictício, para testar baixa parcial.

Proibido:

- Nome, documento ou contato de cliente real.
- Uso de hml como produção ou concessão de licença a tenant real.
- Alterar migration, imagem ou configuração para "fazer o cenário passar".

## Estado operacional em 05/12/2026

O bloqueio de escrita do smoke `37aa5a7` **deixou de valer para as rotas de
financeiro cobertas pelo deploy `455811c`** (#177), publicado em 05/12/2026.
Nesse deploy, a borda foi republicada e o smoke autenticado voltou a criar
dados pela API: teto de aprovação e títulos responderam 201, listagens 200 e
baixa 201/409 conforme o teto. Detalhes e identificadores em
[hml-455811c-deploy.md](hml-455811c-deploy.md).

O cenário criado nesse smoke é `DEMO-455811c` e **pode permanecer em hml**,
conforme a regra acima.

Ainda **sem evidência nova** nesta publicação: `POST /v1/parties`, pontos de
caixa e lotes de conferência, que haviam respondido 404 no smoke anterior. Para
esses, a criação continua dependendo do CI/CD até novo smoke confirmar a borda.

