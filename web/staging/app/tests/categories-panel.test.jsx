import { fireEvent, render, screen, waitFor } from "@testing-library/preact";
import { beforeEach, expect, it, vi } from "vitest";
import { QueryClientProvider } from "@tanstack/preact-query";
import CategoriesPanel from "../src/modules/financeiro/CategoriesPanel.jsx";
import TitleCategory from "../src/modules/financeiro/TitleCategory.jsx";
import { getQueryClient } from "../src/tenant/query.js";

const local = { id: "local", company_id: "a", name: "Flores", direction_hint: "both", status: "active", version: 3 };
const global = { ...local, id: "global", company_id: null, name: "Serviços" };

function fixture(listCategories = vi.fn().mockResolvedValue({ items: [local, global] })) {
  const user = { id: "user", companyId: "a", financeCompanyIds: ["a"], effectivePermissions: ["finance:read", "finance:write"] };
  return {
    session: {
      currentUser: () => user,
      getAccessToken: () => "." + btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId })) + ".",
    },
    clientAPI: { listCategories, createCategory: vi.fn(), updateCategory: vi.fn() },
  };
}

beforeEach(() => getQueryClient().clear());

it("shows the inactive category and requires a reason before reclassifying a paid title", async () => {
  const ctx = fixture(vi.fn().mockResolvedValue({ items: [
    global, local, { ...local, id: "other", company_id: "b", name: "Outra empresa" },
    { ...local, id: "inactive", status: "inactive", name: "Desativada" },
  ] }));
  ctx.clientAPI.reclassifyTitle = vi.fn().mockRejectedValue({ status: 409, code: "CATEGORY_INACTIVE" });
  const title = {
    id: "title", version: 4, company_id: "a", direction: "payable", status: "paid",
    category_id: "old", category_name: "Antiga", category_status: "inactive",
  };
  const refresh = vi.fn();
  const view = (item) => <QueryClientProvider client={getQueryClient()}>
    <TitleCategory ctx={ctx} title={item} canWrite online refresh={refresh} />
  </QueryClientProvider>;
  const { rerender } = render(view({ ...title, status: "cancelled" }));
  expect(screen.getByText("Inativa")).toBeTruthy();
  const action = screen.getByRole("button", { name: "Reclassificar categoria" });
  expect(action.getAttribute("aria-disabled")).toBe("true");
  fireEvent.click(action);
  expect(screen.queryByRole("dialog")).toBeNull();
  rerender(view(title));
  fireEvent.click(screen.getByRole("button", { name: "Reclassificar categoria" }));
  await screen.findByRole("option", { name: /Serviços/ });
  expect(screen.queryByRole("option", { name: "Outra empresa" })).toBeNull();
  expect(screen.queryByRole("option", { name: "Desativada" })).toBeNull();
  fireEvent.change(screen.getByRole("combobox", { name: "Categoria" }), { target: { value: "local" } });
  const save = screen.getByRole("button", { name: "Salvar" });
  expect(save.disabled).toBe(true);
  fireEvent.change(screen.getByRole("combobox", { name: "Motivo" }), { target: { value: "correcao_cadastro" } });
  fireEvent.click(save);
  await screen.findByText("A categoria está inativa. Escolha outra.");
  expect(ctx.clientAPI.reclassifyTitle).toHaveBeenCalledWith("title", {
    expected_version: 4, category_id: "local", reason_code: "correcao_cadastro",
  }, expect.any(String));
});

it("renders a loading state and allows retry after failure", async () => {
  let reject;
  const query = vi.fn().mockImplementationOnce(() => new Promise((_, fail) => { reject = fail; }))
    .mockResolvedValue({ items: [] });
  render(<CategoriesPanel ctx={fixture(query)} active />);
  expect(screen.getByRole("table").getAttribute("aria-busy")).toBe("true");
  await waitFor(() => expect(reject).toBeTypeOf("function"));
  reject(new Error("internal"));
  fireEvent.click(await screen.findByRole("button", { name: "Tentar novamente" }));
  await screen.findByText("Nenhuma categoria encontrada com este filtro.");
});

it("allows local mutations, withholds global actions and sends the version", async () => {
  const ctx = fixture();
  render(<CategoriesPanel ctx={ctx} active />);
  await screen.findByText("Serviços");
  expect(screen.getAllByRole("button", { name: "Renomear" })).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "Renomear" }));
  fireEvent.input(screen.getByRole("textbox", { name: "Nome" }), { target: { value: "Arranjos" } });
  fireEvent.click(screen.getByRole("button", { name: "Salvar" }));
  await waitFor(() => expect(ctx.clientAPI.updateCategory).toHaveBeenCalledWith("local", { expected_version: 3, name: "Arranjos" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  fireEvent.click(screen.getByRole("button", { name: "Desativar" }));
  fireEvent.click(screen.getByRole("button", { name: "Salvar" }));
  await waitFor(() => expect(ctx.clientAPI.updateCategory).toHaveBeenLastCalledWith("local", { expected_version: 3, status: "inactive" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  fireEvent.click(screen.getByRole("button", { name: "Nova categoria" }));
  fireEvent.input(screen.getByRole("textbox", { name: "Nome" }), { target: { value: "Vasos" } });
  fireEvent.click(screen.getByRole("button", { name: "Salvar" }));
  await waitFor(() => expect(ctx.clientAPI.createCategory).toHaveBeenCalledWith({
    name: "Vasos", company_id: "a", direction_hint: "both",
  }, expect.any(String)));
});

it("shows inactive categories on demand and reactivates with the current version", async () => {
  const ctx = fixture(vi.fn(({ status }) => Promise.resolve({
    items: status === "active" ? [] : [{ ...local, status: "inactive", version: 5 }],
  })));
  render(<CategoriesPanel ctx={ctx} active />);
  await screen.findByText("Nenhuma categoria encontrada com este filtro.");
  fireEvent.click(screen.getByRole("checkbox", { name: "Mostrar inativas" }));
  fireEvent.click(await screen.findByRole("button", { name: "Reativar" }));
  fireEvent.click(screen.getByRole("button", { name: "Salvar" }));
  await waitFor(() => expect(ctx.clientAPI.updateCategory).toHaveBeenCalledWith("local", {
    expected_version: 5, status: "active",
  }));
});
