import { h } from "preact";
import { useMessages } from "./i18n.js";
import messages from "./locales/shell.pt-BR.json";

export function HelpButton({ screen }) {
  const t = useMessages(messages);
  const state = screen === "erp.entitlement.blocked";
  return h("button", {
    type: "button",
    class: state ? "context-help-link" : "context-help-trigger",
    "aria-label": state ? undefined : t(screen.split(".").length > 3 ? "help.open_modal" : "help.open_button"),
    "data-help": screen,
  }, state ? t("help.access") : "?");
}
