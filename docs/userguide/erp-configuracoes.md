---
help_id: erp-configuracoes
title: Configurações de navegação e idioma
locale: pt-BR
version: 1
app: erp-web
module: platform
screen_id: erp.settings
kind: screen
status: published
updated_at: 2026-12-04
keywords: [configurações, navegação, menu lateral, idioma, preferência]
related: [client-web-navegacao-modulos, administracao-acessos-rbac]
---

## Propósito

Guarda as preferências do usuário na empresa ativa: forma de navegação (ícones
no topo ou menu lateral) e idioma da interface. Também leva à Administração de
acessos quando o usuário tem permissão.

## Quando usar

Quando o operador quiser mudar a disposição do menu ou o idioma da interface.
As preferências valem por usuário **e** empresa, e são gravadas no servidor.

Pré-requisitos: sessão válida na empresa ativa. A tela não depende de licença de
módulo e sempre aparece no menu.

## Campos

| Campo | Obrigatório | Formato | Exemplo fictício |
|---|---|---|---|
| Preferência de navegação | não | Ícones no topo (padrão) ou Menu lateral | Menu lateral |
| Idioma | não | lista de idiomas suportados | Português (Brasil) |
| Administração de acessos | não | link, só com permissão | — |

## Ações

- **Ícones no topo / Menu lateral** — salva a preferência e aplica na hora. Em
  tela estreita, o menu lateral vira faixa horizontal, nunca uma coluna.
- **Trocar idioma** — carrega as mensagens do idioma, salva a preferência e
  aplica. Enquanto salva, o seletor fica desabilitado.
- **Administração de acessos** — abre Cadastros (grupos e usuários) quando o
  usuário tem permissão de administração de acesso.
- **Tentar novamente** — repete a leitura ou a gravação que falhou.

## Estados

- `loading`: "Carregando sua preferência…" ou "Salvando idioma…".
- `saving`: seletor e opção desabilitados; "Salvando…".
- `success`: a interface muda imediatamente e a preferência fica gravada.
- `erro de leitura`: "Não foi possível ler sua preferência (código)."
- `erro de gravação`: "Não foi possível salvar a preferência (código)." ou "Não
  foi possível salvar o idioma. Tente novamente."
- `troca de empresa durante a gravação`: a resposta da empresa anterior é
  descartada, para não aplicar idioma no escopo errado.

## Erros

| Código | Quando aparece | O que a tela diz |
|---|---|---|
| `VALIDATION_ERROR` | idioma ou modo fora da lista | mensagem de falha ao salvar |
| `PERMISSION_DENIED` | sessão sem acesso à preferência | mensagem de falha ao ler/salvar |
| `UNAVAILABLE` | API indisponível | mensagem de falha com nova tentativa |

## Permissões

Não exige permissão de negócio para as próprias preferências. O link de
Administração de acessos exige as permissões `identity.*`; sem elas, o link não
aparece, mas a tela continua acessível.

## Telas relacionadas

- [client-web-navegacao-modulos](client-web-navegacao-modulos.md)
- [administracao-acessos-rbac](administracao-acessos-rbac.md)
