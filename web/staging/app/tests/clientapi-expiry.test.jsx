// Cartao 20FbV5N8: 401 vindo de ctx.clientAPI (modulo, ex. Aprovacoes) encerra
// a sessao pelo mesmo expire() e volta ao login com a mensagem. Usa as pecas
// reais: auth-session.js + client-api.js classicos, bootstrapSession, a
// AuthenticatedApp e a ApprovalQueue de producao.
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/preact";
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
  return {
    ok: status >= 200 && status < 300, status, headers: { get: () => null },
    json: async () => payload,
    text: async () => JSON.stringify(payload),
  };
}

function installWindowFetch({ approvalsStatus = 401, approvals = [], decisionStatus = 0, user = USER, refreshStatus = 0, refreshCode = "REFRESH_INVALID" } = {}) {
  const calls = [];
  const fetchImpl = vi.fn(async (url, init) => {
    const path = String(url);
    calls.push({ path, init });
    if (path.endsWith("/v1/auth/login")) {
      return json(200, { accessToken: TOKEN, refreshToken: "refresh", accessTokenExpiresIn: 600, user });
    }
    if (path.endsWith("/v1/auth/refresh")) {
      return refreshStatus
        ? json(refreshStatus, { code: refreshCode })
        : json(200, { accessToken: TOKEN, refreshToken: "refresh2", accessTokenExpiresIn: 600, user });
    }
    if (path.includes("/v1/users/me/visible-modules")) return json(200, { modules: ["finance"] });
    if (path.includes("/v1/users/me/ui-preference")) return json(200, { navMode: "top", locale: "pt-BR" });
    if (path.includes("/v1/finance/approvals/") && path.endsWith("/decision")) {
      return decisionStatus
        ? json(decisionStatus, { code: "AUTHENTICATION_REQUIRED", message: "sem token" })
        : json(200, {});
    }
    if (path.includes("/v1/finance/approvals")) {
      return approvalsStatus === 401
        ? json(401, { code: "AUTHENTICATION_REQUIRED", message: "sem token" })
        : json(200, { items: approvals });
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
  expect(await screen.findByText("Sessão expirada. Entre novamente.", { selector: '[role="status"]' }, { timeout: 5000 }))
    .toHaveTextContent("Sessão expirada. Entre novamente.");
  await waitFor(() => expect(ctx.session.isAuthenticated()).toBe(false));
  expect(screen.getByLabelText("E-mail")).toHaveValue("marina@exemplo.test");
  expect(sessionStorage.getItem("amparius.auth.refreshToken")).toBeNull();
  expect(calls.filter((call) => call.path.includes("/v1/finance/approvals")).length).toBe(1);
});

it("login real com 401 (client-api + session) nao expira nem grava token", async () => {
  window.fetch = vi.fn(async () => json(401, { code: "AUTHENTICATION_REQUIRED" }));
  window.AMPARIUS_CONFIG = { apiBase: "" };
  const ctx = bootstrapSession(window);
  const reasons = [];
  ctx.session.setOnSessionExpired((reason) => reasons.push(reason));
  await expect(ctx.session.login("a@b.test", "errada")).rejects.toMatchObject({ status: 401 });
  expect(reasons).toEqual([]);
  expect(ctx.session.isAuthenticated()).toBe(false);
  expect(sessionStorage.getItem("amparius.auth.refreshToken")).toBeNull();
});

it("POST de decisao em Aprovacoes com 401 expira a sessao usando o token do envio", async () => {
  const approver = { ...USER, effectivePermissions: ["finance:read", "finance:approve_payment"] };
  const pending = {
    approval_id: "a1", company_id: "company", requested_by: "requester",
    kind: "payment_release", status: "pending", amount_cents: 123456,
    requested_at: "2026-12-06T00:00:00Z", subject_type: "installment", subject_id: "t1",
  };
  const calls = installWindowFetch({ approvalsStatus: 200, approvals: [pending], decisionStatus: 401, user: approver });
  const ctx = bootstrapSession(window);
  await ctx.session.login(USER.email, "senha");
  const sentToken = ctx.session.getAccessToken();
  const user = userEvent.setup();

  render(<AppHarness ctx={ctx} initialEmail={USER.email} />);
  // Sem depender dos rotulos: primeira acao de decisao dentro da secao de
  // aprovacoes e o submit do dialogo (type=submit).
  const section = await screen.findByRole("region", { name: "Aprovações financeiras" });
  await waitFor(() => expect(within(section).getAllByRole("button").length).toBeGreaterThan(0));
  await user.click(within(section).getAllByRole("button")[0]);
  const dialog = await screen.findByRole("dialog", {}, { timeout: 5000 });
  const submit = dialog.querySelector('button[type="submit"]');
  expect(submit).toBeTruthy();
  await user.click(submit);

  expect(await screen.findByRole("status", {}, { timeout: 5000 }))
    .toHaveTextContent("Sessão expirada. Entre novamente.");
  await waitFor(() => expect(ctx.session.isAuthenticated()).toBe(false));
  expect(sessionStorage.getItem("amparius.auth.refreshToken")).toBeNull();
  const decision = calls.find((call) => call.path.endsWith("/decision"));
  expect(decision).toBeTruthy();
  expect(decision.init.method).toBe("POST");
  expect(decision.init.headers.Authorization).toBe("Bearer " + sentToken);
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

it("troca de empresa com REFRESH_INVALID encerra a sessao e volta ao login (hPHaplP7)", async () => {
  // Rota neutra e Aprovacoes em 200: sem isso o 401 da propria Aprovacoes no
  // mount ja encerraria a sessao e o teste passaria mesmo sem a correcao.
  location.hash = "#/m/configuracoes";
  const calls = installWindowFetch({ approvalsStatus: 200, approvals: [], refreshStatus: 401, refreshCode: "REFRESH_INVALID" });
  const ctx = bootstrapSession(window);
  await ctx.session.login(USER.email, "senha");
  render(<AppHarness ctx={ctx} initialEmail={USER.email} />);
  await screen.findByRole("button", { name: "Sair" }, { timeout: 5000 });
  expect(calls.filter((call) => call.path.includes("/v1/finance/approvals"))).toHaveLength(0);

  await expect(ctx.session.switchCompany("outra-empresa"))
    .rejects.toMatchObject({ code: "SESSION_CLOSED" });
  const refreshCall = calls.find((call) => call.path.endsWith("/v1/auth/refresh"));
  expect(refreshCall.init.body).toContain("outra-empresa");

  expect(await screen.findByRole("status", {}, { timeout: 5000 }))
    .toHaveTextContent("Sessão expirada. Entre novamente.");
  await waitFor(() => expect(ctx.session.isAuthenticated()).toBe(false));
  expect(sessionStorage.getItem("amparius.auth.refreshToken")).toBeNull();
  expect(screen.queryByText(/REFRESH_INVALID/)).toBeNull();
});
