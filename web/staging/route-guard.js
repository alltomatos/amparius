/* Guarda de rota do cliente web (AUTH-01D.1).
 *
 * docs/design/auth-01d-telas-login.md §3.3: detecta acesso/token ausente ou
 * inválido ANTES de chamar qualquer API de negócio (nunca reage só a um 401
 * depois da chamada), para não piscar conteúdo protegido. Com refreshToken
 * em sessionStorage mas sem accessToken em memória (ex.: recarregou a
 * página), tenta uma renovação silenciosa primeiro; só chama a rota de
 * negócio se a renovação confirmar uma sessão válida.
 */
(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  }
  if (root) {
    root.AmpariusRouteGuard = api;
  }
})(typeof self !== "undefined" ? self : (typeof globalThis !== "undefined" ? globalThis : this), function () {
  "use strict";

  function createRouteGuard(options) {
    options = options || {};
    const session = options.session;
    if (!session || typeof session.isAuthenticated !== "function") {
      throw new Error("createRouteGuard requer options.session (auth-session.js).");
    }
    const onUnauthenticated = options.onUnauthenticated || function () {};
    const tryRefreshOnLoad = options.tryRefreshOnLoad !== false;

    async function ensureAuthenticated() {
      if (session.isAuthenticated()) return true;
      if (tryRefreshOnLoad && session.hasRefreshToken()) {
        try {
          await session.refreshNow();
        } catch (_) {
          return false;
        }
        return session.isAuthenticated();
      }
      return false;
    }

    // guard só invoca `run` (a chamada de negócio) depois de confirmar uma
    // sessão válida. Sem sessão válida, `run` nunca é chamado — é isso que o
    // teste de interceptação de fetch do critério de aceite 7 verifica.
    async function guard(run) {
      const authenticated = await ensureAuthenticated();
      if (!authenticated) {
        onUnauthenticated();
        return { allowed: false };
      }
      return { allowed: true, result: await run() };
    }

    return { guard, ensureAuthenticated };
  }

  return { createRouteGuard };
});
