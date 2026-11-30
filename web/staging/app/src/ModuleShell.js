// CW-03 (§9 ModuleShell): carrega o módulo via import() dinâmico — o chunk
// só é buscado quando o usuário navega até ele (critério CW-02 #3). Mantém
// o estado da aba no componente do módulo, não remonta tudo ao trocar aba
// (critério CW-03 #1): activeTab muda sem desmontar o módulo.
import { h } from "preact";
import { useEffect, useState } from "preact/hooks";
import { findModule } from "./modules.js";

export function ModuleShell({ moduleId, activeTab, onTabChange, ctx, navMode, onNavModeChange }) {
  const [mod, setMod] = useState(null);
  const [error, setError] = useState(null);

  useEffect(() => {
    setMod(null);
    setError(null);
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
  }, [moduleId]);

  if (error) {
    return h("div", { class: "cw-state-panel cw-state-panel--error", role: "alert" }, h("p", null, "Não foi possível abrir este módulo."));
  }
  if (!mod) {
    return h("div", { class: "cw-skeleton", "aria-busy": "true" }, "Carregando módulo…");
  }
  const Component = mod.default;
  return h(Component, { ctx, activeTab, onTabChange, navMode, onNavModeChange });
}
