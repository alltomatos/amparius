---
help_id: client-web-navegacao-modulos
title: Home e navegação por módulos
locale: pt-BR
version: 7
app: erp-web
module: platform
screen_id: erp.home
kind: screen
status: published
updated_at: 2026-12-13
keywords: [home, módulos, navegação, empresa, sair, barra]
related: [erp-login, erp-configuracoes, entitlement-modulo-bloqueado]
---

## Propósito

É a tela inicial depois do login: mostra a grade dos módulos liberados para o
usuário na empresa ativa e a barra de navegação com empresa, usuário e saída.
A visibilidade já vem decidida pelo servidor a partir da licença ativa e das
permissões efetivas; a home apenas apresenta.

## Quando usar

Sempre que o usuário entrar ou trocar de empresa. Clique no logotipo ou em
"Início" para voltar a esta tela de qualquer módulo.

Pré-requisitos: sessão válida e empresa resolvida. Sem nenhum módulo liberado, a
home abre mesmo assim, com o estado "Nenhum módulo liberado".

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Grade de módulos | não (exibição) | cartões com ícone e nome | Financeiro |
| Seletor de empresa | não | lista das empresas do usuário | Funerária Exemplo |
| Ação Sair | não | botão no cabeçalho | — |

Cada cartão é um único alvo de clique; o nome acessível vem do catálogo de
interface, não de texto solto no código.

## Ações

- **Selecionar módulo** — abre o módulo e carrega o código daquele módulo sob
  demanda. Módulo sem licença ou permissão não aparece e não baixa o código.
- **Trocar de empresa** — recarrega os módulos e a preferência de navegação da
  nova empresa. A troca limpa o cache do tenant anterior antes de consultar.
  Se a empresa escolhida não estiver liberada para o usuário, a troca é
  recusada, a empresa anterior continua ativa e a mensagem de erro aparece no
  seletor.
- **Trocar de empresa em sequência, com a troca anterior já concluída** — cada
  troca é aplicada em ordem e o seletor termina na última empresa escolhida
  (observado em hml: duas trocas seguidas, dois pedidos de renovação
  concluídos, sem erro).
- **Trocar de empresa com a troca anterior ainda em andamento** — se a segunda
  escolha não gerar pedido (o seletor fica desabilitado enquanto carrega, caso
  visto em hml, onde só um pedido de renovação partiu), vale a primeira
  escolha. Se gerar pedido, ele entra na fila da sessão e vale a última
  escolha. Mesmo assim, confira no seletor a empresa ativa depois de a barra
  voltar ao normal.
- **Sair e entrar com outro usuário no meio de uma troca** — a troca pendente da
  sessão anterior não age na sessão seguinte. A empresa e a sessão de B, o
  usuário que entrou depois, ficam intactas e a tela não mostra código técnico
  (observado em hml, conforme `docs/qa/hml-reteste-queued-switch-3b7c345-2026-12-09.md` e
  `docs/qa/pr229-queued-switch-4d52ffa-parecer.md`).
- **Preferência de navegação** — alterna entre ícones no topo e menu lateral;
  fica em Configurações e é gravada por usuário e empresa.
- **Sair** — encerra a sessão, limpa o cache de empresas do seletor e volta ao
  login; o próximo login não mostra empresas da sessão anterior. A saída vale
  para todas as abas do mesmo navegador: as outras abas também voltam ao login e
  mostram o aviso "Sessão encerrada em outra aba".
  Do mesmo jeito, entrar ou trocar de empresa em uma aba vale para as demais.
- **Tentar novamente** — repete a consulta de módulos quando ela falha.

## Estados

- `loading`: grade com seis cartões em esqueleto, `aria-busy`.
- `success`: "N módulos liberados para o seu papel nesta empresa." (ou "1
  módulo…").
- `empty`: "Nenhum módulo liberado" com a explicação de que não há módulo para
  o papel na empresa.
- `error`: "Não foi possível carregar os módulos." com dica de conexão e botão
  de nova tentativa.
- `troca de empresa`: a barra fica esmaecida e inerte enquanto recarrega, sem
  travar o seletor.
- `sessão expirada`: se a sessão expirar (por exemplo, o servidor recusa a
  sessão durante o uso de um módulo), a tela volta ao login com a mensagem
  "Sessão expirada. Entre novamente.", o e-mail preenchido e a sessão local
  limpa. Senha errada no login mostra só "E-mail ou senha incorretos." e não
  conta como expiração.

> **Atenção:** não provado — a reprodução na interface de duas requisições de troca
> realmente em voo. Em hml a segunda escolha foi coalescida e o seletor final
> da sessão A não foi registrado.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `AUTHENTICATION_REQUIRED` | sessão expirada | volta ao login |
| `PERMISSION_DENIED` | módulo aberto por link direto sem acesso | painel "Este módulo não está disponível para seu acesso nesta empresa." |
| `UNAVAILABLE` | consulta de módulos indisponível | "Não foi possível carregar os módulos." |

## Permissões

A home não exige permissão própria. Cada módulo exige a leitura do seu contexto
(por exemplo, `finance:read`) e a licença ativa; a administração de acessos
exige as permissões `identity.*`. O servidor é a autoridade: a tela não libera
nada por conta própria.

## Telas relacionadas

- [erp-login](erp-login.md)
- [erp-configuracoes](erp-configuracoes.md)
- [entitlement-modulo-bloqueado](entitlement-modulo-bloqueado.md)
