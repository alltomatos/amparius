// CW-02: grade de módulos (home). Mesmos ícones/regra de visibilidade de
// ModuleIconBar; aqui em cards grandes (14px de raio, §1).
import { h } from "preact";
import { MODULE_ICONS } from "./icons.js";

export function ModuleGrid({ status, modules, onSelect, onRetry }) {
  if (status === "loading") {
    return h(
      "div",
      { class: "cw-module-grid", "aria-busy": "true" },
      Array.from({ length: 6 }, (_, i) => h("div", { key: i, class: "cw-module-card cw-module-card--skeleton" })),
    );
  }
  if (status === "error") {
    return h(
      "div",
      { class: "cw-state-panel cw-state-panel--error", role: "alert" },
      h("p", null, "Não foi possível carregar os módulos."),
      h("button", { type: "button", onClick: onRetry }, "Tentar novamente"),
    );
  }
  if (!modules.length) {
    return h(
      "div",
      { class: "cw-state-panel", role: "status" },
      h("p", null, "Nenhum módulo liberado para seu papel nesta empresa."),
    );
  }
  return h(
    "div",
    { class: "cw-module-grid" },
    modules.map((m) => {
      const Icon = MODULE_ICONS[m.id];
      return h(
        "button",
        {
          key: m.id,
          type: "button",
          class: "cw-module-card",
          "aria-label": m.label,
          onClick: () => onSelect(m.id),
        },
        h(Icon, { size: 32 }),
        h("span", { class: "cw-module-card-label" }, m.label),
      );
    }),
  );
}
