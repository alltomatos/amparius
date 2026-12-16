import { fireEvent, render, screen, waitFor } from "@testing-library/preact";
import { beforeEach, expect, it, vi } from "vitest";
import ParcelasPanel from "../src/modules/financeiro/ParcelasPanel.jsx";
import { getQueryClient } from "../src/tenant/query.js";

const row = {
  id: "one", title_id: "title", number: 1, title_description: "Contrato A",
  due_date: "2026-12-10", title_due_date: "2026-12-01",
  status: "open", title_status: "paid", direction: "receivable",
  amount_cents: 10000n, balance_cents: 3000n, party_name: "Pessoa A",
  category_name: "Flores",
};

function fixture() {
  const user = { id: "user", companyId: "a", financeCompanyIds: ["a", "b"], effectivePermissions: ["finance:read"] };
  const listInstallments = vi.fn().mockResolvedValue({ items: [] });
  const ctx = {
    session: {
      currentUser: () => user,
      getAccessToken: () => "." + btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId })) + ".",
    },
    clientAPI: { listInstallments },
  };
  return { ctx, user, listInstallments };
}

beforeEach(() => getQueryClient().clear());

it("uses installment fields and resets the cursor when the applied filters change", async () => {
  const { ctx, listInstallments } = fixture();
  listInstallments.mockResolvedValueOnce({ items: [row], nextCursor: "next" })
    .mockResolvedValueOnce({ items: [{ ...row, id: "two", party_name: "Pessoa B" }] });
  render(<ParcelasPanel ctx={ctx} />);
  const link = await screen.findByRole("link", { name: /Contrato A/ });
  link.focus();
  expect(document.activeElement).toBe(link);
  expect(screen.getByText("10/12/2026")).toBeTruthy();
  expect(screen.queryByText("01/12/2026")).toBeNull();
  expect(screen.getByRole("cell", { name: "Em aberto" })).toBeTruthy();
  expect(screen.getByRole("cell", { name: "Flores" })).toBeTruthy();
  fireEvent.click(screen.getByRole("checkbox", { name: "Categoria" }));
  expect(screen.queryByRole("columnheader", { name: "Categoria" })).toBeNull();
  expect(screen.getByRole("cell", { name: /^R\$\s+30,00$/ })).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Carregar mais" }));
  await screen.findByText("Pessoa B");
  expect(screen.getByText("Pessoa A")).toBeTruthy();
  expect(listInstallments.mock.calls[1][0]).toEqual({ cursor: "next" });
  for (const [label, value] of [
    ["Vencimento da parcela de", "2026-12-10"], ["Vencimento da parcela até", "2026-12-10"],
    ["Situação da parcela", "open"], ["Direção", "receivable"], ["Empresa", "b"],
  ]) fireEvent.change(screen.getByLabelText(label), { target: { value } });
  fireEvent.click(screen.getByRole("button", { name: "Aplicar filtros" }));
  await screen.findByText("Nenhuma parcela encontrada.");
  expect(listInstallments.mock.calls[2][0]).toEqual({
    due_from: "2026-12-10", due_to: "2026-12-10", status: "open", direction: "receivable", company_id: "b", cursor: null,
  });
});

it("cancels the previous company's request and renders only the new scope", async () => {
  const { ctx, user, listInstallments } = fixture();
  let resolvePrevious;
  listInstallments.mockImplementationOnce(() => new Promise((resolve) => { resolvePrevious = resolve; }));
  const { rerender } = render(<ParcelasPanel ctx={ctx} />);
  await waitFor(() => expect(listInstallments).toHaveBeenCalledTimes(1));
  user.companyId = "b";
  rerender(<ParcelasPanel ctx={ctx} />);
  await screen.findByText("Nenhuma parcela encontrada.");
  resolvePrevious({ items: [row] });
  expect(listInstallments.mock.calls[0][1].aborted).toBe(true);
  expect(listInstallments.mock.calls[1][0]).toEqual({ cursor: null });
  expect(screen.queryByText("Pessoa A")).toBeNull();
});

it.each([
  [403, "FORBIDDEN", /permissão/],
  [503, "FINANCE_SCOPE_UNAVAILABLE", /Escopo financeiro/],
  [500, "INTERNAL_ERROR", /Não foi possível/],
])("shows error %i without rendering an empty state", async (status, code, message) => {
  const { ctx, listInstallments } = fixture();
  listInstallments.mockRejectedValueOnce({ status, code });
  render(<ParcelasPanel ctx={ctx} />);
  expect((await screen.findByRole("alert")).textContent).toMatch(message);
  expect(screen.queryByText("Nenhuma parcela encontrada.")).toBeNull();
});
