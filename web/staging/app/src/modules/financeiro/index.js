// Módulo Financeiro (CW-03 §5): duas abas habilitadas (Caixa/sessões,
// Parcelas) e três "em breve" (Pagamentos, Contas a pagar/receber), sem
// nenhuma chamada de rede para as últimas. Pagamentos não tem GET no backend
// nesta fatia (B5), então nunca chama /v1/finance/payments.
//
// N4: cada aba visitada continua montada (wrapper `hidden`), então trocar de
// aba e voltar preserva o estado do painel (critério CW-03 #1). A montagem é
// preguiçosa: uma aba só faz sua busca quando é aberta pela primeira vez.
import { h } from "preact";
import { useEffect, useState } from "preact/hooks";
import { QueryClientProvider } from "@tanstack/preact-query";
import { TabBar, ComingSoonPanel } from "../../TabBar.js";
import { authorizedFetch } from "../../session.js";
import { getQueryClient } from "../../tenant/query.js";
import { TitlesTable } from "./TitlesTable.jsx";
import { FINANCEIRO_TABS, defaultTabId, recordVisited } from "./tabs.js";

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

function ParcelasPanel({ ctx }) {
  const user = ctx.session.currentUser ? ctx.session.currentUser() : null;
  if (!user || !user.id || !user.companyId) {
    // Sem sessão resolvida ainda: nunca monta a tabela sem tenant/user —
    // a queryKey exige os dois (financeTitlesKey, ADR 0052 decisão 5).
    return h("div", { class: "cw-skeleton", "aria-busy": "true" }, "Carregando…");
  }
  return h(
    QueryClientProvider,
    { client: getQueryClient() },
    h(TitlesTable, { tenantId: user.companyId, userId: user.id, api: ctx.clientAPI, status: "all" }),
  );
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

function panelFor(tabId, ctx) {
  switch (tabId) {
    case "caixa":
      return h(CaixaPanel, { ctx });
    case "parcelas":
      return h(ParcelasPanel, { ctx });
    default:
      return h(ComingSoonPanel, null);
  }
}

export default function FinanceiroModule({ ctx, activeTab, onTabChange }) {
  const tab = activeTab || defaultTabId();
  // Só monta painel de aba já visitada; nunca desmonta o que já foi aberto.
  const [visited, setVisited] = useState(() => [tab]);
  useEffect(() => {
    setVisited((current) => recordVisited(current, tab));
  }, [tab]);

  return h(
    "section",
    { class: "cw-module", "aria-label": "Financeiro" },
    h(TabBar, { tabs: FINANCEIRO_TABS, activeTab: tab, onSelect: onTabChange }),
    h(
      "div",
      { class: "cw-module-content" },
      FINANCEIRO_TABS.filter((t) => visited.includes(t.id)).map((t) =>
        h("div", { key: t.id, hidden: t.id !== tab }, panelFor(t.id, ctx)),
      ),
    ),
  );
}

export const tabs = FINANCEIRO_TABS;
