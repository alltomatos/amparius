// CW-05/CW-06 (AppShell): envolve home/módulo/configurações. `navMode`
// decide topo×sidebar (CW-04); a barra permanece fixa (sticky) ao rolar.
import { h } from "preact";
import { ModuleIconBar } from "./ModuleIconBar.js";
import { TenantSwitcher } from "./TenantSwitcher.js";

export function AppShell({ modules, activeModule, navMode, onSelectModule, onGoHome, switcher, user, children }) {
  const barMode = navMode === "sidebar" ? "sidebar" : "top";
  const bar = h(ModuleIconBar, { modules, activeModule, mode: barMode, onSelect: onSelectModule });

  if (barMode === "sidebar") {
    return h(
      "div",
      { class: "cw-shell cw-shell--sidebar" },
      h(
        "aside",
        { class: "cw-sidebar" },
        h("button", { type: "button", class: "cw-logo-button", onClick: onGoHome, "aria-label": "Início" }, "Amparius"),
        h(TenantSwitcher, { controller: switcher, user }),
        bar,
      ),
      h("main", { class: "cw-content" }, children),
    );
  }

  return h(
    "div",
    { class: "cw-shell cw-shell--top" },
    h(
      "header",
      { class: "cw-topbar" },
      h("button", { type: "button", class: "cw-logo-button", onClick: onGoHome, "aria-label": "Início" }, "Amparius"),
      h("div", { class: "cw-topbar-scroller" }, bar),
      h("div", { class: "cw-topbar-spacer" }),
      h(TenantSwitcher, { controller: switcher, user }),
    ),
    h("main", { class: "cw-content" }, children),
  );
}
