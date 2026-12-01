// Módulo funerario: migração incremental (ADR 0050, consequências) — ainda não
// portado para Preact nesta fatia. Mostra "em breve" sem nenhuma chamada de
// rede, igual ao tratamento de abas sem contrato do desenho CW-03 §5.
import { useMessages } from "../../i18n.js";
import messages from "../../locales/shell.pt-BR.json";
import { h } from "preact";
import { ComingSoonPanel } from "../../TabBar.js";

export default function Placeholder() {
  const t = useMessages(messages);
  return h(
    "section",
    { class: "cw-module", "aria-label": t("shell.module.funerario") },
    h(ComingSoonPanel, null),
  );
}
