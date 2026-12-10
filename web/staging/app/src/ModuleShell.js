// CW-03 (§9 ModuleShell): carrega o módulo via import() dinâmico — o chunk
// só é buscado quando o usuário navega até ele (critério CW-02 #3).
//
// `allowed` vem do App depois de consultar visible-modules: deep link
// #/m/<id> de um módulo sem licença/papel NÃO pode baixar o chunk nem montar
// o componente (N3). A guarda é feita antes do import().
import { HelpButton } from "./help.js";
import { useMessages } from "./i18n.js";
import messages from "./locales/shell.pt-BR.json";
import { h } from "preact";
import { useEffect, useState } from "preact/hooks";
import { findModule } from "./modules.js";

export function ModuleShell({ moduleId, allowed, activeTab, onTabChange, ctx, navMode, onNavModeChange, onLanguageChange, onCompanyPromoted, preferenceLoading, modulesError }) {
  const t = useMessages(messages);
  const [mod, setMod] = useState(null);
  const [error, setError] = useState(null);

  useEffect(() => {
    setMod(null);
    setError(null);
    if (!allowed) return;
    const def = findModule(moduleId);
    if (!def) {
      setError("module-not-found");
      return;
    }
    let cancelled = false;
    def
      .load()
      .then((loaded) => {
        if (!cancelled) setMod(loaded);
      })
      .catch(() => {
        if (!cancelled) setError("chunk-load-failed");
      });
    return () => {
      cancelled = true;
    };
  }, [moduleId, allowed]);

  if (!allowed) {
    const approvalsDenied = moduleId === "financeiro" && /^aprovacoes(\?|$)/.test(activeTab || "") &&
      !ctx.session.currentUser?.()?.effectivePermissions?.includes("finance:read");
    const titleDenied = moduleId === "financeiro" && activeTab?.startsWith("parcelas?id=") &&
      !ctx.session.currentUser?.()?.effectivePermissions?.includes("finance:read");
    return h(
      "div",
      { class: "cw-state-panel cw-state-panel--error", role: "alert" },
      h("p", null, approvalsDenied ? "Você não tem permissão para ver aprovações financeiras." : t(titleDenied ? "shell.module.title_forbidden" : "shell.module.forbidden")),
      h(HelpButton, { screen: "erp.entitlement.blocked" }),
    );
  }
  if (error) {
    return h("div", { class: "cw-state-panel cw-state-panel--error", role: "alert" }, h("p", null, t("shell.module.error")));
  }
  if (!mod) {
    return h("div", { class: "cw-skeleton", "aria-busy": "true" }, t("shell.module.loading"));
  }
  const Component = mod.default;
  return h(Component, { ctx, activeTab, onTabChange, navMode, onNavModeChange, onLanguageChange, onCompanyPromoted, preferenceLoading, modulesError });
}
