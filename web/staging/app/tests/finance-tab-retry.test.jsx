import { afterEach, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/preact";
import FinanceiroModule from "@/modules/financeiro/index";
import { loaders } from "@/modules/financeiro/panel-loaders";
import { getQueryClient } from "@/tenant/query";

afterEach(() => {
  vi.restoreAllMocks();
  getQueryClient().clear();
  history.replaceState(null, "", "/");
});

it.each(["aprovacoes", "parcelas", "contas-a-pagar"])("recupera a aba %s no detalhe", async (tab) => {
  const detailRoute = tab + "?id=target";
  const load = vi.spyOn(loaders, tab)
    .mockRejectedValueOnce(new Error("chunk indisponivel"))
    .mockResolvedValue({ default: ({ detailId }) => <h2>Detalhe {detailId}</h2> });
  const globalError = vi.fn();
  window.addEventListener("error", globalError);
  window.addEventListener("unhandledrejection", globalError);
  const ctx = {
    session: { currentUser: () => ({ id: "operator", companyId: "A", roles: [], effectivePermissions: ["finance:read", "finance:write"] }) },
    clientAPI: {
      listCashSessions: vi.fn(async () => ({ items: [] })),
      listCashPoints: vi.fn(async () => [{ id: "p1", company_id: "A", name: "Loja", code: "01", status: "active" }]),
    },
  };
  const panel = (route) => <FinanceiroModule ctx={ctx} activeTab={route} />;
  history.replaceState(null, "", "#/m/financeiro/" + detailRoute);
  try {
    const view = render(panel(detailRoute));
    expect(await screen.findByRole("alert")).toHaveTextContent("N\u00e3o foi poss\u00edvel carregar esta aba.");
    fireEvent.click(screen.getByRole("button", { name: "Tentar novamente" }));
    expect(await screen.findByRole("heading", { name: "Detalhe target" })).toBeVisible();
    expect(load).toHaveBeenCalledTimes(2);
    expect(location.hash).toBe("#/m/financeiro/" + detailRoute);

    // Simula nova entrada fria e troca de aba enquanto o erro est\u00e1 vis\u00edvel.
    view.unmount();
    load.mockRejectedValueOnce(new Error("chunk indisponivel novamente"));
    const reopened = render(panel(detailRoute));
    await screen.findByRole("alert");
    history.replaceState(null, "", "#/m/financeiro/caixa");
    reopened.rerender(panel("caixa"));
    await waitFor(() => expect(ctx.clientAPI.listCashSessions).toHaveBeenCalled());
    expect(await screen.findByRole("heading", { name: /Caixa/ })).toBeVisible();
    expect(screen.queryByRole("alert")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Abrir caixa" }));
    expect(await screen.findByRole("dialog")).toBeVisible();
    expect(await screen.findByRole("option", { name: "Loja (01)" })).toBeVisible();
    expect(globalError).not.toHaveBeenCalled();
  } finally {
    window.removeEventListener("error", globalError);
    window.removeEventListener("unhandledrejection", globalError);
  }
});
