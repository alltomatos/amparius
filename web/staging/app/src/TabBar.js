// TabBar genérico (CW-03 §5, §9): aba "coming_soon" nunca chama rede — ela
// simplesmente renderiza o StatePanel "em breve" em vez de montar o
// conteúdo real, então nenhum efeito de busca de dados roda para ela.
import { h } from "preact";

export function TabBar({ tabs, activeTab, onSelect }) {
  return h(
    "div",
    { role: "tablist", class: "cw-tabbar", "aria-label": "Abas do módulo" },
    tabs.map((tab) =>
      h(
        "button",
        {
          key: tab.id,
          role: "tab",
          type: "button",
          "aria-selected": tab.id === activeTab ? "true" : "false",
          "aria-label": tab.status === "coming_soon" ? `${tab.label}, em breve` : tab.label,
          class: `cw-tab${tab.id === activeTab ? " cw-tab--active" : ""}`,
          onClick: () => onSelect(tab.id),
        },
        tab.label,
      ),
    ),
  );
}

export function ComingSoonPanel() {
  return h(
    "div",
    { class: "cw-state-panel cw-state-panel--neutral", role: "status" },
    h("p", null, "Esta função ainda não está disponível. Avisaremos quando estiver."),
  );
}
