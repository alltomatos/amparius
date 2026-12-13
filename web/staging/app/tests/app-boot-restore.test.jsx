// Qr8O3EIX (T5/T6): monta o src/app.js REAL e prova o boot: skeleton enquanto
// restaura (sem piscar o login), volta ao app com refresh válido, faixa de
// expiração com refresh inválido, login sem limpar o token quando offline e
// nenhuma restauração na rota de ativação.
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/preact";
import userEvent from "@testing-library/user-event";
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

it("fecha a ajuda estática se a restauração da sessão falhar na carga fria", async () => {
  const helpId = "erp-financeiro-aprovacoes";
  sessionStorage.setItem(KEY, "revogado");
  history.replaceState(null, "", "/#/ajuda/" + helpId);
  let rejectRefresh;
  const refresh = new Promise(resolve => { rejectRefresh = resolve; });
  const calls = fetchFor({ refresh: () => refresh });
  const fetchApp = window.fetch;
  vi.stubGlobal("HELP_CATALOG_HASH", "test");
  vi.stubGlobal("fetch", async (url, init) => {
    if (url === "/dist/help-test/" + helpId + ".pt-BR.json") {
      return Response.json({ helpId, title: "Guia de Aprovações", locale: "pt-BR", version: 1,
        updatedAt: "2026-12-12", sections: [] });
    }
    if (String(url).endsWith("/v1/auth/login")) {
      return Response.json({ accessToken: tokenFor(USER.id), refreshToken: "novo",
        accessTokenExpiresIn: 600, user: USER });
    }
    return fetchApp(url, init);
  });
  HTMLDialogElement.prototype.showModal = function () { this.open = true; };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
    this.dispatchEvent(new Event("close"));
  };

  try {
    const ctx = await bootApp();
    await waitFor(() => expect(refreshCalls(calls)).toHaveLength(1));
    const dialog = await screen.findByRole("dialog", { name: "Ajuda contextual" });
    await within(dialog).findByRole("heading", { name: "Guia de Aprovações" });
    expect(ctx.session.isAuthenticated()).toBe(false);
    expect(history.state).toEqual({ helpOrigin: "" });

    rejectRefresh(json(401, { code: "REFRESH_INVALID" }));
    const password = await screen.findByLabelText("Senha");
    expect(location.hash).toBe("#/");
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(history.state?.helpOrigin).toBeUndefined();

    const user = userEvent.setup();
    await user.type(screen.getByLabelText("E-mail"), USER.email);
    await user.type(password, "senha");
    await user.click(screen.getByRole("button", { name: "Entrar" }));
    await waitFor(() => expect(location.hash).toBe("#/home"));
    expect(ctx.session.isAuthenticated()).toBe(true);
    expect(screen.queryByRole("dialog", { name: "Ajuda contextual" })).not.toBeInTheDocument();
  } finally {
    delete HTMLDialogElement.prototype.showModal;
    delete HTMLDialogElement.prototype.close;
    vi.unstubAllGlobals();
  }
}, 30000);

it("aba nova entra pela sessão da outra e exibe o aviso quando ela sai", async () => {
  const channels = [];
  vi.stubGlobal("BroadcastChannel", class {
    constructor() { channels.push(this); }
    postMessage(data) {
      for (const channel of channels) {
        if (channel !== this) queueMicrotask(() => channel.onmessage?.({ data }));
      }
    }
  });
  const source = window.AmpariusAuthSession.createAuthSession({
    storage: fakeStorage(),
    clientAPI: {
      login: async () => ({
        accessToken: tokenFor(USER.id), refreshToken: "peer-secret",
        accessTokenExpiresIn: 600, user: USER,
      }),
      logout: async () => {},
    },
  });
  try {
    await source.login();
    const calls = fetchFor();
    await bootApp();
    await screen.findByRole("button", { name: "Sair" }, { timeout: 15000 });
    expect(refreshCalls(calls)).toHaveLength(0);
    await source.logout();
    expect(await screen.findByText("Sessão encerrada em outra aba")).toBeVisible();
    expect(screen.getByLabelText("E-mail")).toBeVisible();
    expect(screen.queryByText("Sessão expirada. Entre novamente.")).toBeNull();
    expect(sessionStorage.getItem(KEY)).toBeNull();
    expect(localStorage.getItem("amparius.auth.session.v1.signal")).toMatch(/^logout:[a-f\d]+$/);
    expect(JSON.stringify(localStorage)).not.toContain("peer-secret");
  } finally {
    vi.unstubAllGlobals();
  }
}, 30000);

function fakeStorage() {
  const values = new Map();
  return {
    getItem: (key) => values.get(key),
    setItem: (key, value) => values.set(key, value),
    removeItem: (key) => values.delete(key),
  };
}
