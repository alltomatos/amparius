// Metadados das abas do Financeiro (CW-03 §5). Separado do componente de
// render para ser testável sem DOM: a regra "em breve" nunca dispara rede é
// garantida aqui por não ter nenhuma função de fetch associada ao status
// coming_soon.
export const FINANCEIRO_TABS = [
  { id: "caixa", label: "Caixa/sessões", status: "ready" },
  { id: "pagamentos", label: "Pagamentos", status: "ready" },
  { id: "parcelas", label: "Parcelas", status: "ready" },
  { id: "contas-a-pagar", label: "Contas a pagar", status: "coming_soon" },
  { id: "contas-a-receber", label: "Contas a receber", status: "coming_soon" },
];

export function defaultTabId() {
  const firstReady = FINANCEIRO_TABS.find((t) => t.status === "ready");
  return firstReady ? firstReady.id : FINANCEIRO_TABS[0].id;
}
