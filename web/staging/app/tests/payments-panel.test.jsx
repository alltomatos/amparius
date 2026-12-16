import { fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import { onlineManager } from "@tanstack/preact-query";
import { beforeAll, beforeEach, expect, it, vi } from "vitest";
import PaymentsPanel from "../src/modules/financeiro/PaymentsPanel.jsx";
import { financeCashSessionKey, financeTitlesKey, getQueryClient } from "../src/tenant/query.js";
import { Language, translator } from "../src/i18n.js";
import pt from "../src/locales/finance.pt-BR.json";
import { formatCents } from "../src/modules/financeiro/format.js";
import es from "../src/locales/finance.es-419.json";

const row = {
  id: "payment-a", party_name: "Fornecedor A", amount_cents: 100n,
  method: "pix", direction: "payable", paid_at: "2026-12-05T03:00:00Z",
};

function fixture() {
  const user = { id: "user", companyId: "a", financeCompanyIds: ["a", "b"], effectivePermissions: ["finance:read"] };
  const listPayments = vi.fn().mockResolvedValue({ items: [], nextCursor: null });
  const getPayment = vi.fn().mockResolvedValue(row);
  const ctx = {
    session: {
      currentUser: () => user,
      getAccessToken: () => "." + btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId })) + ".",
    },
    clientAPI: { listPayments, getPayment },
  };
  return { ctx, user, listPayments, getPayment };
}
function deferred() {
  let resolve;
  let reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}
beforeAll(() => import("../src/modules/financeiro/PaymentReversalDialog.jsx"));
beforeEach(() => getQueryClient().clear());

it("appends cursor pages, sends civil filters and resets pagination on company change", async () => {
  const { ctx, user, listPayments } = fixture();
  listPayments.mockResolvedValueOnce({ items: [row], nextCursor: "opaque" })
    .mockResolvedValueOnce({ items: [{ ...row, id: "payment-b", party_name: "Fornecedor B" }], nextCursor: null });
  const { rerender } = render(<PaymentsPanel ctx={ctx} />);
  expect(await screen.findByText("Fornecedor A")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "Carregar mais" }));
  expect(await screen.findByText("Fornecedor B")).toBeTruthy();
  expect(screen.getByText("Fornecedor A")).toBeTruthy();
  expect(listPayments.mock.calls[1][0]).toEqual({ cursor: "opaque" });
  fireEvent.change(screen.getByLabelText("Data inicial"), { target: { value: "2026-12-05" } });
  fireEvent.change(screen.getByLabelText("Empresa"), { target: { value: "b" } });
  fireEvent.click(screen.getByRole("button", { name: "Aplicar filtros" }));
  await waitFor(() => expect(listPayments.mock.calls[2][0]).toEqual({ paid_from: "2026-12-05", company_id: "b", cursor: null }));
  user.companyId = "b";
  rerender(<PaymentsPanel ctx={ctx} />);
  expect(await screen.findByText("Nenhum pagamento encontrado.")).toBeTruthy();
  expect(listPayments.mock.calls[3][0]).toEqual({ cursor: null });
  expect(screen.queryByText("Fornecedor A")).toBeNull();
});

it("provides a keyboard-focusable detail link, focuses the heading and restores the link", async () => {
  const { ctx, listPayments, getPayment } = fixture();
  listPayments.mockResolvedValue({ items: [row] });
  getPayment.mockResolvedValue({ ...row, title_id: "title-a", settlement_id: "settlement-a", interest_paid_cents: 12n });
  const { rerender } = render(<PaymentsPanel ctx={ctx} />);
  const link = await screen.findByRole("link", { name: /Ver pagamento/ });
  link.focus();
  expect(document.activeElement).toBe(link);
  expect(link.getAttribute("href")).toContain("?id=" + row.id);
  fireEvent.click(link);
  rerender(<PaymentsPanel ctx={ctx} detailId={row.id} />);
  expect(document.activeElement).toBe(screen.getByRole("heading", { name: "Detalhe do pagamento" }));
  expect(await screen.findByText("title-a")).toBeTruthy();
  expect(screen.getByText("Juros pagos")).toBeTruthy();
  rerender(<PaymentsPanel ctx={ctx} />);
  expect(document.activeElement).toBe(link);
  window.history.replaceState(null, "", window.location.pathname);
});

it.each([
  [401, "Sessão expirada."],
  [403, "Sem permissão para consultar pagamentos."],
  [404, "Pagamento não encontrado."],
  [503, "Consulta temporariamente indisponível."],
])("renders HTTP %s as a distinct state", async (status, message) => {
  const { ctx, getPayment } = fixture();
  getPayment.mockRejectedValue({ status });
  render(<PaymentsPanel ctx={ctx} detailId={row.id} />);
  expect(screen.getByRole("status").getAttribute("aria-busy")).toBe("true");
  expect((await screen.findByRole("alert")).textContent).toBe(message);
});

it("freezes the payment translation debt and renders pt-BR fallback in es-419", async () => {
  const keys = Object.keys(pt).filter((key) => key.startsWith("finance.payments."));
  expect(keys.filter((key) => !key.startsWith("finance.payments.reverse."))).toHaveLength(77);
  expect(keys.filter((key) => key.startsWith("finance.payments.reverse."))).toHaveLength(36);
  expect(Object.keys(es).filter((key) => key.startsWith("finance.payments."))).toEqual([]);
  for (const key of keys) expect(translator(pt, es)(key)).toBe(pt[key]);
  const { ctx } = fixture();
  render(<Language.Provider value={{ locale: "es-419", messages: es }}><PaymentsPanel ctx={ctx} /></Language.Provider>);
  expect(await screen.findByText("Nenhum pagamento encontrado.")).toBeTruthy();
});

it("announces offline while the read is paused", async () => {
  const { ctx, listPayments } = fixture();
  onlineManager.setOnline(false);
  const view = render(<PaymentsPanel ctx={ctx} />);
  try {
    expect(await screen.findByText("Sem conexão.")).toBeTruthy();
    expect(listPayments).not.toHaveBeenCalled();
  } finally {
    view.unmount();
    onlineManager.setOnline(true);
  }
});

async function openReversal(reversePayment = vi.fn(), { payment, title, installments, readError } = {}) {
  const { ctx, user, getPayment } = fixture();
  user.effectivePermissions.push("finance:reverse_payment");
  ctx.clientAPI.reversePayment = reversePayment;
  if (payment) getPayment.mockResolvedValue({ ...row, ...payment });
  ctx.clientAPI.getTitle = readError ? vi.fn().mockRejectedValue(readError) : vi.fn().mockResolvedValue(title);
  ctx.clientAPI.listTitleInstallments = vi.fn().mockResolvedValue(installments);
  render(<PaymentsPanel ctx={ctx} detailId={row.id} />);
  const trigger = await screen.findByRole("button", { name: "Estornar baixa" });
  trigger.focus();
  fireEvent.click(trigger);
  const dialog = await screen.findByRole("dialog");
  const reason = screen.getByLabelText("Motivo do estorno");
  const note = screen.getByLabelText(/Nota opcional/);
  const confirm = screen.getByRole("button", { name: "Confirmar estorno" });
  return { trigger, dialog, reason, note, confirm, getPayment };
}

it("omits reversal for finance:write alone", async () => {
  const { ctx, user } = fixture();
  user.effectivePermissions.push("finance:write");
  render(<PaymentsPanel ctx={ctx} detailId={row.id} />);
  await screen.findByText("Fornecedor A");
  expect(screen.queryByRole("button", { name: "Estornar baixa" })).toBeNull();
});

it("requires the reason, counts Unicode runes, and closes with Escape", async () => {
  const { trigger, dialog, reason, note, confirm } = await openReversal();
  expect(confirm.disabled).toBe(true);
  fireEvent.change(reason, { target: { value: "duplicidade" } });
  fireEvent.input(note, { target: { value: "🌸".repeat(501) } });
  expect(confirm.disabled).toBe(true);
  expect(screen.getByRole("alert").textContent).toContain("500");
  fireEvent.input(note, { target: { value: "🌸".repeat(500) } });
  expect(confirm.disabled).toBe(false);
  fireEvent.keyDown(dialog, { key: "Escape" });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await waitFor(() => expect(document.activeElement).toBe(trigger));
});

it("blocks duplicate submits, preserves the key on 503 and rotates after editing", async () => {
  let reject;
  const reverse = vi.fn()
    .mockImplementationOnce(() => new Promise((_, fail) => { reject = fail; }))
    .mockRejectedValueOnce(new TypeError("network"))
    .mockRejectedValueOnce({ status: 409, code: "REVERSAL_NOT_LATEST", message: "raw" });
  const { reason, note, confirm } = await openReversal(reverse);
  fireEvent.change(reason, { target: { value: "duplicidade" } });
  fireEvent.click(confirm);
  fireEvent.submit(confirm.form);
  expect(reverse).toHaveBeenCalledTimes(1);
  reject({ status: 503, code: "FINANCE_SCOPE_UNAVAILABLE" });
  expect((await screen.findByRole("alert")).textContent).toContain("escopo financeiro");
  fireEvent.click(confirm);
  await screen.findByText(/Não foi possível confirmar/);
  expect(reverse.mock.calls[1]).toEqual(reverse.mock.calls[0]);
  fireEvent.input(note, { target: { value: "Correção" } });
  fireEvent.click(confirm);
  expect((await screen.findByRole("alert")).textContent).toContain("baixa mais recente");
  expect(reverse.mock.calls[2][1]).toEqual({ reason_code: "duplicidade", note: "Correção" });
  expect(reverse.mock.calls[2][2]).not.toBe(reverse.mock.calls[0][2]);
});

it("blocks offline submission and refreshes the detail on success", async () => {
  const reversal = { reason_code: "duplicidade", reversed_at: "2026-12-15T02:00:00Z" };
  const reverse = vi.fn().mockResolvedValue(reversal);
  const { reason, confirm, getPayment } = await openReversal(reverse);
  getPayment.mockResolvedValue({ ...row, reversed: true, reversal });
  fireEvent.change(reason, { target: { value: "duplicidade" } });
  const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
  try {
    fireEvent(window, new Event("offline"));
    expect(confirm.disabled).toBe(true);
    fireEvent.submit(confirm.form);
    expect(reverse).not.toHaveBeenCalled();
    online.mockReturnValue(true);
    fireEvent(window, new Event("online"));
    fireEvent.click(confirm);
    await screen.findByText("Estornado");
    expect(screen.getByText("14/12/2026, 23:00")).toBeTruthy();
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(getPayment).toHaveBeenCalledTimes(2);
  } finally {
    online.mockRestore();
  }
});

it.each([
  [400, "VALIDATION_ERROR"], [401, "401"], [403, "403"],
  [404, "FINANCE_REFERENCE_NOT_FOUND"], [409, "REVERSAL_ALREADY_EXISTS"],
  [409, "REVERSAL_CASH_SESSION_IN_BATCH"], [409, "IDEMPOTENCY_CONFLICT"],
  [409, "FINANCE_CONFLICT"], [503, "FINANCE_UNAVAILABLE"],
])("translates reversal HTTP %s (%s)", async (status, code) => {
  const reverse = vi.fn().mockRejectedValue({ status, code, message: "raw server detail" });
  const { reason, confirm } = await openReversal(reverse);
  fireEvent.change(reason, { target: { value: "outro" } });
  fireEvent.click(confirm);
  expect((await screen.findByRole("alert")).textContent).toBe(pt["finance.payments.reverse." + code]);
});

it.each([
  ["integral", 10000n, 0n, 0n, "paid", 10000n, "Em aberto"],
  ["parcial", 3000n, 0n, 4000n, "partially_paid", 7000n, "Parcial"],
  ["quitação com desconto", 8000n, 2000n, 0n, "paid", 10000n, "Em aberto"],
])("projects title and installment balances and statuses for %s", async (_, paid, discount, balance, status, after, installmentStatus) => {
  const payment = {
    title_id: "title-a", installment_id: "installment-a", settlement_id: "settlement-a",
    principal_paid_cents: paid, principal_written_off_cents: discount,
  };
  const other = paid === 10000n
    ? { id: "installment-b", status: "open", amount_cents: 2000n, balance_cents: 2000n }
    : { id: "installment-b", status: "paid", amount_cents: 2000n, balance_cents: 0n };
  const reverse = vi.fn();
  await openReversal(reverse, {
    payment,
    title: { id: "title-a", balance_cents: balance + other.balance_cents, amount_cents: 12000n },
    installments: [{ id: payment.installment_id, amount_cents: 10000n, balance_cents: balance, status }, other],
  });
  const projection = within(await screen.findByLabelText("Estimativa após o estorno"));
  const value = (caption) => projection.getByText(caption).nextElementSibling.textContent;
  expect(value("Saldo estimado do título após o estorno")).toBe(formatCents(after + other.balance_cents));
  expect(value("Saldo estimado da parcela após o estorno")).toBe(formatCents(after));
  expect(value("Situação estimada do título após o estorno")).toBe(paid === 10000n ? "Em aberto" : "Parcial");
  expect(value("Situação estimada da parcela após o estorno")).toBe(installmentStatus);
  expect(reverse).not.toHaveBeenCalled();
});

it("shows unavailable projection if the settlement composition is incomplete", async () => {
  const { reason, confirm } = await openReversal(vi.fn(), {
    payment: { title_id: "title-a", installment_id: "installment-a", settlement_id: "s", principal_paid_cents: 1n },
    title: { id: "title-a", balance_cents: 0n },
    installments: [{ id: "installment-a", amount_cents: 100n, balance_cents: 0n, status: "paid" }],
  });
  await screen.findByText(/Estimativa de saldo e situação indisponível/);
  expect(screen.queryByText("Principal a restaurar")).toBeNull();
  expect(screen.queryByLabelText("Estimativa após o estorno")).toBeNull();
  fireEvent.change(reason, { target: { value: "outro" } });
  expect(confirm.disabled).toBe(false);
});

it.each([100n, 0n])("omits the projection when a paid installment of %s cents is outside the 100 returned", async (hiddenAmount) => {
  // 101 parcelas: a última está paga (saldo 0) e fica fora das 100 devolvidas.
  const installments = Array.from({ length: 100 }, (_, index) => ({
    id: index === 0 ? "installment-a" : `installment-${index}`,
    amount_cents: 100n, balance_cents: index === 0 ? 0n : 100n, status: index === 0 ? "paid" : "open",
  }));
  await openReversal(vi.fn(), {
    payment: {
      title_id: "title-a", installment_id: "installment-a", settlement_id: "settlement-a",
      principal_paid_cents: 100n, principal_written_off_cents: 0n,
    },
    title: { id: "title-a", amount_cents: 10000n + hiddenAmount, balance_cents: 9900n },
    installments,
  });
  await screen.findByText(/Estimativa de saldo e situação indisponível/);
  expect(screen.queryByLabelText("Estimativa após o estorno")).toBeNull();
  expect(screen.queryByText("Em aberto")).toBeNull();
});

it.each(["open", "closed"])("refreshes scoped tabs after 201 and preserves a %s cash snapshot when applicable", async (status) => {
  const client = getQueryClient();
  const general = financeTitlesKey({ tenantId: "a", userId: "user", direction: "all", status: "all", pageIndex: 0, pageSize: 25 });
  const otherCompany = financeTitlesKey({ tenantId: "b", userId: "user", direction: "all", status: "all", pageIndex: 0, pageSize: 25 });
  const title = ["finance-title-detail", "tenant", "a", "user", "title-a", "installments"];
  const payables = ["finance", "titles", "tenant", "user", "payable", "open"];
  const receivables = ["finance", "titles", "tenant", "user", "receivable", "open"];
  const cash = financeCashSessionKey({ tenantId: "a", userId: "user", sessionId: "cash-a" });
  const otherCash = financeCashSessionKey({ tenantId: "a", userId: "user", sessionId: "cash-b" });
  for (const key of [general, otherCompany, title, payables, receivables]) client.setQueryData(key, "old");
  const snapshot = { status, expectedAmountCents: 12000n, countedAmountCents: 11800n };
  client.setQueryData(cash, snapshot);
  client.setQueryData(otherCash, { status: "open" });
  const reversal = { reason_code: "duplicidade", reversed_at: "2026-12-15T02:00:00Z" };
  const { reason, confirm, getPayment } = await openReversal(vi.fn().mockResolvedValue(reversal), {
    payment: { title_id: "title-a", cash_session_id: "cash-a" },
  });
  getPayment.mockResolvedValue({ ...row, reversed: true, reversal });
  fireEvent.change(reason, { target: { value: "duplicidade" } });
  fireEvent.click(confirm);
  await screen.findByText("Estornado");
  for (const key of [general, title, payables]) expect(client.getQueryState(key).isInvalidated).toBe(true);
  for (const key of [otherCompany, receivables, otherCash]) expect(client.getQueryState(key).isInvalidated).toBe(false);
  expect(client.getQueryState(cash).isInvalidated).toBe(status === "open");
  // A leitura seguinte da aba respeita o estado de invalidação, mesmo com staleTime de 30 s.
  const reloadCash = vi.fn().mockResolvedValue({ status, expectedAmountCents: 10000n });
  const reopened = await client.fetchQuery({ queryKey: cash, queryFn: reloadCash, staleTime: 30000 });
  expect(reopened).toEqual(status === "open" ? { status, expectedAmountCents: 10000n } : snapshot);
  expect(reloadCash).toHaveBeenCalledTimes(status === "open" ? 1 : 0);
  const reloadParcelas = vi.fn().mockResolvedValue("updated");
  expect(await client.fetchQuery({ queryKey: general, queryFn: reloadParcelas, staleTime: 30000 })).toBe("updated");
});

it("allows an explicit confirmation after the estimate read fails", async () => {
  const reverse = vi.fn().mockRejectedValue({ status: 409, code: "FINANCE_CONFLICT" });
  const { reason, confirm } = await openReversal(reverse, {
    payment: { title_id: "title-a", installment_id: "installment-a", principal_amount_cents: 100n },
    readError: { status: 503 },
  });
  await screen.findByText(/Estimativa de saldo e situação indisponível/);
  expect(screen.queryByLabelText("Estimativa após o estorno")).toBeNull();
  fireEvent.change(reason, { target: { value: "outro" } });
  fireEvent.click(confirm);
  expect((await screen.findByRole("alert")).textContent).toContain("situação da baixa mudou");
  expect(reverse).toHaveBeenCalledTimes(1);
});

it("exports applied filters once and only offers a download after completion", async () => {
  const { ctx } = fixture();
  let finish;
  ctx.clientAPI.exportPayments = vi.fn(() => new Promise((resolve) => { finish = resolve; }));
  const create = vi.spyOn(URL, "createObjectURL").mockReturnValue("blob:csv");
  const click = vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => {});
  const revoke = vi.spyOn(URL, "revokeObjectURL").mockImplementation(() => {});
  try {
    render(<PaymentsPanel ctx={ctx} />);
    expect(screen.getByText(/Pagamentos no escopo financeiro autorizado da sess/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Empresa"), { target: { value: "b" } });
    fireEvent.click(screen.getByRole("button", { name: "Aplicar filtros" }));
    const button = screen.getByRole("button", { name: "Exportar CSV" });
    button.focus();
    fireEvent.click(button);
    fireEvent.click(button);
    expect(ctx.clientAPI.exportPayments).toHaveBeenCalledTimes(1);
    expect(ctx.clientAPI.exportPayments.mock.calls[0][0]).toEqual({ company_id: "b" });
    expect(click).not.toHaveBeenCalled();
    expect(screen.getByText(/Escopo solicitado: Empresa: b/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Empresa"), { target: { value: "a" } });
    fireEvent.click(screen.getByRole("button", { name: "Aplicar filtros" }));
    expect(screen.getByText(/Escopo da próxima exportação: Empresa: a/)).toBeTruthy();
    finish({
      blob: new Blob(["csv"]),
      filename: "pagamentos-2026-12-15.csv",
      generatedAt: "2026-12-16T01:00:00.123Z",
    });
    await screen.findByText(/CSV recebido/);
    expect(screen.getByText(/Escopo solicitado: Empresa: b/)).toBeTruthy();
    expect(screen.getByText("Data-base (São Paulo): 15/12/2026")).toBeTruthy();
    expect(click).toHaveBeenCalledTimes(1);
    expect(document.activeElement).toBe(button);
  } finally {
    create.mockRestore();
    click.mockRestore();
    revoke.mockRestore();
  }
});

it.each([
  [{ status: 400 }, "Filtros inválidos para exportar CSV."],
  [{ status: 401 }, "Sessão expirada."],
  [{ status: 403 }, "Sem permissão para exportar pagamentos neste escopo."],
  [{ status: 404 }, "Exportação de pagamentos não encontrada."],
  [{ status: 503 }, "Exportação temporariamente indisponível."],
  [{ code: "DOWNLOAD_INTERRUPTED" }, /arquivo, ele pode estar incompleto/],
])("announces export failure %j without success", async (error, message) => {
  const { ctx } = fixture();
  ctx.clientAPI.exportPayments = vi.fn().mockRejectedValue(error);
  render(<PaymentsPanel ctx={ctx} />);
  fireEvent.click(screen.getByRole("button", { name: "Exportar CSV" }));
  expect((await screen.findByText(message)).closest("[role]")).toHaveAttribute("role", "alert");
  expect(screen.queryByText(/CSV recebido/)).toBeNull();
});

it("labels the company filter with name and masked CNPJ while sending the company UUID", async () => {
  const { ctx, user, listPayments } = fixture();
  user.effectivePermissions.push("context:read");
  ctx.clientAPI.listCompanies = vi.fn()
    .mockResolvedValueOnce({ items: [{ id: "a", legalName: "Empresa Matriz", cnpj: "**************0001" }], nextCursor: "next" })
    .mockResolvedValueOnce({ items: [{ id: "b", legalName: "Empresa Filial", cnpj: "**************0002" }], nextCursor: null });
  render(<PaymentsPanel ctx={ctx} />);
  const select = screen.getByLabelText("Empresa");
  const option = await within(select).findByRole("option", { name: "Empresa Filial · **************0002" });
  expect(option.value).toBe("b");
  expect(within(select).getByRole("option", { name: "Empresa Matriz · **************0001" }).value).toBe("a");
  expect(ctx.clientAPI.listCompanies).toHaveBeenCalledWith({ cursor: undefined });
  expect(ctx.clientAPI.listCompanies).toHaveBeenCalledWith({ cursor: "next" });
  fireEvent.change(select, { target: { value: "b" } });
  fireEvent.click(screen.getByRole("button", { name: "Aplicar filtros" }));
  await waitFor(() => expect(listPayments).toHaveBeenLastCalledWith(
    expect.objectContaining({ company_id: "b", cursor: null }), expect.anything()));
});

it("does not render UUID options while company labels load, then shows name and masked CNPJ", async () => {
  const { ctx, user } = fixture();
  user.effectivePermissions.push("context:read");
  const pending = deferred();
  ctx.clientAPI.listCompanies = vi.fn().mockReturnValueOnce(pending.promise);
  render(<PaymentsPanel ctx={ctx} />);
  const select = screen.getByLabelText("Empresa");
  expect(select.disabled).toBe(true);
  expect(select.getAttribute("aria-busy")).toBe("true");
  expect(within(select).getAllByRole("option").map((option) => [option.value, option.textContent]))
    .toEqual([["", "Carregando empresas…"]]);
  expect(ctx.clientAPI.listCompanies).toHaveBeenCalledWith({ cursor: undefined });
  pending.resolve({
    items: [
      { id: "a", legalName: "Empresa Matriz", cnpj: "**************0001" },
      { id: "b", legalName: "Empresa Filial", cnpj: "**************0002" },
    ],
    nextCursor: null,
  });
  await waitFor(() => expect(select.disabled).toBe(false));
  expect(within(select).getByRole("option", { name: "Empresa Matriz · **************0001" }).value).toBe("a");
  expect(within(select).getByRole("option", { name: "Empresa Filial · **************0002" }).value).toBe("b");
});

it("keeps resolved labels during a background refetch without flashing UUIDs", async () => {
  const { ctx, user } = fixture();
  user.effectivePermissions.push("context:read");
  const refetch = deferred();
  ctx.clientAPI.listCompanies = vi.fn()
    .mockResolvedValueOnce({
      items: [
        { id: "a", legalName: "Empresa Matriz", cnpj: "**************0001" },
        { id: "b", legalName: "Empresa Filial", cnpj: "**************0002" },
      ],
      nextCursor: null,
    })
    .mockReturnValueOnce(refetch.promise);
  render(<PaymentsPanel ctx={ctx} />);
  const select = screen.getByLabelText("Empresa");
  await within(select).findByRole("option", { name: "Empresa Filial · **************0002" });
  void getQueryClient().invalidateQueries({ queryKey: ["finance", "company-labels"] });
  await waitFor(() => expect(ctx.clientAPI.listCompanies).toHaveBeenCalledTimes(2));
  expect(select.disabled).toBe(false);
  expect(within(select).getByRole("option", { name: "Empresa Matriz · **************0001" }).value).toBe("a");
  expect(within(select).getByRole("option", { name: "Empresa Filial · **************0002" }).value).toBe("b");
  refetch.resolve({
    items: [
      { id: "a", legalName: "Empresa Matriz", cnpj: "**************0001" },
      { id: "b", legalName: "Empresa Filial", cnpj: "**************0002" },
    ],
    nextCursor: null,
  });
  await waitFor(() => expect(within(select).getByRole("option", { name: "Empresa Filial · **************0002" })).toBeTruthy());
});

it("shows loading instead of the new UUID after a company scope switch with cold label cache", async () => {
  const { ctx, user } = fixture();
  user.effectivePermissions.push("context:read");
  const second = deferred();
  ctx.clientAPI.listCompanies = vi.fn()
    .mockResolvedValueOnce({
      items: [
        { id: "a", legalName: "Empresa Matriz", cnpj: "**************0001" },
        { id: "b", legalName: "Empresa Filial", cnpj: "**************0002" },
      ],
      nextCursor: null,
    })
    .mockReturnValueOnce(second.promise);
  const { rerender } = render(<PaymentsPanel ctx={ctx} />);
  await within(screen.getByLabelText("Empresa")).findByRole("option", { name: "Empresa Matriz · **************0001" });
  user.companyId = "b";
  rerender(<PaymentsPanel ctx={ctx} />);
  const select = screen.getByLabelText("Empresa");
  expect(select.disabled).toBe(true);
  expect(within(select).getAllByRole("option").map((option) => [option.value, option.textContent]))
    .toEqual([["", "Carregando empresas…"]]);
  second.resolve({
    items: [
      { id: "a", legalName: "Empresa Matriz", cnpj: "**************0001" },
      { id: "b", legalName: "Empresa Filial", cnpj: "**************0002" },
    ],
    nextCursor: null,
  });
  await waitFor(() => expect(select.disabled).toBe(false));
  expect(within(select).getByRole("option", { name: "Empresa Filial · **************0002" }).value).toBe("b");
});

it.each([
  ["403", { status: 403, code: "PERMISSION_DENIED" }],
  ["network", new Error("offline")],
])("keeps the UUID fallback when listCompanies fails (%s)", async (_label, error) => {
  const { ctx, user, listPayments } = fixture();
  user.effectivePermissions.push("context:read");
  ctx.clientAPI.listCompanies = vi.fn().mockRejectedValue(error);
  render(<PaymentsPanel ctx={ctx} />);
  const select = screen.getByLabelText("Empresa");
  expect(select.disabled).toBe(true);
  const fallback = await within(select).findByRole("option", { name: "b" });
  expect(fallback.value).toBe("b");
  expect(select.disabled).toBe(false);
  expect(ctx.clientAPI.listCompanies).toHaveBeenCalled();
  fireEvent.change(select, { target: { value: "b" } });
  fireEvent.click(screen.getByRole("button", { name: "Aplicar filtros" }));
  await waitFor(() => expect(listPayments).toHaveBeenLastCalledWith(
    expect.objectContaining({ company_id: "b", cursor: null }), expect.anything()));
});

it("keeps the UUID fallback without reading companies when context:read is missing", async () => {
  const { ctx } = fixture();
  ctx.clientAPI.listCompanies = vi.fn();
  render(<PaymentsPanel ctx={ctx} />);
  const select = screen.getByLabelText("Empresa");
  expect(within(select).getByRole("option", { name: "b" }).value).toBe("b");
  await screen.findByText("Nenhum pagamento encontrado.");
  expect(ctx.clientAPI.listCompanies).not.toHaveBeenCalled();
});

it("blocks offline export and hides the action without finance:read", () => {
  const { ctx, user } = fixture();
  ctx.clientAPI.exportPayments = vi.fn();
  onlineManager.setOnline(false);
  try {
    const { rerender } = render(<PaymentsPanel ctx={ctx} />);
    const button = screen.getByRole("button", { name: "Exportar CSV" });
    expect(button).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(button);
    expect(ctx.clientAPI.exportPayments).not.toHaveBeenCalled();
    user.effectivePermissions = [];
    rerender(<PaymentsPanel ctx={ctx} />);
    expect(screen.queryByRole("button", { name: "Exportar CSV" })).toBeNull();
  } finally {
    onlineManager.setOnline(true);
  }
});
