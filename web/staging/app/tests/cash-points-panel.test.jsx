import { beforeEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import { CaixaPanel } from "@/modules/financeiro/CaixaPanel";
import { resetQueryClientForTests } from "@/tenant/query";

const point = { id: "p1", company_id: "a", code: "loja-01", name: "Loja A", status: "active", version: 1 };
const other = { ...point, id: "p2", company_id: "b", code: "loja-02", name: "Loja B" };
const legacy = { ...point, id: "legacy", company_id: null, name: "Ponto legado" };

function fixture({ permissions = ["finance:read", "finance:write"], ...overrides } = {}) {
  const user = { id: "user", companyId: "a", effectivePermissions: permissions };
  const ctx = {
    session: {
      currentUser: () => user,
      getAccessToken: () => "." + btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId })) + ".",
    },
    clientAPI: {
      listCashSessions: vi.fn().mockResolvedValue({ items: [] }),
      listCashPoints: vi.fn().mockResolvedValue([point, other, legacy]),
      createCashPoint: vi.fn().mockResolvedValue(point),
      updateCashPointStatus: vi.fn().mockResolvedValue(point),
      ...overrides,
    },
  };
  return { ctx, user, api: ctx.clientAPI };
}

beforeEach(() => resetQueryClientForTests());

function showPoints() {
  fireEvent.click(screen.getByRole("button", { name: "Pontos de caixa" }));
}

async function create(code = "loja-nova", name = "Loja nova") {
  fireEvent.click(await screen.findByRole("button", { name: "Novo ponto de caixa" }));
  const dialog = within(await screen.findByRole("region", { name: "Novo ponto de caixa" }));
  fireEvent.input(dialog.getByLabelText("Código"), { target: { value: code } });
  fireEvent.input(dialog.getByLabelText("Nome"), { target: { value: name } });
  fireEvent.submit(dialog.getByRole("button", { name: "Salvar" }).closest("form"));
  return dialog;
}

it("mostra apenas a empresa ativa e identifica o legado visível em leitura", async () => {
  const { ctx } = fixture({ permissions: ["finance:read"] });
  render(<CaixaPanel ctx={ctx} />);
  showPoints();
  expect(await screen.findByText("Loja A")).toBeVisible();
  expect(screen.getByText("Legado sem CNPJ")).toBeVisible();
  expect(screen.queryByText("Loja B")).toBeNull();
  expect(screen.queryByRole("button", { name: "Novo ponto de caixa" })).toBeNull();
  expect(screen.queryByRole("button", { name: /Ativar|Inativar/ })).toBeNull();
});

it("valida código, cria ponto ativo e recarrega a lista", async () => {
  const { ctx, api } = fixture();
  render(<CaixaPanel ctx={ctx} />);
  showPoints();
  const dialog = await create("Loja");
  expect(await dialog.findByRole("alert")).toHaveTextContent("Confira o código");
  expect(api.createCashPoint).not.toHaveBeenCalled();
  fireEvent.input(dialog.getByLabelText("Código"), { target: { value: "loja-nova" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await screen.findByText("Ponto de caixa criado.")).toBeVisible();
  expect(api.createCashPoint).toHaveBeenCalledExactlyOnceWith({ code: "loja-nova", name: "Loja nova" });
  await waitFor(() => expect(api.listCashPoints).toHaveBeenCalledTimes(2));
});

it.each([
  [new Error("rede"), /Confira se o ponto já existe/],
  [{ status: 409, code: "CASH_POINT_CODE_CONFLICT" }, /Esse código já está em uso/],
])("recarrega a lista e orienta conferir antes de repetir cadastro (%j)", async (error, message) => {
  const { ctx, api } = fixture({ createCashPoint: vi.fn().mockRejectedValue(error) });
  render(<CaixaPanel ctx={ctx} />);
  showPoints();
  await create();
  expect(await screen.findByText(message)).toBeVisible();
  expect(screen.queryByRole("region", { name: "Novo ponto de caixa" })).toBeNull();
  await waitFor(() => expect(api.listCashPoints).toHaveBeenCalledTimes(2));
  expect(api.createCashPoint).toHaveBeenCalledTimes(1);
});

it("recarrega o ponto em conflito e exige nova confirmação com a versão atual", async () => {
  const updateCashPointStatus = vi.fn().mockRejectedValueOnce({ status: 409, code: "VERSION_CONFLICT" })
    .mockResolvedValueOnce({ ...point, status: "inactive", version: 3 });
  const listCashPoints = vi.fn().mockResolvedValueOnce([point, legacy])
    .mockResolvedValueOnce([{ ...point, version: 2 }, legacy])
    .mockResolvedValueOnce([{ ...point, version: 3, status: "inactive" }, legacy]);
  const { ctx } = fixture({ updateCashPointStatus, listCashPoints });
  render(<CaixaPanel ctx={ctx} />);
  showPoints();
  for (const version of [1, 2]) {
    fireEvent.click(await screen.findByRole("button", { name: "Inativar Loja A" }));
    const dialog = within(await screen.findByRole("region", { name: "Inativar", exact: true }));
    expect(updateCashPointStatus).toHaveBeenCalledTimes(version - 1);
    fireEvent.click(dialog.getByRole("button", { name: "Inativar" }));
    await waitFor(() => expect(screen.queryByRole("region", { name: "Inativar", exact: true })).toBeNull());
    if (version === 1) expect(await screen.findByRole("alert")).toHaveTextContent("confirme a alteração novamente");
  }
  expect(await screen.findByRole("button", { name: "Ativar Loja A" })).toBeEnabled();
  expect(updateCashPointStatus.mock.calls).toEqual([
    ["p1", { status: "inactive", expected_version: 1 }], ["p1", { status: "inactive", expected_version: 2 }],
  ]);
});

it("descarta resposta tardia após trocar a empresa ativa", async () => {
  let resolve;
  const listCashPoints = vi.fn().mockImplementationOnce(() => new Promise((done) => { resolve = done; }))
    .mockResolvedValueOnce([other]);
  const { ctx, user } = fixture({ listCashPoints });
  const view = render(<CaixaPanel ctx={ctx} />);
  showPoints();
  await waitFor(() => expect(listCashPoints).toHaveBeenCalledTimes(1));
  const oldSignal = listCashPoints.mock.calls[0][0].signal;
  user.companyId = "b";
  view.rerender(<CaixaPanel ctx={ctx} />);
  expect(await screen.findByRole("cell", { name: "Loja B" })).toBeVisible();
  expect(oldSignal.aborted).toBe(true);
  resolve([point]);
  await waitFor(() => expect(screen.queryByText("Loja A")).toBeNull());
  expect(screen.getByRole("cell", { name: "Loja B" })).toBeVisible();
});

it("retorna foco ao cancelar com Esc e permite reativar ap?s nova confirma??o", async () => {
  const inactive = { ...point, status: "inactive", version: 2 };
  const { ctx, api } = fixture({ listCashPoints: vi.fn().mockResolvedValueOnce([inactive])
    .mockResolvedValueOnce([{ ...point, version: 3 }]) });
  render(<CaixaPanel ctx={ctx} />);
  showPoints();
  const trigger = await screen.findByRole("button", { name: "Ativar Loja A" });
  fireEvent.click(trigger);
  const form = within(await screen.findByRole("region", { name: "Ativar", exact: true }));
  const cancel = form.getByRole("button", { name: "Cancelar" });
  await waitFor(() => expect(cancel).toHaveFocus());
  fireEvent.keyDown(cancel, { key: "Escape" });
  await waitFor(() => expect(trigger).toHaveFocus());
  expect(api.updateCashPointStatus).not.toHaveBeenCalled();
  fireEvent.click(trigger);
  fireEvent.click(within(await screen.findByRole("region", { name: "Ativar", exact: true })).getByRole("button", { name: "Ativar" }));
  expect(await screen.findByRole("button", { name: "Inativar Loja A" })).toBeVisible();
  expect(api.updateCashPointStatus).toHaveBeenCalledExactlyOnceWith("p1", { status: "active", expected_version: 2 });
});
