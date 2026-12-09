// Cartao 20FbV5N8: 401 vindo de ctx.clientAPI (modulo, ex. Aprovacoes) encerra
// a sessao pelo mesmo expire() e volta ao login com a mensagem. Usa as pecas
// reais: auth-session.js + client-api.js classicos, bootstrapSession, a
// AuthenticatedApp e a ApprovalQueue de producao.
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import { useState } from "preact/hooks";
import "../../auth-session.js";
import "../../client-api.js";
import { AuthenticatedApp } from "@/AuthenticatedApp";
import { Login } from "@/Login";
import { bootstrapSession, expireIfCurrent } from "@/session";
import { resetQueryClientForTests } from "@/tenant/query";

beforeEach(() => {
  resetQueryClientForTests();
  sessionStorage.clear();
  location.hash = "#/m/financeiro/aprovacoes";
});

const TOKEN = "x." + btoa(JSON.stringify({
  tenant_id: "tenant", company_id: "company", sub: "user",
})) + ".x";
const USER = { id: "user", companyId: "company", email: "marina@exemplo.test", effectivePermissions: ["finance:read"] };

function json(status, payload) {
  return { ok: status >= 200 && status < 300, status, headers: { get: () => null }, json: async () => payload };
}

function installWindowFetch({ approvalsStatus = 401 } = {}) {
  const calls = [];
  const fetchImpl = vi.fn(async (url, init) => {
    const path = String(url);
    calls.push({ path, init });
    if (path.endsWith("/v1/auth/login")) {
      return json(200, { accessToken: TOKEN, refreshToken: "refresh", accessTokenExpiresIn: 600, user: USER });
    }
    if (path.includes("/v1/users/me/visible-modules")) return json(200, { modules: ["finance"] });
    if (path.includes("/v1/users/me/ui-preference")) return json(200, { navMode: "top", locale: "pt-BR" });
    if (path.includes("/v1/finance/approvals")) {
      return approvalsStatus === 401
        ? json(401, { code: "AUTHENTICATION_REQUIRED", message: "sem token" })
        : json(200, { items: [] });
    }
    if (path.includes("/v1/companies")) return json(200, { items: [] });
    return json(404, { code: "NOT_FOUND" });
  });
  window.fetch = fetchImpl;
  window.AMPARIUS_CONFIG = { apiBase: "" };
  return calls;
}

function AppHarness({ ctx, initialEmail }) {
  const [expired, setExpired] = useState(false);
  if (expired) {
    return <Login ctx={ctx} catalog={null} initialEmail={initialEmail} sessionExpired
      onAuthenticated={() => {}} />;
  }
  return <AuthenticatedApp ctx={ctx} switcher={null} userEmail={initialEmail}
    onLoggedOut={() => {}} onSessionExpired={() => setExpired(true)} />;
}

it("401 de Aprovacoes volta ao login com a mensagem e limpa a sessao", async () => {
  const calls = installWindowFetch();
  const ctx = bootstrapSession(window);
  await ctx.session.login("marina@exemplo.test", "senha");
  expect(ctx.session.isAuthenticated()).toBe(true);

  render(<AppHarness ctx={ctx} initialEmail="marina@exemplo.test" />);
  expect(await screen.findByRole("status", {}, { timeout: 5000 }))
    .toHaveTextContent("Sessão expirada. Entre novamente.");
  await waitFor(() => expect(ctx.session.isAuthenticated()).toBe(false));
  expect(screen.getByLabelText("E-mail")).toHaveValue("marina@exemplo.test");
  expect(sessionStorage.getItem("amparius.auth.refreshToken")).toBeNull();
  expect(calls.filter((call) => call.path.includes("/v1/finance/approvals")).length).toBe(1);
});

it("401 com token vigente encerra a sessao; resposta tardia de A nao derruba B", () => {
  const expire = vi.fn();
  expect(expireIfCurrent({ getAccessToken: () => "token-a", expire }, "token-a")).toBe(true);
  expect(expire).toHaveBeenCalledWith("UNAUTHORIZED");

  expire.mockClear();
  expect(expireIfCurrent({ getAccessToken: () => "token-b", expire }, "token-a")).toBe(false);
  expect(expire).not.toHaveBeenCalled();

  expect(expireIfCurrent({ getAccessToken: () => "token-b", expire }, "")).toBe(false);
  expect(expire).not.toHaveBeenCalled();
});
