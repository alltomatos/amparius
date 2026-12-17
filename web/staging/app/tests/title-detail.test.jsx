import { afterEach, beforeAll, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/preact-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import { TitleDetail } from "@/modules/financeiro/TitleDetail";
import { paymentDateUTC, parseSettlementAmount } from "@/modules/financeiro/title-settlement";

import { formatCents } from "@/modules/financeiro/format";

const read = "finance:read";
const write = "finance:write";
const installment = { id: "i1", number: 1, status: "open", amount_cents: 150000n, paid_cents: 0n, balance_cents: 150000n };
const deferred = () => {
  let resolve;
  const promise = new Promise((done) => { resolve = done; });
  return { promise, resolve };
};

function mount({ permissions = [read, write], tenantId = "tenant", title = {}, installments = [installment], overrides, expectedDirection } = {}) {
  const api = {
    getTitle: vi.fn().mockResolvedValue({ ...installment, id: "title", direction: "payable", party_name: "Cliente fictício", ...title }),
    listTitleInstallments: vi.fn().mockResolvedValue(installments),
    listTitleSettlements: vi.fn().mockResolvedValue([]),
    listCashSessions: vi.fn().mockResolvedValue({ items: [] }),
    settleInstallment: vi.fn().mockResolvedValue({ id: "payment" }),
    ...overrides,
  };
  const client = new QueryClient();
  const user = { id: "operator", companyId: "company", tenantId, effectivePermissions: permissions };
  const claims = btoa(JSON.stringify({ tenant_id: tenantId, sub: user.id, company_id: user.companyId }));
  const session = { currentUser: () => user, getAccessToken: () => `header.${claims}.signature` };
  const view = render(<QueryClientProvider client={client}>
    <TitleDetail titleId="title" user={user} ctx={{ clientAPI: api, session }} expectedDirection={expectedDirection} />
  </QueryClientProvider>);
  return { ...api, client, unmount: view.unmount };
}

beforeAll(async () => { await import("@/modules/financeiro/SettlementDialog.jsx"); });

it("carrega histórico sob demanda e esconde IDs sem rótulo", async () => {
  const getTitleCostCenterHistory = vi.fn().mockResolvedValue({
    items: [{ occurred_at: "2026-12-16T23:40:00Z", actor_user_id: "raw-actor",
      before_cost_center_id: "raw-center", after_cost_center_id: null, reason_code: "outro" }],
    next_offset: null,
  });
  mount({ permissions: [read], overrides: { getTitleCostCenterHistory } });
  const button = await screen.findByRole("button", { name: "Histórico de centro de custo" });
  expect(getTitleCostCenterHistory).not.toHaveBeenCalled();
  fireEvent.click(button);
  expect(await screen.findByText(/Centro indisponível → Sem centro/)).toBeVisible();
  expect(screen.queryByText(/raw-actor|raw-center/)).toBeNull();
});

it.each([
  [{ status: 404 }, "Centro indisponível"],
  [{ status: 409, code: "FINANCE_COMPANY_MISMATCH", details: { company_id: "company" } }, /Troque para a empresa/],
  [{ status: 409, code: "FINANCE_COMPANY_MISMATCH", details: { company_id: null } }, /sem empresa vinculada/],
])("distingue erros da reclassificação (%j)", async (error, message) => {
  const reclassifyTitleCostCenter = vi.fn().mockRejectedValue(error);
  mount({ title: { company_id: "company", cost_center_id: "old", cost_center_name: "Antigo", version: 3 },
    overrides: { reclassifyTitleCostCenter, listCostCenters: vi.fn().mockResolvedValue({ items: [] }) } });
  fireEvent.click(await screen.findByRole("button", { name: "Alterar centro de custo" }));
  const dialog = within(await screen.findByRole("dialog"));
  const field = dialog.getByLabelText("Centro de custo");
  await waitFor(() => expect(field).toBeEnabled());
  fireEvent.change(field, { target: { value: "" } });
  fireEvent.change(dialog.getByLabelText("Motivo"), { target: { value: "outro" } });
  fireEvent.click(dialog.getByRole("button", { name: "Salvar" }));
  expect(await dialog.findByRole("alert")).toHaveTextContent(message);
  expect(reclassifyTitleCostCenter).toHaveBeenCalledWith("title",
    { cost_center_id: null, expected_version: 3, reason_code: "outro" }, expect.any(String));
});

async function open(method = "pix", { withoutAccount = true } = {}) {
  fireEvent.click(await screen.findByRole("button", { name: "Baixar parcela" }));
  const dialog = await screen.findByRole("dialog");
  fireEvent.change(within(dialog).getByLabelText("Forma de pagamento"), { target: { value: method } });
  if (withoutAccount) confirmWithoutAccount(within(dialog));
  return within(dialog);
}

function confirmWithoutAccount(dialog) {
  fireEvent.click(dialog.getByRole("checkbox", { name: "Baixar sem conta" }));
}

function submit(dialog) {
  fireEvent.submit(dialog.getByRole("button", { name: /Confirmar baixa|Registrando baixa/ }).closest("form"));
}

const payableApproval = {
  approval_id: "payable-approval", kind: "payment_release", subject_id: "i1",
  requested_by: "operator", status: "approved", consumed: false, amount_cents: 45000n,
};

it("retoma a aprovação da parcela consultada no servidor e repete o mesmo corpo e chave", async () => {
  const listApprovals = vi.fn().mockResolvedValueOnce([payableApproval])
    .mockResolvedValue([{ ...payableApproval, consumed: true }]);
  const settleInstallment = vi.fn().mockRejectedValueOnce({ status: 503 }).mockResolvedValue({ id: "payment" });
  const api = mount({ expectedDirection: "payable", overrides: { listApprovals, settleInstallment } });
  fireEvent.click(await screen.findByRole("button", { name: "Retomar baixa" }));
  const dialog = within(await screen.findByRole("dialog"));
  expect(dialog.getByText(/Valor fixado na aprovação/)).toHaveTextContent(/R\$\s450,00/);
  expect(dialog.queryByLabelText(/Valor a baixar/)).toBeNull();
  expect(dialog.getByLabelText(/Data do pagamento/)).toHaveValue("");
  fireEvent.change(dialog.getByLabelText("Forma de pagamento"), { target: { value: "pix" } });
  confirmWithoutAccount(dialog);
  submit(dialog);
  await dialog.findByRole("alert");
  submit(dialog);
  expect(await screen.findByText("Baixa registrada")).toBeVisible();
  expect(await screen.findByText(/Aprovação consumida/)).toBeVisible();
  expect(listApprovals).toHaveBeenCalledWith({ kind: "payment_release", subjectId: "i1" });
  expect(settleInstallment.mock.calls[0]).toEqual([{
    installment_id: "i1", approval_id: "payable-approval", amount_cents: 45000n, method: "pix",
  }, expect.any(String)]);
  expect(settleInstallment.mock.calls[1]).toEqual(settleInstallment.mock.calls[0]);
  expect(api.listTitleSettlements).toHaveBeenCalledTimes(2);
});

it.each([
  [{ requested_by: "other" }, [read, write]],
  [{ consumed: true }, [read, write]],
  [{ status: "pending" }, [read, write]],
  [{}, [read]],
])("exibe a aprovação sem oferecer retomada sem os requisitos (%j, %j)", async (changes, permissions) => {
  mount({ permissions, expectedDirection: "payable", overrides: {
    listApprovals: vi.fn().mockResolvedValue([{ ...payableApproval, ...changes }]),
  } });
  expect(await screen.findByText("payable-approval")).toBeVisible();
  expect(screen.queryByRole("button", { name: "Retomar baixa" })).toBeNull();
});

it.each([
  [403, "APPROVAL_REQUESTER_MISMATCH", /Somente quem solicitou/],
  [409, "APPROVAL_ALREADY_USED", /já foi usada/],
  [409, "IDEMPOTENCY_CONFLICT", /dados diferentes/],
  [409, "FINANCE_CONFLICT", /Saldo atual/],
])("mostra o erro %s %s no diálogo de retomada", async (status, code, message) => {
  mount({ expectedDirection: "payable", overrides: {
    listApprovals: vi.fn().mockResolvedValue([payableApproval]),
    settleInstallment: vi.fn().mockRejectedValue({ status, code }),
  } });
  fireEvent.click(await screen.findByRole("button", { name: "Retomar baixa" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("Forma de pagamento"), { target: { value: "pix" } });
  confirmWithoutAccount(dialog);
  submit(dialog);
  expect(await dialog.findByRole("alert")).toHaveTextContent(message);
  expect(dialog.getByRole("button", { name: "Confirmar baixa" })).toBeDisabled();
});

afterEach(() => {
  vi.restoreAllMocks();
  fireEvent(window, new Event("online"));
  sessionStorage.clear();
});

it("1 e 15: mostra totais e saldo em reais, e habilita a baixa", async () => {
  mount();
  expect(await screen.findByText("Fornecedor: Cliente fictício")).toBeVisible();
  expect(screen.getAllByText("Em aberto")).toHaveLength(2);
  expect(screen.getAllByText(/R\$\s1\.500,00/)).toHaveLength(4);
  expect(screen.getByRole("button", { name: "Baixar parcela" })).toBeEnabled();
});

it.each(["Compra de material", null])("exibe a descrição somente quando preenchida (%s)", async (description) => {
  mount({ title: { description } });
  const header = (await screen.findByRole("heading", { name: /Título #/ })).closest("header");
  const paragraphs = Array.from(header.querySelectorAll("p"), (paragraph) => paragraph.textContent);
  expect(paragraphs[0]).toBe(description ?? "Fornecedor: Cliente fictício");
  expect(paragraphs).not.toContain("");
});

it.each([
  [[read], installment, "Você não tem permissão para baixar parcelas"],
  [[read, write], { ...installment, balance_cents: 0n }, "Parcela sem saldo"],
])("2 e 4: desabilita a baixa com a razão correspondente", async (permissions, row, reason) => {
  mount({ permissions, installments: [row] });
  const button = await screen.findByRole("button", { name: "Baixar parcela" });
  expect(button).toHaveAttribute("aria-disabled", "true");
  expect(button).toHaveAccessibleDescription(reason);
  button.focus();
  expect(button).toHaveFocus();
  fireEvent.click(button);
  expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
});

it("3: bloqueia a leitura antes de chamar a API", () => {
  const api = mount({ permissions: [] });
  expect(screen.getByRole("alert")).toHaveTextContent("Você não tem permissão");
  expect(api.getTitle).not.toHaveBeenCalled();
});

it("5 e 7: envia os centavos do saldo e uma única requisição durante o envio", async () => {
  const pending = deferred();
  const api = mount({ overrides: { settleInstallment: vi.fn(() => pending.promise) } });
  const dialog = await open();
  expect(dialog.getByLabelText("Valor a baixar (R$)")).toHaveValue("1500,00");
  submit(dialog);
  submit(dialog);
  expect(api.settleInstallment).toHaveBeenCalledTimes(1);
  expect(api.settleInstallment).toHaveBeenCalledWith(expect.objectContaining({
    amount_cents: 150000n, installment_id: "i1", method: "pix",
  }), expect.stringMatching(/^[0-9a-f-]{36}$/));
  pending.resolve({ id: "payment" });
  expect(await screen.findByText("Baixa registrada")).toBeVisible();
  expect(screen.queryByRole("dialog")).toBeNull();
  await waitFor(() => {
    for (const load of [api.getTitle, api.listTitleInstallments, api.listTitleSettlements]) expect(load).toHaveBeenCalledTimes(2);
  });
});

it("6: envia acima do saldo e atualiza o saldo depois do conflito", async () => {
  const api = mount({ overrides: {
    settleInstallment: vi.fn().mockRejectedValue({ status: 409, code: "FINANCE_CONFLICT" }),
    listTitleInstallments: vi.fn().mockResolvedValueOnce([installment]).mockResolvedValue([{ ...installment, balance_cents: 2525n }]),
  } });
  const dialog = await open();
  fireEvent.input(dialog.getByLabelText("Valor a baixar (R$)"), { target: { value: "1600,00" } });
  submit(dialog);
  expect(await dialog.findByRole("alert")).toHaveTextContent(/Saldo atual: R\$\s25,25/);
  expect(api.settleInstallment.mock.calls[0][0].amount_cents).toBe(160000n);
});

it("8: repete o mesmo corpo e chave após uma resposta perdida", async () => {
  const api = mount({ overrides: {
    settleInstallment: vi.fn().mockRejectedValueOnce({ status: 0 }).mockResolvedValue({ id: "payment" }),
  } });
  const dialog = await open();
  submit(dialog);
  expect(await dialog.findByRole("alert")).toHaveTextContent("repetir a mesma solicitação");
  expect(dialog.getByLabelText("Valor a baixar (R$)")).toBeDisabled();
  submit(dialog);
  await screen.findByText("Baixa registrada");
  expect(api.settleInstallment.mock.calls[1]).toEqual(api.settleInstallment.mock.calls[0]);
});

it("9: aprovação mantém o saldo e retoma manualmente com o id recebido", async () => {
  const api = mount({ title: { direction: "payable" }, overrides: {
    settleInstallment: vi.fn().mockRejectedValueOnce({ status: 409, code: "APPROVAL_REQUIRED", approvalId: "approval-1" }).mockResolvedValue({ id: "payment" }),
  } });
  submit(await open());
  expect(await screen.findByText("approval-1")).toBeVisible();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(api.getTitle).toHaveBeenCalledTimes(1);
  fireEvent.click(screen.getByRole("button", { name: "Repetir baixa" }));
  submit(within(await screen.findByRole("dialog")));
  await screen.findByText("Baixa registrada");
  const [initial, resumed] = api.settleInstallment.mock.calls;
  expect(resumed[0]).toEqual({ ...initial[0], approval_id: "approval-1" });
  expect(resumed[1]).not.toBe(initial[1]);
});

it.each([true, false])("10: a sessão do usuário vem marcada e pode ser desmarcada (%s)", async (link) => {
  const listCashSessions = vi.fn()
    .mockResolvedValueOnce({ items: [{ id: "other", userId: "someone" }], nextCursor: "next" })
    .mockResolvedValueOnce({ items: [{ id: "mine", userId: "operator" }] });
  const api = mount({ overrides: { listCashSessions } });
  const dialog = await open("cash");
  const checkbox = await dialog.findByRole("checkbox", { name: /caixa/i });
  expect(checkbox).toBeChecked();
  if (!link) fireEvent.click(checkbox);
  submit(dialog);
  await screen.findByText("Baixa registrada");
  expect(api.settleInstallment.mock.calls[0][0].cash_session_id).toBe(link ? "mine" : undefined);
  expect(listCashSessions.mock.calls).toEqual([[{ status: "open", cursor: undefined }], [{ status: "open", cursor: "next" }]]);
});

it("11: forma não monetária em espécie não consulta sessões; caixa alheio não exibe vínculo", async () => {
  const api = mount({ overrides: { listCashSessions: vi.fn().mockResolvedValue({ items: [{ id: "other", userId: "someone" }] }) } });
  const dialog = await open();
  expect(api.listCashSessions).not.toHaveBeenCalled();
  fireEvent.change(dialog.getByLabelText("Forma de pagamento"), { target: { value: "cash" } });
  await waitFor(() => expect(api.listCashSessions).toHaveBeenCalled());
  expect(dialog.queryByRole("checkbox", { name: /caixa/i })).toBeNull();
});

it.each([[404, "Título não encontrado"], [403, "Você não tem permissão para ver este título"]])(
  "12 e 403: falha do título esconde os outros blocos (%s)", async (status, message) => {
    mount({ overrides: { getTitle: vi.fn().mockRejectedValue({ status }) } });
    expect(await screen.findByText(message)).toBeVisible();
    expect(screen.queryByRole("table")).toBeNull();
  },
);

it("13: recupera o histórico após 503 sem esconder o restante", async () => {
  mount({ overrides: { listTitleSettlements: vi.fn().mockRejectedValueOnce({ status: 503 }).mockResolvedValue([]) } });
  expect(await screen.findByText("Fornecedor: Cliente fictício")).toBeVisible();
  expect(await screen.findByRole("table", { name: "Parcelas" })).toBeVisible();
  fireEvent.click(await screen.findByRole("button", { name: "Tentar novamente" }));
  expect(await screen.findByText("Nenhuma baixa registrada ainda")).toBeVisible();
});

it("14: ficar offline com o modal aberto bloqueia o envio", async () => {
  const api = mount();
  const dialog = await open();
  vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
  fireEvent(window, new Event("offline"));
  expect(dialog.getByRole("button", { name: "Confirmar baixa" })).toBeDisabled();
  submit(dialog);
  expect(api.settleInstallment).not.toHaveBeenCalled();
});

it("valida centavos inteiros e converte o horário de Brasília", () => {
  expect(formatCents(9223372036854775807n)).toMatch(/92\.233\.720\.368\.547\.758,07/);
  expect(parseSettlementAmount("12,34")).toBe(1234n);
  for (const value of ["0", "-1", "2,345", "1e2", "90071992547409,92"]) expect(parseSettlementAmount(value)).toBeNull();
  expect(paymentDateUTC("2026-12-06T12:00")).toBe("2026-12-06T15:00:00.000Z");
});

it("restaura a aprovação ao remontar somente no mesmo tenant", async () => {
  const first = mount({ overrides: {
    settleInstallment: vi.fn().mockRejectedValue({ status: 409, code: "APPROVAL_REQUIRED", approvalId: "approval-reload" }),
  } });
  submit(await open());
  expect(await screen.findByText("approval-reload")).toBeVisible();
  first.unmount();
  const other = mount({ tenantId: "other" });
  await screen.findByRole("button", { name: "Baixar parcela" });
  expect(screen.queryByText("approval-reload")).not.toBeInTheDocument();
  other.unmount();
  mount();
  expect(await screen.findByText("approval-reload")).toBeVisible();
});

const previewBase = {
  installment_id: "i1", principal_before_cents: 20000n, penalty_total_cents: 0n,
  interest_total_cents: 0n, discount_total_cents: 1000n, total_due_cents: 19000n,
  payment_amount_cents: 19000n, days_late: 0, grace_days: 2, rule_id: "rule", rule_version: 1,
};

it.each([false, true])("exige nova prévia ao editar a data da retomada (conflito: %s)", async (conflict) => {
  const firstDate = "2026-12-14T10:00";
  const nextDate = "2026-12-15T10:00";
  const nextPreview = deferred();
  const data = { ...previewBase, payment_amount_cents: payableApproval.amount_cents, total_due_cents: 50000n };
  const previewSettlement = vi.fn().mockResolvedValueOnce(data)
    .mockImplementationOnce(async () => {
      await nextPreview.promise;
      if (conflict) throw { status: 409, code: "FINANCE_CONFLICT" };
      return { ...data, interest_total_cents: 525n };
    });
  const api = mount({ expectedDirection: "payable", overrides: {
    listApprovals: vi.fn().mockResolvedValue([payableApproval]), previewSettlement,
  } });
  fireEvent.click(await screen.findByRole("button", { name: "Retomar baixa" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("Forma de pagamento"), { target: { value: "pix" } });
  confirmWithoutAccount(dialog);
  const date = dialog.getByLabelText(/Data do pagamento/);
  fireEvent.input(date, { target: { value: firstDate } });
  const confirm = dialog.getByRole("button", { name: "Confirmar baixa" });
  await waitFor(() => expect(confirm).toBeEnabled());
  expect(dialog.getByRole("region", { name: /Composição/ })).toBeVisible();

  fireEvent.input(date, { target: { value: nextDate } });
  expect(confirm).toBeDisabled();
  expect(dialog.queryByRole("region", { name: /Composição/ })).toBeNull();
  submit(dialog);
  expect(api.settleInstallment).not.toHaveBeenCalled();
  await waitFor(() => expect(previewSettlement).toHaveBeenLastCalledWith("title", "i1", {
    paid_at: paymentDateUTC(nextDate), payment_amount_cents: payableApproval.amount_cents,
  }, expect.any(AbortSignal)));
  expect(previewSettlement).toHaveBeenCalledTimes(2);
  nextPreview.resolve();

  if (conflict) {
    expect(await dialog.findByRole("alert")).toHaveTextContent(/parcela está sem saldo/);
    expect(confirm).toBeDisabled();
    submit(dialog);
    expect(api.settleInstallment).not.toHaveBeenCalled();
  } else {
    expect(await dialog.findByText(/R\$\s5,25/)).toBeVisible();
    expect(confirm).toBeEnabled();
    submit(dialog);
    await waitFor(() => expect(api.settleInstallment).toHaveBeenCalledWith(expect.objectContaining({
      approval_id: payableApproval.approval_id, amount_cents: payableApproval.amount_cents,
      paid_at: paymentDateUTC(nextDate),
    }), expect.any(String)));
  }
});

function mountReceivable(previewSettlement) {
  return mount({ title: { direction: "receivable" }, overrides: { previewSettlement } });
}

it.each([
  [previewBase, "190,00", "10,00", 0],
  [{ ...previewBase, penalty_total_cents: 300n, interest_total_cents: 230n,
    discount_total_cents: 0n, total_due_cents: 20530n, payment_amount_cents: 20530n, days_late: 4 },
    "205,30", "0,00", 4],
])("confirma a quitação total pela composição oficial", async (data, total, discount, late) => {
  const pending = deferred();
  const api = mountReceivable(vi.fn(() => pending.promise));
  const dialog = await open();
  const confirm = dialog.getByRole("button", { name: "Confirmar baixa" });
  expect(confirm).toBeDisabled();
  submit(dialog);
  expect(api.settleInstallment).not.toHaveBeenCalled();
  await waitFor(() => expect(api.previewSettlement).toHaveBeenCalledTimes(1));
  const [titleId, installmentId, query] = api.previewSettlement.mock.calls[0];
  expect(titleId).toBe("title");
  expect(query.payment_amount_cents).toBeUndefined();
  pending.resolve(data);
  const section = await dialog.findByRole("region", { name: /Composição oficial/ });
  const value = (label) => within(section).getByText(label).nextElementSibling;
  expect(value("Total devido")).toHaveTextContent(total);
  expect(value("Desconto")).toHaveTextContent(discount);
  expect(value("Multa").textContent).toBe(formatCents(data.penalty_total_cents));
  expect(value("Juros").textContent).toBe(formatCents(data.interest_total_cents));
  expect(value("Dias de atraso")).toHaveTextContent(String(late));
  expect(value("Dias de carência")).toHaveTextContent("2");
  expect(value("Regra aplicada")).toHaveTextContent("rule (v1)");
  expect(confirm).toBeEnabled();
  submit(dialog);
  expect(api.settleInstallment).toHaveBeenCalledWith(expect.objectContaining({
    installment_id: installmentId, paid_at: query.paid_at, amount_cents: data.total_due_cents,
  }), expect.any(String));
  await screen.findByText("Baixa registrada");
});

it.each([[400, /Confira/], [404, /Parcela indisponível/], [409, /valor menor/],
  [503, /escopo financeiro/], [500, /Não foi possível/], [0, /Não foi possível/]])(
  "bloqueia a baixa quando a prévia falha com %s", async (status, message) => {
    const api = mountReceivable(vi.fn().mockRejectedValue({ status }));
    const dialog = await open();
    expect(await dialog.findByRole("alert")).toHaveTextContent(message);
    expect(dialog.getByRole("button", { name: "Confirmar baixa" })).toBeDisabled();
    submit(dialog);
    expect(api.settleInstallment).not.toHaveBeenCalled();
  },
);

it("mostra desconto de 100% e bloqueia pagamento zerado", async () => {
  const api = mountReceivable(vi.fn().mockResolvedValue({
    ...previewBase, payment_amount_cents: 0n, total_due_cents: 0n, discount_total_cents: 20000n,
  }));
  const dialog = await open();
  expect(await dialog.findByRole("alert")).toHaveTextContent("O total devido é zero");
  expect(dialog.getByText("Total devido").nextElementSibling).toHaveTextContent("0,00");
  expect(dialog.getByRole("button", { name: "Confirmar baixa" })).toBeDisabled();
  submit(dialog);
  expect(api.settleInstallment).not.toHaveBeenCalled();
});

it("invalida valor e data anteriores e envia a baixa parcial com a prévia atual", async () => {
  const stale = deferred();
  const api = mountReceivable(vi.fn()
    .mockResolvedValueOnce(previewBase)
    .mockImplementationOnce(() => stale.promise)
    .mockResolvedValue({ ...previewBase, discount_total_cents: 0n, payment_amount_cents: 5000n }));
  const dialog = await open();
  await dialog.findByText(/Composição oficial/);
  fireEvent.change(dialog.getByLabelText("Tipo de baixa"), { target: { value: "partial" } });
  fireEvent.input(dialog.getByLabelText("Valor a baixar (R$)"), { target: { value: "40,00" } });
  expect(dialog.queryByText(/Composição oficial/)).toBeNull();
  await waitFor(() => expect(api.previewSettlement).toHaveBeenCalledTimes(2));
  fireEvent.input(dialog.getByLabelText(/Data do pagamento/), { target: { value: "2026-12-14T12:00" } });
  fireEvent.input(dialog.getByLabelText("Valor a baixar (R$)"), { target: { value: "50,00" } });
  expect(dialog.getByRole("button", { name: "Confirmar baixa" })).toBeDisabled();
  submit(dialog);
  expect(api.settleInstallment).not.toHaveBeenCalled();
  await dialog.findByText(/Composição oficial/);
  expect(api.previewSettlement.mock.calls[1][3].aborted).toBe(true);
  stale.resolve(previewBase);
  submit(dialog);
  expect(api.previewSettlement.mock.calls[2][2]).toEqual({
    payment_amount_cents: 5000n, paid_at: "2026-12-14T15:00:00.000Z",
  });
  expect(api.settleInstallment).toHaveBeenCalledWith(expect.objectContaining({
    amount_cents: 5000n, paid_at: "2026-12-14T15:00:00.000Z", installment_id: "i1",
  }), expect.any(String));
  await screen.findByText("Baixa registrada");
});

it("oculta os dados do detalhe ao receber 403 na prévia", async () => {
  const api = mountReceivable(vi.fn().mockRejectedValue({ status: 403 }));
  await open();
  expect(await screen.findByRole("alert")).toHaveTextContent("Você não tem permissão");
  expect(screen.queryByRole("table")).toBeNull();
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(api.settleInstallment).not.toHaveBeenCalled();
});

it("preserva a baixa original no histórico com o motivo e a data do estorno", async () => {
  mount({ overrides: {
    listTitleSettlements: vi.fn().mockResolvedValue([{
      id: "settlement-1", installment_id: installment.id, paid_at: "2026-12-13T12:00:00Z",
      payment_amount_cents: 7250n, method: "pix",
      reversal: { reversed_at: "2026-12-15T02:00:00Z", reason_code: "conta_incorreta" },
    }]),
  } });
  const mark = await screen.findByText("Estornado");
  const original = within(mark.closest("tr"));
  expect(original.getByText(/R\$\s72,50/)).toBeVisible();
  expect(original.getByText(/Conta incorreta/)).toBeVisible();
  expect(original.getByText("14/12/2026, 23:00")).toBeVisible();
});

const bankA = {
  id: "bank-a", company_id: "company", name: "Conta A", kind: "checking",
  bank_code: "001", branch: "1234", account_number: "56789-0", status: "active",
  opening_balance_cents: 1000n, opening_balance_at: "2026-12-16",
};
const bankB = {
  id: "bank-b", company_id: "company", name: "Conta B", kind: "savings",
  bank_code: null, branch: null, account_number: null, status: "active",
  opening_balance_cents: 0n, opening_balance_at: "2026-12-16",
};
const bankInactive = { ...bankA, id: "bank-inactive", name: "Conta Inativa", status: "inactive" };
const bankLegacy = { ...bankA, id: "bank-legacy", name: "Caixa legado", kind: "cash" };

it("#274 mostra seletor de contas ativas em métodos eletrônicos e envia bank_account_id", async () => {
  const listBankAccounts = vi.fn().mockResolvedValue({ items: [bankA, bankB, bankInactive, bankLegacy], next_offset: null });
  const api = mount({ title: { company_id: "company" }, overrides: { listBankAccounts } });
  const dialog = await open("pix");
  const select = await dialog.findByLabelText("Conta bancária");
  await within(select).findByRole("option", { name: /Conta A/ });
  expect(select.value).toBe("__choose__");
  expect(within(select).queryByRole("option", { name: /Conta Inativa/ })).toBeNull();
  expect(within(select).queryByRole("option", { name: /Caixa legado/ })).toBeNull();
  fireEvent.change(select, { target: { value: "bank-a" } });
  submit(dialog);
  await screen.findByText("Baixa registrada");
  expect(api.settleInstallment).toHaveBeenCalledWith(expect.objectContaining({
    method: "pix", bank_account_id: "bank-a",
  }), expect.any(String));
  expect(listBankAccounts).toHaveBeenCalledWith({
    company_id: "company", status: "active", limit: 100, offset: 0,
  }, expect.anything());
});

it("#274 não mostra conta bancária em pagamento em dinheiro e não envia o campo", async () => {
  const listBankAccounts = vi.fn().mockResolvedValue({ items: [bankA], next_offset: null });
  const api = mount({ title: { company_id: "company" }, overrides: { listBankAccounts } });
  const dialog = await open("cash");
  await waitFor(() => expect(dialog.getByRole("button", { name: "Confirmar baixa" })).toBeEnabled());
  expect(dialog.queryByLabelText("Conta bancária")).toBeNull();
  submit(dialog);
  await screen.findByText("Baixa registrada");
  expect(api.settleInstallment.mock.calls[0][0].bank_account_id).toBeUndefined();
});

it("#274 retomada pré-seleciona a conta persistida e o retry preserva conta e chave", async () => {
  const approval = { ...payableApproval, bank_account_id: "bank-a" };
  const settleInstallment = vi.fn().mockRejectedValueOnce({ status: 503 }).mockResolvedValue({ id: "payment" });
  const api = mount({
    title: { company_id: "company" }, expectedDirection: "payable",
    overrides: {
      listApprovals: vi.fn().mockResolvedValue([approval]),
      listBankAccounts: vi.fn().mockResolvedValue({ items: [bankA, bankB], next_offset: null }),
      settleInstallment,
    },
  });
  fireEvent.click(await screen.findByRole("button", { name: "Retomar baixa" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("Forma de pagamento"), { target: { value: "pix" } });
  const select = await dialog.findByLabelText("Conta bancária");
  await within(select).findByRole("option", { name: /Conta A/ });
  expect(select.value).toBe("bank-a");
  submit(dialog);
  expect(await dialog.findByRole("alert")).toHaveTextContent("repetir a mesma solicitação");
  api.listBankAccounts.mockResolvedValue({ items: [bankB], next_offset: null });
  await api.client.invalidateQueries({ queryKey: ["finance", "bank-accounts"] });
  await waitFor(() => expect(select.value).toBe("__choose__"));
  expect(dialog.getByRole("button", { name: "Confirmar baixa" })).toBeEnabled();
  submit(dialog);
  await screen.findByText("Baixa registrada");
  expect(settleInstallment.mock.calls[0]).toEqual([{
    installment_id: "i1", approval_id: "payable-approval", amount_cents: 45000n,
    method: "pix", bank_account_id: "bank-a",
  }, expect.any(String)]);
  expect(settleInstallment.mock.calls[1]).toEqual(settleInstallment.mock.calls[0]);
});

it.each([
  ["conta ativa substituta", "bank-b", "bank-b"],
  ["baixar sem conta explícito", "", null],
])("274 retomada com conta persistida indisponível exige escolha explícita (%s)", async (_label, choice, expected) => {
  const approval = { ...payableApproval, bank_account_id: "bank-a" };
  const settleInstallment = vi.fn().mockResolvedValue({ id: "payment" });
  mount({
    title: { company_id: "company" }, expectedDirection: "payable",
    overrides: {
      listApprovals: vi.fn().mockResolvedValue([approval]),
      listBankAccounts: vi.fn().mockResolvedValue({ items: [bankB], next_offset: null }),
      settleInstallment,
    },
  });
  fireEvent.click(await screen.findByRole("button", { name: "Retomar baixa" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("Forma de pagamento"), { target: { value: "pix" } });
  const select = await dialog.findByLabelText("Conta bancária");
  expect(await dialog.findByText("A conta escolhida na solicitação não está mais disponível; selecione novamente")).toBeVisible();
  expect(select.value).toBe("__choose__");
  const confirm = dialog.getByRole("button", { name: "Confirmar baixa" });
  expect(confirm).toBeDisabled();
  submit(dialog);
  expect(settleInstallment).not.toHaveBeenCalled();
  expect(dialog.getByText("Selecione uma conta bancária ou escolha baixar sem conta.")).toBeVisible();
  if (choice) fireEvent.change(select, { target: { value: choice } });
  else confirmWithoutAccount(dialog);
  expect(confirm).toBeEnabled();
  submit(dialog);
  await screen.findByText("Baixa registrada");
  const sent = settleInstallment.mock.calls[0][0];
  expect(sent.approval_id).toBe("payable-approval");
  if (expected === null) expect("bank_account_id" in sent).toBe(false);
  else expect(sent.bank_account_id).toBe(expected);
});

it.each(["pix", "cash"])("#274 exige confirmação para omitir conta após erro de recarga (%s)", async (method) => {
  const approval = { ...payableApproval, bank_account_id: "bank-a" };
  const settleInstallment = vi.fn().mockResolvedValue({ id: "payment" });
  const api = mount({
    title: { company_id: "company" }, expectedDirection: "payable",
    overrides: {
      listApprovals: vi.fn().mockResolvedValue([approval]),
      listBankAccounts: vi.fn().mockResolvedValueOnce({ items: [bankA], next_offset: null }).mockRejectedValue({ status: 503 }),
      settleInstallment,
    },
  });
  fireEvent.click(await screen.findByRole("button", { name: "Retomar baixa" }));
  const dialog = within(await screen.findByRole("dialog"));
  fireEvent.change(dialog.getByLabelText("Forma de pagamento"), { target: { value: "pix" } });
  const select = await dialog.findByLabelText("Conta bancária");
  await within(select).findByRole("option", { name: /Conta A/ });
  await api.client.invalidateQueries({ queryKey: ["finance", "bank-accounts"] });
  expect(await dialog.findByText("Não foi possível carregar as contas bancárias.")).toBeVisible();
  expect(dialog.getByText("A conta escolhida na solicitação não está mais disponível; selecione novamente")).toBeVisible();
  expect(within(select).queryByRole("option", { name: /Conta / })).toBeNull();
  const confirm = dialog.getByRole("button", { name: "Confirmar baixa" });
  expect(confirm).toBeDisabled();
  if (method === "cash") {
    fireEvent.change(dialog.getByLabelText("Forma de pagamento"), { target: { value: method } });
    expect(confirm).toBeDisabled();
    submit(dialog);
    expect(settleInstallment).not.toHaveBeenCalled();
    fireEvent.click(dialog.getByRole("checkbox", { name: "Baixar sem conta" }));
  } else {
    confirmWithoutAccount(dialog);
  }
  await waitFor(() => expect(confirm).toBeEnabled());
  submit(dialog);
  await screen.findByText("Baixa registrada");
  expect(settleInstallment.mock.calls[0][0].approval_id).toBe("payable-approval");
  expect("bank_account_id" in settleInstallment.mock.calls[0][0]).toBe(false);
});

it("#274 falha ao listar contas exige confirmação explícita", async () => {
  const api = mount({
    title: { company_id: "company" },
    overrides: {
      listBankAccounts: vi.fn().mockRejectedValue({ status: 403 }),
      settleInstallment: vi.fn().mockResolvedValue({ id: "payment" }),
    },
  });
  const dialog = await open("pix", { withoutAccount: false });
  expect(await dialog.findByText("Não foi possível carregar as contas bancárias.")).toBeVisible();
  expect(dialog.queryByLabelText("Conta bancária")).toBeNull();
  expect(dialog.getByRole("button", { name: "Confirmar baixa" })).toBeDisabled();
  submit(dialog);
  expect(api.settleInstallment).not.toHaveBeenCalled();
  confirmWithoutAccount(dialog);
  submit(dialog);
  await screen.findByText("Baixa registrada");
  expect(api.settleInstallment.mock.calls[0][0].bank_account_id).toBeUndefined();
});

it("#274 APPROVAL_REQUIRED preserva a conta escolhida no corpo e no retry", async () => {
  const settleInstallment = vi.fn()
    .mockRejectedValueOnce({ status: 409, code: "APPROVAL_REQUIRED", approvalId: "approval-bank", details: { bank_account_id: "bank-a" } })
    .mockResolvedValue({ id: "payment" });
  mount({
    title: { company_id: "company" },
    overrides: {
      listBankAccounts: vi.fn().mockResolvedValue({ items: [bankA], next_offset: null }),
      settleInstallment,
    },
  });
  const dialog = await open("pix");
  const select = await dialog.findByLabelText("Conta bancária");
  await within(select).findByRole("option", { name: /Conta A/ });
  fireEvent.change(select, { target: { value: "bank-a" } });
  submit(dialog);
  expect(await screen.findByText("approval-bank")).toBeVisible();
  fireEvent.click(screen.getByRole("button", { name: "Repetir baixa" }));
  const resumed = within(await screen.findByRole("dialog"));
  submit(resumed);
  await screen.findByText("Baixa registrada");
  const [first, second] = settleInstallment.mock.calls;
  expect(first[0]).toMatchObject({ bank_account_id: "bank-a", method: "pix" });
  expect(second[0]).toMatchObject({ approval_id: "approval-bank", bank_account_id: "bank-a", method: "pix" });
});

it.each([
  [{ status: 409, code: "BANK_ACCOUNT_INACTIVE" }, /Conta bancária inativa; escolha uma conta ativa/],
  [{ status: 409, code: "BANK_ACCOUNT_COMPANY_REQUIRED" }, /Título sem empresa vinculada não aceita conta bancária/],
  [{ status: 409, code: "FINANCE_COMPANY_MISMATCH", details: { company_id: "company" } }, /Troque para a empresa do título/],
  [{ status: 409, code: "FINANCE_AMOUNT_LIMIT_EXCEEDED" }, /excede o limite monetário/],
  [{ status: 403, code: "FINANCE_SCOPE_DENIED" }, /Conta bancária de outra empresa/],
  [{ status: 404, code: "FINANCE_REFERENCE_NOT_FOUND" }, /Conta bancária não encontrada ou fora do escopo/],
])("#274 traduz erro da baixa %j", async (error, message) => {
  mount({ title: { company_id: "company" }, overrides: { settleInstallment: vi.fn().mockRejectedValue(error) } });
  const dialog = await open("pix");
  submit(dialog);
  expect(await dialog.findByRole("alert")).toHaveTextContent(message);
});

it("#274 histórico usa o nome da conta e nunca exibe UUID cru", async () => {
  mount({
    title: { company_id: "company" },
    overrides: {
      listBankAccounts: vi.fn().mockResolvedValue({ items: [bankA], next_offset: null }),
      listTitleSettlements: vi.fn().mockResolvedValue([{
        id: "settlement-bank", installment_id: "i1", paid_at: "2026-12-13T12:00:00Z",
        payment_amount_cents: 7250n, method: "pix", bank_account_id: "bank-a",
      }]),
    },
  });
  expect(await screen.findByText("Conta A · Banco 001 · Ag. 1234 · Conta 56789-0")).toBeVisible();
  expect(screen.queryByText(/bank-a/)).toBeNull();
});

it.each(["pix", "cash"])("#274 baixa nova (%s) exige confirmar explicitamente a omissão", async (method) => {
  const api = mount({ title: { company_id: "company" }, overrides: {
    listBankAccounts: vi.fn().mockResolvedValue({ items: [bankA], next_offset: null }),
  } });
  const dialog = await open(method, { withoutAccount: false });
  const confirm = dialog.getByRole("button", { name: "Confirmar baixa" });
  if (method === "pix") {
    const select = dialog.getByLabelText("Conta bancária");
    await within(select).findByRole("option", { name: /Conta A/ });
    expect(select).toHaveValue("__choose__");
  }
  expect(dialog.getByRole("checkbox", { name: "Baixar sem conta" })).not.toBeChecked();
  expect(confirm).toBeDisabled();
  submit(dialog);
  expect(api.settleInstallment).not.toHaveBeenCalled();
  confirmWithoutAccount(dialog);
  await waitFor(() => expect(confirm).toBeEnabled());
  fireEvent.click(confirm);
  await screen.findByText("Baixa registrada");
  expect(api.settleInstallment.mock.calls[0][0]).not.toHaveProperty("bank_account_id");
});
