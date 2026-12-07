import { afterEach, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/preact-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/preact";
import { ApprovalQueue } from "@/modules/financeiro/ApprovalQueue";

const read = "finance:read";
const approve = "finance:approve_payment";
const pending = {
  approval_id: "a1", company_id: "company", requested_by: "requester",
  kind: "payment_release", status: "pending", amount_cents: 123456n,
  requested_at: "2026-12-06T00:00:00Z",
};

function mount({ permissions = [read, approve], rows = [pending], detailId, decide } = {}) {
  const user = { id: "operator", companyId: "company", effectivePermissions: permissions };
  const claims = btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId }));
  const session = { currentUser: () => user, getAccessToken: () => "header." + claims + ".signature" };
  const api = { listApprovals: vi.fn().mockResolvedValue(rows), decideApproval: decide || vi.fn() };
  render(<QueryClientProvider client={new QueryClient()}>
    <ApprovalQueue ctx={{ session, clientAPI: api }} detailId={detailId} />
  </QueryClientProvider>);
  return api;
}

async function open() {
  fireEvent.click(await screen.findByRole("button", { name: "Aprovar", exact: true }));
  return screen.findByRole("button", { name: "Confirmar aprovação" });
}

afterEach(() => vi.restoreAllMocks());

it("1: exibe a fila em modo de leitura", async () => {
  mount({ permissions: [read] });
  expect(await screen.findByRole("cell", { name: "Baixa a pagar" })).toBeVisible();
  expect(screen.queryByRole("button", { name: /Aprovar|Rejeitar/ })).toBeNull();
});

it("2: mantém a explicação da autoaprovação acessível", async () => {
  const api = mount({ rows: [{ ...pending, requested_by: "operator" }] });
  const button = await screen.findByRole("button", { name: "Aprovar" });
  expect(button).toHaveAttribute("aria-disabled", "true");
  expect(button).toHaveAttribute("title", "Você solicitou este pedido e não pode decidi-lo.");
  fireEvent.click(button);
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(api.decideApproval).not.toHaveBeenCalled();
});

it("3: recarrega a decisão real após conflito concorrente", async () => {
  const api = mount({ detailId: "a1", decide: vi.fn().mockRejectedValue({ status: 409, code: "APPROVAL_ALREADY_DECIDED" }) });
  const button = await open();
  api.listApprovals.mockResolvedValue([{ ...pending, status: "rejected" }]);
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
  const confirm = await open();
  const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
  fireEvent(window, new Event("offline"));
  expect(confirm).toBeDisabled();
  fireEvent.submit(confirm.closest("form"));
  online.mockReturnValue(true);
  fireEvent(window, new Event("online"));
  await waitFor(() => expect(confirm).toBeEnabled());
  expect(api.decideApproval).not.toHaveBeenCalled();
});

it("busca todos os status pelo link direto, inclusive pedidos decididos", async () => {
  const api = mount({ detailId: "a1&titulo=t1", rows: [{ ...pending, status: "approved", subject_type: "installment" }] });
  expect(await screen.findByText("Aprovado")).toBeVisible();
  expect(screen.getByRole("link", { name: "Voltar ao título" })).toHaveAttribute("href", "#/m/financeiro/parcelas?id=t1");
  expect(api.listApprovals).toHaveBeenCalledWith({ status: undefined });
});

it("trata COMPANY_NOT_ALLOWED retornado pelo servidor", async () => {
  const api = mount({ decide: vi.fn().mockRejectedValue({ status: 403, code: "COMPANY_NOT_ALLOWED" }) });
  fireEvent.click(await open());
  expect(await screen.findByText("Você só pode decidir pedidos da empresa ativa.")).toBeVisible();
  expect(api.decideApproval).toHaveBeenCalledTimes(1);
});
