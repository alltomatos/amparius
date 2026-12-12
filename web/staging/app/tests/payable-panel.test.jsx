import { afterEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/preact";
import FinanceiroModule from "@/modules/financeiro/index";
import { getQueryClient } from "@/tenant/query";

afterEach(() => getQueryClient().clear());

it("filtra contas a pagar e preserva o cursor ao voltar do detalhe", async () => {
  const row = { id: "title", description: "Fornecedor", direction: "payable", status: "open",
    amount_cents: 12000n, paid_cents: 2000n, balance_cents: 10000n };
  let user = { id: "operator", companyId: "A", effectivePermissions: ["finance:read"] };
  const ctx = {
    session: {
      currentUser: () => user,
      getAccessToken: () => "header." + btoa(JSON.stringify({
        tenant_id: "tenant", sub: user.id, company_id: user.companyId,
      })) + ".signature",
    },
    clientAPI: {
      listTitles: vi.fn(async ({ cursor }) => ({
        items: [row], nextCursor: cursor ? null : "page-2",
      })),
      getTitle: vi.fn(async () => row),
      listTitleInstallments: vi.fn(async () => [{ ...row, number: 1 }]),
      listTitleSettlements: vi.fn(async () => []),
    },
  };
  const list = <FinanceiroModule ctx={ctx} activeTab="contas-a-pagar" />;
  const view = render(list);
  fireEvent.change(await screen.findByLabelText("Situa\u00e7\u00e3o"), { target: { value: "open" } });
  fireEvent.input(screen.getByLabelText("Vencimento de"), { target: { value: "2026-12-01" } });
  fireEvent.input(screen.getByLabelText("Vencimento at\u00e9"), { target: { value: "2026-12-31" } });

  expect(await screen.findByText(/Total da p\u00e1gina: R\$\s120,00/)).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: /Pr\u00f3xima/ }));
  await waitFor(() => expect(ctx.clientAPI.listTitles).toHaveBeenLastCalledWith({
    direction: "payable", status: "open", dueFrom: "2026-12-01", dueTo: "2026-12-31",
    cursor: "page-2", limit: 10,
  }));
  expect(await screen.findByRole("link", { name: "Fornecedor" }))
    .toHaveAttribute("href", "#/m/financeiro/contas-a-pagar?id=title");

  view.rerender(<FinanceiroModule ctx={ctx} activeTab="contas-a-pagar?id=title" />);
  expect(await screen.findByRole("heading", { name: "Parcelas" })).toBeVisible();
  expect(screen.getAllByText(/R\$\s100,00/).some((element) => element.closest("dd"))).toBe(true);
  await waitFor(() => expect(ctx.clientAPI.listTitleInstallments).toHaveBeenCalledWith("title"));
  expect(screen.getByRole("link", { name: /Voltar/ })).toHaveAttribute("href", "#/m/financeiro/contas-a-pagar");
  view.rerender(<FinanceiroModule ctx={ctx} activeTab="contas-a-pagar" />);
  expect(screen.getByLabelText("Vencimento de")).toHaveValue("2026-12-01");
  expect(screen.getByText(/P\u00e1gina 2/)).toBeVisible();

  user = { ...user, companyId: "B" };
  ctx.clientAPI.listTitles.mockResolvedValue({ items: [], nextCursor: null });
  view.rerender(<FinanceiroModule ctx={ctx} activeTab="contas-a-pagar" />);
  expect(screen.getByLabelText("Vencimento de")).toHaveValue("");
  expect(screen.queryByRole("link", { name: "Fornecedor" })).toBeNull();
  await waitFor(() => expect(ctx.clientAPI.listTitles).toHaveBeenLastCalledWith({
    direction: "payable", status: undefined, dueFrom: undefined, dueTo: undefined,
    cursor: null, limit: 10,
  }));
});

it("bloqueia um titulo a receber aberto por link direto antes de consultar parcelas ou historico", async () => {
  const user = { id: "operador", companyId: "A", effectivePermissions: ["finance:read", "finance:write"] };
  const ctx = {
    session: {
      currentUser: () => user,
      getAccessToken: () => "header." + btoa(JSON.stringify({
        tenant_id: "tenant", sub: user.id, company_id: user.companyId,
      })) + ".signature",
    },
    clientAPI: {
      listTitles: vi.fn(),
      getTitle: vi.fn(async (id) => ({
        id, direction: "receivable", party_name: "Cliente confidencial", status: "open",
        amount_cents: 98765n, paid_cents: 0n, balance_cents: 98765n,
      })),
      listTitleInstallments: vi.fn(async () => []),
      listTitleSettlements: vi.fn(async () => []),
    },
  };
  render(<FinanceiroModule ctx={ctx} activeTab="contas-a-pagar?id=receivable" />);
  expect(await screen.findByRole("alert")).toHaveTextContent(/n\u00e3o pertence a esta aba/);
  expect(ctx.clientAPI.getTitle).toHaveBeenCalledWith("receivable");
  expect(ctx.clientAPI.listTitleInstallments).not.toHaveBeenCalled();
  expect(ctx.clientAPI.listTitleSettlements).not.toHaveBeenCalled();
  expect(screen.queryByText(/Cliente confidencial|987,65|^A receber$/)).toBeNull();
  expect(screen.getByRole("link", { name: /Voltar/ })).toHaveAttribute("href", "#/m/financeiro/contas-a-pagar");
});
