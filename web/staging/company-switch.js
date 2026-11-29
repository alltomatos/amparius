/* Troca de empresa na tela principal, sem logout (AUTH-01D.1).
 *
 * Correção de fluxo (decisão de Ronaldo, 29/11/2026) para docs/design/
 * auth-01d-telas-login.md §1.3/§3: a tela principal mostra a empresa ativa e
 * um controle "Trocar de empresa" disponível a qualquer momento. A lista de
 * empresas vem de GET /v1/companies (client-api.js `listCompanies`), fonte
 * autenticada e corretamente escopada por identity.user_company — nunca de
 * localStorage/sessionStorage, só da variável `companies` deste módulo
 * (critério de aceite (e)).
 *
 * A troca reusa POST /v1/auth/refresh com companyId (auth-session.js
 * `switchCompany`, que é doRefresh(companyId)). Em COMPANY_NOT_ALLOWED
 * (critério (d)) o backend nunca roda o refresh token (login_service.go: a
 * checagem de acesso ocorre antes de RotateRefreshToken) e o cliente também
 * nunca chama applySession nesse caminho — a sessão atual permanece válida,
 * só o erro é reportado via onBlocked, sem invocar onSwitched/discardStale.
 *
 * Em sucesso (critério (c)), onSwitched é chamado para que o chamador
 * descarte todo estado/cache da empresa anterior e recarregue o contexto da
 * nova empresa (na página real: recarrega a janela, já que o novo par de
 * tokens substituiu o anterior e nenhuma chamada seguinte usa o estado da
 * empresa antiga).
 */
(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  }
  if (root) {
    root.AmpariusCompanySwitch = api;
  }
})(typeof self !== "undefined" ? self : (typeof globalThis !== "undefined" ? globalThis : this), function () {
  "use strict";

  function createCompanySwitch(options) {
    options = options || {};
    const session = options.session;
    const clientAPI = options.clientAPI;
    if (!session || typeof session.switchCompany !== "function") {
      throw new Error("createCompanySwitch requer options.session (auth-session.js).");
    }
    if (!clientAPI || typeof clientAPI.listCompanies !== "function") {
      throw new Error("createCompanySwitch requer options.clientAPI (client-api.js).");
    }
    const onSwitched = options.onSwitched || function () {};
    const onBlocked = options.onBlocked || function () {};

    let companies = []; // só em memória (critério de aceite (e)).

    async function loadCompanies() {
      const page = await clientAPI.listCompanies();
      companies = page.items || [];
      return companies;
    }

    function listCompanies() {
      return companies.slice();
    }

    async function switchTo(companyId) {
      try {
        const result = await session.switchCompany(companyId);
        onSwitched(result);
        return { ok: true };
      } catch (err) {
        if (err && err.code === "COMPANY_NOT_ALLOWED") {
          onBlocked(err);
          return { ok: false, code: "COMPANY_NOT_ALLOWED" };
        }
        throw err;
      }
    }

    return { loadCompanies, listCompanies, switchTo };
  }

  return { createCompanySwitch };
});
