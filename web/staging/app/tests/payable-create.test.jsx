import { afterEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import { QueryClientProvider } from "@tanstack/preact-query";
import userEvent from "@testing-library/user-event";
import PayableCreate from "@/modules/financeiro/PayableCreate";
import FinanceiroModule from "@/modules/financeiro/index";
import { getQueryClient } from "@/tenant/query";

afterEach(() => {
  getQueryClient().clear();
  window.location.hash = "";
});

function fixture(statuses = [201], permissions = ["finance:read", "finance:write"]) {
  const user = { id: "operator", companyId: "A", effectivePermissions: permissions };
  const posts = [];
  const ctx = {
    apiBase: "",
    session: {
      currentUser: () => user,
      getAccessToken: () => "header." + btoa(JSON.stringify({
        tenant_id: "tenant", sub: user.id, company_id: user.companyId,
      })) + ".signature",
    },
    clientAPI: {
      listTitles: vi.fn(async () => ({ items: [], nextCursor: null })),
      searchParties: vi.fn(async () => [{ id: "supplier", name: "Fornecedor A" }]),
    },
    fetchImpl: vi.fn(async (url, init) => {
      if (init.method !== "POST") return new Response(JSON.stringify({ count: 12, title_ids: ["existing"] }));
      posts.push(init);
      return new Response(JSON.stringify({ id: "created-" + posts.length }), { status: statuses.shift() ?? 201 });
    }),
  };
  return { ctx, posts, user };
}

function setup(statuses, permissions) {
  const { ctx, posts, user } = fixture(statuses, permissions);
  const panel = () => <FinanceiroModule ctx={ctx} activeTab="contas-a-pagar" />;
  const view = render(panel());
  const open = async () => {
    fireEvent.click(await screen.findByRole("button", { name: "Nova conta" }));
    return within(await screen.findByRole("dialog"));
  };
  return { open, posts, ctx, switchCompany: () => { user.companyId = "B"; view.rerender(panel()); } };
}

function fill(form, amount = "0,30") {
  fireEvent.input(form.getByLabelText("Valor (R$)"), { target: { value: amount } });
  fireEvent.input(form.getByLabelText("Vencimento"), { target: { value: "2026-12-22" } });
}

async function fillSupplier(form) {
  fill(form);
  fireEvent.input(form.getByLabelText("Buscar contraparte"), { target: { value: "Fornecedor" } });
  fireEvent.click(form.getByRole("button", { name: "Buscar" }));
  await form.findByRole("option", { name: "Fornecedor A" });
  const party = form.getByLabelText("Contraparte", { exact: true });
  fireEvent.change(party, { target: { value: "supplier" } });
  return party;
}

function save(form) {
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
}

it("envia centro da empresa ativa e preserva o corpo e a chave no retry", async () => {
  const { ctx, open, posts } = setup([503, 201]);
  ctx.clientAPI.listCostCenters = vi.fn(async () => ({
    items: [{ id: "center", name: "Atendimento", company_id: "A", status: "active" }], next_offset: null,
  }));
  const form = await open();
  await fillSupplier(form);
  await form.findByRole("option", { name: "Atendimento" });
  fireEvent.change(form.getByLabelText("Centro de custo"), { target: { value: "center" } });
  save(form);
  await form.findByRole("alert");
  save(form);
  await waitFor(() => expect(posts).toHaveLength(2));
  expect(JSON.parse(posts[0].body).cost_center_id).toBe("center");
  expect(posts[1].body).toBe(posts[0].body);
  expect(posts[1].headers["Idempotency-Key"]).toBe(posts[0].headers["Idempotency-Key"]);
  expect(ctx.clientAPI.listCostCenters).toHaveBeenCalledWith(
    { company_id: "A", status: "active", limit: 100, offset: 0 }, expect.any(AbortSignal));
});

it("avisa sobre duplicatas, cria à vista e reutiliza a chave no retry", async () => {
  const { open, posts, ctx } = setup([503, 201]);
  const form = await open();
  expect(form.getByRole("button", { name: /Abrir ajuda/ })).toHaveAttribute("data-help", "erp.finance.payables");
  const party = await fillSupplier(form);
  fireEvent.focusOut(party);
  expect(await form.findByRole("link", { name: "Abrir título 1" })).toHaveAttribute("href", "#/m/financeiro/contas-a-pagar?id=existing");
  expect(form.getByRole("status")).toHaveTextContent("(12)");
  save(form);
  expect(await form.findByRole("alert")).toHaveTextContent("indisponível");
  expect(screen.queryByText(/Conta criada/)).toBeNull();
  save(form);
  expect(await screen.findByRole("link", { name: /Conta criada/ })).toHaveAttribute("href", "#/m/financeiro/contas-a-pagar?id=created-2");
  expect(window.location.hash).toContain("created-2");
  expect(posts[0].headers["Idempotency-Key"]).toBe(posts[1].headers["Idempotency-Key"]);
  expect(JSON.parse(posts[0].body)).toMatchObject({ amount_cents: 30, party_id: "supplier",
    installments: [{ number: 1, amount_cents: 30, due_date: "2026-12-22" }] });
  expect(JSON.parse(posts[0].body)).not.toHaveProperty("company_id");
  expect(ctx.fetchImpl.mock.calls.filter(([url]) => url.includes("/duplicates"))).toHaveLength(1);
});

it("mantém o aviso antes dos campos das parcelas", async () => {
  const { open } = setup();
  const form = await open();
  const party = await fillSupplier(form);
  fireEvent.focusOut(party);
  fireEvent.change(form.getByLabelText("Parcelamento"), { target: { value: "split" } });
  const warning = await form.findByRole("status");
  const installment = form.getByLabelText("Valor da parcela 1");
  expect(installment.closest("[data-scroll]")).toBeInTheDocument();
  expect(warning.closest("[data-scroll]")).toBeNull();
  expect(warning.compareDocumentPosition(installment) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

it("consulta duplicatas sem blur e não repete o mesmo estado", async () => {
  const { open, ctx } = setup();
  const form = await open();
  await fillSupplier(form);
  const calls = () => ctx.fetchImpl.mock.calls.filter(([url]) => url.includes("/duplicates"));
  expect(calls()).toHaveLength(0);
  await form.findByRole("status");
  expect(calls()).toHaveLength(1);
  const amount = form.getByLabelText("Valor (R$)");
  fireEvent.focusOut(amount);
  expect(calls()).toHaveLength(1);
  fireEvent.input(amount, { target: { value: "0,31" } });
  fireEvent.input(form.getByLabelText("Vencimento"), { target: { value: "2026-12-23" } });
  expect(calls()).toHaveLength(1);
  await form.findByRole("status");
  expect(calls()).toHaveLength(2);
  expect(calls()[1][0]).toContain("amount_cents=31&due_date=2026-12-23");
  fireEvent.focusOut(amount);
  expect(calls()).toHaveLength(2);
});

it("cria dois títulos com o mesmo corpo e chaves distintas ao reabrir", async () => {
  const { open, posts } = setup();
  for (const id of ["created-1", "created-2"]) {
    const form = await open();
    await fillSupplier(form);
    save(form);
    await waitFor(() => expect(screen.getByRole("link", { name: /Conta criada/ }))
      .toHaveAttribute("href", "#/m/financeiro/contas-a-pagar?id=" + id));
    expect(posts).toHaveLength(id === "created-1" ? 1 : 2);
  }
  expect(posts[1].body).toBe(posts[0].body);
  expect(JSON.parse(posts[0].body)).toMatchObject({ party_id: "supplier", amount_cents: 30 });
  expect(posts[1].headers["Idempotency-Key"]).not.toBe(posts[0].headers["Idempotency-Key"]);
});

it("protege três cliques em voo, reaproveita a chave no retry e a renova após sucesso", async () => {
  const { ctx, posts } = fixture([503, 201, 201]);
  const fetch = ctx.fetchImpl.getMockImplementation();
  const pending = Promise.withResolvers();
  ctx.fetchImpl.mockImplementation(async (url, init) => {
    const response = await fetch(url, init);
    if (init.method === "POST") await pending.promise;
    return response;
  });
  const onSuccess = vi.fn();
  // O diálogo continua montado para provar que o sucesso limpa a tentativa.
  render(<PayableCreate ctx={ctx} href={(id) => "#" + id} sameScope={() => true}
    onClose={vi.fn()} onSuccess={onSuccess} trigger={document.createElement("button")} />);
  const form = within(await screen.findByRole("dialog"));
  await fillSupplier(form);
  const button = form.getByRole("button", { name: "Salvar" });
  button.click();
  button.click();
  button.click();
  pending.resolve();
  await form.findByRole("alert");
  expect(posts).toHaveLength(1);
  expect(onSuccess).not.toHaveBeenCalled();

  save(form);
  await waitFor(() => expect(onSuccess).toHaveBeenCalledExactlyOnceWith("created-2"));
  expect(posts).toHaveLength(2);
  expect(posts[1].body).toBe(posts[0].body);
  expect(posts[1].headers["Idempotency-Key"]).toBe(posts[0].headers["Idempotency-Key"]);

  save(form);
  await waitFor(() => expect(onSuccess).toHaveBeenNthCalledWith(2, "created-3"));
  expect(posts).toHaveLength(3);
  expect(posts[2].body).toBe(posts[1].body);
  expect(posts[2].headers["Idempotency-Key"]).not.toBe(posts[1].headers["Idempotency-Key"]);
});

it("recusa parcelas com diferença e aceita a soma exata em centavos", async () => {
  const { open, posts } = setup();
  const form = await open();
  fill(form);
  fireEvent.change(form.getByLabelText("Parcelamento"), { target: { value: "split" } });
  expect(form.getByLabelText("Valor total (R$)")).toHaveValue("0,30");
  expect(form.getByLabelText("1º vencimento")).toHaveValue("2026-12-22");
  expect(form.getByLabelText("Vencimento da parcela 1")).toHaveValue("2026-12-22");
  expect(form.getByLabelText("Vencimento da parcela 2")).toHaveValue("2026-12-22");
  const first = form.getByLabelText("Valor da parcela 1");
  const second = form.getByLabelText("Valor da parcela 2");
  fireEvent.input(first, { target: { value: "0,10" } });
  fireEvent.input(second, { target: { value: "0,19" } });
  save(form);
  expect(await form.findByRole("alert")).toHaveTextContent("A soma");
  expect(posts).toHaveLength(0);
  fireEvent.input(second, { target: { value: "0,20" } });
  save(form);
  await screen.findByRole("link", { name: /Conta criada/ });
  expect(JSON.parse(posts[0].body).installments.map((row) => row.amount_cents)).toEqual([10, 20]);
});

it.each([[400, "Confira"], [404, "Contraparte indisponível"], [409, "conflito"], [200, "confirmar"]])(
  "mantém o formulário e informa a falha HTTP %s", async (status, message) => {
    const { open } = setup([status]);
    const form = await open();
    fill(form);
    save(form);
    expect(await form.findByRole("alert")).toHaveTextContent(message);
    expect(screen.queryByText(/Conta criada/)).toBeNull();
  },
);

it("restaura o foco com Esc e descarta o rascunho ao trocar de CNPJ", async () => {
  const { open, switchCompany } = setup();
  const keyboard = userEvent.setup();
  const form = await open();
  await waitFor(() => expect(form.getByLabelText("Buscar contraparte")).toHaveFocus());
  await keyboard.keyboard("{Escape}");
  await waitFor(() => expect(screen.getByRole("button", { name: "Nova conta" })).toHaveFocus());
  fill(await open());
  switchCompany();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect((await open()).getByLabelText("Valor (R$)")).toHaveValue("");
});

it("oculta a ação de criação sem finance:write", async () => {
  const { ctx } = setup([], ["finance:read"]);
  await waitFor(() => expect(ctx.clientAPI.listTitles).toHaveBeenCalled());
  expect(screen.queryByRole("button", { name: "Nova conta" })).toBeNull();
});

const pickerCategories = [
  { id: "global-ap", name: "Salário", company_id: null, direction_hint: "payable", status: "active", display_order: 1 },
  { id: "global-ar", name: "Serviço", company_id: null, direction_hint: "receivable", status: "active", display_order: 2 },
  { id: "company-a", name: "Flores", company_id: "A", direction_hint: "receivable", status: "active", display_order: 3 },
  { id: "company-b", name: "Outra", company_id: "B", direction_hint: "both", status: "active", display_order: 4 },
  { id: "inactive", name: "Velha", company_id: null, direction_hint: "both", status: "inactive", display_order: 5 },
];

async function mountCreate({ direction = "payable", categories = pickerCategories, respond, listCategories } = {}) {
  const user = { id: "operator", companyId: "A", effectivePermissions: ["finance:read", "finance:write"] };
  const list = listCategories || vi.fn(async () => ({ items: categories }));
  const onSuccess = vi.fn();
  const ctx = {
    apiBase: "",
    session: {
      currentUser: () => user,
      getAccessToken: () => "header." + btoa(JSON.stringify({
        tenant_id: "tenant", sub: user.id, company_id: user.companyId,
      })) + ".signature",
    },
    clientAPI: {
      listCategories: list,
      searchParties: vi.fn(async () => [{ id: "supplier", name: "Fornecedor A" }]),
    },
    fetchImpl: vi.fn(async (url, init) => {
      if (init.method !== "POST") return new Response(JSON.stringify({ count: 0, title_ids: [] }), { status: 200 });
      return respond ? respond(url, init) : new Response(JSON.stringify({ id: "created-1" }), { status: 201 });
    }),
  };
  render(<QueryClientProvider client={getQueryClient()}>
    <PayableCreate ctx={ctx} direction={direction} href={(id) => "#/m/financeiro/" + id} sameScope={() => true}
      onClose={vi.fn()} onSuccess={onSuccess} trigger={document.createElement("button")} />
  </QueryClientProvider>);
  return { ctx, listCategories: list, onSuccess, form: within(await screen.findByRole("dialog")) };
}

it("1: reenvio após perda de resposta preserva corpo e chave mesmo com ida e volta offline", async () => {
  const created = new Map();
  let postCalls = 0;
  const { ctx, onSuccess, form } = await mountCreate({
    respond: async (url, init) => {
      postCalls++;
      const key = init.headers["Idempotency-Key"];
      if (!created.has(key)) created.set(key, { id: "created-1", body: init.body });
      if (postCalls === 1) throw new TypeError("response lost");
      return new Response(JSON.stringify({ id: created.get(key).id }), { status: 201 });
    },
  });
  await fillSupplier(form);
  const category = await form.findByLabelText("Categoria", { exact: true });
  await waitFor(() => expect(category).toBeEnabled());
  fireEvent.change(category, { target: { value: "company-a" } });
  save(form);
  expect(await form.findByRole("alert")).toHaveTextContent("Não foi possível confirmar");
  const posts = () => ctx.fetchImpl.mock.calls.filter(([, init]) => init.method === "POST");
  expect(posts()).toHaveLength(1);
  expect(JSON.parse(posts()[0][1].body)).toMatchObject({ category_id: "company-a" });
  expect(form.getByLabelText("Categoria", { exact: true })).toBeDisabled();

  const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
  try {
    fireEvent(window, new Event("offline"));
    const button = form.getByRole("button", { name: "Salvar" });
    await waitFor(() => expect(button).toBeDisabled());
    fireEvent.submit(button.closest("form"));
    expect(posts()).toHaveLength(1);

    online.mockReturnValue(true);
    fireEvent(window, new Event("online"));
    await waitFor(() => expect(button).toBeEnabled());
    fireEvent.click(button);
    await waitFor(() => expect(onSuccess).toHaveBeenCalledExactlyOnceWith("created-1"));
  } finally {
    online.mockRestore();
  }
  expect(posts()).toHaveLength(2);
  expect(posts()[1][1].body).toBe(posts()[0][1].body);
  expect(posts()[1][1].headers["Idempotency-Key"]).toBe(posts()[0][1].headers["Idempotency-Key"]);
  expect(JSON.parse(posts()[1][1].body).category_id).toBe("company-a");
  expect(created.size).toBe(1);
});

it.each(["payable", "receivable"])("criação %s mostra globais e categorias ativas da empresa com legenda de uso", async (direction) => {
  const { ctx, form } = await mountCreate({ direction });
  const category = await form.findByLabelText("Categoria", { exact: true });
  await waitFor(() => expect(category).toBeEnabled());
  const options = within(category).getAllByRole("option").map((option) => option.textContent);
  expect(options).toEqual(expect.arrayContaining(["Salário · AP · Global", "Serviço · AR · Global", "Flores · AR"]));
  expect(options.join("|")).not.toContain("Outra");
  expect(options.join("|")).not.toContain("Velha");
  expect(ctx.clientAPI.listCategories).toHaveBeenCalledWith(
    expect.objectContaining({ company_id: "A", status: "active" }), expect.anything());
});

it("criação offline não oferece categoria e informa a limitação", async () => {
  const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
  try {
    const { form } = await mountCreate();
    expect(form.getByText("Categoria só pode ser atribuída com conexão com a internet; classifique depois de sincronizar.")).toBeTruthy();
    expect(form.queryByLabelText("Categoria", { exact: true })).toBeNull();
  } finally {
    online.mockRestore();
  }
});

it("409 CATEGORY_INACTIVE na criação mostra mensagem própria, limpa a seleção e atualiza as opções", async () => {
  const listCategories = vi.fn(async () => ({ items: pickerCategories }));
  const { ctx, form } = await mountCreate({
    listCategories,
    respond: async () => new Response(JSON.stringify({ code: "CATEGORY_INACTIVE", message: "categoria inativa" }), { status: 409 }),
  });
  await fillSupplier(form);
  const category = await form.findByLabelText("Categoria", { exact: true });
  await waitFor(() => expect(category).toBeEnabled());
  fireEvent.change(category, { target: { value: "company-a" } });
  expect(listCategories).toHaveBeenCalledTimes(1);
  save(form);
  expect(await form.findByRole("alert")).toHaveTextContent("A categoria está inativa. Escolha outra.");
  expect(form.getByLabelText("Categoria", { exact: true })).toHaveValue("");
  await waitFor(() => expect(listCategories.mock.calls.length).toBeGreaterThanOrEqual(2));
  expect(form.getByLabelText("Categoria", { exact: true })).toBeEnabled();
  expect(ctx.fetchImpl.mock.calls.filter(([, init]) => init.method === "POST")).toHaveLength(1);
});
