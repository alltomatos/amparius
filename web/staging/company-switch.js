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
 *
 * Pós-condição (P1.2): o resultado só é sucesso se a sessão ativa estiver na
 * empresa pedida (session.currentUser().companyId). Se não estiver — refresh
 * preventivo reaproveitado, resposta fora de ordem — devolve TENANT_MISMATCH,
 * não chama onSwitched e a empresa atual continua ativa.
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
    // Geração do cache: reset() no logout avança e uma resposta de
    // loadCompanies iniciada na sessão anterior não pode repovoar a lista.
    let generation = 0;

    async function loadCompanies() {
      const current = generation;
      const page = await clientAPI.listCompanies();
      if (current !== generation) return companies.slice();
      companies = page.items || [];
      return companies.slice();
    }

    function listCompanies() {
      return companies.slice();
    }

    // Troca de sessão (logout/login sem reload): esquece a lista da empresa
    // anterior e invalida qualquer carregamento em voo.
    function reset() {
      generation += 1;
      companies = [];
    }

    // Empresa ativa segundo a sessão. Usa currentUser() quando existe (sessão
    // real); nos testes antigos que só devolvem o resultado, cai para
    // result.user.companyId.
    function activeCompanyId(sessionRef, result) {
      if (typeof sessionRef.currentUser === "function") {
        const current = sessionRef.currentUser();
        return current && current.companyId ? String(current.companyId) : "";
      }
      const fromResult = result && result.user && result.user.companyId;
      return fromResult ? String(fromResult) : "";
    }

    async function switchTo(companyId) {
      const target = String(companyId || "").trim();
      try {
        const result = await session.switchCompany(target);
        // Pós-condição (P1.2): "sucesso" só vale se a sessão ativa está na
        // empresa pedida. Sem esta conferência, um refresh respondido fora de
        // ordem (ou reutilizado da empresa anterior) devolveria ok:true e a UI
        // limparia o cache e ativaria a empresa ANTIGA.
        const active = activeCompanyId(session, result);
        if (active !== target) {
          const mismatch = new Error("A sessão não está na empresa solicitada após a troca.");
          mismatch.code = "TENANT_MISMATCH";
          onBlocked(mismatch);
          return { ok: false, code: "TENANT_MISMATCH" };
        }
        onSwitched(result);
        return { ok: true };
      } catch (err) {
        if (err && err.code === "COMPANY_NOT_ALLOWED") {
          onBlocked(err);
          return { ok: false, code: "COMPANY_NOT_ALLOWED" };
        }
        // SHjZNXBg: logout aconteceu enquanto esta troca estava em voo
        // (auth-session.js já recusou aplicar o resultado). Não há sessão
        // para reportar erro nem empresa anterior para manter ativa — nunca
        // chama onBlocked/onSwitched, só devolve a recusa.
        if (err && err.code === "SESSION_CLOSED") {
          return { ok: false, code: "SESSION_CLOSED" };
        }
        throw err;
      }
    }

    return { loadCompanies, listCompanies, switchTo, reset };
  }

  return { createCompanySwitch };
});
