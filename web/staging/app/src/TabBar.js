// TabBar genérico (CW-03 §5, §9): aba "coming_soon" nunca chama rede — ela
// simplesmente renderiza o StatePanel "em breve" em vez de montar o
// conteúdo real, então nenhum efeito de busca de dados roda para ela.
import { useMessages } from "./i18n.js";
import messages from "./locales/shell.pt-BR.json";
import { h } from "preact";

export function TabBar({ tabs, activeTab, onSelect }) {
  const t = useMessages(messages);
  return h(
    "div",
    { role: "tablist", class: "cw-tabbar", "aria-label": t("shell.tabs.label") },
    tabs.map((tab) =>
      h(
        "button",
        {
          key: tab.id,
          role: "tab",
          type: "button",
          "aria-selected": tab.id === activeTab ? "true" : "false",
          "aria-label": tab.status === "coming_soon" ? t("shell.tabs.soon", { label: tab.label }) : tab.label,
          class: `cw-tab${tab.id === activeTab ? " cw-tab--active" : ""}`,
          onClick: () => onSelect(tab.id),
        },
        tab.label,
      ),
    ),
  );
}

export function ComingSoonPanel() {
  const t = useMessages(messages);
  return h(
    "div",
    { class: "cw-state-panel cw-state-panel--neutral", role: "status" },
    h("p", null, t("shell.tabs.unavailable")),
  );
}
