// Lote de tesouraria (#277) pela aba Caixa: chunk lazy, lista, criação,
// detalhe, fechamento com tolerância, importação, offline e perfis.
import { beforeEach, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import { CaixaPanel } from "@/modules/financeiro/CaixaPanel";
import { ApprovalQueue } from "@/modules/financeiro/ApprovalQueue";
import { QueryClient, QueryClientProvider } from "@tanstack/preact-query";
import { resetQueryClientForTests } from "@/tenant/query";

const UUID = /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}/i;
const points = [
  { id: "p1", company_id: "a", code: "01", name: "Loja 1", status: "active" },
  { id: "p2", company_id: "a", code: "02", name: "Loja 2", status: "active" },
];
const closed = (id, pointId, closedAt) => ({ id, pointId, status: "closed", openedAt: "2026-12-01T10:00:00Z", closedAt });
const sessions = [closed("11111111-aaaa-bbbb-cccc-000000000001", "p1", "2026-12-01T20:00:00Z"),
  closed("11111111-aaaa-bbbb-cccc-000000000002", "p2", "2026-12-02T20:00:00Z")];

function batch(over = {}) {
  return {
    id: "22222222-aaaa-bbbb-cccc-000000000009", companyId: "a", status: "draft", version: 3, requiresApproval: false,
    approvalId: null, toleranceAppliedCents: null, toleranceAppliedLevel: null, closedAt: null, crossCompanyHistoricalCount: 0,
    expectedCents: null, countedCents: null, differenceCents: null,
    items: sessions.map((s) => ({ sessionId: s.id, justification: "", releasedAt: null })),
    methods: [{ method: "cash", counted: false, justification: "", expectedCents: null, countedCents: null, differenceCents: null }],
    ...over,
  };
}

function fixture({ permissions = ["finance:read", "finance:write"], ...overrides } = {}) {
  const user = { id: "user", companyId: "a", effectivePermissions: permissions };
  const ctx = {
    session: {
      currentUser: () => user,
      getAccessToken: () => "." + btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: "a" })) + ".",
    },
    clientAPI: {
      listCashSessions: vi.fn().mockResolvedValue({ items: sessions, nextCursor: null }),
      listCashPoints: vi.fn().mockResolvedValue(points),
      listCashBatches: vi.fn().mockResolvedValue([]),
      getCashBatch: vi.fn().mockResolvedValue(batch()),
      createCashBatch: vi.fn().mockResolvedValue(batch()),
      countCashBatch: vi.fn(), closeCashBatch: vi.fn(), cancelCashBatch: vi.fn(), importCashBatch: vi.fn(),
      addCashBatchSession: vi.fn(), releaseCashBatchSession: vi.fn(), getCashSession: vi.fn(async (id) => sessions.find((item) => item.id === id)),
      ...overrides,
    },
  };
  return ctx;
}

beforeEach(() => { resetQueryClientForTests(); Object.defineProperty(navigator, "onLine", { value: true, configurable: true }); });

async function expandPanel(ctx) {
  const button = await screen.findByRole("button", { name: "Lotes de tesouraria" });
  await act(async () => {
    fireEvent.click(button);
    await vi.dynamicImportSettled();
  });
  await waitFor(() => expect(ctx.clientAPI.listCashBatches).toHaveBeenCalled());
}

async function openPanel(ctx) {
  render(<CaixaPanel ctx={ctx} />);
  await expandPanel(ctx);
}

async function closeBatch() {
  const button = await screen.findByRole("button", { name: "Fechar lote" });
  await waitFor(() => expect(button).toBeEnabled());
  fireEvent.click(button);
  fireEvent.click(await screen.findByRole("button", { name: "Confirmar fechamento" }));
}

it("não baixa o chunk nem lista lotes até abrir; vazio mostra aviso", async () => {
  const ctx = fixture();
  render(<CaixaPanel ctx={ctx} />);
  await screen.findByRole("button", { name: "Lotes de tesouraria" });
  expect(ctx.clientAPI.listCashBatches).not.toHaveBeenCalled();
  await expandPanel(ctx);
  expect(await screen.findByText("Nenhum lote de tesouraria para este filtro.")).toBeTruthy();
});

it("lista cheia sem lote da empresa não afirma vazio", async () => {
  const ctx = fixture({ listCashBatches: vi.fn().mockResolvedValue(Array.from({ length: 100 }, (_, i) => batch({ id: "x" + i, companyId: "b" }))) });
  await openPanel(ctx);
  expect(await screen.findByText(/Mostrando os mais recentes/)).toBeTruthy();
  expect(screen.queryByText("Nenhum lote de tesouraria para este filtro.")).toBeNull();
});

it("perfil leitor não vê botões de escrita", async () => {
  const ctx = fixture({ permissions: ["finance:read"], listCashBatches: vi.fn().mockResolvedValue([batch()]) });
  await openPanel(ctx);
  expect(await screen.findByText(/consulta lotes/)).toBeTruthy();
  expect(screen.queryByRole("button", { name: "Novo lote" })).toBeNull();
});

it("erro 403 na lista mostra texto de permissão", async () => {
  const ctx = fixture({ listCashBatches: vi.fn().mockRejectedValue({ status: 403, code: "PERMISSION_DENIED" }) });
  await openPanel(ctx);
  expect((await screen.findByRole("alert")).textContent).toMatch(/não tem permissão/);
});

it("criar exige 2 sessões, sem UUID, e erro 409 destaca a sessão com ponto e data", async () => {
  const err = { status: 409, code: "CASH_BATCH_SESSION_INELIGIBLE", details: { session_id: sessions[0].id } };
  const ctx = fixture({ createCashBatch: vi.fn().mockRejectedValue(err) });
  await openPanel(ctx);
  fireEvent.click(await screen.findByRole("button", { name: "Novo lote" }));
  const create = await screen.findByRole("button", { name: "Criar lote" });
  const boxes = await screen.findAllByRole("checkbox");
  expect(create.disabled).toBe(true);
  fireEvent.click(boxes[0]);
  expect(create.disabled).toBe(true);
  fireEvent.click(boxes[1]);
  expect(create.disabled).toBe(false);
  expect(document.body.textContent).not.toMatch(UUID);
  fireEvent.click(create);
  expect((await screen.findByRole("alert")).textContent).toMatch(/Loja 1/);
  expect(screen.getByRole("button", { name: "Retirar da seleção" })).toBeTruthy();
  expect(ctx.clientAPI.createCashBatch.mock.calls[0][0].sessionIds).toHaveLength(2);
});

it("offline: criar não envia nada", async () => {
  const ctx = fixture();
  await openPanel(ctx);
  fireEvent.click(await screen.findByRole("button", { name: "Novo lote" }));
  const boxes = await screen.findAllByRole("checkbox");
  fireEvent.click(boxes[0]); fireEvent.click(boxes[1]);
  Object.defineProperty(navigator, "onLine", { value: false, configurable: true });
  fireEvent(window, new Event("offline"));
  await waitFor(() => expect(screen.getByRole("button", { name: "Criar lote" }).disabled).toBe(true));
  expect(ctx.clientAPI.createCashBatch).not.toHaveBeenCalled();
  Object.defineProperty(navigator, "onLine", { value: true, configurable: true });
  fireEvent(window, new Event("online"));
});

async function openDetail(ctx) {
  ctx.clientAPI.listCashBatches.mockResolvedValue([batch()]);
  await openPanel(ctx);
  fireEvent.click(await screen.findByLabelText(/^Lote de tesouraria Loja 1/, undefined, { timeout: 4000 }));
  await screen.findByRole("heading", { name: "Lote de tesouraria" });
  await screen.findByRole("heading", { name: "Sessões do lote" });
}

it("detalhe: contagem cega, envia só o que mudou e fecha só com tudo contado", async () => {
  const pix = { method: "pix", counted: true, justification: "Já gravada", expectedCents: 0n, countedCents: 0n, differenceCents: 0n };
  const initial = batch({ methods: [...batch().methods, pix] });
  const counted = batch({ version: 6, methods: [{ method: "cash", counted: true, justification: "", expectedCents: 1000n, countedCents: 1000n, differenceCents: 0n }, pix] });
  const read = Promise.withResolvers();
  const ctx = fixture({
    getCashBatch: vi.fn().mockResolvedValueOnce(initial).mockReturnValueOnce(read.promise),
    countCashBatch: vi.fn().mockResolvedValue({ ...counted, version: 4 }),
    closeCashBatch: vi.fn().mockResolvedValue(batch({ status: "closed", version: 7 })),
  });
  await openDetail(ctx);
  expect(screen.getByText("a contar")).toBeTruthy();
  expect(screen.getByRole("button", { name: "Fechar lote" }).disabled).toBe(true);
  fireEvent.input(screen.getByLabelText("Contagem de Dinheiro"), { target: { value: "10,00" } });
  const unsent = screen.getByLabelText("Justificativa de Pix");
  fireEvent.input(unsent, { target: { value: pix.justification } });
  fireEvent.click(screen.getByRole("button", { name: "Lançar contagem" }));
  await waitFor(() => expect(ctx.clientAPI.countCashBatch).toHaveBeenCalled());
  const [, body] = ctx.clientAPI.countCashBatch.mock.calls[0];
  expect(body.expectedVersion).toBe(3);
  expect(body.methods).toEqual([{ method: "cash", countedCents: 1000n, justification: "" }]);
  await waitFor(() => expect(ctx.clientAPI.getCashBatch).toHaveBeenCalledTimes(2));
  expect(screen.getByText("a contar")).toBeVisible();
  expect(screen.getByRole("button", { name: "Lançar contagem" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Fechar lote" })).toBeDisabled();
  expect(ctx.clientAPI.closeCashBatch).not.toHaveBeenCalled();
  await act(async () => read.resolve(counted));
  await waitFor(() => expect(screen.getByLabelText("Editar contagem de Dinheiro")).toHaveValue(""));
  expect(unsent).toHaveValue(pix.justification);
  await closeBatch();
  expect(await screen.findByText("Lote fechado.")).toBeTruthy();
  expect(ctx.clientAPI.closeCashBatch).toHaveBeenCalledWith(counted.id, { expectedVersion: 6 });
});

it("fechar acima da tolerância abre o pedido pelo approval_id da raiz (null/null)", async () => {
  const counted = batch({ methods: [{ method: "cash", counted: true, justification: "", expectedCents: 1000n, countedCents: 500n, differenceCents: -500n }] });
  const err = { status: 409, code: "CASH_TOLERANCE_EXCEEDED", approvalId: "ap-77", details: { id: "lote-nao-usar" }, toleranceAppliedLevel: null, toleranceAppliedCents: null };
  const ctx = fixture({ getCashBatch: vi.fn().mockResolvedValue(counted), closeCashBatch: vi.fn().mockRejectedValue(err) });
  await openDetail(ctx);
  await closeBatch();
  const link = await screen.findByRole("link", { name: "Abrir pedido de aprovação" });
  expect(link.getAttribute("href")).toBe("#/m/financeiro/aprovacoes?id=ap-77");
  expect(document.body.textContent).toMatch(/Sem registro de tolerância/);
  expect(document.body.textContent).not.toMatch(/Sem regra vigente/);
});

it("409 FINANCE_COMPANY_MISMATCH orienta trocar a empresa; VERSION_CONFLICT relê sem reenviar", async () => {
  const counted = batch({ methods: [{ method: "cash", counted: true, justification: "", expectedCents: 1000n, countedCents: 1000n, differenceCents: 0n }] });
  const closeCashBatch = vi.fn().mockRejectedValueOnce({ status: 409, code: "VERSION_CONFLICT" })
    .mockRejectedValueOnce({ status: 409, code: "FINANCE_COMPANY_MISMATCH" });
  const ctx = fixture({ getCashBatch: vi.fn().mockResolvedValue(counted), closeCashBatch });
  await openDetail(ctx);
  await closeBatch();
  expect((await screen.findByRole("alert")).textContent).toMatch(/atualizado por outra pessoa/);
  await waitFor(() => expect(ctx.clientAPI.getCashBatch.mock.calls.length).toBeGreaterThan(1));
  expect(closeCashBatch).toHaveBeenCalledTimes(1);
  await closeBatch();
  await waitFor(() => expect(screen.getByRole("alert").textContent).toMatch(/Troque a empresa ativa/));
  expect(screen.getByRole("button", { name: "Ir ao seletor de empresa" })).toBeTruthy();
});

it("cancelar pede confirmação e liberar nomeia a sessão sem UUID", async () => {
  const ctx = fixture({ cancelCashBatch: vi.fn().mockResolvedValue(batch({ status: "cancelled" })) });
  await openDetail(ctx);
  expect(document.body.textContent).not.toMatch(UUID);
  fireEvent.click(screen.getByRole("button", { name: "Cancelar lote" }));
  const dialog = await screen.findByRole("dialog");
  expect(ctx.clientAPI.cancelCashBatch).not.toHaveBeenCalled();
  fireEvent.click(within(dialog).getByRole("button", { name: "Cancelar lote" }));
  expect(await screen.findByText("Lote cancelado.")).toBeTruthy();
});

it("importar: escolhe destino aberto e mostra o resultado", async () => {
  const open = { id: "dest-1", pointId: "p1", status: "open", openedAt: "2026-12-03T10:00:00Z", closedAt: null };
  const ctx = fixture({
    listCashSessions: vi.fn(async ({ status }) => ({ items: status === "open" ? [open] : sessions, nextCursor: null })),
    getCashBatch: vi.fn().mockResolvedValue(batch({ status: "closed", methods: [{ method: "cash", counted: true, justification: "", expectedCents: 1000n, countedCents: 0n, differenceCents: -1000n }] })),
    importCashBatch: vi.fn().mockResolvedValue(batch({ status: "imported", destinationSessionId: "dest-1", methods: [{ method: "cash", counted: true, countedCents: 0n }] })),
  });
  await openDetail(ctx);
  const select = await screen.findByLabelText("Sessão de destino (aberta)");
  await waitFor(() => expect(select.querySelectorAll("option").length).toBe(2));
  fireEvent.change(select, { target: { value: "dest-1" } });
  fireEvent.click(screen.getByRole("button", { name: "Importar para sessão de destino" }));
  expect(await screen.findByText(/Importado para Loja 1/)).toBeTruthy();
  expect(screen.getByText(/Sem movimento de dinheiro/)).toBeTruthy();
  expect(ctx.clientAPI.importCashBatch.mock.calls[0][1]).toEqual({ destinationSessionId: "dest-1" });
});

const third = closed("third", "p1", "2026-12-04T20:00:00Z");

function setOnline(value) {
  Object.defineProperty(navigator, "onLine", { value, configurable: true });
  fireEvent(window, new Event(value ? "online" : "offline"));
}

async function selectThree(ctx) {
  await openPanel(ctx);
  fireEvent.click(await screen.findByRole("button", { name: "Novo lote" }));
  const boxes = await screen.findAllByRole("checkbox");
  expect(boxes).toHaveLength(3);
  boxes.forEach((box) => fireEvent.click(box));
  const create = screen.getByRole("button", { name: "Criar lote" });
  await waitFor(() => expect(create).toBeEnabled());
  return create;
}

it("reconexão pendente ou falha bloqueia escrita e exige confirmar a perda de uma candidata", async () => {
  const list = vi.fn().mockResolvedValue({ items: [...sessions, third] });
  const ctx = fixture({ listCashSessions: list });
  const create = await selectThree(ctx);
  Object.defineProperty(navigator, "onLine", { value: false, configurable: true });
  fireEvent.submit(create.closest("form"));
  expect(ctx.clientAPI.createCashBatch).not.toHaveBeenCalled();
  setOnline(false);
  let fail;
  list.mockImplementation(() => new Promise((_, reject) => { fail = reject; }));
  setOnline(true);
  await waitFor(() => expect(fail).toBeTypeOf("function"));
  expect(create).toBeDisabled();
  await act(async () => fail({ status: 503 }));
  expect(create).toBeDisabled();
  list.mockResolvedValue({ items: sessions });
  fireEvent.click(await screen.findByRole("button", { name: "Tentar novamente" }));
  const confirm = await screen.findByRole("button", { name: "Confirmar sessões disponíveis" });
  expect(create).toBeDisabled();
  fireEvent.click(confirm);
  fireEvent.click(create);
  expect(ctx.clientAPI.createCashBatch.mock.calls[0][0].sessionIds).toEqual(sessions.map((item) => item.id));
});

it.each([false, true])("503 após commit com candidata removida (muda seleção: %s)", async (changeSelection) => {
  const list = vi.fn().mockResolvedValue({ items: [...sessions, third] });
  const createCashBatch = vi.fn().mockImplementationOnce(async () => {
    list.mockResolvedValue({ items: sessions });
    throw { status: 503 };
  }).mockResolvedValueOnce(batch());
  const ctx = fixture({ createCashBatch, listCashSessions: list });
  fireEvent.click(await selectThree(ctx));
  const replay = await screen.findByRole("button", { name: "Repetir tentativa anterior" });
  if (changeSelection) {
    fireEvent.click(screen.getByRole("button", { name: "Confirmar sessões disponíveis" }));
    fireEvent.click(screen.getByRole("button", { name: "Criar lote" }));
  } else fireEvent.click(replay);
  await waitFor(() => expect(createCashBatch).toHaveBeenCalledTimes(2));
  expect(createCashBatch.mock.calls[0][0].sessionIds).toHaveLength(3);
  const [first, second] = createCashBatch.mock.calls.map(([body]) => body);
  if (changeSelection) {
    expect(second.sessionIds).toEqual(sessions.map((item) => item.id));
    expect(second.idempotencyKey).not.toBe(first.idempotencyKey);
  } else expect(second).toEqual(first);
});

it("liberar uma sessão descarta sua justificativa e preserva a da sessão ativa", async () => {
  const items = batch().items.map((item) => ({ ...item, differenceCents: 10n }));
  const initial = batch({ items });
  const released = batch({ version: 4, items: [{ ...items[0], releasedAt: "2026-12-04T20:00:00Z" }, items[1]] });
  const recovered = { ...released, version: 7 };
  const ctx = fixture({
    getCashBatch: vi.fn().mockResolvedValueOnce(initial).mockRejectedValueOnce({ status: 503 }).mockResolvedValue(recovered),
    releaseCashBatchSession: vi.fn().mockResolvedValue(released),
    countCashBatch: vi.fn().mockResolvedValue(recovered),
  });
  await openDetail(ctx);
  const notes = screen.getAllByRole("textbox", { name: /Justificativa.*Loja/ });
  expect(notes).toHaveLength(2);
  fireEvent.input(notes[0], { target: { value: "liberada" } });
  fireEvent.input(notes[1], { target: { value: "preservada" } });
  fireEvent.click(screen.getAllByRole("button", { name: /Liberar a sessão/ })[0]);
  const dialog = await screen.findByRole("dialog");
  fireEvent.click(within(dialog).getByRole("button", { name: /Liberar/ }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(ctx.clientAPI.getCashBatch).toHaveBeenCalledTimes(2);
  const save = screen.getByRole("button", { name: "Lançar contagem" });
  expect(save).toBeDisabled();
  expect(screen.getByRole("textbox", { name: /Justificativa.*Loja 1/ })).toHaveValue("liberada");
  fireEvent.submit(save.closest("form"));
  expect(ctx.clientAPI.countCashBatch).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
  await waitFor(() => expect(save).toBeEnabled());
  expect(screen.queryByRole("textbox", { name: /Justificativa.*Loja 1/ })).toBeNull();
  expect(screen.getByRole("textbox", { name: /Justificativa.*Loja 2/ })).toHaveValue("preservada");
  fireEvent.click(save);
  expect(ctx.clientAPI.countCashBatch).toHaveBeenCalledWith(initial.id, {
    expectedVersion: 7, methods: [], items: [{ sessionId: items[1].sessionId, justification: "preservada" }],
  });
});

it("outro ator rejeita pedido fora da fila e retoma seleção na versão atual do mesmo lote", async () => {
  const initial = batch();
  const pending = { approval_id: "order-1", kind: "cash_batch", subject_id: initial.id,
    requested_by: "conferente", company_id: "a", status: "pending", amount_cents: 10n };
  const current = batch({ version: 8, items: initial.items.map((item) => ({ ...item, releasedAt: "2026-12-04T20:00:00Z" })) });
  const getApproval = vi.fn().mockResolvedValue(pending);
  const getCashBatch = vi.fn().mockResolvedValue(initial);
  const listApprovals = vi.fn().mockResolvedValue([]);
  const decideApproval = vi.fn(async () => {
    getApproval.mockResolvedValue({ ...pending, status: "rejected", decided_by: "user" });
    getCashBatch.mockResolvedValue(current);
  });
  const ctx = fixture({ permissions: ["finance:read", "finance:write", "finance:approve_cash_batch"],
    getApproval, getCashBatch, listApprovals, decideApproval, addCashBatchSession: vi.fn().mockResolvedValue(initial) });
  const view = render(<QueryClientProvider client={new QueryClient()}>
    <ApprovalQueue ctx={ctx} detailId={pending.approval_id} />
  </QueryClientProvider>);
  expect(await screen.findByText(/Loja 1.*Loja 2/)).toBeVisible();
  fireEvent.click(await screen.findByRole("button", { name: "Rejeitar" }));
  fireEvent.click(await screen.findByRole("button", { name: "Confirmar rejeição" }));
  const link = await screen.findByRole("link", { name: "Voltar ao lote para recompor as sessões" });
  const detailId = link.getAttribute("href").split("?id=")[1];
  expect(listApprovals).not.toHaveBeenCalled();
  expect(decideApproval).toHaveBeenCalledWith("order-1", { decision: "rejected", note: undefined });
  view.unmount();

  render(<CaixaPanel ctx={ctx} detailId={detailId} />);
  expect(await screen.findByText(/Lote rejeitado/)).toBeVisible();
  const picker = await screen.findByLabelText(/Sessão fechada/);
  await waitFor(() => expect(picker).toHaveFocus());
  fireEvent.change(picker, { target: { value: sessions[0].id } });
  fireEvent.click(screen.getByRole("button", { name: "Adicionar sessão" }));
  expect(ctx.clientAPI.addCashBatchSession).toHaveBeenCalledWith(initial.id, { sessionId: sessions[0].id, expectedVersion: 8 });
  expect(ctx.clientAPI.createCashBatch).not.toHaveBeenCalled();
});

it("reabertura resolve sessão histórica e destino fora da lista e mostra o valor importado", async () => {
  const old = closed("historical", "p2", "2025-12-02T20:00:00Z");
  const target = closed("destination", "p1", "2025-12-05T20:00:00Z");
  const imported = batch({ status: "imported", destinationSessionId: target.id,
    items: [{ sessionId: old.id, releasedAt: null }], methods: [{ method: "cash", counted: true, countedCents: 123456n }] });
  const ctx = fixture({
    listCashSessions: vi.fn().mockResolvedValue({ items: [], nextCursor: "more" }),
    getCashBatch: vi.fn().mockResolvedValue(imported),
    getCashSession: vi.fn(async (id) => [old, target].find((item) => item.id === id)),
    listCompanies: vi.fn().mockResolvedValue({ items: [{ id: "a", legalName: "Empresa de teste" }] }),
  });
  await act(async () => {
    render(<CaixaPanel ctx={ctx} detailId={"batch:" + imported.id} />);
    await vi.dynamicImportSettled();
  });
  expect(await screen.findByText(/Loja 2.*02\/12\/2025/)).toBeVisible();
  expect(await screen.findByText(/Importado para Loja 1/)).toBeVisible();
  expect(screen.getByText(/^Movimento de dinheiro:.*1\.234,56/)).toBeVisible();
  expect(screen.getByText(/Empresa de teste/)).toBeVisible();
  expect(ctx.clientAPI.getCashSession).toHaveBeenCalledWith(old.id, expect.anything());
  expect(ctx.clientAPI.getCashSession).toHaveBeenCalledWith(target.id, expect.anything());
  expect(document.body.textContent).not.toMatch(UUID);
});

it("adicionar sessão aguarda o GET e usa os métodos e a versão lidos, preservando a edição", async () => {
  const initial = batch();
  const read = Promise.withResolvers();
  const added = { ...initial, version: 4, items: [...initial.items, { sessionId: third.id, releasedAt: null }] };
  const readBatch = { ...added, version: 6, methods: [...initial.methods, { method: "pix", counted: false }] };
  const ctx = fixture({
    listCashSessions: vi.fn().mockResolvedValue({ items: [...sessions, third] }),
    getCashBatch: vi.fn().mockResolvedValueOnce(initial).mockReturnValueOnce(read.promise).mockResolvedValue(readBatch),
    addCashBatchSession: vi.fn().mockResolvedValue(added),
    countCashBatch: vi.fn().mockResolvedValue(readBatch),
  });
  await openDetail(ctx);
  const field = screen.getByLabelText("Contagem de Dinheiro");
  fireEvent.input(field, { target: { value: "7,50" } });
  const picker = screen.getByLabelText("Sessão fechada");
  await waitFor(() => expect(picker).toBeEnabled());
  fireEvent.change(picker, { target: { value: third.id } });
  fireEvent.click(screen.getByRole("button", { name: "Adicionar sessão" }));

  expect(ctx.clientAPI.addCashBatchSession).toHaveBeenCalledWith(initial.id, { sessionId: third.id, expectedVersion: 3 });
  await waitFor(() => expect(ctx.clientAPI.getCashBatch).toHaveBeenCalledTimes(2));
  const save = screen.getByRole("button", { name: "Lançar contagem" });
  expect(save).toBeDisabled();
  fireEvent.submit(save.closest("form"));
  expect(ctx.clientAPI.countCashBatch).not.toHaveBeenCalled();

  await act(async () => read.resolve(readBatch));
  expect(await screen.findByLabelText("Contagem de Pix")).toBeVisible();
  expect(field).toHaveValue("7,50");
  await waitFor(() => expect(save).toBeEnabled());
  fireEvent.click(save);
  expect(ctx.clientAPI.countCashBatch).toHaveBeenCalledWith(initial.id, {
    expectedVersion: 6, items: [], methods: [{ method: "cash", countedCents: 750n, justification: "" }],
  });
});

it("importação recusada relê o destino removido e exige escolher outro antes de reenviar", async () => {
  const current = batch({ status: "closed" });
  const dest = { ...sessions[0], id: "dest-1", status: "open" };
  const other = { ...sessions[1], id: "dest-2", status: "open" };
  const read = Promise.withResolvers();
  let openResults = [dest, other];
  const ctx = fixture({
    listCashSessions: vi.fn(async ({ status }) => ({ items: status === "open" ? openResults : sessions })),
    getCashBatch: vi.fn().mockResolvedValueOnce(current).mockReturnValueOnce(read.promise),
    importCashBatch: vi.fn().mockImplementationOnce(async () => {
      openResults = [other];
      throw { status: 404, code: "FINANCE_REFERENCE_NOT_FOUND" };
    }).mockResolvedValue({ ...current, status: "imported", destinationSessionId: other.id }),
  });
  await openDetail(ctx);
  const picker = screen.getByLabelText("Sessão de destino (aberta)");
  const submit = screen.getByRole("button", { name: "Importar para sessão de destino" });
  await waitFor(() => expect(picker).toBeEnabled());
  fireEvent.change(picker, { target: { value: dest.id } });
  fireEvent.click(submit);
  await waitFor(() => expect(ctx.clientAPI.getCashBatch).toHaveBeenCalledTimes(2));
  expect(submit).toBeDisabled();

  await act(async () => read.resolve(current));
  expect(await screen.findByText(/A sessão de destino não está mais disponível/)).toBeVisible();
  expect(picker.value).toBe("");
  expect(submit).toBeDisabled();
  fireEvent.click(submit);
  expect(ctx.clientAPI.importCashBatch).toHaveBeenCalledExactlyOnceWith(current.id, { destinationSessionId: dest.id });

  fireEvent.change(picker, { target: { value: other.id } });
  fireEvent.click(submit);
  expect(ctx.clientAPI.importCashBatch).toHaveBeenNthCalledWith(2, current.id, { destinationSessionId: other.id });
});
