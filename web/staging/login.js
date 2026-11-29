/* Tela de login (AUTH-01D.1).
 *
 * Consome /v1/auth/login através de client-api.js + auth-session.js. Todo
 * texto exibido vem de auth-catalog.js — nenhuma string de interface é
 * escrita aqui (docs/design/auth-01d-telas-login.md §1, §1.7, §5.1, §5.2).
 *
 * `init()` só é chamado automaticamente quando existe `document` global (uso
 * em navegador real). Em teste (`require("./login.js")` no Node), o módulo
 * expõe `init` sem executá-lo, para que o teste monte seu próprio DOM falso
 * e chame `init(fakeWindow)` de forma controlada.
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
    const clientAPI = windowRef.AmpariusClientAPI;
    const session = windowRef.AmpariusAuthSession.createAuthSession({
      clientAPI,
      onSessionExpired: () => showState("session-expired"),
    });

    const containers = {
      offline: document_.getElementById("auth-state-offline"),
      unavailable: document_.getElementById("auth-state-unavailable"),
      "session-expired": document_.getElementById("auth-state-session-expired"),
      form: document_.getElementById("auth-login-form"),
      company: document_.getElementById("auth-company-form"),
    };

    const els = {
      title: document_.getElementById("auth-title"),
      offlineTitle: document_.getElementById("auth-offline-title"),
      offlineBody: document_.getElementById("auth-offline-body"),
      offlineReassurance: document_.getElementById("auth-offline-reassurance"),
      unavailableTitle: document_.getElementById("auth-unavailable-title"),
      unavailableBody: document_.getElementById("auth-unavailable-body"),
      expiredTitle: document_.getElementById("auth-expired-title"),
      expiredBody: document_.getElementById("auth-expired-body"),
      expiredContinue: document_.getElementById("auth-expired-continue"),
      form: containers.form,
      formAlert: document_.getElementById("auth-form-alert"),
      formAlertText: document_.getElementById("auth-form-alert-text"),
      emailLabel: document_.getElementById("auth-email-label"),
      email: document_.getElementById("auth-email"),
      emailError: document_.getElementById("auth-email-error"),
      passwordLabel: document_.getElementById("auth-password-label"),
      password: document_.getElementById("auth-password"),
      passwordError: document_.getElementById("auth-password-error"),
      submit: document_.getElementById("auth-submit"),
      forgotLink: document_.getElementById("auth-forgot-link"),
      companyForm: containers.company,
      companyAlert: document_.getElementById("auth-company-alert"),
      companyAlertText: document_.getElementById("auth-company-alert-text"),
      companyHint: document_.getElementById("auth-company-hint"),
      companyLegend: document_.getElementById("auth-company-legend"),
      companyList: document_.getElementById("auth-company-list"),
      companySubmit: document_.getElementById("auth-company-submit"),
      companyBack: document_.getElementById("auth-company-back"),
    };

    let currentState = null;
    let pendingCredentials = null;
    let lastEmail = "";

    function setStaticTexts() {
      els.emailLabel.textContent = catalog.t("auth.login.email_label");
      els.passwordLabel.textContent = catalog.t("auth.login.password_label");
      els.submit.textContent = catalog.t("auth.login.submit_button");
      els.forgotLink.textContent = catalog.t("auth.login.forgot_password_link");
      els.offlineTitle.textContent = catalog.t("auth.offline.title");
      els.offlineBody.textContent = catalog.t("auth.offline.body");
      els.offlineReassurance.textContent = catalog.t("auth.offline.reassurance");
      els.unavailableTitle.textContent = catalog.t("auth.unavailable.title");
      els.unavailableBody.textContent = catalog.t("errors.AUTH.AUTHENTICATION_UNAVAILABLE");
      els.expiredTitle.textContent = catalog.t("auth.session.expired_title");
      els.expiredBody.textContent = catalog.t("auth.session.expired_body");
      els.expiredContinue.textContent = catalog.t("auth.session.return_button");
      els.companyHint.textContent = catalog.t("auth.login.company_hint");
      els.companyLegend.textContent = catalog.t("auth.login.company_label");
      els.companySubmit.textContent = catalog.t("auth.login.company_submit_button");
      els.companyBack.textContent = catalog.t("auth.login.company_back_link");
    }

    function clearFieldErrors() {
      els.emailError.textContent = "";
      els.passwordError.textContent = "";
    }

    function hideAlert(alertEl, textEl) {
      textEl.textContent = "";
      alertEl.setAttribute("data-visible", "false");
    }

    function showAlert(alertEl, textEl, message) {
      textEl.textContent = message;
      alertEl.setAttribute("data-visible", "true");
      if (typeof alertEl.focus === "function") alertEl.focus();
    }

    function showState(name) {
      currentState = name;
      for (const key of Object.keys(containers)) {
        containers[key].hidden = key !== name;
      }
      if (name === "form") {
        els.title.textContent = catalog.t("auth.login.title");
        hideAlert(els.formAlert, els.formAlertText);
      } else if (name === "company") {
        els.title.textContent = catalog.t("auth.login.title");
      } else if (name === "offline") {
        els.title.textContent = catalog.t("auth.offline.title");
      } else if (name === "unavailable") {
        els.title.textContent = catalog.t("auth.unavailable.title");
      } else if (name === "session-expired") {
        els.title.textContent = catalog.t("auth.session.expired_title");
      }
      if (typeof els.title.focus === "function") els.title.focus();
    }

    function renderCompanies(companies) {
      const items = (companies || []).map((company, index) => {
        const input = document_.createElement("input");
        input.setAttribute("type", "radio");
        input.setAttribute("name", "auth-company");
        input.value = company.id;
        if (index === 0) input.checked = true;
        const label = document_.createElement("label");
        const text = document_.createElement("span");
        text.textContent = (company.legalName || "") + (company.cnpj ? " · " + company.cnpj : "");
        label.append(input, text);
        const item = document_.createElement("li");
        item.append(label);
        item.companyInput = input;
        return item;
      });
      els.companyList.replaceChildren(...items);
      els.companyList.items = items;
    }

    // Lê o estado VIVO (propriedade .checked), nunca o atributo "checked" do
    // markup: o atributo só reflete o valor inicial/padrão e não muda quando
    // o usuário escolhe outro rádio do grupo — usá-lo aqui faria esta função
    // sempre devolver o primeiro card, ignorando a escolha real do usuário
    // (critério de aceite (b) da correção de fluxo de 29/11/2026).
    function selectedCompanyId() {
      const items = els.companyList.items || [];
      for (const item of items) {
        if (item.companyInput && item.companyInput.checked) return item.companyInput.value;
      }
      return items[0] && items[0].companyInput ? items[0].companyInput.value : null;
    }

    function onAuthenticated() {
      pendingCredentials = null;
      const target = (windowRef.AMPARIUS_CONFIG && windowRef.AMPARIUS_CONFIG.postLoginRedirect) || "/index.html";
      if (windowRef.location && typeof windowRef.location.assign === "function") {
        windowRef.location.assign(target);
      } else if (windowRef.location) {
        windowRef.location.href = target;
      }
    }

    // Mapeia o `code` do contrato para o texto fixo do catálogo — NUNCA o
    // `message` vindo do servidor, mesmo que ele exista. Isso é o que garante
    // a paridade byte-a-byte entre "credenciais inválidas" e "resolução
    // ambígua de tenant" (critério de aceite 2): os dois chegam aqui como o
    // mesmo `code` (INVALID_CREDENTIALS) e o texto do servidor é ignorado.
    function handleAuthError(err, context) {
      const code = (err && err.code) || "AUTHENTICATION_UNAVAILABLE";
      if (code === "OFFLINE") {
        showState("offline");
        return;
      }
      if (code === "AUTHENTICATION_UNAVAILABLE") {
        showState("unavailable");
        return;
      }
      const message = catalog.errorMessage(code);
      if (context === "company") {
        showAlert(els.companyAlert, els.companyAlertText, message);
      } else {
        showAlert(els.formAlert, els.formAlertText, message);
      }
    }

    function setBusy(button, busy) {
      button.disabled = busy;
      if (busy) button.textContent = catalog.t("auth.login.submit_button_busy");
      else button.textContent = button === els.submit
        ? catalog.t("auth.login.submit_button")
        : catalog.t("auth.login.company_submit_button");
    }

    async function handleLoginSubmit(event) {
      event.preventDefault();
      clearFieldErrors();
      hideAlert(els.formAlert, els.formAlertText);
      const email = String(els.email.value || "").trim();
      const password = String(els.password.value || "");
      lastEmail = email;
      let valid = true;
      if (!email) {
        els.emailError.textContent = catalog.t("auth.validation.email_required");
        valid = false;
      }
      if (!password) {
        els.passwordError.textContent = catalog.t("auth.validation.password_required");
        valid = false;
      }
      if (!valid) {
        if (typeof els.email.focus === "function" && !email) els.email.focus();
        else if (typeof els.password.focus === "function") els.password.focus();
        return;
      }
      setBusy(els.submit, true);
      try {
        const result = await session.login(email, password);
        setBusy(els.submit, false);
        if (result.status === "company_selection_required") {
          pendingCredentials = { email, password };
          renderCompanies(result.companies);
          showState("company");
          return;
        }
        onAuthenticated();
      } catch (err) {
        setBusy(els.submit, false);
        handleAuthError(err, "form");
      }
    }

    async function handleCompanySubmit(event) {
      event.preventDefault();
      hideAlert(els.companyAlert, els.companyAlertText);
      if (!pendingCredentials) {
        showState("form");
        return;
      }
      const companyId = selectedCompanyId();
      setBusy(els.companySubmit, true);
      try {
        const result = await session.login(pendingCredentials.email, pendingCredentials.password, companyId);
        setBusy(els.companySubmit, false);
        if (result.status === "company_selection_required") {
          renderCompanies(result.companies);
          return;
        }
        onAuthenticated();
      } catch (err) {
        setBusy(els.companySubmit, false);
        handleAuthError(err, "company");
      }
    }

    els.form.addEventListener("submit", handleLoginSubmit);
    els.companyForm.addEventListener("submit", handleCompanySubmit);
    els.companyBack.addEventListener("click", (event) => {
      event.preventDefault();
      pendingCredentials = null;
      showState("form");
    });
    els.expiredContinue.addEventListener("click", () => {
      els.password.value = "";
      els.email.value = lastEmail;
      showState("form");
    });

    const navigatorRef = windowRef.navigator || {};
    windowRef.addEventListener("online", () => {
      if (currentState === "offline") showState("form");
    });
    windowRef.addEventListener("offline", () => {
      if (currentState === "form" || currentState === "company") showState("offline");
    });

    setStaticTexts();
    showState(navigatorRef.onLine === false ? "offline" : "form");

    return { showState, handleLoginSubmit, handleCompanySubmit, session };
  }

  return { init };
});
