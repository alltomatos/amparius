// Qr8O3EIX (T5/T6): monta o src/app.js REAL e prova o boot: skeleton enquanto
// restaura (sem piscar o login), volta ao app com refresh válido, faixa de
// expiração com refresh inválido, login sem limpar o token quando offline e
// nenhuma restauração na rota de ativação.
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/preact";
import "../../auth-session.js";
import "../../client-api.js";

const KEY = "amparius.auth.refreshToken";
const USER = { id: "user-a", companyId: "company", email: "a@exemplo.test", effectivePermissions: [] };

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

function fetchFor({ refresh = () => json(200, {
  accessToken: tokenFor(USER.id),
  refreshToken: "ra2",
  accessTokenExpiresIn: 600,
  user: USER,
}) } = {}) {
  const calls = [];
  const fetchImpl = vi.fn(async (url, init) => {
    const path = String(url);
    calls.push({ path, init });
    if (path.endsWith("/v1/auth/refresh")) return refresh();
    if (path.includes("/v1/users/me/visible-modules")) return json(200, { modules: [] });
    if (path.includes("/v1/users/me/ui-preference")) return json(200, { navMode: "top", locale: "pt-BR" });
    if (path.includes("/v1/companies")) return json(200, { items: [] });
    return json(404, { code: "NOT_FOUND" });
  });
  window.fetch = fetchImpl;
  return calls;
}

async function bootApp() {
  window.AMPARIUS_CONFIG = { apiBase: "" };
  const { bootstrapSession } = await import("@/session");
  window.__cwCtx = bootstrapSession(window);
  window.__cwSwitcher = null;
  // Pre-carrega o chunk lazy para o Suspense resolver no runner de teste;
  // o app.js real continua sendo o renderizado (render em #app no import).
  await import("@/AuthenticatedApp.jsx");
  await import("@/Activation.jsx");
  await import("@/app.js");
  return window.__cwCtx;
}

function refreshCalls(calls) {
  return calls.filter((call) => call.path.endsWith("/v1/auth/refresh"));
}

beforeEach(() => {
  vi.resetModules();
  sessionStorage.clear();
  document.body.innerHTML = '<div id="app"></div>';
  location.hash = "#/m/configuracoes";
  delete window.__cwCtx;
  delete window.__cwSwitcher;
});

// app.js chama preact render direto no #app (fora do testing-library); sem
// desmontar, a instância de um teste reage a hashchange/estado do seguinte.
afterEach(async () => {
  const mount = document.getElementById("app");
  if (!mount) return;
  const { render } = await import("preact");
  render(null, mount);
});

it("T5: F5 com refresh válido restaura sem piscar o login e volta ao app", async () => {
  sessionStorage.setItem(KEY, "ra");
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const calls = fetchFor({ refresh: async () => { await gate; return json(200, {
    accessToken: tokenFor(USER.id), refreshToken: "ra2", accessTokenExpiresIn: 600, user: USER,
  }); } });

  await bootApp();
  // Enquanto a renovação está em voo: skeleton, nunca o formulário de login.
  expect(document.querySelector(".cw-skeleton")).not.toBeNull();
  expect(screen.queryByLabelText("E-mail")).toBeNull();

  release();
  await screen.findByRole("button", { name: "Sair" }, { timeout: 15000 });
  expect(screen.queryByLabelText("E-mail")).toBeNull();

  const refreshes = refreshCalls(calls);
  expect(refreshes).toHaveLength(1);
  expect(JSON.parse(refreshes[0].init.body).refreshToken).toBe("ra");
  expect(sessionStorage.getItem(KEY)).toBe("ra2");
}, 30000);

it("T5b: F5 com refresh inválido mostra a faixa de expiração e limpa o token", async () => {
  sessionStorage.setItem(KEY, "revogado");
  const calls = fetchFor({ refresh: () => json(401, { code: "REFRESH_INVALID" }) });

  await bootApp();

  expect(await screen.findByRole("status", {}, { timeout: 5000 }))
    .toHaveTextContent("Sessão expirada. Entre novamente.");
  await waitFor(() => expect(sessionStorage.getItem(KEY)).toBeNull());
  expect(location.hash).toBe("#/");
  expect(refreshCalls(calls)).toHaveLength(1);
  expect(screen.queryByText(/REFRESH_INVALID|REFRESH_REUSE_DETECTED/)).toBeNull();
}, 30000);

it("T5c: offline no boot cai no login sem limpar o refreshToken", async () => {
  sessionStorage.setItem(KEY, "ra");
  fetchFor({ refresh: async () => { throw new TypeError("fetch failed"); } });

  await bootApp();

  expect(await screen.findByLabelText("E-mail", {}, { timeout: 5000 })).toBeTruthy();
  expect(screen.queryByText("Sessão expirada. Entre novamente.")).toBeNull();
  expect(sessionStorage.getItem(KEY)).toBe("ra");
}, 30000);

it("T6: rota de ativação não tenta restaurar a sessão", async () => {
  location.hash = "#/ativar-conta?token=abc";
  // RefreshToken presente para que a ausência de refresh provenha SÓ do
  // curto-circuito da ativação, não da falta de token.
  sessionStorage.setItem(KEY, "ra");
  const calls = fetchFor();

  await bootApp();
  await new Promise((resolve) => setTimeout(resolve, 150));

  expect(refreshCalls(calls)).toHaveLength(0);
}, 30000);
