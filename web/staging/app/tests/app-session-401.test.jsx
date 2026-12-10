// QdTWQA2E / parecer #241 P3: harness que renderiza o app.js real (nao so os
// componentes) para 401 duplicado e 401 tardio. Usa os classicos reais
// (auth-session.js/client-api.js), bootstrapSession e o import de src/app.js.
import { beforeEach, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/preact";
import "../../auth-session.js";
import "../../client-api.js";

function json(status, payload) {
  return {
    ok: status >= 200 && status < 300, status, headers: { get: () => null },
    json: async () => payload,
    text: async () => JSON.stringify(payload),
  };
}

function tokenFor(userId) {
  return "x." + btoa(JSON.stringify({ tenant_id: "tenant", company_id: "company", sub: userId })) + ".x";
}

const USER_A = { id: "user-a", companyId: "company", email: "a@exemplo.test", effectivePermissions: [] };
const USER_B = { id: "user-b", companyId: "company", email: "b@exemplo.test", effectivePermissions: [] };

function baseFetch({ approvals = () => json(401, { code: "AUTHENTICATION_REQUIRED" }) } = {}) {
  return vi.fn(async (url, init) => {
    const path = String(url);
    if (path.endsWith("/v1/auth/login")) {
      const email = JSON.parse(init?.body || "{}").email || "";
      const user = email.startsWith("b@") ? USER_B : USER_A;
      return json(200, {
        accessToken: tokenFor(user.id),
        refreshToken: user.id === "user-b" ? "rb" : "ra",
        accessTokenExpiresIn: 600,
        user,
      });
    }
    if (path.includes("/v1/users/me/visible-modules")) return json(200, { modules: [] });
    if (path.includes("/v1/users/me/ui-preference")) return json(200, { navMode: "top", locale: "pt-BR" });
    if (path.includes("/v1/finance/approvals")) return approvals();
    return json(404, { code: "NOT_FOUND" });
  });
}

async function boot(fetchImpl) {
  window.fetch = fetchImpl;
  window.AMPARIUS_CONFIG = { apiBase: "" };
  const { bootstrapSession } = await import("@/session");
  const ctx = bootstrapSession(window);
  await ctx.session.login("a@exemplo.test", "senha");
  window.__cwCtx = ctx;
  window.__cwSwitcher = null;
  // Pre-carrega o chunk lazy para o Suspense resolver de forma deterministica
  // no runner de teste; o app.js real continua sendo o renderizado.
  await import("@/AuthenticatedApp.jsx");
  await import("@/app.js");
  await screen.findByRole("button", { name: "Sair" }, { timeout: 15000 });
  // Deixa os efeitos do AuthenticatedApp registrarem o handler de expiracao.
  await new Promise((resolve) => setTimeout(resolve, 200));
  return ctx;
}

beforeEach(() => {
  vi.resetModules();
  sessionStorage.clear();
  document.body.innerHTML = '<div id="app"></div>';
  location.hash = "#/";
  delete window.__cwCtx;
  delete window.__cwSwitcher;
});

it("dois 401 da mesma sessao encerram uma vez e mostram o login uma vez", async () => {
  const ctx = await boot(baseFetch());
  const original = ctx.session.expire.bind(ctx.session);
  const results = [];
  ctx.session.expire = (reason) => {
    const out = original(reason);
    results.push(out);
    return out;
  };

  await Promise.allSettled([ctx.clientAPI.listApprovals(), ctx.clientAPI.listApprovals()]);

  await waitFor(() => expect(ctx.session.isAuthenticated()).toBe(false));
  // O segundo 401 encontra a sessao ja encerrada e nem chama expire de novo.
  expect(results).toEqual([true]);
  expect(await screen.findAllByText("Sessão expirada. Entre novamente.", {}, { timeout: 5000 })).toHaveLength(1);
  expect(sessionStorage.getItem("amparius.auth.refreshToken")).toBeNull();
}, 30000);

it("401 tardio do token de A nao derruba a sessao de B no app real", async () => {
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const fetchImpl = baseFetch({ approvals: async () => { await gate; return json(401, { code: "AUTHENTICATION_REQUIRED" }); } });
  const ctx = await boot(fetchImpl);

  const stale = ctx.clientAPI.listApprovals(); // cabecalho com o token de A
  await ctx.session.logout();
  await ctx.session.login("b@exemplo.test", "senha"); // B assume
  release();
  await expect(stale).rejects.toMatchObject({ status: 401 });

  expect(ctx.session.isAuthenticated()).toBe(true);
  expect(ctx.session.currentUser().email).toBe("b@exemplo.test");
  expect(sessionStorage.getItem("amparius.auth.refreshToken")).toBe("rb");
  expect(screen.queryByText("Sessão expirada. Entre novamente.")).toBeNull();
}, 30000);
