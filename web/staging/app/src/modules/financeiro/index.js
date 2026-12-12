// Módulo Financeiro (CW-03 §5): Caixa, Parcelas e Aprovações usam as rotas
// existentes. As abas "em breve" não fazem chamadas de rede.
//
// N4: cada aba visitada continua montada (wrapper `hidden`), então trocar de
// aba e voltar preserva o estado do painel (critério CW-03 #1). A montagem é
// preguiçosa: uma aba só faz sua busca quando é aberta pela primeira vez.
import { loadMessages } from "../../locales/load-finance.js";
import { DEFAULT_LOCALE, Language, translator } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
import { h } from "preact";
import { lazy, Suspense } from "preact/compat";
import { useContext, useEffect, useState } from "preact/hooks";
import { QueryClientProvider } from "@tanstack/preact-query";
import { HelpButton } from "../../help.js";
import { TabBar, ComingSoonPanel } from "../../TabBar.js";
import { getQueryClient } from "../../tenant/query.js";
import { CaixaPanel } from "./CaixaPanel.jsx";
import { FINANCEIRO_TABS, defaultTabId, recordVisited } from "./tabs.js";

const ApprovalQueue = lazy(() => import("./ApprovalQueue.jsx").then(({ ApprovalQueue }) => ({ default: ApprovalQueue })));
const ParcelasPanel = lazy(() => import("./ParcelasPanel.js"));
const PayablePanel = lazy(() => import("./PayablePanel.js"));

function panelFor(tabId, ctx, detailId, active) {
  switch (tabId) {
    case "caixa":
      return h(CaixaPanel, { ctx, detailId });
    case "aprovacoes":
      return h(QueryClientProvider, { client: getQueryClient() }, h(ApprovalQueue, { ctx, detailId }));
    case "parcelas":
      return h(ParcelasPanel, { ctx, titleId: detailId });
    case "contas-a-pagar":
      return h(PayablePanel, { ctx, titleId: detailId, active });
    default:
      return h(ComingSoonPanel, null);
  }
}

export default function FinanceiroModule({ ctx, activeTab, onTabChange }) {
  const language = useContext(Language);
  const [localized, setLocalized] = useState(null);
  useEffect(() => {
    if (language.locale === DEFAULT_LOCALE) return;
    let active = true;
    loadMessages(language.locale).then((translations) => {
      if (active) setLocalized({ locale: language.locale, translations });
    }).catch(() => {});
    return () => { active = false; };
  }, [language.locale]);
  const financeLanguage = localized?.locale === language.locale
    ? { ...language, messages: { ...language.messages, ...localized.translations } }
    : language;
  const translate = translator(messages, financeLanguage.messages);
  const [tab, detailId] = (activeTab || defaultTabId()).split("?id=");
  // Preserva as abas visitadas. A fila desmonta ao sair para fechar qualquer
  // confirmação e descartar o motivo digitado.
  const [visited, setVisited] = useState(() => [tab]);
  useEffect(() => {
    setVisited((current) => recordVisited(current, tab));
  }, [tab]);

  return h(Language.Provider, { value: financeLanguage }, h(
    "section",
    { class: "cw-module", "aria-label": translate("finance.tabs.title") },
    h(TabBar, { tabs: FINANCEIRO_TABS.filter((item) => item.id !== "aprovacoes" || ctx.session.currentUser?.()?.effectivePermissions?.includes("finance:read")).map((item) => ({ ...item, label: translate("finance.tabs." + item.id.replaceAll("-", "_")) })), activeTab: tab, onSelect: onTabChange }),
    h(
      "div",
      { class: "cw-module-content" },
      h("div", { class: "flex justify-end" }, h(HelpButton, { screen: "current" })),
      FINANCEIRO_TABS.filter((t) => (t.id === "aprovacoes" ? t.id === tab : visited.includes(t.id))).map((t) =>
        h("div", { key: t.id, hidden: t.id !== tab },
          h(Suspense, {
            fallback: h("div", { class: "cw-skeleton", role: "status", "aria-busy": "true" }, translate("finance.cash.loading")),
          }, panelFor(t.id, ctx, t.id === tab ? detailId : undefined, t.id === tab)),
        ),
      ),
    ),
  ));
}

export const tabs = FINANCEIRO_TABS;
