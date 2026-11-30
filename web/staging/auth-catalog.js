/* Catálogo de textos pt-BR do login/sessão (AUTH-01D.1).
 *
 * Única fonte de texto fixo para a tela de login, estados de erro, sessão
 * expirada e seletor de empresa (docs/design/auth-01d-telas-login.md §5.1).
 * Nenhum componente novo desta fatia deve ter texto fixo fora daqui — é
 * verificado por um teste (`auth-catalog.test.mjs` / varredura dos arquivos).
 */
(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  }
  if (root) {
    root.AmpariusAuthCatalog = api;
  }
})(typeof self !== "undefined" ? self : (typeof globalThis !== "undefined" ? globalThis : this), function () {
  "use strict";

  // Chaves e textos vêm literalmente de docs/design/auth-01d-telas-login.md
  // §5.1, exceto as marcadas "(D.1)" abaixo, que cobrem estados adicionais
  // necessários nesta fatia (rótulos de campo, validação local, seletor de
  // empresa) e seguem o mesmo tom definido no documento.
  const CATALOG = {
    "auth.login.title": "Entrar",
    "auth.login.email_label": "E-mail",
    "auth.login.password_label": "Senha",
    "auth.login.submit_button": "Entrar",
    "auth.login.submit_button_busy": "Entrando…",
    "auth.login.forgot_password_link": "Esqueci minha senha",

    // (D.1) Seletor de empresa: aparece só depois da senha ser validada,
    // quando o backend responde company_selection_required (§1.3).
    "auth.login.company_label": "Empresa",
    "auth.login.company_hint": "Esta conta tem acesso a mais de uma empresa. Escolha uma para continuar.",
    "auth.login.company_submit_button": "Continuar",
    "auth.login.company_back_link": "Voltar",

    // (D.1) Validação local de campo (VALIDATION_ERROR antes de chamar a API).
    "auth.validation.email_required": "Informe o e-mail.",
    "auth.validation.password_required": "Informe a senha.",

    "auth.offline.title": "Sem conexão",
    "auth.offline.body": "É preciso estar online para entrar.",
    "auth.offline.reassurance": "Se você já tem um atendimento aberto no relay local, ele continua funcionando sem conexão.",
    "auth.offline.permissions_expired_body": "Suas permissões salvas expiraram. Não é possível continuar sem conectar.",

    "auth.unavailable.title": "Não foi possível entrar agora",

    "errors.AUTH.INVALID_CREDENTIALS": "E-mail ou senha incorretos.",
    "errors.AUTH.ACCOUNT_LOCKED": "Conta temporariamente bloqueada por tentativas incorretas. Tente novamente em alguns minutos.",
    "errors.AUTH.ACCOUNT_PENDING_AUTH": "Esta conta ainda não concluiu a ativação. Veja seu convite para definir a senha.",
    "errors.AUTH.COMPANY_NOT_ALLOWED": "Esta conta não tem acesso a esta empresa.",
    "errors.AUTH.VALIDATION_ERROR": "Verifique os campos e tente novamente.",
    "errors.AUTH.AUTHENTICATION_UNAVAILABLE": "Não foi possível entrar agora. Tente novamente em alguns minutos.",
    "errors.AUTH.OFFLINE": "É preciso estar online para entrar.",
    // (D.1) Mesmo texto/ícone/classe de INVALID_CREDENTIALS — nunca revela
    // resolução ambígua de tenant (anti-enumeração). Não é uma chave nova de
    // produto; é o alias explícito usado pelo teste de paridade byte-a-byte.
    "errors.AUTH.AMBIGUOUS_TENANT_RESOLUTION": "E-mail ou senha incorretos.",

    "auth.session.expired_title": "Sua sessão expirou",
    "auth.session.expired_body": "Por segurança, é preciso entrar de novo. O que você estava fazendo foi salvo quando possível.",
    "auth.session.return_button": "Entrar novamente",

    "auth.logout.confirm_button": "Sair",
    "auth.logout.done_message": "Sessão encerrada.",

    "platform.login.totp_label": "Código TOTP",
    "errors.AUTH.TOTP_INVALID": "Código incorreto. Verifique o horário do seu dispositivo e tente de novo.",

    // (D.1, correção de fluxo 29/11/2026) Troca de empresa na tela principal,
    // sem logout — reusa /v1/auth/refresh com companyId (§1.3/§3).
    "main.company.active_label": "Empresa ativa",
    "main.company.switch_button": "Trocar de empresa",
    "main.company.switch_title": "Escolha a empresa",
    "main.company.switch_hint": "A troca não desconecta sua sessão.",
    "main.company.switch_submit_button": "Confirmar",
    "main.company.switch_cancel_button": "Cancelar",
    "main.company.switch_busy_button": "Trocando…",
    "main.company.switch_empty": "Nenhuma outra empresa disponível para esta conta.",
  };

  function t(key) {
    if (Object.prototype.hasOwnProperty.call(CATALOG, key)) return CATALOG[key];
    return key;
  }

  function errorMessage(code) {
    return t("errors.AUTH." + code);
  }

  return { t, errorMessage, CATALOG };
});
