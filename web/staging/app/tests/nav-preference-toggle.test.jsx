// CW-04: o controle de preferência exercita GET/PUT de verdade, com estados
// de carregamento e de erro. Nada de estado local como verdade.
import { describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";

import { NavPreferenceToggle } from "@/NavPreferenceToggle";
import { PREFERENCE_PATH } from "@/tenant/ui-preference";

function fakeCtx(handler) {
  const calls = [];
  return {
    calls,
    apiBase: "",
    fetchImpl: async (url, init = {}) => {
      const call = { url, method: init.method || "GET", body: init.body };
      calls.push(call);
      return handler(call);
    },
    session: { getAccessToken: () => "tok" },
  };
}

function ok(navMode) {
  return { ok: true, status: 200, json: async () => ({ navMode }) };
}

describe("preferência de navegação", () => {
  it("lê o valor do servidor ao montar e aplica (GET)", async () => {
    const ctx = fakeCtx(() => ok("sidebar"));
    const onApplied = vi.fn();

    render(<NavPreferenceToggle ctx={ctx} onApplied={onApplied} />);

    await waitFor(() =>
      expect(screen.getByRole("radio", { name: /Menu lateral/ })).toHaveAttribute("aria-checked", "true"),
    );
    expect(screen.getByRole("radio", { name: /Ícones no topo/ })).toHaveAttribute("aria-checked", "false");
    expect(onApplied).toHaveBeenCalledWith("sidebar");
    expect(ctx.calls[0]).toMatchObject({ url: PREFERENCE_PATH, method: "GET" });
  });

  it("falha na leitura mostra erro e permite tentar de novo", async () => {
    const user = userEvent.setup();
    let attempt = 0;
    const ctx = fakeCtx(() => {
      attempt += 1;
      return attempt === 1 ? { ok: false, status: 500 } : ok("sidebar");
    });

    render(<NavPreferenceToggle ctx={ctx} />);

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Não foi possível ler sua preferência (HTTP_500).");

    await user.click(screen.getByRole("button", { name: "Tentar novamente" }));

    await waitFor(() =>
      expect(screen.getByRole("radio", { name: /Menu lateral/ })).toHaveAttribute("aria-checked", "true"),
    );
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("grava com PUT e só aplica depois da confirmação do servidor", async () => {
    const user = userEvent.setup();
    const ctx = fakeCtx((call) => (call.method === "PUT" ? { ok: true, status: 204 } : ok("top")));
    const onApplied = vi.fn();

    render(<NavPreferenceToggle ctx={ctx} onApplied={onApplied} />);
    const sidebar = await screen.findByRole("radio", { name: /Menu lateral/ });
    await waitFor(() => expect(sidebar).toHaveAttribute("aria-checked", "false"));

    await user.click(sidebar);

    await waitFor(() => expect(sidebar).toHaveAttribute("aria-checked", "true"));
    const put = ctx.calls.find((call) => call.method === "PUT");
    expect(put.url).toBe(PREFERENCE_PATH);
    expect(JSON.parse(put.body)).toEqual({ navMode: "sidebar" });
    expect(onApplied).toHaveBeenLastCalledWith("sidebar");
  });

  it("falha na gravação mantém a opção anterior e mostra o erro", async () => {
    const user = userEvent.setup();
    const ctx = fakeCtx((call) => (call.method === "PUT" ? { ok: false, status: 500 } : ok("top")));
    const onApplied = vi.fn();

    render(<NavPreferenceToggle ctx={ctx} onApplied={onApplied} />);
    const top = await screen.findByRole("radio", { name: /Ícones no topo/ });
    const sidebar = screen.getByRole("radio", { name: /Menu lateral/ });
    await waitFor(() => expect(top).toHaveAttribute("aria-checked", "true"));

    await user.click(sidebar);

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Não foi possível salvar a preferência (HTTP_500).");
    expect(top).toHaveAttribute("aria-checked", "true", "nada é aplicado sem confirmação");
    expect(sidebar).toHaveAttribute("aria-checked", "false");
    expect(onApplied).not.toHaveBeenCalledWith("sidebar");
  });
});
