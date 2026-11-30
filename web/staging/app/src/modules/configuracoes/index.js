// Módulo Configurações (sempre visível) — aba "Navegação" (CW-04 §8).
import { h } from "preact";
import { NavPreferenceToggle } from "../../NavPreferenceToggle.js";

export default function ConfiguracoesModule({ ctx, navMode, onNavModeChange }) {
  return h(
    "section",
    { class: "cw-module", "aria-label": "Configurações" },
    h("h2", null, "Navegação"),
    h(NavPreferenceToggle, { ctx, initial: navMode, onApplied: onNavModeChange }),
  );
}
