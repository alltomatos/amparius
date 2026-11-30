// Módulo cadastros: migração incremental (ADR 0050, consequências) — ainda não
// portado para Preact nesta fatia. Mostra "em breve" sem nenhuma chamada de
// rede, igual ao tratamento de abas sem contrato do desenho CW-03 §5.
import { h } from "preact";
import { ComingSoonPanel } from "../../TabBar.js";

export default function Placeholder() {
  return h(
    "section",
    { class: "cw-module", "aria-label": "cadastros" },
    h(ComingSoonPanel, null),
  );
}
