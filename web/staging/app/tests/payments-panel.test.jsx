import { fireEvent, render, screen, waitFor } from "@testing-library/preact";
import { onlineManager } from "@tanstack/preact-query";
import { beforeEach, expect, it, vi } from "vitest";
import PaymentsPanel from "../src/modules/financeiro/PaymentsPanel.jsx";
import { getQueryClient } from "../src/tenant/query.js";
import { Language, translator } from "../src/i18n.js";
import pt from "../src/locales/finance.pt-BR.json";
import es from "../src/locales/finance.es-419.json";

const row = {
  id: "payment-a", party_name: "Fornecedor A", amount_cents: 100n,
  method: "pix", direction: "payable", paid_at: "2026-12-05T03:00:00Z",
};

function fixture() {
  const user = { id: "user", companyId: "a", financeCompanyIds: ["a", "b"], effectivePermissions: ["finance:read"] };
  const listPayments = vi.fn().mockResolvedValue({ items: [], nextCursor: null });
  const getPayment = vi.fn().mockResolvedValue(row);
  const ctx = {
    session: {
      currentUser: () => user,
      getAccessToken: () => "." + btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId })) + ".",
    },
    clientAPI: { listPayments, getPayment },
  };
  return { ctx, user, listPayments, getPayment };
}
beforeEach(() => getQueryClient().clear());

it("appends cursor pages, sends civil filters and resets pagination on company change", async () => {
  const { ctx, user, listPayments } = fixture();
  listPayments.mockResolvedValueOnce({ items: [row], nextCursor: "opaque" })
    .mockResolvedValueOnce({ items: [{ ...row, id: "payment-b", party_name: "Fornecedor B" }], nextCursor: null });
  const { rerender } = render(<PaymentsPanel ctx={ctx} />);
  expect(await screen.findByText("Fornecedor A")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Carregar mais" }));
  expect(await screen.findByText("Fornecedor B")).toBeTruthy();
  expect(screen.getByText("Fornecedor A")).toBeTruthy();
  expect(listPayments.mock.calls[1][0]).toEqual({ cursor: "opaque" });
  fireEvent.change(screen.getByLabelText("Data inicial"), { target: { value: "2026-12-05" } });
  fireEvent.change(screen.getByLabelText("Empresa"), { target: { value: "b" } });
  fireEvent.click(screen.getByRole("button", { name: "Aplicar filtros" }));
  await waitFor(() => expect(listPayments.mock.calls[2][0]).toEqual({ paid_from: "2026-12-05", company_id: "b", cursor: null }));
  user.companyId = "b";
  rerender(<PaymentsPanel ctx={ctx} />);
  expect(await screen.findByText("Nenhum pagamento encontrado.")).toBeTruthy();
  expect(listPayments.mock.calls[3][0]).toEqual({ cursor: null });
  expect(screen.queryByText("Fornecedor A")).toBeNull();
});

it("provides a keyboard-focusable detail link, focuses the heading and restores the link", async () => {
  const { ctx, listPayments, getPayment } = fixture();
  listPayments.mockResolvedValue({ items: [row] });
  getPayment.mockResolvedValue({ ...row, title_id: "title-a", settlement_id: "settlement-a", interest_paid_cents: 12n });
  const { rerender } = render(<PaymentsPanel ctx={ctx} />);
  const link = await screen.findByRole("link", { name: /Ver pagamento/ });
  link.focus();
  expect(document.activeElement).toBe(link);
  expect(link.getAttribute("href")).toContain("?id=" + row.id);
  fireEvent.click(link);
  rerender(<PaymentsPanel ctx={ctx} detailId={row.id} />);
  expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Detalhe do pagamento" }));
  expect(await screen.findByText("title-a")).toBeTruthy();
  expect(screen.getByText("Juros pagos")).toBeTruthy();
  rerender(<PaymentsPanel ctx={ctx} />);
  expect(document.activeElement).toBe(link);
  window.history.replaceState(null, "", window.location.pathname);
});

it.each([
  [401, "Sessão expirada."],
  [403, "Sem permissão para consultar pagamentos."],
  [404, "Pagamento não encontrado."],
  [503, "Consulta temporariamente indisponível."],
])("renders HTTP %s as a distinct state", async (status, message) => {
  const { ctx, getPayment } = fixture();
  getPayment.mockRejectedValue({ status });
  render(<PaymentsPanel ctx={ctx} detailId={row.id} />);
  expect(screen.getByRole("status").getAttribute("aria-busy")).toBe("true");
  expect((await screen.findByRole("alert")).textContent).toBe(message);
});

it("freezes the payment translation debt and renders pt-BR fallback in es-419", async () => {
  const keys = Object.keys(pt).filter((key) => key.startsWith("finance.payments."));
  expect(keys).toHaveLength(60);
  expect(Object.keys(es).filter((key) => key.startsWith("finance.payments."))).toEqual([]);
  for (const key of keys) expect(translator(pt, es)(key)).toBe(pt[key]);
  const { ctx } = fixture();
  render(<Language.Provider value={{ locale: "es-419", messages: es }}><PaymentsPanel ctx={ctx} /></Language.Provider>);
  expect(await screen.findByText("Nenhum pagamento encontrado.")).toBeTruthy();
});

it("announces offline while the read is paused", async () => {
  const { ctx, listPayments } = fixture();
  onlineManager.setOnline(false);
  const view = render(<PaymentsPanel ctx={ctx} />);
  try {
    expect(await screen.findByText("Sem conexão.")).toBeTruthy();
    expect(listPayments).not.toHaveBeenCalled();
  } finally {
    view.unmount();
    onlineManager.setOnline(true);
  }
});
