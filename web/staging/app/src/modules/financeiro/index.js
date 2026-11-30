// Módulo Financeiro (CW-03 §5): três abas habilitadas (Caixa/sessões,
// Pagamentos, Parcelas) e duas "em breve" (Contas a pagar/receber), sem
// nenhuma chamada de rede para as últimas.
import { h } from "preact";
import { useEffect, useState } from "preact/hooks";
import { TabBar, ComingSoonPanel } from "../../TabBar.js";
import { authorizedFetch } from "../../session.js";
import { FINANCEIRO_TABS, defaultTabId } from "./tabs.js";

function useAsyncList(loader, deps) {
  const [state, setState] = useState({ status: "loading", items: [] });
  useEffect(() => {
    let cancelled = false;
    setState({ status: "loading", items: [] });
    loader()
      .then((items) => {
        if (cancelled) return;
        setState({ status: items.length ? "success" : "empty", items });
      })
      .catch((err) => {
        if (cancelled) return;
        setState({ status: "error", items: [], error: err });
      });
    return () => {
      cancelled = true;
    };
  }, deps);
  return state;
}

function CaixaPanel({ ctx }) {
  const state = useAsyncList(async () => {
    const res = await authorizedFetch(ctx, "/v1/finance/cash-sessions");
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const payload = await res.json();
    return payload.sessions || payload.items || [];
  }, [ctx]);
  return renderList(state, (item) => `Sessão #${item.id || item.sessionId} — ${item.status || ""}`);
}

function PagamentosPanel({ ctx }) {
  const state = useAsyncList(async () => {
    const res = await authorizedFetch(ctx, "/v1/finance/payments");
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const payload = await res.json();
    return payload.payments || payload.items || [];
  }, [ctx]);
  return renderList(state, (item) => `Pagamento #${item.id} — ${item.amount || ""}`);
}

function ParcelasPanel({ ctx }) {
  const state = useAsyncList(async () => {
    const result = await ctx.clientAPI.listTitles({});
    return result.items || result.titles || [];
  }, [ctx]);
  return renderList(state, (item) => `Título ${item.id} — ${item.status || item.situation || ""}`);
}

function renderList(state, formatItem) {
  if (state.status === "loading") {
    return h("div", { class: "cw-skeleton", "aria-busy": "true" }, "Carregando…");
  }
  if (state.status === "error") {
    return h(
      "div",
      { class: "cw-state-panel cw-state-panel--error", role: "alert" },
      h("p", null, "Não foi possível carregar. Tentar novamente?"),
    );
  }
  if (state.status === "empty") {
    return h("div", { class: "cw-state-panel", role: "status" }, h("p", null, "Nenhum registro encontrado."));
  }
  return h(
    "ul",
    { class: "cw-list" },
    state.items.map((item, i) => h("li", { key: i }, formatItem(item))),
  );
}

export default function FinanceiroModule({ ctx, activeTab, onTabChange }) {
  const tab = activeTab || defaultTabId();
  let content;
  switch (tab) {
    case "caixa":
      content = h(CaixaPanel, { ctx });
      break;
    case "pagamentos":
      content = h(PagamentosPanel, { ctx });
      break;
    case "parcelas":
      content = h(ParcelasPanel, { ctx });
      break;
    default:
      content = h(ComingSoonPanel, null);
  }
  return h(
    "section",
    { class: "cw-module", "aria-label": "Financeiro" },
    h(TabBar, { tabs: FINANCEIRO_TABS, activeTab: tab, onSelect: onTabChange }),
    h("div", { class: "cw-module-content" }, content),
  );
}

export const tabs = FINANCEIRO_TABS;
