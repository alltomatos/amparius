import { fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import { beforeEach, expect, it, vi } from "vitest";
import { QueryClientProvider } from "@tanstack/preact-query";
import CategoriesPanel from "../src/modules/financeiro/CategoriesPanel.jsx";
import TitleCategory from "../src/modules/financeiro/TitleCategory.jsx";
import { getQueryClient } from "../src/tenant/query.js";

const local = { id: "local", company_id: "a", name: "Flores", direction_hint: "both", status: "active", version: 3 };
const global = { ...local, id: "global", company_id: null, name: "Serviços" };

function fixture(listCategories = vi.fn().mockResolvedValue({ items: [local, global] }), overrides = {}) {
  const user = {
    id: "user", companyId: "a", financeCompanyIds: ["a"], financeScope: "restricted",
    effectivePermissions: ["finance:read", "finance:write"], ...overrides,
  };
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
  expect(action.getAttribute("title")).toBe("Título cancelado não permite reclassificação.");
  expect(document.getElementById(action.getAttribute("aria-describedby")).textContent)
    .toBe("Título cancelado não permite reclassificação.");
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

it("global operator without identity.user:read creates, renames and deactivates a global category", async () => {
  const onlyGlobal = vi.fn().mockResolvedValue({ items: [global] });
  const ctx = fixture(onlyGlobal, { financeScope: "global" });
  render(<CategoriesPanel ctx={ctx} active />);
  await screen.findByText("Serviços");
  expect(screen.getByRole("button", { name: "Renomear" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "Desativar" })).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "Nova categoria" }));
  let dialog = within(screen.getByRole("dialog"));
  fireEvent.input(dialog.getByRole("textbox", { name: "Nome" }), { target: { value: "Vasos" } });
  expect(dialog.getByRole("option", { name: "Todo o tenant (global)" })).toBeTruthy();
  fireEvent.change(dialog.getByRole("combobox", { name: "Empresa" }), { target: { value: "" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  await waitFor(() => expect(ctx.clientAPI.createCategory).toHaveBeenCalledWith({
    name: "Vasos", company_id: null, direction_hint: "both",
  }, expect.any(String)));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

  fireEvent.click(screen.getByRole("button", { name: "Renomear" }));
  dialog = within(screen.getByRole("dialog"));
  fireEvent.input(dialog.getByRole("textbox", { name: "Nome" }), { target: { value: "Arranjos" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  await waitFor(() => expect(ctx.clientAPI.updateCategory).toHaveBeenCalledWith("global", {
    expected_version: 3, name: "Arranjos",
  }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

  fireEvent.click(screen.getByRole("button", { name: "Desativar" }));
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Salvar" }));
  await waitFor(() => expect(ctx.clientAPI.updateCategory).toHaveBeenCalledWith("global", {
    expected_version: 3, status: "inactive",
  }));
});

it("global operator without identity.user:read reactivates a global category", async () => {
  const ctx = fixture(vi.fn(({ status }) => Promise.resolve({
    items: status === "active" ? [] : [{ ...global, status: "inactive", version: 5 }],
  })), { financeScope: "global" });
  render(<CategoriesPanel ctx={ctx} active />);
  await screen.findByText("Nenhuma categoria encontrada com este filtro.");
  fireEvent.click(screen.getByRole("checkbox", { name: "Mostrar inativas" }));
  fireEvent.click(await screen.findByRole("button", { name: "Reativar" }));
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Salvar" }));
  await waitFor(() => expect(ctx.clientAPI.updateCategory).toHaveBeenCalledWith("global", {
    expected_version: 5, status: "active",
  }));
});

it("restricted operator with the same company ids gets no global actions or tenant option", async () => {
  const ctx = fixture(vi.fn().mockResolvedValue({ items: [local, global] }), { financeScope: "restricted" });
  render(<CategoriesPanel ctx={ctx} active />);
  await screen.findByText("Serviços");
  expect(screen.getAllByRole("button", { name: "Renomear" })).toHaveLength(1);
  expect(screen.getAllByRole("button", { name: "Desativar" })).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "Nova categoria" }));
  const dialog = within(screen.getByRole("dialog"));
  expect(dialog.queryByRole("option", { name: "Todo o tenant (global)" })).toBeNull();
  expect(dialog.getByRole("option", { name: "Esta empresa" })).toBeTruthy();
});

it("fails closed when the session omits financeScope and moves focus safely after a row disappears", async () => {
  let active = true;
  const list = vi.fn(({ status }) => Promise.resolve({ items: active && status === "active" ? [local, global] : [] }));
  const ctx = fixture(list, { financeScope: undefined });
  ctx.clientAPI.updateCategory = vi.fn(async () => { active = false; });
  render(<CategoriesPanel ctx={ctx} active />);
  await screen.findByText("Flores");
  expect(screen.getAllByRole("button", { name: "Renomear" })).toHaveLength(1);
  expect(screen.getAllByRole("button", { name: "Desativar" })).toHaveLength(1);
  fireEvent.click(screen.getByRole("button", { name: "Desativar" }));
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Salvar" }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await waitFor(() => expect(screen.getByRole("region", { name: "Categorias" })).toHaveFocus());
});

it("keeps legacy title reclassification limited to global categories", async () => {
  const ctx = fixture(vi.fn().mockResolvedValue({ items: [
    global, local, { ...local, id: "other", company_id: "b", name: "Outra empresa" },
  ] }));
  const title = { id: "legacy", version: 2, company_id: null, direction: "payable", status: "open",
    category_id: null, category_name: null, category_status: null };
  render(<QueryClientProvider client={getQueryClient()}>
    <TitleCategory ctx={ctx} title={title} canWrite online update={vi.fn()} refresh={vi.fn()} />
  </QueryClientProvider>);
  fireEvent.click(screen.getByRole("button", { name: "Reclassificar categoria" }));
  await screen.findByRole("option", { name: /Serviços/ });
  expect(screen.queryByRole("option", { name: /Flores/ })).toBeNull();
  expect(screen.queryByRole("option", { name: /Outra empresa/ })).toBeNull();
});

it("offers company categories regardless of the usage hint in reclassification", async () => {
  const ctx = fixture(vi.fn().mockResolvedValue({ items: [
    global, local, { ...local, id: "ar", name: "Serviço AR", direction_hint: "receivable" },
    { ...local, id: "other", company_id: "b", name: "Outra empresa" },
    { ...local, id: "inactive", status: "inactive", name: "Desativada" },
  ] }));
  const title = { id: "title", version: 4, company_id: "a", direction: "payable", status: "open",
    category_id: "local", category_name: "Flores", category_status: "active" };
  render(<QueryClientProvider client={getQueryClient()}>
    <TitleCategory ctx={ctx} title={title} canWrite online update={vi.fn()} refresh={vi.fn()} />
  </QueryClientProvider>);
  fireEvent.click(screen.getByRole("button", { name: "Reclassificar categoria" }));
  expect(await screen.findByRole("option", { name: /Serviço AR · AR/ })).toBeTruthy();
  expect(screen.getByRole("option", { name: /Flores/ })).toBeTruthy();
  expect(screen.queryByRole("option", { name: /Outra empresa/ })).toBeNull();
  expect(screen.queryByRole("option", { name: /Desativada/ })).toBeNull();
});

it("requires explicit removal to Sem categoria and only a reason does not enable saving", async () => {
  const ctx = fixture(vi.fn().mockResolvedValue({ items: [local, global] }));
  ctx.clientAPI.reclassifyTitle = vi.fn().mockResolvedValue({ id: "title" });
  const update = vi.fn();
  const title = { id: "title", version: 4, company_id: "a", direction: "payable", status: "paid",
    category_id: "local", category_name: "Flores", category_status: "active" };
  render(<QueryClientProvider client={getQueryClient()}>
    <TitleCategory ctx={ctx} title={title} canWrite online update={update} refresh={vi.fn()} />
  </QueryClientProvider>);
  fireEvent.click(screen.getByRole("button", { name: "Reclassificar categoria" }));
  const category = screen.getByLabelText("Categoria", { exact: true });
  await waitFor(() => expect(category).toBeEnabled());
  const save = screen.getByRole("button", { name: "Salvar" });
  expect(save.disabled).toBe(true);
  fireEvent.change(screen.getByLabelText("Motivo"), { target: { value: "mudanca_classificacao" } });
  expect(save.disabled).toBe(true);
  fireEvent.change(category, { target: { value: "" } });
  expect(save.disabled).toBe(false);
  expect(screen.getByText(/De: Flores → Para: Sem categoria/)).toBeTruthy();
  fireEvent.click(save);
  await waitFor(() => expect(ctx.clientAPI.reclassifyTitle).toHaveBeenCalledWith("title", {
    expected_version: 4, category_id: null, reason_code: "mudanca_classificacao",
  }, expect.any(String)));
  await waitFor(() => expect(update).toHaveBeenCalled());
});

it("reclassifies from Sem categoria to a category with an explicit reason", async () => {
  const ctx = fixture(vi.fn().mockResolvedValue({ items: [local, global] }));
  ctx.clientAPI.reclassifyTitle = vi.fn().mockResolvedValue({ id: "title" });
  const title = { id: "title", version: 4, company_id: "a", direction: "payable", status: "open",
    category_id: null, category_name: null, category_status: null };
  render(<QueryClientProvider client={getQueryClient()}>
    <TitleCategory ctx={ctx} title={title} canWrite online update={vi.fn()} refresh={vi.fn()} />
  </QueryClientProvider>);
  fireEvent.click(screen.getByRole("button", { name: "Reclassificar categoria" }));
  const category = screen.getByLabelText("Categoria", { exact: true });
  await waitFor(() => expect(category).toBeEnabled());
  expect(screen.getByText(/De: Sem categoria → Para: Sem categoria/)).toBeTruthy();
  const save = screen.getByRole("button", { name: "Salvar" });
  fireEvent.change(screen.getByLabelText("Motivo"), { target: { value: "correcao_cadastro" } });
  expect(save.disabled).toBe(true);
  fireEvent.change(category, { target: { value: "local" } });
  expect(save.disabled).toBe(false);
  expect(screen.getByText(/De: Sem categoria → Para: Flores/)).toBeTruthy();
  fireEvent.click(save);
  await waitFor(() => expect(ctx.clientAPI.reclassifyTitle).toHaveBeenCalledWith("title", {
    expected_version: 4, category_id: "local", reason_code: "correcao_cadastro",
  }, expect.any(String)));
});
