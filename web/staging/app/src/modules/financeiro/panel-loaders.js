export const loaders = {
  "contas-bancarias": () => import("./BankAccountsPanel.jsx"),
  categorias: () => import("./CategoriesPanel.jsx"),
  pagamentos: () => import("./PaymentsPanel.jsx"),
  aprovacoes: () => import("./ApprovalQueue.jsx"),
  parcelas: () => import("./ParcelasPanel.jsx"),
  "contas-a-receber": () => import("./ReceivablePanel.js"),
  "contas-a-pagar": () => import("./PayablePanel.js"),
};
