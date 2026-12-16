import { expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/preact";
import "../../auth-session.js";
import "../../client-api.js";

it("abre a ajuda de Contas a pagar na lista, no detalhe e no diálogo de criação", async () => {
  const helpId = "erp-financeiro-contas-a-pagar";
  const helpTitle = "Guia de contas a pagar";
  const financeGuides = [
    ["Caixa/sessões", "caixa", "caixa-sessoes-e-conciliacao"],
    ["Pagamentos", "pagamentos", "erp-financeiro-pagamentos"],
    ["Aprovações", "aprovacoes", "erp-financeiro-aprovacoes"],
    ["Parcelas", "parcelas", "erp-financeiro-parcelas"],
    ["Parcelas", "parcelas?id=payable", "erp-financeiro-parcelas"],
    ["Contas a receber", "contas-a-receber", "erp-financeiro-contas-a-receber"],
    ["Categorias", "categorias", "erp-financeiro-categorias"],
  ];
  const user = { id: "user", companyId: "company", effectivePermissions: ["finance:read", "finance:write"] };
  const token = "x." + btoa(JSON.stringify({ tenant_id: "tenant", sub: user.id, company_id: user.companyId })) + ".x";
  const title = { id: "payable", direction: "payable", status: "open", description: "Fornecedor",
    amount_cents: 10000, paid_cents: 0, balance_cents: 10000 };
  let rejectHelp = false;
  const fetchImpl = vi.fn(async (url) => {
    const path = new URL(url, location.origin).pathname;
    if (rejectHelp && path.startsWith("/v1/help/")) {
      return Response.json({ code: "UNAUTHENTICATED" }, { status: 401 });
    }
    switch (path) {
      case "/v1/auth/login":
        return Response.json({ accessToken: token, refreshToken: "refresh", accessTokenExpiresIn: 600, user });
      case "/v1/users/me/visible-modules":
        return Response.json({ modules: ["finance"] });
      case "/v1/users/me/ui-preference":
        return Response.json({ navMode: "top", locale: "pt-BR" });
      case "/v1/finance/titles":
        return Response.json({ items: [title] });
      case "/v1/finance/categories":
        return Response.json({ items: [], next_offset: null });
      case "/v1/finance/titles/payable":
        return Response.json(title);
      case "/v1/finance/titles/payable/installments":
        return Response.json({ items: [{ ...title, number: 1 }] });
      case "/v1/finance/titles/payable/settlements":
        return Response.json({ items: [] });
      case "/v1/help/" + helpId:
        return Response.json({ helpId, title: helpTitle, locale: "pt-BR", version: 1,
          updatedAt: "2026-12-11", sections: [{ heading: "Telas relacionadas", blocks: [
            { type: "paragraph", spans: [{ t: "link", v: "Guia de parcelas", href: "erp-financeiro-parcelas" }] },
          ] }] });
      default:
        if (financeGuides.some(([, , id]) => path === "/v1/help/" + id)) {
          const id = path.split("/").at(-1);
          return Response.json({ helpId: id, title: id, locale: "pt-BR", version: 1,
            updatedAt: "2026-12-11", sections: [] });
        }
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
      expect(trigger).toHaveTextContent("?");
      expect(trigger.parentElement).toBe(screen.getByRole("tablist").parentElement);
      // O jsdom nao calcula layout. Apenas o acionador renderizado tem um retangulo.
      vi.spyOn(trigger, "getClientRects").mockReturnValue([{}]);

      for (const open of [
        () => fireEvent.click(trigger),
        () => fireEvent.keyDown(trigger, { key: "F1" }),
      ]) {
        const origin = location.href;
        const addListener = vi.spyOn(window, "addEventListener");
        const removeListener = vi.spyOn(window, "removeEventListener");
        trigger.focus();
        open();
        const dialog = await screen.findByRole("dialog", { name: "Ajuda contextual" });
        await within(dialog).findByRole("heading", { name: helpTitle });
        expect.soft(location.hash).toBe("#/ajuda/" + helpId);
        const registrations = addListener.mock.calls.filter(([type]) => type === "hashchange");
        expect(registrations).toHaveLength(1);
        const guideUrl = location.href;
        history.replaceState(history.state, "", origin);
        window.dispatchEvent(new HashChangeEvent("hashchange"));
        expect(dialog).toBeInTheDocument();
        history.replaceState(history.state, "", guideUrl);
        const close = within(dialog).getByRole("button", { name: "Fechar" });
        expect(close).toHaveFocus();
        fireEvent.click(close);
        expect(removeListener).toHaveBeenCalledWith(...registrations[0]);
        expect(location.href).toBe(origin);
        expect(trigger).toHaveFocus();
        expect(dialog).not.toBeInTheDocument();
        addListener.mockRestore();
        removeListener.mockRestore();
      }
      vi.restoreAllMocks();
    }
    const requests = fetchImpl.mock.calls.map(([url]) => String(url)).filter((url) => url.includes("/v1/help/"));
    expect(requests).toEqual(Array(5).fill("/v1/help/" + helpId + "?locale=pt-BR"));

    const payableHash = location.hash;
    fireEvent.click(screen.getByRole("button", { name: "Abrir ajuda desta tela" }));
    const related = await screen.findByRole("button", { name: "Guia de parcelas" });
    fireEvent.click(related);
    await screen.findByRole("heading", { name: "erp-financeiro-parcelas" });
    expect(location.hash).toBe("#/ajuda/erp-financeiro-parcelas");
    fireEvent.click(screen.getByRole("button", { name: "Fechar" }));
    expect(location.hash).toBe(payableHash);

    for (const [name, tab, id] of financeGuides) {
      location.hash = "#/m/financeiro/" + tab;
      await waitFor(() => expect(screen.getByRole("tab", { name, selected: true })).toBeVisible());
      const trigger = screen.getByRole("button", { name: "Abrir ajuda desta tela" });
      expect(trigger).toBeVisible();
      expect(trigger).toHaveTextContent("?");
      vi.spyOn(trigger, "getClientRects").mockReturnValue([{}]);
      const origin = location.href;
      trigger.focus();
      if (tab === "aprovacoes") fireEvent.click(trigger);
      else fireEvent.keyDown(trigger, { key: "F1" });
      await screen.findByRole("heading", { name: id });
      expect.soft(location.hash).toBe("#/ajuda/" + id);
      fireEvent.click(screen.getByRole("button", { name: "Fechar" }));
      expect(location.href).toBe(origin);
      expect(trigger).toHaveFocus();
      vi.restoreAllMocks();
    }

    location.hash = "#/ajuda/erp-financeiro-parcelas";
    const deep = await screen.findByRole("dialog", { name: "Ajuda contextual" });
    await within(deep).findByRole("heading", { name: "erp-financeiro-parcelas" });
    fireEvent.click(within(deep).getByRole("button", { name: "Fechar" }));
    expect(location.pathname).toBe("/");
    expect(location.hash).toBe("");

    async function signInAgain(expectedHash) {
      const password = await screen.findByLabelText("Senha");
      await waitFor(() => expect(screen.queryByRole("dialog", { name: "Ajuda contextual" })).not.toBeInTheDocument());
      fireEvent.input(screen.getByLabelText("E-mail"), { target: { value: "user@exemplo.test" } });
      fireEvent.input(password, { target: { value: "senha" } });
      fireEvent.click(screen.getByRole("button", { name: "Entrar" }));
      await waitFor(() => expect(location.hash).toBe(expectedHash));
      await screen.findByRole("button", { name: "Abrir ajuda desta tela" });
      expect(screen.queryByRole("dialog", { name: "Ajuda contextual" })).not.toBeInTheDocument();
    }

    const approvalsHash = "#/m/financeiro/aprovacoes";
    for (const [hash, tab] of [[payableHash, "Contas a pagar"], [approvalsHash, "Aprovações"]]) {
      location.hash = hash;
      await screen.findByRole("tab", { name: tab, selected: true });
      if (hash === payableHash) await screen.findByRole("heading", { name: "Parcelas" });
      rejectHelp = true;
      fireEvent.click(screen.getByRole("button", { name: "Abrir ajuda desta tela" }));
      await signInAgain(hash);
      rejectHelp = false;
    }

    location.hash = payableHash;
    await screen.findByRole("heading", { name: "Parcelas" });
    fireEvent.click(screen.getByRole("button", { name: "Abrir ajuda desta tela" }));
    await screen.findByRole("heading", { name: helpTitle });
    fireEvent.click(screen.getByRole("button", { name: "Fechar" }));
    // Reutiliza a entrada para que a navegação não descarte um estado residual.
    history.replaceState(history.state, "", approvalsHash);
    window.dispatchEvent(new HashChangeEvent("hashchange"));
    await screen.findByRole("tab", { name: "Aprovações", selected: true });
    ctx.session.expire();
    await signInAgain(approvalsHash);
  } finally {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    delete window.__cwCtx;
    delete window.__cwSwitcher;
    sessionStorage.clear();
  }
}, 30000);
