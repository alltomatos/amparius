export const FINANCEIRO_TABS = [
  { id: "caixa", label: "Caixa/sessões", status: "ready" },
  { id: "pagamentos", label: "Pagamentos", status: "ready" },
  { id: "aprovacoes", label: "Aprovações", status: "ready" },
  { id: "parcelas", label: "Parcelas", status: "ready" },
  { id: "contas-a-pagar", label: "Contas a pagar", status: "ready" },
  { id: "contas-a-receber", label: "Contas a receber", status: "ready" },
  { id: "categorias", label: "Categorias", status: "ready" },
  { id: "contas-bancarias", label: "Contas bancárias", status: "ready" },
];

export function defaultTabId() {
  const firstReady = FINANCEIRO_TABS.find((t) => t.status === "ready");
  return firstReady ? firstReady.id : FINANCEIRO_TABS[0].id;
}

// recordVisited devolve a lista de abas já abertas, sem duplicar. O painel de
// uma aba visitada continua montado (wrapper `hidden`) ao trocar de aba, para
// preservar o estado dela (CW-03 critério 1, N4).
export function recordVisited(visited, tabId) {
  const current = Array.isArray(visited) ? visited : [];
  return current.includes(tabId) ? current : current.concat(tabId);
}
