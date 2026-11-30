/* Controle "Trocar de empresa" da tela principal (AUTH-01D.1).
 *
 * Correção de fluxo (decisão de Ronaldo, 29/11/2026) para docs/design/
 * auth-01d-telas-login.md §1.3/§3: a tela principal (index.html) mostra a
 * empresa ativa e um controle disponível a qualquer momento, sem logout.
 *
 * Esta tela roda o próprio ciclo de sessão (auth-session.js + route-guard.js)
 * independente do client-live.js: na primeira carga, tenta renovação
 * silenciosa a partir do refreshToken em sessionStorage (guard.
 * ensureAuthenticated). Sem sessão válida, o controle fica oculto — esta
 * fatia não cobre redirecionamento para o login a partir da tela principal.
 *
 * Em troca bem-sucedida (onSwitched), recarrega a página: o novo par de
 * tokens (de /v1/auth/refresh com companyId) já substituiu o anterior em
 * auth-session.js, e o refreshToken antigo já foi rotacionado/consumido no
 * servidor, então nenhuma chamada após o reload pode usar estado da empresa
 * anterior — é a forma mais simples e correta de descartar todo cache local
 * (client-live.js, client-demo.js) sem enumerar cada pedaço de estado.
 */
(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) {
    module.exports = api;
  }
  if (root && root.document) {
    api.init(root);
  }
})(typeof window !== "undefined" ? window : undefined, function () {
  "use strict";

  function init(windowRef) {
    const document_ = windowRef.document;
    const catalog = windowRef.AmpariusAuthCatalog;
    const sessionLib = windowRef.AmpariusAuthSession;
    const guardLib = windowRef.AmpariusRouteGuard;
    const apiFactory = windowRef.AmpariusClientAPIFactory;
    const switchLib = windowRef.AmpariusCompanySwitch;
    const rootEl = document_.getElementById("company-switch");
    if (!rootEl || !catalog || !sessionLib || !guardLib || !apiFactory || !switchLib) {
      return { mounted: false };
    }

    const config = windowRef.AMPARIUS_CONFIG || {};
    const fetchImpl = windowRef.fetch ? windowRef.fetch.bind(windowRef) : undefined;
    const authAPI = apiFactory({ apiBase: config.apiBase, fetch: fetchImpl });
    const session = sessionLib.createAuthSession({ clientAPI: authAPI });
    const guard = guardLib.createRouteGuard({ session });

    const els = {
      active: document_.getElementById("company-switch-active"),
      button: document_.getElementById("company-switch-button"),
      panel: document_.getElementById("company-switch-panel"),
      alert: document_.getElementById("company-switch-alert"),
      alertText: document_.getElementById("company-switch-alert-text"),
      hint: document_.getElementById("company-switch-hint"),
      list: document_.getElementById("company-switch-list"),
      cancel: document_.getElementById("company-switch-cancel"),
    };

    els.button.textContent = catalog.t("main.company.switch_button");
    els.hint.textContent = catalog.t("main.company.switch_hint");
    els.cancel.textContent = catalog.t("main.company.switch_cancel_button");

    let switcher = null;

    function hideAlert() {
      els.alertText.textContent = "";
      els.alert.setAttribute("data-visible", "false");
    }

    function showAlert(message) {
      els.alertText.textContent = message;
      els.alert.setAttribute("data-visible", "true");
    }

    function closePanel() {
      els.panel.hidden = true;
      hideAlert();
    }

    async function handleSwitch(companyId, button) {
      hideAlert();
      button.disabled = true;
      button.textContent = catalog.t("main.company.switch_busy_button");
      try {
        const outcome = await switcher.switchTo(companyId);
        if (!outcome.ok) {
          showAlert(catalog.errorMessage(outcome.code));
        }
      } catch (err) {
        showAlert(catalog.errorMessage((err && err.code) || "AUTHENTICATION_UNAVAILABLE"));
      } finally {
        button.disabled = false;
        button.textContent = companyLabel(companyId);
      }
    }

    let companyLabelById = new Map();
    function companyLabel(companyId) {
      const company = companyLabelById.get(companyId);
      return company ? (company.legalName || "") + (company.cnpj ? " · " + company.cnpj : "") : companyId;
    }

    function renderCompanies(companies, activeCompanyId) {
      companyLabelById = new Map(companies.map((c) => [c.id, c]));
      const active = companies.find((c) => c.id === activeCompanyId);
      els.active.textContent = catalog.t("main.company.active_label") + (active ? ": " + active.legalName : "");
      const others = companies.filter((c) => c.id !== activeCompanyId);
      if (!others.length) {
        const empty = document_.createElement("li");
        empty.textContent = catalog.t("main.company.switch_empty");
        els.list.replaceChildren(empty);
        return;
      }
      els.list.replaceChildren(...others.map((company) => {
        const item = document_.createElement("li");
        const button = document_.createElement("button");
        button.type = "button";
        button.textContent = companyLabel(company.id);
        button.addEventListener("click", () => handleSwitch(company.id, button));
        item.appendChild(button);
        return item;
      }));
    }

    els.button.addEventListener("click", () => {
      els.panel.hidden = !els.panel.hidden;
      if (els.panel.hidden) hideAlert();
    });
    els.cancel.addEventListener("click", closePanel);

    async function boot() {
      const authenticated = await guard.ensureAuthenticated();
      if (!authenticated) return;
      const businessAPI = apiFactory({ apiBase: config.apiBase, accessToken: session.getAccessToken(), fetch: fetchImpl });
      switcher = switchLib.createCompanySwitch({
        session,
        clientAPI: businessAPI,
        onSwitched: () => { windowRef.location.reload(); },
        onBlocked: (err) => { showAlert(catalog.errorMessage(err.code)); },
      });
      try {
        const companies = await switcher.loadCompanies();
        const activeCompanyId = session.currentUser() && session.currentUser().companyId;
        renderCompanies(companies, activeCompanyId);
        rootEl.hidden = false;
      } catch (_) {
        // Sem a lista de empresas (rede/servidor indisponível), o controle
        // permanece oculto em vez de mostrar um estado incompleto.
      }
    }

    const ready = boot();

    return { mounted: true, session, ready, switcher: () => switcher };
  }

  return { init };
});
