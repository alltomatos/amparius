import { afterEach, describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/preact-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import { ApprovalQueue } from "@/modules/financeiro/ApprovalQueue";

const read = "finance:read";
const approve = "finance:approve_payment";
const pending = {
  approval_id: "a1", company_id: "company", requested_by: "requester",
  kind: "payment_release", status: "pending", amount_cents: 123456n,
  requested_at: "2026-12-06T00:00:00Z",
};

function mount({ permissions = [read, approve], rows = [pending], detail = rows[0], detailId, decide, listBankAccounts, extra, client = new QueryClient() } = {}) {
  const user = { id: "operator", companyId: "company", effectivePermissions: permissions };
  const claims = btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId }));
  const session = { currentUser: () => user, getAccessToken: () => "header." + claims + ".signature" };
  const api = { listApprovals: vi.fn().mockResolvedValue(rows), getApproval: vi.fn().mockResolvedValue(detail), decideApproval: decide || vi.fn(), listBankAccounts, ...extra };
  const { unmount } = render(<QueryClientProvider client={client}>
    <ApprovalQueue ctx={{ session, clientAPI: api }} detailId={detailId} />
  </QueryClientProvider>);
  return { ...api, unmount };
}

async function open() {
  fireEvent.click(await screen.findByRole("button", { name: "Aprovar", exact: true }));
  return screen.findByRole("button", { name: "Confirmar aprovação" });
}

afterEach(() => vi.restoreAllMocks());

it.each([
  { view: "lista" },
  { view: "detalhe", detailId: "a1" },
])("$view: aplica as restricoes aos dois botoes", async ({ detailId }) => {
  async function check(options, reason, allCompanies = false) {
    const api = mount({ ...options, detailId });
    if (allCompanies && !detailId) {
      fireEvent.click(await screen.findByLabelText("Ver de todas as empresas"));
    }
    const approveButton = await screen.findByRole("button", { name: "Aprovar" });
    const rejectButton = screen.getByRole("button", { name: "Rejeitar" });
    if (reason) {
      expect(screen.getByText(reason)).toBeVisible();
      const keyboard = userEvent.setup();
      for (const button of [approveButton, rejectButton]) {
        expect(button).toBeDisabled();
        expect(button).toHaveAttribute("title", reason);
        fireEvent.click(button);
      }
      for (let step = 0; step < 10; step++) {
        await keyboard.tab();
        expect(approveButton).not.toHaveFocus();
        expect(rejectButton).not.toHaveFocus();
      }
      expect(screen.queryByRole("dialog")).toBeNull();
      expect(api.decideApproval).not.toHaveBeenCalled();
    } else {
      expect(approveButton).toBeEnabled();
      expect(rejectButton).toBeEnabled();
    }
    api.unmount();
  }

  await check({ rows: [{ ...pending, requested_by: "operator", requested_by_name: "Outra pessoa" }] },
    "Você solicitou este pedido e não pode decidi-lo.");
  await check({ permissions: [read] }, "Você não pode decidir este pedido.");
  await check({ rows: [{ ...pending, company_id: "company2" }] },
    "Você só pode decidir pedidos da empresa ativa.", true);
  await check({ rows: [{ ...pending, requested_by_name: "operator" }] });
});

it.each([
  ["Nome do solicitante", "Nome do decisor"],
  [undefined, undefined],
])("exibe nomes ou IDs na fila e no detalhe (%s)", async (requestedName, decidedName) => {
  const row = { ...pending, requested_by: "abcdef12-3456", requested_by_name: requestedName };
  const requester = requestedName || "abcdef12";
  const list = mount({ rows: [row] });
  expect(await screen.findByText(requester, { selector: "td" })).toBeVisible();
  list.unmount();

  const detail = mount({ rows: [row], detailId: "a1", decide: vi.fn().mockResolvedValue({}) });
  expect(await screen.findByText(requester)).toBeVisible();
  const confirm = await open();
  detail.getApproval.mockResolvedValue({
    ...row, status: "approved", decided_by: "123456ab-cdef", decided_by_name: decidedName,
  });
  fireEvent.click(confirm);
  expect(await screen.findByText(decidedName || "123456ab")).toBeVisible();
});

it("3: recarrega a decisão real após conflito concorrente", async () => {
  const api = mount({ detailId: "a1", decide: vi.fn().mockRejectedValue({ status: 409, code: "APPROVAL_ALREADY_DECIDED" }) });
  const button = await open();
  api.getApproval.mockResolvedValue({ ...pending, status: "rejected" });
  fireEvent.click(button);
  expect(await screen.findByText("Este pedido já foi decidido por outra pessoa.")).toBeVisible();
  expect(await screen.findByText("Rejeitado")).toBeVisible();
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("4: dois envios na mesma confirmação produzem um único POST", async () => {
  let finish;
  const api = mount({ decide: vi.fn(() => new Promise((resolve) => { finish = resolve; })) });
  const confirm = await open();
  const form = confirm.closest("form");
  fireEvent.submit(form);
  fireEvent.submit(form);
  expect(api.decideApproval).toHaveBeenCalledExactlyOnceWith("a1", { decision: "approved", note: undefined });
  finish({});
  expect(await screen.findByText("Pedido aprovado.")).toBeVisible();
});

it("5, 6 e 10: filtra pendentes da empresa ativa e formata centavos com sinal", async () => {
  const api = mount({ rows: [
    { ...pending, kind: "cash_close", difference_amount_cents: -1250n },
    { ...pending, approval_id: "a2", company_id: "company2", kind: "cash_batch" },
    { ...pending, approval_id: "a3", status: "approved", kind: "payment_release" },
  ] });
  expect(await screen.findByText(/R\$\s1\.234,56/)).toBeVisible();
  expect(screen.getByText(/-R\$\s12,50/)).toBeVisible();
  expect(screen.getAllByRole("row")).toHaveLength(2);
  expect(api.listApprovals).toHaveBeenCalledWith({ status: "pending" });
  fireEvent.click(screen.getByLabelText("Ver de todas as empresas"));
  expect(screen.getAllByRole("row")).toHaveLength(3);
});

it("7: bloqueia a rota antes de buscar pedidos", () => {
  const api = mount({ permissions: [], detailId: "a1" });
  expect(screen.getByRole("alert")).toHaveTextContent("Você não tem permissão para ver aprovações financeiras.");
  expect(api.listApprovals).not.toHaveBeenCalled();
});

it("8: o Retry-After bloqueia a confirmação até expirar", async () => {
  const api = mount({ decide: vi.fn().mockRejectedValue({ status: 429, retryAfter: 1 }) });
  const confirm = await open();
  fireEvent.click(confirm);
  expect(await screen.findByText(/Muitas tentativas/)).toBeVisible();
  expect(confirm).toBeDisabled();
  fireEvent.submit(confirm.closest("form"));
  expect(api.decideApproval).toHaveBeenCalledTimes(1);
  await waitFor(() => expect(confirm).toBeEnabled(), { timeout: 2200 });
});

it("9: offline bloqueia a confirmação e não reenvia ao reconectar", async () => {
  const api = mount();
  const approveButton = await screen.findByRole("button", { name: "Aprovar" });
  const confirm = await open();
  const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
  fireEvent(window, new Event("offline"));
  expect(approveButton).toBeDisabled();
  expect(confirm).toBeDisabled();
  fireEvent.submit(confirm.closest("form"));
  online.mockReturnValue(true);
  fireEvent(window, new Event("online"));
  await waitFor(() => expect(confirm).toBeEnabled());
  expect(api.decideApproval).not.toHaveBeenCalled();
});

it("busca pedido decidido pelo link direto sem depender da lista", async () => {
  const api = mount({ detailId: "a1&titulo=t1", rows: [{ ...pending, status: "approved", subject_type: "installment" }] });
  expect(await screen.findByText("Aprovado")).toBeVisible();
  expect(screen.getByRole("link", { name: "Voltar ao título" })).toHaveAttribute("href", "#/m/financeiro/parcelas?id=t1");
  expect(api.getApproval).toHaveBeenCalledWith("a1", expect.anything());
  expect(api.listApprovals).not.toHaveBeenCalled();
});

it("trata COMPANY_NOT_ALLOWED retornado pelo servidor", async () => {
  const api = mount({ decide: vi.fn().mockRejectedValue({ status: 403, code: "COMPANY_NOT_ALLOWED" }) });
  fireEvent.click(await open());
  expect(await screen.findByText("Você só pode decidir pedidos da empresa ativa.")).toBeVisible();
  expect(api.decideApproval).toHaveBeenCalledTimes(1);
});

describe.each([
  { view: "lista" },
  { view: "detalhe", detailId: "a1" },
])("foco ao fechar a confirmação na tela de $view", ({ detailId }) => {
  it("devolve o foco ao título enquanto o refetch bloqueia o botão de origem", async () => {
    const api = mount({ detailId, decide: vi.fn().mockResolvedValue({}) });
    const trigger = await screen.findByRole("button", { name: "Aprovar" });
    const heading = screen.getByRole("heading", { level: 2 });
    const confirm = await open();
    let finishRefetch;
    const readApproval = detailId ? api.getApproval : api.listApprovals;
    readApproval.mockImplementation(() => new Promise((resolve) => {
      finishRefetch = resolve;
    }));

    try {
      fireEvent.click(confirm);
      await waitFor(() => expect(readApproval).toHaveBeenCalledTimes(2));
      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
      expect(trigger).toBeDisabled();
      await waitFor(() => expect(heading).toHaveFocus());
    } finally {
      const approved = { ...pending, status: "approved" };
      finishRefetch?.(detailId ? approved : [approved]);
    }
  });

  it("ao cancelar, devolve o foco ao botão de origem habilitado", async () => {
    const api = mount({ detailId });
    const trigger = await screen.findByRole("button", { name: "Aprovar" });
    await open();

    fireEvent.click(screen.getByRole("button", { name: "Cancelar" }));

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(trigger).toBeEnabled();
    await waitFor(() => expect(trigger).toHaveFocus());
    expect(api.decideApproval).not.toHaveBeenCalled();
  });
});

it("orienta a conclusão do caixa depois da aprovação", async () => {
  mount({ permissions: [read, "finance:approve_cash"], rows: [{ ...pending, kind: "cash_close" }], detailId: "a1" });
  await open();
  expect(screen.getByRole("dialog")).toHaveTextContent(
    "A sessão continua aberta. Após a aprovação, quem abriu a sessão conclui o fechamento no Caixa.",
  );
  expect(screen.getByRole("dialog")).not.toHaveTextContent("A baixa deverá ser repetida manualmente.");
});

it.each([
  [[{ id: "raw-bank-account-id", name: "Conta operacional", status: "inactive" }], "Conta operacional"],
  [[], "Conta indisponível"],
])("#274 mostra a conta do pedido no detalhe com nome ou fallback", async (items, label) => {
  const listBankAccounts = vi.fn().mockResolvedValue({ items, next_offset: null });
  mount({ rows: [{ ...pending, bank_account_id: "raw-bank-account-id" }], detailId: "a1", listBankAccounts });
  expect(await screen.findByText(label)).toBeVisible();
  expect(screen.getByText("Conta bancária")).toBeVisible();
  expect(screen.queryByText("raw-bank-account-id")).toBeNull();
  expect(listBankAccounts).toHaveBeenCalledWith({ company_id: pending.company_id, limit: 100, offset: 0 }, expect.anything());
});

it("exibe snapshot da aprovação e bloqueia a decisão com autoria indeterminada", async () => {
  const api = mount({
    detailId: "a1", permissions: [read, "finance:approve_cash"],
    rows: [{ ...pending, kind: "cash_close", subject_id: "uuid-bruto", requested_by_name: "Nome pessoal",
      tolerance_applied_cents: 0n, tolerance_applied_level: "none", actionable: false,
      blocked_reason: "CASH_CLOSE_AUTHOR_INDETERMINATE" }],
  });
  expect(await screen.findByText(/0,00.*Sem regra vigente/)).toBeVisible();
  expect(screen.getByText(/aprovação está suspensa/)).toBeVisible();
  expect(screen.getByRole("button", { name: "Aprovar" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Rejeitar" })).toBeDisabled();
  expect(screen.queryByText("uuid-bruto")).toBeNull();
  expect(screen.queryByText("Nome pessoal")).toBeNull();
  expect(api.decideApproval).not.toHaveBeenCalled();
});

it("404 no detalhe é opaco, mesmo se o pedido estiver na lista simulada", async () => {
  const api = mount({ detailId: "a1", extra: {
    getApproval: vi.fn().mockRejectedValue({ status: 404, message: "referência interna" }),
  } });
  const alert = await screen.findByRole("alert");
  expect(alert).toHaveTextContent(/pedido.*(encontrado|disponível)/i);
  expect(alert).not.toHaveTextContent("referência interna");
  expect(screen.queryByRole("button", { name: "Aprovar" })).toBeNull();
  expect(api.listApprovals).not.toHaveBeenCalled();
});

it.each([200, 404])("reabrir pedido pendente em cache exige GET e aplica a resposta %s", async (status) => {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: 30_000, refetchOnWindowFocus: false } } });
  const detail = { ...pending, kind: "cash_batch", subject_id: "lote" };
  const options = { detailId: detail.approval_id, detail, client, permissions: [read, "finance:approve_cash_batch"] };
  const first = mount(options);
  await waitFor(() => expect(screen.getByRole("button", { name: "Aprovar" })).toBeEnabled());
  first.unmount();

  const response = Promise.withResolvers();
  const getApproval = vi.fn(() => response.promise);
  const second = mount({ ...options, extra: { getApproval } });
  await waitFor(() => expect(getApproval).toHaveBeenCalledExactlyOnceWith("a1", expect.anything()));
  for (const name of ["Aprovar", "Rejeitar"]) {
    const button = screen.getByRole("button", { name });
    expect(button).toBeDisabled();
    fireEvent.click(button);
  }
  expect(screen.queryByRole("dialog")).toBeNull();

  await act(async () => {
    if (status === 404) response.reject({ status, message: "referência interna" });
    else response.resolve({ ...detail, status: "rejected", decided_by: "outro-decisor" });
  });
  if (status === 404) {
    expect(await screen.findByRole("alert")).toHaveTextContent(/^Pedido de aprovação não encontrado\.$/);
    expect(screen.queryByRole("link", { name: /recompor/ })).toBeNull();
  } else {
    expect(await screen.findByText("Rejeitado")).toBeVisible();
    expect(screen.getByRole("link", { name: /recompor/ })).toHaveAttribute(
      "href", "#/m/financeiro/caixa?id=batch:lote&rejeicao=a1",
    );
  }
  expect(screen.queryByRole("button", { name: "Aprovar" })).toBeNull();
  expect(second.listApprovals).not.toHaveBeenCalled();
  expect(second.decideApproval).not.toHaveBeenCalled();
});
