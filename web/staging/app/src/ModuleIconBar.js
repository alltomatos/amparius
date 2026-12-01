// CW-05/CW-06/CW-04 sidebar: barra de ícones de módulo, reaproveitada tanto
// no modo "top" (barra fixa) quanto "sidebar" (coluna) — só muda a classe
// de layout (`mode`), nunca a lista de módulos nem a regra de visibilidade.
import { h } from "preact";
import { MODULE_ICONS } from "./icons.js";
import { Icon } from "./components/icon.jsx";

export function ModuleIconBar({ modules, activeModule, mode, onSelect }) {
  return h(
    "nav",
    {
      class: `cw-module-bar cw-module-bar--${mode}`,
      "aria-label": "Módulos",
    },
    modules.map((m) => {
      const active = m.id === activeModule;
      return h(
        "button",
        {
          key: m.id,
          type: "button",
          class: `cw-module-icon${active ? " cw-module-icon--active" : ""}`,
          "aria-current": active ? "true" : "false",
          "aria-label": m.label,
          title: m.label,
          onClick: () => onSelect(m.id),
        },
        h(Icon, { name: MODULE_ICONS[m.id], size: 22 }),
        h("span", { class: "cw-module-icon-label" }, m.label),
      );
    }),
  );
}
