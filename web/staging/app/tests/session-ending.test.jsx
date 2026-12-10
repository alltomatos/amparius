// gntFjdb1: na expiracao, a rota atual nao pode pintar o erro do request que
// provocou o 401 antes do login. O AuthenticatedApp fica em branco enquanto o
// encerramento corre; o login aparece quando o App troca o estado.
import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
import { useState } from "preact/hooks";
import "../../auth-session.js";
import "../../client-api.js";
import { AuthenticatedApp } from "@/AuthenticatedApp";
import { Login } from "@/Login";
import { bootstrapSession } from "@/session";
import { resetQueryClientForTests } from "@/tenant/query";

let resetDeferred = null;
vi.mock("@/tenant/switch-company", () => ({
  resetTenantSession: vi.fn(() => (resetDeferred ? resetDeferred.promise : Promise.resolve())),
  switchCompanyTenant: vi.fn(),
}));

beforeEach(() => {
  resetQueryClientForTests();
  sessionStorage.clear();
  location.hash = "#/m/financeiro/aprovacoes";
});

const TOKEN = "x." + btoa(JSON.stringify({ tenant_id: "tenant", company_id: "company", sub: "user" })) + ".x";
const USER = { id: "user", companyId: "company", email: "marina@exemplo.test", effectivePermissions: ["finance:read"] };

function json(status, payload) {
  return {
    ok: status >= 200 && status < 300, status, headers: { get: () => null },
    json: async () => payload,
    text: async () => JSON.stringify(payload),
  };
}

function installFetch({ approvals = [], decisionStatus = 0, user = USER } = {}) {
  window.fetch = vi.fn(async (url) => {
    const path = String(url);
    if (path.endsWith("/v1/auth/login")) {
      return json(200, { accessToken: TOKEN, refreshToken: "refresh", accessTokenExpiresIn: 600, user });
    }
    if (path.includes("/v1/users/me/visible-modules")) return json(200, { modules: ["finance"] });
    if (path.includes("/v1/users/me/ui-preference")) return json(200, { navMode: "top", locale: "pt-BR" });
    if (path.includes("/v1/finance/approvals/") && path.endsWith("/decision")) {
      return decisionStatus ? json(decisionStatus, { code: "AUTHENTICATION_REQUIRED" }) : json(200, {});
    }
    if (path.includes("/v1/finance/approvals")) {
      return approvals.length
        ? json(200, { items: approvals })
        : json(401, { code: "AUTHENTICATION_REQUIRED" });
    }
    return json(404, { code: "NOT_FOUND" });
  });
  window.AMPARIUS_CONFIG = { apiBase: "" };
}

function Harness({ ctx }) {
  const [expired, setExpired] = useState(false);
  if (expired) {
    return <Login ctx={ctx} catalog={null} initialEmail={USER.email} sessionExpired onAuthenticated={() => {}} />;
  }
  return <AuthenticatedApp ctx={ctx} switcher={null} userEmail={USER.email}
    onLoggedOut={() => {}} onSessionExpired={() => setExpired(true)} />;
}

it("nao mostra o erro do painel durante o encerramento; login vem depois", async () => {
  let resolveReset;
  resetDeferred = { promise: new Promise((resolve) => { resolveReset = resolve; }) };
  installFetch();
  const ctx = bootstrapSession(window);
  await ctx.session.login(USER.email, "senha");

  render(<Harness ctx={ctx} />);
  await waitFor(() => expect(ctx.session.isAuthenticated()).toBe(false), { timeout: 15000 });
  await new Promise((resolve) => setTimeout(resolve, 300));

  // Encerramento em curso (limpeza pendente): nada de painel de erro na tela.
  expect(screen.queryByText(/Não foi possível carregar os pedidos|Aguardando a sessão autenticada|não tem permissão para ver aprovações/)).toBeNull();
  expect(screen.queryByText(/Sessão expirada/)).toBeNull();

  resolveReset();
  expect(await screen.findByRole("status", {}, { timeout: 5000 }))
    .toHaveTextContent("Sessão expirada. Entre novamente.");
});

it("POST de decisao com 401 nao mostra o painel de erro durante o encerramento", async () => {
  const approver = { ...USER, effectivePermissions: ["finance:read", "finance:approve_payment"] };
  const pending = {
    approval_id: "a1", company_id: "company", requested_by: "requester",
    kind: "payment_release", status: "pending", amount_cents: 123456,
    requested_at: "2026-12-06T00:00:00Z", subject_type: "installment", subject_id: "t1",
  };
  let resolveReset;
  resetDeferred = { promise: new Promise((resolve) => { resolveReset = resolve; }) };
  installFetch({ approvals: [pending], decisionStatus: 401, user: approver });
  const ctx = bootstrapSession(window);
  await ctx.session.login(USER.email, "senha");
  const user = userEvent.setup();

  render(<Harness ctx={ctx} />);
  const section = await screen.findByRole("region", { name: "Aprovações financeiras" });
  await waitFor(() => expect(within(section).getAllByRole("button").length).toBeGreaterThan(0));
  await user.click(within(section).getAllByRole("button")[0]);
  const dialog = await screen.findByRole("dialog", {}, { timeout: 5000 });
  const submit = dialog.querySelector('button[type="submit"]');
  expect(submit).toBeTruthy();
  await user.click(submit);

  await waitFor(() => expect(ctx.session.isAuthenticated()).toBe(false), { timeout: 15000 });
  await new Promise((resolve) => setTimeout(resolve, 300));
  expect(screen.queryByText(/Não foi possível registrar a decisão|Aguardando a sessão autenticada|não tem permissão para ver aprovações/)).toBeNull();
  expect(screen.queryByText(/Sessão expirada/)).toBeNull();

  resolveReset();
  expect(await screen.findByRole("status", {}, { timeout: 5000 }))
    .toHaveTextContent("Sessão expirada. Entre novamente.");
});
