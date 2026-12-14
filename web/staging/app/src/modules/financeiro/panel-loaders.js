export const loaders = {
  pagamentos: () => import("./PaymentsPanel.jsx"),
  aprovacoes: () => import("./ApprovalQueue.jsx"),
  parcelas: () => import("./ParcelasPanel.js"),
  "contas-a-receber": () => import("./ReceivablePanel.js"),
  "contas-a-pagar": () => import("./PayablePanel.js"),
};
