// CW-05 (§6 requisito 7): TenantSwitcher reaproveita company-switch.js
// (lógica de GET /v1/companies + POST /v1/auth/refresh com companyId) sem
// reescrita — só o shell visual é novo. Em erro (TENANT_MISMATCH/
// PERMISSION_DENIED), company-switch.js já chama onBlocked mantendo a
// empresa anterior ativa; este componente só exibe o código do erro.
import { h } from "preact";
import { useEffect, useState } from "preact/hooks";

export function createSwitchController(windowRef, ctx) {
  const switchLib = windowRef.AmpariusCompanySwitch;
  if (!switchLib || !ctx) return null;
  return switchLib.createCompanySwitch({ session: ctx.session, clientAPI: ctx.clientAPI });
}

export function TenantSwitcher({ controller, user }) {
  const [state, setState] = useState({ status: "loading", companies: [], active: null, error: null });

  useEffect(() => {
    if (!controller) {
      setState({ status: "empty", companies: [], active: null, error: null });
      return;
    }
    controller
      .loadCompanies()
      .then(() => {
        const companies = controller.listCompanies();
        setState({ status: companies.length ? "idle" : "empty", companies, active: controller.activeCompanyId, error: null });
      })
      .catch(() => setState((s) => Object.assign({}, s, { status: "error" })));
  }, [controller]);

  async function handleSwitch(companyId) {
    if (!controller || companyId === state.active) return;
    setState((s) => Object.assign({}, s, { status: "loading" }));
    try {
      await controller.switchTo(companyId);
      setState((s) => Object.assign({}, s, { status: "idle", active: companyId, error: null }));
    } catch (err) {
      setState((s) => Object.assign({}, s, { status: "error", error: (err && err.code) || "ERRO_DESCONHECIDO" }));
    }
  }

  return h(
    "div",
    { class: "cw-tenant-switcher" },
    state.status === "empty"
      ? h("span", { class: "cw-user-name" }, user && user.name)
      : h(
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
    h("span", { class: "cw-user-name" }, user && user.name),
    h("button", { type: "button", class: "cw-logout-button", "aria-label": "Sair" }, "Sair"),
  );
}
