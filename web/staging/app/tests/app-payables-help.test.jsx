import { expect, it, vi } from "vitest";
import { fireEvent, screen, within } from "@testing-library/preact";
import "../../auth-session.js";
import "../../client-api.js";

it("abre a ajuda de Contas a pagar na lista, no detalhe e no diálogo de criação", async () => {
  const helpId = "erp-financeiro-contas-a-pagar";
  const helpTitle = "Guia de contas a pagar";
  const user = { id: "user", companyId: "company", effectivePermissions: ["finance:read", "finance:write"] };
  const token = "x." + btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId })) + ".x";
  const title = { id: "payable", direction: "payable", status: "open", description: "Fornecedor",
    amount_cents: 10000, paid_cents: 0, balance_cents: 10000 };
  const fetchImpl = vi.fn(async (url) => {
    const path = new URL(url, location.origin).pathname;
    switch (path) {
      case "/v1/auth/login":
        return Response.json({ accessToken: token, refreshToken: "refresh", accessTokenExpiresIn: 600, user });
      case "/v1/users/me/visible-modules":
        return Response.json({ modules: ["finance"] });
      case "/v1/users/me/ui-preference":
        return Response.json({ navMode: "top", locale: "pt-BR" });
      case "/v1/finance/titles":
        return Response.json({ items: [title] });
      case "/v1/finance/titles/payable":
        return Response.json(title);
      case "/v1/finance/titles/payable/installments":
        return Response.json({ items: [{ ...title, number: 1 }] });
      case "/v1/finance/titles/payable/settlements":
        return Response.json({ items: [] });
      case "/v1/help/" + helpId:
        return Response.json({ helpId, title: helpTitle, locale: "pt-BR", version: 1,
          updatedAt: "2026-12-11", sections: [] });
      default:
        return Response.json({}, { status: 404 });
    }
  });
  window.AMPARIUS_CONFIG = { apiBase: "" };
  vi.stubGlobal("fetch", fetchImpl);
  document.body.innerHTML = '<div id="app"></div>';
  history.replaceState(null, "", "#/m/financeiro/contas-a-pagar");
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
    this.querySelector("[autofocus]").focus();
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
    this.dispatchEvent(new Event("close"));
  };
  const { bootstrapSession } = await import("@/session");
  const ctx = bootstrapSession(window);
  await ctx.session.login("user@exemplo.test", "senha");
  window.__cwCtx = ctx;
  window.__cwSwitcher = null;
  await import("@/AuthenticatedApp.jsx");
  await import("@/app.js");

  try {
    fireEvent.click(await screen.findByRole("button", { name: "Nova conta" }, { timeout: 15000 }));
    const create = await screen.findByRole("dialog", { name: "Nova conta" });
    const form = within(create);
    const amount = form.getByLabelText("Valor (R$)");
    const due = form.getByLabelText("Vencimento");
    fireEvent.input(amount, { target: { value: "12,34" } });
    fireEvent.input(due, { target: { value: "2026-12-22" } });
    const help = form.getByRole("button", { name: /Abrir ajuda/ });
    help.focus();
    fireEvent.click(help);
    const panel = await form.findByRole("dialog", { name: "Ajuda contextual" });
    await within(panel).findByRole("heading", { name: helpTitle });
    expect(amount).toBeInTheDocument();
    expect(amount).toHaveValue("12,34");
    expect(due).toHaveValue("2026-12-22");

    const close = within(panel).getByRole("button", { name: "Fechar" });
    expect(close).toHaveFocus();
    fireEvent.keyDown(close, { key: "Escape" });
    expect(panel).not.toBeInTheDocument();
    expect(create).toBeInTheDocument();
    expect(amount).toHaveValue("12,34");
    expect(due).toHaveValue("2026-12-22");
    expect(help).toHaveFocus();
    fireEvent.keyDown(help, { key: "Escape" });
    expect(create).not.toBeInTheDocument();

    for (const detail of [false, true]) {
      if (detail) {
        const link = screen.getByRole("link", { name: "Fornecedor" });
        location.hash = link.hash;
        await screen.findByRole("heading", { name: "Parcelas" });
      } else {
        await screen.findByRole("link", { name: "Fornecedor" }, { timeout: 15000 });
      }
      const trigger = screen.getByRole("button", { name: "Abrir ajuda desta tela" });
      expect(trigger).toBeVisible();
      expect(trigger).toHaveAttribute("data-help", "erp.finance.payables");
      // O jsdom nao calcula layout. Apenas o acionador renderizado tem um retangulo.
      vi.spyOn(trigger, "getClientRects").mockReturnValue([{}]);

      for (const open of [
        () => fireEvent.click(trigger),
        () => fireEvent.keyDown(trigger, { key: "F1" }),
      ]) {
        trigger.focus();
        open();
        const dialog = await screen.findByRole("dialog", { name: "Ajuda contextual" });
        await within(dialog).findByRole("heading", { name: helpTitle });
        const close = within(dialog).getByRole("button", { name: "Fechar" });
        expect(close).toHaveFocus();
        fireEvent.click(close);
        expect(trigger).toHaveFocus();
        expect(dialog).not.toBeInTheDocument();
      }
      vi.restoreAllMocks();
    }
    const requests = fetchImpl.mock.calls.map(([url]) => String(url)).filter((url) => url.includes("/v1/help/"));
    expect(requests).toEqual(Array(5).fill("/v1/help/" + helpId + "?locale=pt-BR"));
  } finally {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    delete window.__cwCtx;
    delete window.__cwSwitcher;
    sessionStorage.clear();
  }
}, 30000);
