// Tela de Caixa do Financeiro (fatia 5): lista por cursor, abrir sessão (com
// 409 de caixa já aberto), movimentos, fechamento com e sem diferença,
// permissão de escrita, sessão de outro operador, troca de tenant em carga e
// acessibilidade da tabela.
import { describe, expect, it, vi, beforeEach } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/preact-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";

import { CashSessionsTable } from "@/modules/financeiro/CashSessionsTable";
import { CashSessionDetail } from "@/modules/financeiro/CashSessionDetail";
import { CaixaPanel } from "@/modules/financeiro/CaixaPanel";
import { resetQueryClientForTests } from "@/tenant/query";

const TENANT_ID = "tenant-a";
const USER_ID = "u-marina";
const OTHER_USER_ID = "u-outro";
const NOT_OPENER_ERROR = { status: 403, code: "CASH_SESSION_NOT_OPENER" };

function session(overrides = {}) {
  return {
    id: "s1",
    userId: USER_ID,
    openedByName: "Marina Alves",
    openedAt: "2026-12-01T14:00:00Z",
    closedAt: null,
    openingAmountCents: 80000n,
    status: "open",
    expectedAmountCents: 80000n,
    countedAmountCents: null,
    differenceAmountCents: null,
    closedBy: null,
    note: "",
    ...overrides,
  };
}

// Mesma sessão da carga fictícia em hml: esperado 800,00, contado 780,50,
// diferença −19,50.
function closedSession(overrides = {}) {
  return session({
    id: "s-closed",
    status: "closed",
    closedAt: "2026-12-01T22:10:00Z",
    countedAmountCents: 78050n,
    differenceAmountCents: -1950n,
    ...overrides,
  });
}

function detailOf(base, overrides = {}) {
  return {
    ...base,
    expectedAmountCents: base.expectedAmountCents ?? base.openingAmountCents,
    movementInCents: 0n,
    movementOutCents: 0n,
    paymentsByMethodCents: {},
    ...overrides,
  };
}

function page(items, nextCursor = null) {
  return { items, nextCursor };
}

function fakeApi(overrides = {}) {
  return {
    listCashSessions: vi.fn().mockResolvedValue(page([])),
    getCashSession: vi.fn().mockResolvedValue(detailOf(session())),
    listCashMovements: vi.fn().mockResolvedValue([]),
    listCashPoints: vi.fn().mockResolvedValue([
      { id: "p1", company_id: TENANT_ID, name: "Loja 1", code: "01", status: "active" },
      { id: "p2", company_id: TENANT_ID, name: "Loja 2", code: "02", status: "active" },
      { id: "legacy", company_id: null, name: "Legado", status: "active" },
      { id: "p-other", company_id: "other-company", name: "Outra empresa", status: "active" },
      { id: "p-inactive", company_id: TENANT_ID, name: "Ponto inativo", status: "inactive" },
    ]),
    openCashSession: vi.fn().mockResolvedValue(session({ id: "s-new" })),
    closeCashSession: vi.fn().mockResolvedValue(closedSession()),
    getApproval: vi.fn().mockResolvedValue({
      approval_id: "a-9",
      status: "pending",
      counted_amount_cents: 78050n,
      difference_amount_cents: -1950n,
      note: "",
    }),
    recordCashMovement: vi.fn().mockResolvedValue({
      id: "m1",
      sessionId: "s1",
      kind: "out",
      amountCents: 5000n,
      reason: "Sangria",
      occurredAt: "2026-12-01T15:00:00Z",
    }),
    ...overrides,
  };
}

function renderWithClient(node) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: 0 } } });
  render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
  return client;
}

function ctxFor(api, userOverrides = {}) {
  return {
    session: {
      currentUser: () => ({
        id: USER_ID,
        companyId: TENANT_ID,
        roles: [],
        effectivePermissions: ["finance:read", "finance:write"],
        ...userOverrides,
      }),
    },
    clientAPI: api,
  };
}

const dialog = () => screen.findByRole("dialog");

beforeEach(() => {
  resetQueryClientForTests();
});

describe("CashSessionsTable", () => {
  it("renderiza sessão fechada com diferença negativa (sinal, seta e palavra) e tabela nomeada", async () => {
    const api = fakeApi({
      listCashSessions: vi.fn().mockResolvedValue(page([closedSession(), session({ openedByName: null })])),
    });
    renderWithClient(
      <CashSessionsTable tenantId={TENANT_ID} userId={USER_ID} api={api} onSelect={() => {}} />,
    );

    await screen.findByText("Fechada");
    const table = screen.getByRole("table", { name: "Sessões de caixa do Financeiro" });
    expect(table).toBeInTheDocument();
    expect(within(table).getByText(/Faltou/)).toBeInTheDocument();
    expect(within(table).getByText(/19,50/)).toBeInTheDocument();
    expect(within(table).getByRole("cell", { name: "Marina Alves" })).toBeInTheDocument();
    expect(within(table).getByRole("cell", { name: "Nome não informado" })).toBeInTheDocument();
    expect(api.listCashSessions).toHaveBeenCalledWith(expect.objectContaining({ cursor: null, limit: 10 }));
  });

  it("sessão com pedido de fechamento mostra o selo 'Com pedido de aprovação'", async () => {
    const api = fakeApi({
      listCashSessions: vi.fn().mockResolvedValue(page([
        session({ requiresApproval: true, approvalId: "a-1" }),
      ])),
    });
    renderWithClient(
      <CashSessionsTable tenantId={TENANT_ID} userId={USER_ID} api={api} onSelect={() => {}} />,
    );

    expect(await screen.findByText("Com pedido de aprovação")).toBeInTheDocument();
    expect(screen.getByText("Aberta")).toBeInTheDocument();
  });

  it("pagina por cursor do servidor", async () => {
    const user = userEvent.setup();
    const api = fakeApi({
      listCashSessions: vi.fn().mockImplementation(({ cursor }) => {
        if (!cursor) return Promise.resolve(page([closedSession()], "cursor-2"));
        if (cursor === "cursor-2") return Promise.resolve(page([closedSession({ id: "s2" })]));
        throw new Error(`cursor inesperado: ${cursor}`);
      }),
    });
    renderWithClient(
      <CashSessionsTable tenantId={TENANT_ID} userId={USER_ID} api={api} onSelect={() => {}} />,
    );

    await screen.findByText("Fechada");
    expect(screen.getByRole("button", { name: /Anterior/ })).toBeDisabled();

    await user.click(screen.getByRole("button", { name: /Próxima/ }));
    await waitFor(() =>
      expect(api.listCashSessions).toHaveBeenCalledWith(expect.objectContaining({ cursor: "cursor-2" })),
    );
  });

  it("troca de tenant no meio da carga: nada do tenant anterior aparece nem repopula o cache", async () => {    const resolvers = [];
    const api = fakeApi({
      listCashSessions: vi.fn().mockImplementation(() => new Promise((resolve) => resolvers.push(resolve))),
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: 0 } } });
    const { rerender } = render(
      <QueryClientProvider client={client}>
        <CashSessionsTable tenantId={TENANT_ID} userId={USER_ID} api={api} onSelect={() => {}} />
      </QueryClientProvider>,
    );

    // Troca de empresa: cancelar em voo e limpar, como no ponto único real.
    await client.cancelQueries();
    client.clear();
    rerender(
      <QueryClientProvider client={client}>
        <CashSessionsTable tenantId="tenant-b" userId={USER_ID} api={api} onSelect={() => {}} />
      </QueryClientProvider>,
    );

    // A promise do tenant A só resolve depois da troca.
    resolvers[0](page([closedSession({ id: "s-tenant-a" })]));
    await new Promise((resolve) => setTimeout(resolve, 20));

    expect(screen.queryByText("Fechada")).toBeNull();
    expect(client.getQueryCache().getAll().map((query) => query.queryKey[2])).not.toContain(TENANT_ID);
  });

  it("troca de empresa na página 2: a empresa nova começa na página 1, sem cursor antigo", async () => {
    const user = userEvent.setup();
    const api = fakeApi({
      listCashSessions: vi.fn().mockImplementation(({ cursor }) => {
        if (!cursor) return Promise.resolve(page([closedSession()], "cursor-2"));
        if (cursor === "cursor-2") return Promise.resolve(page([closedSession({ id: "s2" })], "cursor-3"));
        throw new Error(`cursor inesperado: ${cursor}`);
      }),
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: 0 } } });
    const { rerender } = render(
      <QueryClientProvider client={client}>
        <CashSessionsTable tenantId={TENANT_ID} userId={USER_ID} api={api} onSelect={() => {}} />
      </QueryClientProvider>,
    );

    await screen.findByText("Fechada");
    await user.click(screen.getByRole("button", { name: /Próxima/ }));
    await waitFor(() =>
      expect(api.listCashSessions).toHaveBeenCalledWith(expect.objectContaining({ cursor: "cursor-2" })),
    );
    expect(screen.getByText("Página 2")).toBeInTheDocument();

    await client.cancelQueries();
    client.clear();
    // A empresa nova usa o clientAPI dela: qualquer chamada feita por ele é,
    // por definição, da tela nova (o refetch de encerramento da tabela antiga
    // ainda usa o clientAPI anterior).
    const apiB = fakeApi({
      listCashSessions: vi.fn().mockResolvedValue(page([closedSession({ id: "s-b" })])),
    });
    rerender(
      <QueryClientProvider client={client}>
        <CashSessionsTable tenantId="tenant-b" userId={USER_ID} api={apiB} onSelect={() => {}} />
      </QueryClientProvider>,
    );

    await waitFor(() => expect(apiB.listCashSessions).toHaveBeenCalled());
    const afterSwitch = apiB.listCashSessions.mock.calls;
    // Nenhuma chamada da empresa nova pode carregar o cursor da anterior.
    expect(afterSwitch.every(([args]) => args.cursor === null)).toBe(true);
    expect(afterSwitch[0][0].limit).toBe(10);
    expect(screen.getByText("Página 1")).toBeInTheDocument();
    expect(screen.queryByText("Página 2")).toBeNull();
  });
});

describe("CaixaPanel — abrir sessão", () => {
  it("bloqueia ponto já aberto e duplo envio para outro ponto", async () => {
    const user = userEvent.setup();
    let finish;
    const api = fakeApi({
      listCashSessions: vi.fn().mockResolvedValue(page([session({ pointId: "p1" })])),
      openCashSession: vi.fn(() => new Promise((resolve) => { finish = resolve; })),
    });
    render(<CaixaPanel ctx={ctxFor(api)} />);
    await user.click(screen.getByRole("button", { name: "Abrir caixa" }));
    expect(await within(await dialog()).findByRole("option", { name: /Loja 1.*caixa já aberto/ })).toBeDisabled();
    expect(within(await dialog()).queryByRole("option", { name: /Legado/ })).toBeNull();
    expect(within(await dialog()).queryByRole("option", { name: /Outra empresa/ })).toBeNull();
    expect(within(await dialog()).queryByRole("option", { name: /Ponto inativo/ })).toBeNull();
    expect(within(await dialog()).getByRole("button", { name: "Abrir sessão" })).toBeDisabled();
    await user.selectOptions(screen.getByLabelText("Ponto de caixa"), "p2");
    await user.type(screen.getByLabelText("Valor de abertura (R$)"), "0");
    const form = within(await dialog()).getByRole("button", { name: "Abrir sessão" }).closest("form");
    fireEvent.submit(form);
    fireEvent.submit(form);
    expect(api.openCashSession).toHaveBeenCalledTimes(1);
    expect(api.openCashSession).toHaveBeenCalledWith(expect.objectContaining({ pointId: "p2", openingAmountCents: 0n }));
    finish(null);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("abre sessão com o valor digitado e a chave de idempotência, e mostra o detalhe criado", async () => {
    const user = userEvent.setup();
    const created = session({ id: "s-new" });
    const api = fakeApi({
      listCashSessions: vi.fn().mockResolvedValue(page([])),
      openCashSession: vi.fn().mockResolvedValue(created),
      getCashSession: vi.fn().mockResolvedValue(detailOf(created)),
    });
    render(<CaixaPanel ctx={ctxFor(api)} />);

    await screen.findByText("Nenhuma sessão de caixa para os filtros escolhidos.");
    await user.click(screen.getByRole("button", { name: "Abrir caixa" }));
    await within(await dialog()).findByRole("option", { name: "Loja 1 (01)" });
    await user.selectOptions(screen.getByLabelText("Ponto de caixa"), "p1");
    await user.type(screen.getByLabelText("Valor de abertura (R$)"), "780,50");
    await user.click(within(await dialog()).getByRole("button", { name: "Abrir sessão" }));

    await waitFor(() =>
      expect(api.openCashSession).toHaveBeenCalledWith({
        pointId: "p1",
        openingAmountCents: 78050n,
        idempotencyKey: expect.any(String),
      }),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(api.getCashSession).toHaveBeenCalledWith("s-new"));
    expect(await screen.findByText("Sessão de caixa aberta.")).toBeInTheDocument();
    // Foco volta ao gatilho que abriu o diálogo.
    await waitFor(() => expect(screen.getByRole("button", { name: "Abrir caixa" })).toHaveFocus());
  });

  it.each([true, false])("#275 recarrega os pontos após 409 de ponto inativo (alternativa: %s)", async (alternative) => {
    const user = userEvent.setup();
    const first = { id: "p1", company_id: TENANT_ID, name: "Loja 1", code: "01", status: "active" };
    const next = { ...first, id: "p2", name: "Loja 2", code: "02" };
    const api = fakeApi({
      listCashPoints: vi.fn().mockResolvedValueOnce([first, next])
        .mockResolvedValueOnce([{ ...first, status: "inactive" }, ...(alternative ? [next] : [])]),
      openCashSession: vi.fn().mockRejectedValueOnce({ status: 409, code: "CASH_POINT_INACTIVE" })
        .mockResolvedValueOnce(session()),
    });
    render(<CaixaPanel ctx={ctxFor(api)} />);
    await user.click(screen.getByRole("button", { name: "Abrir caixa" }));
    const form = within(await dialog());
    await form.findByRole("option", { name: "Loja 1 (01)" });
    const select = form.getByLabelText("Ponto de caixa");
    const amount = form.getByLabelText("Valor de abertura (R$)");
    const submit = form.getByRole("button", { name: "Abrir sessão" });
    await user.selectOptions(select, "p1");
    await user.type(amount, "780,50");
    await user.click(submit);

    expect(await form.findByRole("alert")).toHaveTextContent("O ponto selecionado está inativo.");
    await waitFor(() => expect(select).toHaveValue(""));
    expect(api.listCashPoints).toHaveBeenCalledTimes(2);
    expect(form.queryByRole("option", { name: "Loja 1 (01)" })).toBeNull();
    expect(amount).toHaveValue("780,50");
    expect(submit).toBeDisabled();
    fireEvent.submit(submit.closest("form"));
    expect(api.openCashSession).toHaveBeenCalledTimes(1);
    if (alternative) {
      await user.selectOptions(select, "p2");
      expect(submit).toBeEnabled();
      await user.click(submit);
      expect(api.openCashSession.mock.calls[1][0]).toMatchObject({ pointId: "p2", openingAmountCents: 78050n });
      expect(api.openCashSession.mock.calls[1][0].idempotencyKey).not.toBe(api.openCashSession.mock.calls[0][0].idempotencyKey);
    } else {
      expect(await form.findByText(/Ative ou cadastre um ponto/)).toBeVisible();
      expect(select).toBeDisabled();
    }
  });

  it("409 CASH_SESSION_ALREADY_OPEN: mostra mensagem honesta e oferece ver as sessões abertas", async () => {
    const user = userEvent.setup();
    const conflict = Object.assign(new Error("já existe caixa aberto"), {
      code: "CASH_SESSION_ALREADY_OPEN",
      status: 409,
    });
    const api = fakeApi({
      listCashSessions: vi.fn().mockResolvedValue(page([])),
      openCashSession: vi.fn().mockRejectedValue(conflict),
    });
    render(<CaixaPanel ctx={ctxFor(api)} />);

    await screen.findByText("Nenhuma sessão de caixa para os filtros escolhidos.");
    await user.click(screen.getByRole("button", { name: "Abrir caixa" }));
    await within(await dialog()).findByRole("option", { name: "Loja 1 (01)" });
    await user.selectOptions(screen.getByLabelText("Ponto de caixa"), "p1");
    await user.type(screen.getByLabelText("Valor de abertura (R$)"), "100,00");
    await user.click(within(await dialog()).getByRole("button", { name: "Abrir sessão" }));

    expect(await within(await dialog()).findByText(/Já existe um caixa aberto para este usuário/)).toBeInTheDocument();

    await user.click(within(await dialog()).getByRole("button", { name: "Ver sessões abertas" }));
    await waitFor(() =>
      expect(api.listCashSessions).toHaveBeenLastCalledWith(expect.objectContaining({ status: "open" })),
    );
    expect(await screen.findByText("Mostrando apenas as sessões abertas.")).toBeInTheDocument();
  });

  it("usuário com finance:write via grupo e roles vazio pode abrir caixa", async () => {
    const user = userEvent.setup();
    const api = fakeApi({ listCashSessions: vi.fn().mockResolvedValue(page([])) });
    render(<CaixaPanel ctx={ctxFor(api, { roles: [], effectivePermissions: ["finance:read", "finance:write"] })} />);

    const open = await screen.findByRole("button", { name: "Abrir caixa" });
    expect(open).toBeEnabled();
    expect(screen.queryByText(/finance:write/)).toBeNull();
    await user.click(open);
    expect(await screen.findByRole("dialog")).toBeInTheDocument();
  });

  it("perfil sem finance:write não oferece a ação e explica o motivo", async () => {
    const api = fakeApi({
      listCashSessions: vi.fn().mockResolvedValue(page([session()])),
    });
    render(<CaixaPanel ctx={ctxFor(api, { effectivePermissions: ["finance:read"] })} />);

    await screen.findByText("Aberta");
    expect(screen.getByRole("button", { name: "Abrir caixa" })).toBeDisabled();
    expect(screen.getByText(/finance:write/)).toBeInTheDocument();
  });

  it("sem effectivePermissions no payload mantém somente leitura (nem papel legado libera)", async () => {
    const api = fakeApi({
      listCashSessions: vi.fn().mockResolvedValue(page([session()])),
    });
    render(<CaixaPanel ctx={ctxFor(api, { roles: ["owner"], effectivePermissions: undefined })} />);

    await screen.findByText("Aberta");
    expect(screen.getByRole("button", { name: "Abrir caixa" })).toBeDisabled();
    expect(screen.getByText(/finance:write/)).toBeInTheDocument();
  });

  it("fechamento: o resultado persistido pelo servidor aparece no detalhe após fechar", async () => {
    const user = userEvent.setup();
    const openSession = session();
    const persisted = closedSession({
      id: "s1",
      openedAt: openSession.openedAt,
      countedAmountCents: 80000n,
      differenceAmountCents: 0n,
    });
    const api = fakeApi({
      listCashSessions: vi.fn().mockResolvedValue(page([openSession])),
      getCashSession: vi
        .fn()
        .mockResolvedValueOnce(detailOf(openSession))
        .mockResolvedValue(detailOf(persisted)),
      closeCashSession: vi.fn().mockResolvedValue(persisted),
    });
    render(<CaixaPanel ctx={ctxFor(api)} />);

    await user.click(await screen.findByRole("button", { name: /Ver detalhe da sessão/ }));
    await screen.findByRole("button", { name: "Fechar caixa" });

    await user.click(screen.getByRole("button", { name: "Fechar caixa" }));
    await user.type(within(await dialog()).getByLabelText("Valor contado (R$)"), "800,00");
    await user.click(within(await dialog()).getByRole("button", { name: "Fechar caixa" }));

    await waitFor(() =>
      expect(api.closeCashSession).toHaveBeenCalledWith("s1", expect.objectContaining({ countedAmountCents: 80000n })),
    );
    // O detalhe volta a consultar o servidor (invalidação) e mostra o
    // fechamento persistido — nada é "resolvido" só na tela.
    await waitFor(() => expect(api.getCashSession).toHaveBeenCalledTimes(2));
    const detail = await screen.findByRole("region", { name: "Detalhe da sessão de caixa" });
    expect(within(detail).getByText(/Sem diferença/)).toBeInTheDocument();
    expect(within(detail).getByText("Fechada")).toBeInTheDocument();
  });
});

describe("CashSessionDetail", () => {
  function renderDetail(api, props = {}) {
    return renderWithClient(
      <CashSessionDetail
        tenantId={TENANT_ID}
        userId={USER_ID}
        api={api}
        sessionId="s1"
        canWrite
        onChanged={() => {}}
        onHide={() => {}}
        {...props}
      />,
    );
  }

  it("mostra a reconciliação do servidor (esperado, entradas, saídas, baixas em dinheiro)", async () => {
    const api = fakeApi({
      getCashSession: vi.fn().mockResolvedValue(
        detailOf(session(), { movementInCents: 20000n, movementOutCents: 5000n, paymentsByMethodCents: { cash: 30000n } }),
      ),
    });
    renderDetail(api);

    expect(await screen.findByText("Esperado")).toBeInTheDocument();
    expect(screen.getByText("Marina Alves")).toBeInTheDocument();
    expect(screen.getByText(/Abertura \+ entradas − saídas \+ baixas em dinheiro/)).toBeInTheDocument();
    expect(screen.getByRole("table", { name: "Movimentos da sessão de caixa" })).toBeInTheDocument();
    expect(screen.getByText("Nenhum movimento registrado nesta sessão.")).toBeInTheDocument();
  });

  it("bloqueia movimento e fechamento quando falha a atualização do detalhe em cache", async () => {
    const api = fakeApi();
    const client = renderDetail(api);

    const closeButton = await screen.findByRole("button", { name: "Fechar caixa" });
    const movementButton = screen.getByRole("button", { name: "Registrar movimento" });
    expect(closeButton).toBeEnabled();
    expect(movementButton).toBeEnabled();

    api.getCashSession.mockRejectedValueOnce({ status: 503 });
    await client.refetchQueries({ type: "active" });

    expect(await screen.findByRole("alert")).toHaveTextContent("Não foi possível carregar a sessão de caixa.");
    expect(screen.getByRole("button", { name: "Fechar caixa" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Registrar movimento" })).toBeDisabled();
  });

  it("registra movimentos de entrada e saída com motivo", async () => {
    const user = userEvent.setup();
    const api = fakeApi();
    renderDetail(api);

    await screen.findByText("Registrar movimento");
    await user.click(screen.getByRole("button", { name: "Registrar movimento" }));
    await user.click(within(await dialog()).getByRole("button", { name: "Saída" }));
    await user.type(within(await dialog()).getByLabelText("Valor (R$)"), "50,00");
    await user.type(within(await dialog()).getByLabelText("Motivo"), "Sangria");
    await user.click(within(await dialog()).getByRole("button", { name: "Registrar movimento" }));

    await waitFor(() =>
      expect(api.recordCashMovement).toHaveBeenCalledWith({
        sessionId: "s1",
        kind: "out",
        amountCents: 5000n,
        reason: "Sangria",
        idempotencyKey: expect.any(String),
      }),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it.each([80000n, null])("envia direto com o esperado exibido (%s)", async (expectedAmountCents) => {
    const user = userEvent.setup();
    const api = fakeApi({
      getCashSession: vi.fn()
        .mockResolvedValueOnce(detailOf(session(), { expectedAmountCents }))
        .mockResolvedValue(detailOf(session({ expectedAmountCents: 85000n }))),
    });
    renderDetail(api);

    await user.click(await screen.findByRole("button", { name: "Fechar caixa" }));
    await user.type(within(await dialog()).getByLabelText("Valor contado (R$)"), "800,00");
    await user.click(within(await dialog()).getByRole("button", { name: "Fechar caixa" }));

    await waitFor(() =>
      expect(api.closeCashSession).toHaveBeenCalledWith("s1", {
        countedAmountCents: 80000n,
        ...(expectedAmountCents === null ? {} : { expectedAmountCents }),
        note: "",
        idempotencyKey: expect.any(String),
      }),
    );
  });

  it("fecha com diferença diferente de zero só após confirmação explícita", async () => {
    const user = userEvent.setup();
    const api = fakeApi();
    renderDetail(api);

    await user.click(await screen.findByRole("button", { name: "Fechar caixa" }));
    await user.type(within(await dialog()).getByLabelText("Valor contado (R$)"), "780,50");
    await user.click(within(await dialog()).getByRole("button", { name: "Fechar caixa" }));

    // Primeiro passo: nada é enviado; a diferença aparece com sinal e palavra.
    expect(api.closeCashSession).not.toHaveBeenCalled();
    expect(within(await dialog()).getByText(/Faltou/)).toBeInTheDocument();
    expect(within(await dialog()).getByText(/19,50/)).toBeInTheDocument();

    // Teclado: o foco acompanha o passo de confirmação...
    const confirmButton = within(await dialog()).getByRole("button", { name: "Confirmar fechamento" });
    await waitFor(() => expect(confirmButton).toHaveFocus());

    // ...e volta ao campo do valor contado ao desistir da confirmação.
    await user.click(within(await dialog()).getByRole("button", { name: "Voltar" }));
    await waitFor(async () => expect(within(await dialog()).getByLabelText("Valor contado (R$)")).toHaveFocus());
    expect(api.closeCashSession).not.toHaveBeenCalled();

    await user.click(within(await dialog()).getByRole("button", { name: "Fechar caixa" }));
    await user.click(within(await dialog()).getByRole("button", { name: "Confirmar fechamento" }));
    await waitFor(() =>
      expect(api.closeCashSession).toHaveBeenCalledWith("s1", {
        countedAmountCents: 78050n,
        expectedAmountCents: 80000n,
        note: "",
        idempotencyKey: expect.any(String),
      }),
    );
  });

  it("409 de tolerância: informa o pedido de aprovação criado, mostra a diferença e leva à fila", async () => {
    const user = userEvent.setup();
    const api = fakeApi();
    // Contrato real (cash_session_http.go): approval_id no topo e a sessão
    // pendente em details, com a diferença que o servidor calculou.
    api.closeCashSession.mockRejectedValueOnce({
      status: 409,
      code: "CASH_TOLERANCE_EXCEEDED",
      approvalId: "a-9",
      details: { difference_amount_cents: -1950 },
    });
    renderDetail(api);

    await user.click(await screen.findByRole("button", { name: "Fechar caixa" }));
    const form = within(await dialog());
    await user.type(form.getByLabelText("Valor contado (R$)"), "780,50");
    await user.click(form.getByRole("button", { name: "Fechar caixa" }));
    await user.click(form.getByRole("button", { name: "Confirmar fechamento" }));

    expect(await form.findByText("Pedido de aprovação criado")).toBeInTheDocument();
    expect(form.getByText(/ficou pendente de aprovação/)).toBeInTheDocument();
    const amount = form.getByText("−R$ 19,50");
    expect(amount.parentElement).toHaveTextContent(/Faltou/);
    expect(form.getByRole("link", { name: "Ir para Aprovações" }))
      .toHaveAttribute("href", "#/m/financeiro/aprovacoes?id=a-9");
    expect(form.queryByRole("alert")).toBeNull();
    expect(api.closeCashSession).toHaveBeenCalledTimes(1);
  });

  it("devolve o foco ao botão de origem ao fechar o modal com Esc", async () => {
    const user = userEvent.setup();
    renderDetail(fakeApi());
    const trigger = await screen.findByRole("button", { name: "Fechar caixa" });
    await user.click(trigger);
    await dialog();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(trigger).toHaveFocus());
  });

  it("fecha o modal ao seguir para Aprovações e devolve o foco ao botão de origem", async () => {
    const user = userEvent.setup();
    const api = fakeApi();
    api.closeCashSession.mockRejectedValueOnce({
      status: 409,
      code: "CASH_TOLERANCE_EXCEEDED",
      approvalId: "a-9",
      details: { difference_amount_cents: -1950 },
    });
    renderDetail(api);

    const trigger = await screen.findByRole("button", { name: "Fechar caixa" });
    await user.click(trigger);
    const form = within(await dialog());
    await user.type(form.getByLabelText("Valor contado (R$)"), "780,50");
    await user.click(form.getByRole("button", { name: "Fechar caixa" }));
    await user.click(form.getByRole("button", { name: "Confirmar fechamento" }));
    const link = await form.findByRole("link", { name: "Ir para Aprovações" });
    // Impede a navegação real do jsdom; o pedido a-9 já existe no servidor.
    link.addEventListener("click", (event) => event.preventDefault());
    await user.click(link);

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(api.closeCashSession).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(trigger).toHaveFocus());
  });

  it("sessão aberta com pedido pendente mostra o estado e não oferece novo fechamento", async () => {
    const api = fakeApi({
      getCashSession: vi.fn().mockResolvedValue(
        detailOf(session({ requiresApproval: true, approvalId: "a-1" })),
      ),
      getApproval: vi.fn().mockResolvedValue({
        approval_id: "a-1",
        status: "pending",
        counted_amount_cents: 78050n,
        difference_amount_cents: -1950n,
        note: "",
      }),
    });
    renderDetail(api);

    expect(await screen.findByText("Aguardando aprovação")).toBeInTheDocument();
    expect(screen.getByText(/A sessão continua aberta até a decisão/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Ver pedido" }))
      .toHaveAttribute("href", "#/m/financeiro/aprovacoes?id=a-1");
    expect(screen.queryByRole("button", { name: "Fechar caixa" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Concluir fechamento" })).toBeNull();
    const movement = screen.getByRole("button", { name: "Registrar movimento" });
    expect(movement).toBeDisabled();
    expect(movement).toHaveAttribute("aria-describedby", "cash-approval-block");
    expect(screen.getByText(/conclua ou aguarde a decisão antes de registrar movimento/))
      .toHaveAttribute("id", "cash-approval-block");
  });

  it("409 com aprovação antiga libera nova contagem sem reenviar o approval_id", async () => {
    const user = userEvent.setup();
    const api = fakeApi({
      getCashSession: vi.fn().mockImplementation(async () => api.closeCashSession.mock.calls.length === 2
        ? detailOf(session({ requiresApproval: true, approvalId: "a-2" }))
        : detailOf(
        session({ requiresApproval: true, approvalId: "a-1" }),
        { expectedAmountCents: null },
      )),
      getApproval: vi.fn().mockResolvedValue({
        status: "pending",
      }).mockResolvedValueOnce({ status: "approved", counted_amount_cents: 78050n })
        .mockResolvedValueOnce({ status: "approved", counted_amount_cents: 78050n }),
      closeCashSession: vi.fn()
        .mockRejectedValueOnce({ status: 409, code: "APPROVAL_NOT_GRANTED" })
        .mockRejectedValueOnce({ status: 409, code: "CASH_TOLERANCE_EXCEEDED", approvalId: "a-2" }),
    });
    renderDetail(api);

    await user.click(await screen.findByRole("button", { name: "Concluir fechamento" }));
    const form = within(await dialog());
    await user.click(form.getByRole("button", { name: "Concluir fechamento" }));
    expect(await form.findByText(/Informe a contagem novamente/)).toBeInTheDocument();
    expect(screen.getByText("Aprovação desatualizada")).toBeInTheDocument();
    expect(api.getApproval.mock.calls.filter(([id]) => id === "a-1")).toHaveLength(2);
    const input = form.getByLabelText("Valor contado (R$)");
    await waitFor(() => expect(input).toHaveValue("780,50"));
    expect(input).toBeEnabled();
    await user.clear(input);
    await user.type(input, "770,00");
    await user.click(form.getByRole("button", { name: "Fechar caixa" }));
    expect(api.closeCashSession).toHaveBeenNthCalledWith(2, "s1", {
      countedAmountCents: 77000n,
      note: "",
      idempotencyKey: expect.any(String),
    });
    expect(api.closeCashSession.mock.calls[1][1].idempotencyKey)
      .not.toBe(api.closeCashSession.mock.calls[0][1].idempotencyKey);
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.getByRole("link", { name: "Ver pedido" }))
      .toHaveAttribute("href", "#/m/financeiro/aprovacoes?id=a-2"));
    expect(screen.getByText("Aguardando aprovação")).toBeInTheDocument();
    expect(screen.queryByText("Aprovação desatualizada")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Registrar movimento" })).toBeDisabled();
    expect(api.closeCashSession).toHaveBeenCalledTimes(2);
  });

  it("sessão fechada exibe o desfecho da aprovação sem instrução para concluir", async () => {
    const api = fakeApi({
      getCashSession: vi.fn().mockResolvedValue(detailOf(
        closedSession({ requiresApproval: true, approvalId: "a-1" }),
      )),
      getApproval: vi.fn().mockResolvedValue({ status: "approved" }),
    });
    renderDetail(api);

    expect(await screen.findByText("Aprovação concedida")).toBeInTheDocument();
    expect(screen.queryByText(/Conclua o fechamento/)).toBeNull();
    expect(screen.queryByRole("button", { name: "Concluir fechamento" })).toBeNull();
  });

  it("pedido aprovado: 'Concluir fechamento' envia approval_id e o valor aprovado", async () => {
    const user = userEvent.setup();
    const api = fakeApi({
      getCashSession: vi.fn().mockResolvedValue(
        detailOf(session({ requiresApproval: true, approvalId: "a-1" })),
      ),
      getApproval: vi.fn().mockResolvedValue({
        approval_id: "a-1",
        status: "approved",
        counted_amount_cents: 78050n,
        difference_amount_cents: -1950n,
        note: "confere com o comprovante",
      }),
    });
    renderDetail(api);

    expect(await screen.findByText("Aprovação concedida")).toBeInTheDocument();
    expect(screen.getByText(/não feche de novo para não criar outro pedido/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Concluir fechamento" }));

    const form = within(await dialog());
    await waitFor(() => expect(form.getByLabelText("Valor contado (R$)")).toHaveValue("780,50"));
    expect(form.getByLabelText("Valor contado (R$)")).toBeDisabled();
    await user.click(form.getByRole("button", { name: "Concluir fechamento" }));

    await waitFor(() =>
      expect(api.closeCashSession).toHaveBeenCalledWith("s1", {
        countedAmountCents: 78050n,
        note: "",
        idempotencyKey: expect.any(String),
        approvalId: "a-1",
      }),
    );
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("pedido rejeitado mostra o motivo e permite fechar de novo", async () => {
    const api = fakeApi({
      getCashSession: vi.fn().mockResolvedValue(
        detailOf(session({ requiresApproval: true, approvalId: "a-1" })),
      ),
      getApproval: vi.fn().mockResolvedValue({
        approval_id: "a-1",
        status: "rejected",
        counted_amount_cents: 78050n,
        difference_amount_cents: -1950n,
        note: "valor não confere",
      }),
    });
    renderDetail(api);

    expect(await screen.findByText("Pedido rejeitado")).toBeInTheDocument();
    expect(screen.getByText(/valor não confere/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Fechar caixa" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Registrar movimento" })).toBeEnabled();
  });

  it("pedido aprovado com esperado alterado libera um novo fechamento", async () => {
    const api = fakeApi({
      getCashSession: vi.fn().mockResolvedValue(
        detailOf(session({ requiresApproval: true, approvalId: "a-1", expectedAmountCents: 82000n })),
      ),
      getApproval: vi.fn().mockResolvedValue({
        approval_id: "a-1",
        status: "approved",
        expected_amount_cents: 80000n,
        counted_amount_cents: 78050n,
        difference_amount_cents: -1950n,
        note: "",
      }),
    });
    renderDetail(api);

    expect(await screen.findByText("Aprovação desatualizada")).toBeInTheDocument();
    expect(screen.getByText(/Informe a contagem novamente/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Fechar caixa" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Concluir fechamento" })).toBeNull();
  });

  it("409 de pedido já aprovado: o diálogo conclui o fechamento com approval_id", async () => {
    const user = userEvent.setup();
    const api = fakeApi();
    api.closeCashSession.mockRejectedValueOnce({
      status: 409,
      code: "CASH_TOLERANCE_EXCEEDED",
      approvalId: "a-9",
      details: { difference_amount_cents: -1950 },
    });
    api.getApproval.mockResolvedValueOnce({
      approval_id: "a-9",
      status: "approved",
      counted_amount_cents: 78050n,
      difference_amount_cents: -1950n,
      note: "",
    });
    renderDetail(api);

    await user.click(await screen.findByRole("button", { name: "Fechar caixa" }));
    const form = within(await dialog());
    await user.type(form.getByLabelText("Valor contado (R$)"), "780,50");
    await user.click(form.getByRole("button", { name: "Fechar caixa" }));
    await user.click(form.getByRole("button", { name: "Confirmar fechamento" }));

    expect(await form.findByText("Aprovação concedida")).toBeInTheDocument();
    await user.click(form.getByRole("button", { name: "Concluir fechamento" }));

    await waitFor(() =>
      expect(api.closeCashSession).toHaveBeenLastCalledWith("s1", expect.objectContaining({
        countedAmountCents: 78050n,
        approvalId: "a-9",
      })),
    );
  });

  it("outro 409 sem pedido de aprovação no corpo continua erro e preserva os campos", async () => {
    const user = userEvent.setup();
    const api = fakeApi();
    // Mesmo código sem approval_id: não há prova de que o pedido foi criado,
    // então a tela não pode afirmar isso nem oferecer a fila.
    api.closeCashSession.mockRejectedValueOnce({ status: 409, code: "CASH_TOLERANCE_EXCEEDED" });
    renderDetail(api);

    await user.click(await screen.findByRole("button", { name: "Fechar caixa" }));
    const form = within(await dialog());
    await user.type(form.getByLabelText("Valor contado (R$)"), "780,50");
    await user.click(form.getByRole("button", { name: "Fechar caixa" }));
    await user.click(form.getByRole("button", { name: "Confirmar fechamento" }));

    expect(await form.findByRole("alert")).toHaveTextContent(/Não foi possível concluir a operação/);
    expect(form.getByLabelText("Valor contado (R$)")).toHaveValue("780,50");
    expect(form.queryByText("Pedido de aprovação criado")).toBeNull();
    expect(form.queryByRole("link", { name: "Ir para Aprovações" })).toBeNull();
  });

  it("campos com erro recebem aria-invalid e apontam para a mensagem (aria-describedby)", async () => {
    const user = userEvent.setup();
    const api = fakeApi();
    renderDetail(api);

    // Motivo vazio no movimento: o alerta é a descrição dos dois campos.
    await user.click(await screen.findByRole("button", { name: "Registrar movimento" }));
    await user.type(within(await dialog()).getByLabelText("Valor (R$)"), "10,00");
    await user.click(within(await dialog()).getByRole("button", { name: "Registrar movimento" }));

    const alert = await within(await dialog()).findByRole("alert");
    expect(alert).toHaveAttribute("id", "cash-movement-error");
    expect(within(await dialog()).getByLabelText("Motivo")).toHaveAttribute("aria-invalid", "true");
    expect(within(await dialog()).getByLabelText("Motivo")).toHaveAttribute("aria-describedby", "cash-movement-error");
    expect(within(await dialog()).getByLabelText("Valor (R$)")).toHaveAttribute("aria-describedby", "cash-movement-error");
    expect(api.recordCashMovement).not.toHaveBeenCalled();
  });

  it("sessão de outro operador sem nome: mostra o fallback e explica o bloqueio", async () => {
    const api = fakeApi({
      getCashSession: vi.fn().mockResolvedValue(detailOf(session({ userId: OTHER_USER_ID, openedByName: null }))),
    });
    renderDetail(api);

    const movementButton = await screen.findByRole("button", { name: "Registrar movimento" });
    expect(movementButton).toBeDisabled();
    expect(screen.getByRole("button", { name: "Fechar caixa" })).toBeDisabled();
    expect(screen.getByText("Nome não informado")).toBeInTheDocument();
    expect(screen.getByText(/Somente quem abriu a sessão/)).toBeInTheDocument();
  });

  it("403 no movimento preserva os campos e permite reenviar com a mesma chave", async () => {
    const user = userEvent.setup();
    const api = fakeApi();
    api.recordCashMovement.mockRejectedValueOnce(NOT_OPENER_ERROR);
    renderDetail(api);

    await user.click(await screen.findByRole("button", { name: "Registrar movimento" }));
    const form = within(await dialog());
    await user.click(form.getByRole("button", { name: "Saída" }));
    await user.type(form.getByLabelText("Valor (R$)"), "50,00");
    await user.type(form.getByLabelText("Motivo"), "Sangria");
    const submit = form.getByRole("button", { name: "Registrar movimento" });
    await user.click(submit);

    expect(await form.findByRole("alert")).toHaveTextContent(/Somente quem abriu a sessão/);
    expect(form.getByLabelText("Valor (R$)")).toHaveValue("50,00");
    expect(form.getByLabelText("Motivo")).toHaveValue("Sangria");
    expect(form.getByLabelText("Valor (R$)")).not.toHaveAttribute("aria-invalid");
    expect(form.getByRole("button", { name: "Saída" })).toHaveAttribute("aria-pressed", "true");
    expect(submit).toBeEnabled();
    await user.click(submit);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(api.recordCashMovement).toHaveBeenCalledTimes(2);
    expect(api.recordCashMovement.mock.calls[1]).toEqual(api.recordCashMovement.mock.calls[0]);
  });

  it("403 no fechamento com diferença preserva os campos e permite reconfirmar", async () => {
    const user = userEvent.setup();
    const api = fakeApi();
    api.closeCashSession.mockRejectedValueOnce(NOT_OPENER_ERROR);
    renderDetail(api);

    await user.click(await screen.findByRole("button", { name: "Fechar caixa" }));
    const form = within(await dialog());
    await user.type(form.getByLabelText("Valor contado (R$)"), "780,50");
    await user.type(form.getByLabelText("Observação (opcional)"), "Conferido");
    await user.click(form.getByRole("button", { name: "Fechar caixa" }));
    await user.click(form.getByRole("button", { name: "Confirmar fechamento" }));

    expect(await form.findByRole("alert")).toHaveTextContent(/Somente quem abriu a sessão/);
    expect(form.getByLabelText("Valor contado (R$)")).toHaveValue("780,50");
    expect(form.getByLabelText("Observação (opcional)")).toHaveValue("Conferido");
    expect(form.getByLabelText("Valor contado (R$)")).not.toHaveAttribute("aria-invalid");
    await user.click(form.getByRole("button", { name: "Fechar caixa" }));
    await user.click(form.getByRole("button", { name: "Confirmar fechamento" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(api.closeCashSession).toHaveBeenCalledTimes(2);
    expect(api.closeCashSession.mock.calls[1]).toEqual(api.closeCashSession.mock.calls[0]);
  });

  it("sem finance:write no detalhe: ações desabilitadas e motivo explícito", async () => {
    const api = fakeApi();
    renderDetail(api, { canWrite: false });

    const movementButton = await screen.findByRole("button", { name: "Registrar movimento" });
    expect(movementButton).toBeDisabled();
    expect(screen.getAllByText(/finance:write/).length).toBeGreaterThan(0);
  });

  it.each([false, true])("reconfirma após o 409 e informa divergência persistida: %s", async (changedDuringWrite) => {
    const user = userEvent.setup();
    let expectedAmountCents = 10000n;
    const api = fakeApi({
      getCashSession: vi.fn(async () => detailOf(session({ expectedAmountCents }))),
      closeCashSession: vi.fn(async () => closedSession({
        differenceAmountCents: changedDuringWrite ? -4600n : -4500n,
      })).mockRejectedValueOnce({
        status: 409,
        code: "CASH_EXPECTED_CHANGED",
        details: { expected_amount_cents: 10500 },
      }),
    });
    renderDetail(api);
    await user.click(await screen.findByRole("button", { name: "Fechar caixa" }));
    const form = within(await dialog());
    await user.type(form.getByLabelText("Valor contado (R$)"), "60,00");
    await user.click(form.getByRole("button", { name: "Fechar caixa" }));
    expect(await form.findByRole("group")).toHaveTextContent("40,00");

    expectedAmountCents = 10500n;
    await user.click(form.getByRole("button", { name: "Confirmar fechamento" }));
    expect(await form.findByText(/confirme novamente/)).toBeInTheDocument();
    expect(form.getByRole("group")).toHaveTextContent("45,00");
    expect(form.getByRole("group")).toHaveTextContent("105,00");
    expect(api.closeCashSession).toHaveBeenCalledTimes(1);
    expect(api.closeCashSession).toHaveBeenNthCalledWith(1, "s1", expect.objectContaining({
      countedAmountCents: 6000n,
      expectedAmountCents: 10000n,
    }));

    await user.click(form.getByRole("button", { name: "Confirmar fechamento" }));
    expect(api.closeCashSession).toHaveBeenCalledTimes(2);
    expect(api.closeCashSession).toHaveBeenNthCalledWith(2, "s1", expect.objectContaining({
      countedAmountCents: 6000n,
      expectedAmountCents: 10500n,
    }));
    if (changedDuringWrite) {
      const receipt = await form.findByRole("alert");
      expect(receipt).toHaveTextContent(/Diferença confirmada:.*45,00/);
      expect(receipt).toHaveTextContent(/Diferença registrada:.*46,00/);
      expect(form.queryByRole("button", { name: "Confirmar fechamento" })).not.toBeInTheDocument();
    } else {
      await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    }
  });
});
