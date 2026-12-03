import { useMessages } from "../../i18n.js";
import messages from "../../locales/shell.pt-BR.json";
import { h } from "preact";
import { ComingSoonPanel } from "../../TabBar.js";

export default function Catalogo() {
  const t = useMessages(messages);
  return h(
    "section",
    { class: "cw-module", "aria-label": t("shell.module.cadastros") },
    h(ComingSoonPanel, null),
  );
}
