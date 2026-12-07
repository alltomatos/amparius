// Metadados das abas do Financeiro (CW-03 §5). Separado do componente de
// render para ser testável sem DOM: a regra "em breve" nunca dispara rede é
// garantida aqui por não ter nenhuma função de fetch associada ao status
// coming_soon.
//
// Pagamentos é "em breve": o backend só tem POST /v1/finance/payments nesta
// fatia (internal/modules/finance/production_http.go); não existe GET, então a
// aba não pode ficar "ready" nem chamar a rede (B5).
export const FINANCEIRO_TABS = [
  { id: "caixa", label: "Caixa/sessões", status: "ready" },
  { id: "pagamentos", label: "Pagamentos", status: "coming_soon" },
  { id: "aprovacoes", label: "Aprovações", status: "ready" },
  { id: "parcelas", label: "Parcelas", status: "ready" },
  { id: "contas-a-pagar", label: "Contas a pagar", status: "coming_soon" },
  { id: "contas-a-receber", label: "Contas a receber", status: "coming_soon" },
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
