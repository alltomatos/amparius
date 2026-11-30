// CW-05/CW-06 (AppShell): envolve home/módulo/configurações. `navMode`
// decide topo×sidebar (CW-04); a barra permanece fixa (sticky) ao rolar.
//
// `modulesLoading` esmaece a barra de módulos enquanto a troca de empresa
// recarrega visible-modules (§6, estado `loading` de CW-05), sem travar o
// seletor. `onCompanyChanged` propaga a troca para o App recarregar módulos e
// preferência da nova empresa; `onLogout` liga o botão "Sair" à sessão real.
import { h } from "preact";
import { ModuleIconBar } from "./ModuleIconBar.js";
import { TenantSwitcher } from "./TenantSwitcher.js";

export function AppShell({
  modules,
  activeModule,
  navMode,
  onSelectModule,
  onGoHome,
  switcher,
  user,
  activeCompanyId,
  onCompanyChanged,
  onLogout,
  modulesLoading,
  children,
}) {
  const barMode = navMode === "sidebar" ? "sidebar" : "top";
  const bar = h(ModuleIconBar, { modules, activeModule, mode: barMode, onSelect: onSelectModule });
  const switcherNode = h(TenantSwitcher, {
    controller: switcher,
    user,
    activeCompanyId,
    onCompanyChanged,
    onLogout,
  });
  const barClass = modulesLoading ? "cw-modules-loading" : "";

  if (barMode === "sidebar") {
    return h(
      "div",
      { class: "cw-shell cw-shell--sidebar" },
      h(
        "aside",
        { class: "cw-sidebar" },
        h("button", { type: "button", class: "cw-logo-button", onClick: onGoHome, "aria-label": "Início" }, "Amparius"),
        switcherNode,
        h("div", { class: barClass }, bar),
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
      h("div", { class: `cw-topbar-scroller ${barClass}`.trim() }, bar),
      h("div", { class: "cw-topbar-spacer" }),
      switcherNode,
    ),
    h("main", { class: "cw-content" }, children),
  );
}
