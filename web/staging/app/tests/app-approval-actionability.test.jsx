import { expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import "../../auth-session.js";
import "../../client-api.js";

const reasons = [
  ["cash_session_not_pending","A sessão de caixa não está mais aguardando aprovação."],
  ["cash_session_already_linked","O fechamento desta sessão já está vinculado a outro pedido."],
  ["amount_snapshot_changed","Os valores da sessão mudaram desde o pedido."],
  ["cash_session_missing","A sessão de caixa não existe mais."],
  ["cash_batch_not_pending","O lote de caixa não está mais aguardando aprovação."],
  ["cash_batch_missing","O lote de caixa não existe mais."],
  ["status_pending", "Este pedido não pode mais ser decidido."],
  ["cash_future", "Este pedido não pode mais ser decidido."],
];

it("aplica os motivos vindos da API na lista e no detalhe", async () => {
  const route = "#/m/financeiro/aprovacoes";
  const user = { id: "operator", companyId: "company", effectivePermissions: [
    "finance:read", "finance:approve_cash", "finance:approve_cash_batch",
  ] };
  const accessToken = "x." + btoa(JSON.stringify({
    tenant_id: "tenant", company_id: user.companyId, sub: user.id,
  })) + ".x";
  const pending = { company_id: user.companyId, requested_by: "other", status: "pending",
    amount_cents: 1000, requested_at: "2026-12-12T12:00:00Z", kind: "cash_close" };
  const items = reasons.map(([reason], index) => ({
    ...pending, approval_id: String(index), subject_id: "referência-" + index, kind: reason.startsWith("cash_batch") ? "cash_batch" : "cash_close",
    actionable: false, blocked_reason: reason,
  })).concat(
    { ...pending, approval_id: "enabled", actionable: true },
    { ...pending, approval_id: "legacy" },
  );
  const fetchImpl = vi.fn(async (url) => {
    const { pathname } = new URL(url, location.origin);
    const detail = pathname.match(/^\/v1\/finance\/approvals\/([^/]+)$/);
    if (detail) {
      const item = items.find((row) => row.approval_id === detail[1]);
      return item ? Response.json(item) : Response.json({}, { status: 404 });
    }
    switch (pathname) {
      case "/v1/auth/login":
        return Response.json({ accessToken, refreshToken: "refresh", accessTokenExpiresIn: 600, user });
      case "/v1/users/me/visible-modules":
        return Response.json({ modules: ["finance"] });
      case "/v1/users/me/ui-preference":
        return Response.json({ navMode: "top", locale: "pt-BR" });
      case "/v1/finance/approvals":
        return Response.json({ items: [items[0], items.at(-2), ...items.slice(1, -2), items.at(-1)] });
      default:
        return Response.json({}, { status: 404 });
    }
  });
  vi.stubGlobal("fetch", fetchImpl);
  window.AMPARIUS_CONFIG = { apiBase: "" };
  document.body.innerHTML = '<div id="app"></div>';
  history.replaceState(null, "", route);

  const keyboard = userEvent.setup();
  async function check(view, reason) {
    const approve = view.getByRole("button", { name: "Aprovar" });
    const reject = view.getByRole("button", { name: "Rejeitar" });
    if (!reason) {
      expect(approve).toBeEnabled();
      expect(reject).toBeEnabled();
      expect(view.queryByText("Não decidível")).toBeNull();
      return;
    }
    expect(view.getByText("Não decidível")).toBeVisible();
    expect(view.getByText(reason)).toBeVisible();
    expect(view.queryByText(/status_pending|cash_future/)).toBeNull();
    for (const button of [approve, reject]) {
      expect(button).toBeDisabled();
      expect(button).toHaveAttribute("title", reason);
      fireEvent.click(button);
    }
    expect(screen.queryByRole("dialog")).toBeNull();
    for (let step = 0; step < 3; step++) {
      await keyboard.tab();
      expect(approve).not.toHaveFocus();
      expect(reject).not.toHaveFocus();
    }
  }

  try {
    const { bootstrapSession } = await import("@/session");
    const ctx = bootstrapSession(window);
    await ctx.session.login("user@exemplo.test", "senha");
    window.__cwCtx = ctx;
    window.__cwSwitcher = null;
    await import("@/AuthenticatedApp.jsx");
    await import("@/app.js");

    const rows = within(await screen.findByRole("table", {}, { timeout: 15000 })).getAllByRole("row");
    const sorted = [...items.slice(-2), ...items.slice(0, -2)];
    for (const [index, item] of sorted.entries()) {
      const row = within(rows[index + 1]);
      row.getByRole("link").focus();
      await check(row, reasons[item.approval_id]?.[1]);
      expect(row.getByRole("link").hash).toBe(route + "?id=" + item.approval_id);
    }
    for (const [index, item] of items.entries()) {
      location.hash = route + "?id=" + item.approval_id;
      const back = await screen.findByRole("link", { name: /voltar/i });
      await waitFor(() => expect(screen.queryByRole("table")).toBeNull());
      if (reasons[index]) {
        await screen.findByText(reasons[index][1]);
        expect(screen.queryByText(item.subject_id)).toBeNull();
      } else await waitFor(() => expect(screen.getByRole("button", { name: "Aprovar" })).toBeEnabled());
      back.focus();
      await check(screen, reasons[index]?.[1]);
    }
    expect(fetchImpl.mock.calls.some(([url]) => String(url).endsWith("/decision"))).toBe(false);
  } finally {
    vi.unstubAllGlobals();
    sessionStorage.clear();
    delete window.__cwCtx;
    delete window.__cwSwitcher;
  }
}, 30000);
