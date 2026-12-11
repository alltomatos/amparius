import { afterEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import FinanceiroModule from "@/modules/financeiro/index";
import { getQueryClient } from "@/tenant/query";

afterEach(() => {
  getQueryClient().clear();
  window.location.hash = "";
});

function setup(statuses = [201], permissions = ["finance:read", "finance:write"]) {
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
  const panel = () => <FinanceiroModule ctx={ctx} activeTab="contas-a-pagar" />;
  const view = render(panel());
  const open = async () => {
    fireEvent.click(screen.getByRole("button", { name: "Nova conta" }));
    return within(await screen.findByRole("dialog"));
  };
  return { open, posts, ctx, switchCompany: () => { user.companyId = "B"; view.rerender(panel()); } };
}

function fill(form, amount = "0,30") {
  fireEvent.input(form.getByLabelText("Valor (R$)"), { target: { value: amount } });
  fireEvent.input(form.getByLabelText("Vencimento"), { target: { value: "2026-12-22" } });
}

function save(form) {
  fireEvent.click(form.getByRole("button", { name: "Salvar" }));
}

it("avisa sobre duplicatas, cria à vista e reutiliza a chave no retry", async () => {
  const { open, posts, ctx } = setup([503, 201, 201]);
  const form = await open();
  fill(form);
  fireEvent.input(form.getByLabelText("Buscar contraparte"), { target: { value: "Fornecedor" } });
  fireEvent.click(form.getByRole("button", { name: "Buscar" }));
  await form.findByRole("option", { name: "Fornecedor A" });
  const party = form.getByLabelText("Contraparte", { exact: true });
  fireEvent.change(party, { target: { value: "supplier" } });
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
  expect(ctx.fetchImpl.mock.calls.filter(([url]) => url.includes("/duplicates"))).toHaveLength(3);
  const second = await open();
  fill(second);
  save(second);
  await waitFor(() => expect(posts).toHaveLength(3));
  expect(posts[2].headers["Idempotency-Key"]).not.toBe(posts[1].headers["Idempotency-Key"]);
});

it("recusa parcelas com diferença e aceita a soma exata em centavos", async () => {
  const { open, posts } = setup();
  const form = await open();
  fill(form);
  fireEvent.change(form.getByLabelText("Parcelamento"), { target: { value: "split" } });
  const [, first, second] = form.getAllByLabelText("Valor (R$)");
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

it("oculta a ação de criação sem finance:write", () => {
  setup([], ["finance:read"]);
  expect(screen.queryByRole("button", { name: "Nova conta" })).toBeNull();
});
