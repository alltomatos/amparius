// CW-05 (§6 requisito 7): TenantSwitcher reaproveita company-switch.js
// (lógica de GET /v1/companies + POST /v1/auth/refresh com companyId) sem
// reescrita — só o shell visual é novo. Em erro (TENANT_MISMATCH/
// PERMISSION_DENIED), company-switch.js já chama onBlocked mantendo a
// empresa anterior ativa; este componente só exibe o código do erro.
//
// Troca bem-sucedida avisa o AppShell (onCompanyChanged) para recarregar
// visible-modules e a preferência da NOVA empresa, nunca manter a grade da
// anterior (critério 1 de CW-05).
import { h } from "preact";
import { useEffect, useState } from "preact/hooks";

export function createSwitchController(windowRef, ctx) {
  const switchLib = windowRef.AmpariusCompanySwitch;
  if (!switchLib || !ctx) return null;
  return switchLib.createCompanySwitch({ session: ctx.session, clientAPI: ctx.clientAPI });
}

export function TenantSwitcher({ controller, user, activeCompanyId, onCompanyChanged, onLogout }) {
  const [state, setState] = useState({
    status: "loading",
    companies: [],
    active: activeCompanyId || null,
    error: null,
  });

  useEffect(() => {
    if (!controller) {
      setState({ status: "empty", companies: [], active: activeCompanyId || null, error: null });
      return;
    }
    controller
      .loadCompanies()
      .then(() => {
        const companies = controller.listCompanies();
        const active = activeCompanyId || (companies[0] && companies[0].id) || null;
        setState({ status: companies.length ? "idle" : "empty", companies, active, error: null });
      })
      .catch(() => setState((s) => Object.assign({}, s, { status: "error" })));
  }, [controller]);

  async function handleSwitch(companyId) {
    if (!controller || !companyId || companyId === state.active) return;
    const previous = state.active;
    setState((s) => Object.assign({}, s, { status: "loading" }));
    try {
      const result = await controller.switchTo(companyId);
      if (!result.ok) {
        // COMPANY_NOT_ALLOWED: mantém a empresa anterior (nunca troca "no
        // escuro") e mostra o código devolvido pelo servidor.
        setState((s) => Object.assign({}, s, { status: "error", active: previous, error: result.code }));
        return;
      }
      setState((s) => Object.assign({}, s, { status: "idle", active: companyId, error: null }));
      if (typeof onCompanyChanged === "function") onCompanyChanged(companyId);
    } catch (err) {
      setState((s) => Object.assign({}, s, { status: "error", active: previous, error: (err && err.code) || "ERRO_DESCONHECIDO" }));
    }
  }

  const email = user && user.email;

  return h(
    "div",
    { class: "cw-tenant-switcher" },
    state.status !== "empty" &&
      h(
        "select",
        {
          "aria-label": "Trocar de empresa",
          disabled: state.status === "loading",
          value: state.active || "",
          onChange: (e) => handleSwitch(e.target.value),
        },
        state.companies.map((c) => h("option", { key: c.id, value: c.id }, c.legalName || c.name)),
      ),
    state.status === "error" && h("span", { role: "alert", class: "cw-error-text" }, state.error),
    email ? h("span", { class: "cw-user-name" }, email) : null,
    h(
      "button",
      { type: "button", class: "cw-logout-button", "aria-label": "Sair", onClick: () => onLogout && onLogout() },
      "Sair",
    ),
  );
}
