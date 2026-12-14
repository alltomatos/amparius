import { expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/preact-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/preact";
import { TitlesTable } from "@/modules/financeiro/TitlesTable.jsx";
import { payableBody } from "@/modules/financeiro/payable-create.js";
import { helpScreen } from "@/help-panel.js";

it("acrescenta resultados pelo cursor e reinicia a lista ao mudar o filtro", async () => {
  const item = (id) => ({ id, description: id, amount_cents: 100n, due_date: "2026-12-14", status: "open" });
  const listTitles = vi.fn(({ cursor, status }) => Promise.resolve(status
    ? { items: [] }
    : cursor ? { items: [item("Segundo")] } : { items: [item("Primeiro")], nextCursor: "page2" }));
  const listHref = "#/m/financeiro/contas-a-receber";
  render(<QueryClientProvider client={new QueryClient()}>
    <TitlesTable tenantId="tenant" companyId="company" userId="user"
      api={{ listTitles }} direction="receivable" linkDetails listHref={listHref} />
  </QueryClientProvider>);
  expect(await screen.findByRole("link", { name: "Primeiro" })).toHaveAttribute("href", listHref + "?id=Primeiro");
  fireEvent.click(screen.getByRole("button", { name: "Carregar mais" }));
  expect(await screen.findByRole("link", { name: "Segundo" })).toBeVisible();
  expect(screen.getByRole("link", { name: "Primeiro" })).toBeVisible();
  expect(listTitles).toHaveBeenLastCalledWith(expect.objectContaining({ direction: "receivable", cursor: "page2" }));
  fireEvent.change(screen.getByRole("combobox"), { target: { value: "paid" } });
  await waitFor(() => expect(listTitles).toHaveBeenLastCalledWith(expect.objectContaining({ status: "paid", cursor: null })));
  await waitFor(() => expect(screen.queryByRole("link", { name: "Primeiro" })).toBeNull());
});

it("monta contas a receber a vista e parceladas", () => {
  const draft = { party: "", amount: "20,00", due: "2026-12-14", origin: "manual", description: "", rows: null };
  const single = payableBody(draft, "receivable").body;
  expect(single).toMatchObject({ direction: "receivable", origin: "manual", amount_cents: 2000 });
  expect(single.installments).toEqual([{ number: 1, amount_cents: 2000, due_date: draft.due }]);
  const rows = [{ amount: "10,00", due: draft.due }, { amount: "10,00", due: "2027-01-14" }];
  expect(payableBody({ ...draft, rows }, "receivable").body.installments.map(({ amount_cents }) => amount_cents))
    .toEqual([1000, 1000]);
});

it.each([
  ["receivable", "Carregar mais"],
  ["payable", /próxim/i],
])("oculta títulos em cache e paginação após recusa em %s", async (direction, nextPageLabel) => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const listTitles = vi.fn().mockResolvedValueOnce({
    items: [{ id: "anterior", description: "Título anterior", amount_cents: 100n, due_date: "2026-12-14", status: "open" }],
    nextCursor: "page2",
  }).mockRejectedValue(Object.assign(new Error("Acesso negado"), {
    status: 403, code: "FINANCE_SCOPE_DENIED",
  }));
  render(<QueryClientProvider client={client}>
    <TitlesTable tenantId="tenant" companyId="company" userId="user" api={{ listTitles }} direction={direction} linkDetails />
  </QueryClientProvider>);
  expect(await screen.findByRole("link", { name: "Título anterior" })).toBeVisible();
  expect(screen.getByRole("button", { name: nextPageLabel })).toBeVisible();

  await client.invalidateQueries({ queryKey: ["finance", "titles"] });

  expect(await screen.findByRole("alert")).toHaveTextContent("Você não tem acesso aos títulos deste CNPJ.");
  expect(screen.queryByRole("link", { name: "Título anterior" })).toBeNull();
  expect(screen.queryByRole("button", { name: nextPageLabel })).toBeNull();
});

it("resolve a ajuda contextual na lista e no detalhe", () => {
  const route = { name: "module", moduleId: "financeiro", tab: "contas-a-receber" };
  expect(helpScreen(route, true)).toBe("erp.finance.receivables");
  expect(helpScreen({ ...route, tab: route.tab + "?id=titulo" }, true)).toBe("erp.finance.receivables");
});
