// 8X6wsx36: Financeiro em es-419. Aprovações (fila, detalhe, confirmação) e os
// rótulos que faltavam em "Abrir caja" usam o catálogo finance; com a
// preferência es-419 nada pode continuar em pt-BR. Os catálogos reais são os
// mesmos carregados em runtime (load-finance.js), sem cópia no teste.
import { beforeEach, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/preact-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import { Language } from "@/i18n";
import shellEs from "@/locales/es-419.json";
import financeEs from "@/locales/finance.es-419.json";
import { ApprovalQueue } from "@/modules/financeiro/ApprovalQueue";
import FinanceiroModule from "@/modules/financeiro/index.js";
import { CaixaPanel } from "@/modules/financeiro/CaixaPanel";
import { resetQueryClientForTests } from "@/tenant/query";

const read = "finance:read";
const approve = "finance:approve_payment";
const pending = {
  approval_id: "a1", company_id: "company", requested_by: "requester",
  kind: "payment_release", status: "pending", amount_cents: 123456n,
  requested_at: "2026-12-06T00:00:00Z",
};

const esMessages = { ...shellEs, ...financeEs };

function renderEs(node) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: 0 } } });
  render(<Language.Provider value={{ locale: "es-419", messages: esMessages }}>
    <QueryClientProvider client={client}>{node}</QueryClientProvider>
  </Language.Provider>);
  return client;
}

function approvalsCtx({ permissions = [read, approve], rows = [pending], decide } = {}) {
  const user = { id: "operator", companyId: "company", effectivePermissions: permissions };
  const claims = btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId }));
  const api = {
    listApprovals: vi.fn().mockResolvedValue(rows),
    getApproval: vi.fn(async (id) => rows.find((row) => row.approval_id === id)),
    listCompanies: vi.fn().mockResolvedValue({ items: [] }),
    decideApproval: decide || vi.fn().mockResolvedValue({}),
  };
  return { ctx: { session: { currentUser: () => user, getAccessToken: () => "header." + claims + ".signature" }, clientAPI: api }, api };
}

function cashApi() {
  return {
    listCashSessions: vi.fn().mockResolvedValue({ items: [
      { id: "s1", userId: "u1", status: "open", pointId: "p1", openedAt: "2026-12-01T14:00:00Z",
        openingAmountCents: 80000n, expectedAmountCents: 80000n, countedAmountCents: null, differenceAmountCents: null },
    ], nextCursor: null }),
    getCashSession: vi.fn(),
    listCashMovements: vi.fn().mockResolvedValue([]),
    listCashPoints: vi.fn().mockResolvedValue([
      { id: "p1", company_id: "company", name: "Loja 1", code: "01", status: "active" },
      { id: "p2", company_id: "company", name: "Loja 2", code: "02", status: "active" },
    ]),
    openCashSession: vi.fn(),
    closeCashSession: vi.fn(),
    recordCashMovement: vi.fn(),
  };
}

beforeEach(resetQueryClientForTests);

it("Financeiro: a aba Aprovações aparece como Aprobaciones em es-419", async () => {
  const { ctx } = approvalsCtx();
  renderEs(<FinanceiroModule ctx={ctx} activeTab="aprovacoes" onTabChange={() => {}} />);

  expect(await screen.findByRole("tab", { name: "Aprobaciones" })).toBeVisible();
  expect(screen.queryByRole("tab", { name: "Aprovações" })).toBeNull();
  expect(await screen.findByRole("region", { name: "Aprobaciones financieras" })).toBeVisible();
});

it("Aprovações: fila inteira em es-419, sem resíduo de pt-BR", async () => {
  const { ctx } = approvalsCtx();
  renderEs(<ApprovalQueue ctx={ctx} />);

  expect(await screen.findByRole("region", { name: "Aprobaciones financieras" })).toBeVisible();
  expect(await screen.findByRole("cell", { name: "Baja por pagar" })).toBeVisible();
  expect(screen.getByText("Pendiente")).toBeVisible();
  expect(screen.getByRole("link", { name: "Ver detalle" })).toBeVisible();
  expect(screen.getByRole("button", { name: "Aprobar" })).toBeVisible();
  expect(screen.getByRole("button", { name: "Rechazar" })).toBeVisible();
  expect(screen.getByLabelText("Estado")).toBeVisible();
  expect(screen.getByLabelText("Tipo")).toBeVisible();

  for (const pt of ["Aprovações financeiras", "Pendentes", "Ver detalhe", "Rejeitar", "Solicitação", "Ações"]) {
    expect(screen.queryByText(pt)).toBeNull();
  }
});

it("Aprovações: autoaprovação explica em espanhol e bloqueia", async () => {
  const { ctx } = approvalsCtx({ rows: [{ ...pending, requested_by: "operator" }] });
  renderEs(<ApprovalQueue ctx={ctx} />);

  const button = await screen.findByRole("button", { name: "Aprobar" });
  expect(button).toBeDisabled();
  expect(button).toHaveAttribute("title", "Usted presentó esta solicitud y no puede decidirla.");
  expect(screen.queryByText(/Você solicitou/)).toBeNull();
});

it("Aprovações: detalhe em es-419", async () => {
  const { ctx } = approvalsCtx({
    rows: [{ ...pending, status: "approved", subject_type: "installment", difference_amount_cents: -1250n }],
  });
  renderEs(<ApprovalQueue ctx={ctx} detailId="a1" />);

  expect(await screen.findByRole("heading", { name: "Solicitud de aprobación" })).toBeVisible();
  expect(await screen.findByText("Solicitado por")).toBeVisible();
  expect(screen.getByRole("link", { name: "Volver a la cola" })).toBeVisible();
  expect(screen.getByText("Solicitado por")).toBeVisible();
  expect(screen.getByText("Solicitado el")).toBeVisible();
  expect(screen.getByText("Diferencia")).toBeVisible();
  expect(screen.getByRole("link", { name: "Ir a Cuotas" })).toBeVisible();
  for (const pt of ["Pedido de aprovação", "Solicitado em", "Diferença", "Ir para Parcelas", "Voltar para a fila"]) {
    expect(screen.queryByText(pt)).toBeNull();
  }
});

it("Aprovações: confirmação e retorno em es-419", async () => {
  const user = userEvent.setup();
  const { ctx, api } = approvalsCtx();
  renderEs(<ApprovalQueue ctx={ctx} />);

  await user.click(await screen.findByRole("button", { name: "Aprobar" }));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getByText("Aprobar solicitud")).toBeVisible();
  expect(within(dialog).getByText("La baja deberá repetirse manualmente.")).toBeVisible();
  expect(within(dialog).getByLabelText("Motivo (opcional)")).toBeVisible();
  expect(within(dialog).getByRole("button", { name: "Confirmar aprobación" })).toBeVisible();
  expect(within(dialog).getByRole("button", { name: "Cancelar" })).toBeVisible();

  fireEvent.submit(dialog.querySelector("form"));
  expect(await screen.findByText("Solicitud aprobada.")).toBeVisible();
  expect(api.decideApproval).toHaveBeenCalledExactlyOnceWith("a1", { decision: "approved", note: undefined });
});

it("Abrir caja: rótulos de ponto e caixa ocupada em es-419", async () => {
  const user = userEvent.setup();
  const api = cashApi();
  renderEs(<CaixaPanel ctx={{ session: { currentUser: () => ({ id: "u1", companyId: "company", roles: [], effectivePermissions: ["finance:read", "finance:write"] }) }, clientAPI: api }} />);

  await user.click(await screen.findByRole("button", { name: "Abrir caja" }));
  const dialog = await screen.findByRole("dialog");
  expect(await within(dialog).findByLabelText("Punto de caja")).toBeVisible();
  expect(within(dialog).getByRole("option", { name: "Seleccione un punto" })).toBeVisible();
  expect(await within(dialog).findByRole("option", { name: /Loja 1.*caja ya abierta/ })).toBeDisabled();
  expect(within(dialog).getByRole("option", { name: "Loja 2 (02)" })).toBeEnabled();

  for (const pt of ["Ponto de caixa", "Selecione um ponto", "caixa já aberto"]) {
    expect(within(dialog).queryByText(pt, { exact: false })).toBeNull();
  }
  await waitFor(() => expect(api.listCashPoints).toHaveBeenCalled());
});
