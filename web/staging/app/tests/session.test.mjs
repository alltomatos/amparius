// Ponte de sessão do client web (web/staging/app/src/session.js).
//
// Regressão que este teste trava: o access token do app vive só em memória
// (auth-session.js). Se o clientAPI for montado com token fixo — sem provedor
// —, toda leitura autenticada do Financeiro (títulos, caixa) sai sem
// Authorization e o servidor responde 401. O teste monta o bootstrap real com
// o createClientAPI real e confere o cabeçalho antes e depois do login.
import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";

import { bootstrapSession, authorizedFetch } from "../src/session.js";

const require = createRequire(import.meta.url);
const { createClientAPI } = require("../../client-api.js");
const { createAuthSession, REFRESH_TOKEN_KEY } = require("../../auth-session.js");

function jsonResponse(payload) {
  return {
    ok: true,
    status: 200,
    json: async () => payload,
    text: async () => JSON.stringify(payload),
  };
}

function fakeWindow({ token = "" } = {}) {
  const calls = [];
  const state = { token };
  const session = {
    getAccessToken: () => state.token,
    isAuthenticated: () => !!state.token,
  };
  return {
    state,
    calls,
    window: {
      AMPARIUS_CONFIG: { apiBase: "http://api" },
      AmpariusClientAPIFactory: createClientAPI,
      AmpariusAuthSession: { createAuthSession: () => session },
      fetch: async (url, init) => {
        calls.push({ url, init });
        return jsonResponse({ items: [], next_cursor: null });
      },
    },
  };
}

test("clientAPI do app usa o token vigente da sessão em cada requisição", async () => {
  const fake = fakeWindow();
  const ctx = bootstrapSession(fake.window);

  // Antes do login não há token: nada é inventado.
  await ctx.clientAPI.listCashSessions({});
  assert.equal(fake.calls[0].init.headers.Authorization, undefined);

  // Depois do login, a leitura sai autenticada...
  fake.state.token = "tok-login";
  await ctx.clientAPI.listCashSessions({});
  assert.equal(fake.calls[1].init.headers.Authorization, "Bearer tok-login");

  // ...e uma renovação (refresh/troca de empresa) é usada na chamada seguinte.
  fake.state.token = "tok-renovado";
  await ctx.clientAPI.listCashSessions({});
  assert.equal(fake.calls[2].init.headers.Authorization, "Bearer tok-renovado");
  assert.equal(fake.calls[2].url, "http://api/v1/finance/cash-sessions?limit=50");
});

test("authorizedFetch continua lendo o token da própria sessão", async () => {
  const fake = fakeWindow({ token: "tok-direto" });
  const ctx = bootstrapSession(fake.window);
  const response = await authorizedFetch(ctx, "/v1/users/me/visible-modules");
  assert.equal(response.ok, true);
  assert.equal(fake.calls[0].init.headers.Authorization, "Bearer tok-direto");
  assert.equal(fake.calls[0].url, "http://api/v1/users/me/visible-modules");
});

test("leituras de caixa preservam opened_by_name, nomes ausentes e os centavos", async () => {
  const base = {
    id: "s1",
    user_id: "u1",
    opening_amount_cents: 80000,
    status: "open",
  };
  const fake = fakeWindow({ token: "tok-caixa" });
  fake.window.fetch = async (url, init) => {
    assert.equal(init.headers.Authorization, "Bearer tok-caixa");
    assert.equal(init.cache, "no-store");
    assert.equal(init.redirect, "error");
    if (url === "http://api/v1/finance/cash-sessions?status=open&cursor=p%2B2&limit=10") {
      return jsonResponse({
        items: [
          { ...base, opened_by_name: "Marina Alves" },
          { ...base, id: "s2", opened_by_name: null },
          { ...base, id: "s3" },
        ],
        next_cursor: "p3",
      });
    }
    assert.equal(url, "http://api/v1/finance/cash-sessions/s1");
    return jsonResponse({
      ...base,
      opened_by_name: "Marina Alves",
      expected_amount_cents: 82000,
      movement_in_cents: 2000,
      movement_out_cents: 0,
      payments_by_method_cents: { cash: 100, pix: null },
    });
  };
  const { clientAPI } = bootstrapSession(fake.window);
  const list = await clientAPI.listCashSessions({ status: "open", cursor: "p+2", limit: 10 });
  assert.deepEqual(list.items.map((item) => item.openedByName), ["Marina Alves", null, null]);
  assert.equal(list.items[0].openingAmountCents, 80000n);
  assert.equal(list.items[0].userId, "u1");
  assert.equal(list.nextCursor, "p3");

  const detail = await clientAPI.getCashSession("s1");
  assert.equal(detail.openedByName, "Marina Alves");
  assert.equal(detail.expectedAmountCents, 82000n);
  assert.deepEqual(detail.paymentsByMethodCents, { cash: 100n, pix: null });
});

test("as duas escritas de caixa preservam o código de domínio recebido no HTTP 403", async () => {
  const fake = fakeWindow({ token: "tok-caixa" });
  const urls = [];
  fake.window.fetch = async (url, init) => {
    assert.equal(init.method, "POST");
    urls.push(url);
    return { ...jsonResponse({ code: "CASH_SESSION_NOT_OPENER" }), ok: false, status: 403 };
  };
  const { clientAPI } = bootstrapSession(fake.window);
  const denied = { status: 403, code: "CASH_SESSION_NOT_OPENER" };
  await assert.rejects(clientAPI.recordCashMovement({
    sessionId: "s1", kind: "out", reason: "Sangria", amountCents: 500n, idempotencyKey: "m1",
  }), denied);
  await assert.rejects(clientAPI.closeCashSession("s1", {
    countedAmountCents: 80000n, idempotencyKey: "c1",
  }), denied);
  assert.deepEqual(urls, [
    "http://api/v1/finance/cash-movements",
    "http://api/v1/finance/cash-sessions/s1/close",
  ]);
});

test("bootstrap falha alto sem os scripts clássicos, em vez de seguir sem rede", () => {
  assert.throws(() => bootstrapSession({ AMPARIUS_CONFIG: {} }), /client-api\.js e auth-session\.js/);
});
test("429 conserva Retry-After e o token da sessao no transporte do app", async () => {
  const fake = fakeWindow({ token: "active" });
  const events = [];
  fake.window.dispatchEvent = (event) => events.push(event);
  fake.window.fetch = async () => new Response("{}", { status: 429, headers: { "Retry-After": "30" } });
  const ctx = bootstrapSession(fake.window);
  await assert.rejects(ctx.clientAPI.searchParties("teste"), { status: 429, retryAfter: 30 });
  assert.deepEqual(events.map(({ type, detail }) => [type, detail]), [["amparius:rate-limit", 30]]);
  assert.equal(ctx.session.isAuthenticated(), true);
  assert.equal(ctx.session.getAccessToken(), "active");
});

// V63XI50g: 401 numa leitura autenticada do app significa sessão encerrada.
// authorizedFetch usa a sessão REAL (auth-session.js): o mesmo encerramento
// local do Sair, uma única notificação e nenhuma leitura seguinte autenticada.
function fakeSessionStorage() {
  const data = new Map();
  return {
    getItem: (key) => (data.has(key) ? data.get(key) : null),
    setItem: (key, value) => data.set(key, value),
    removeItem: (key) => data.delete(key),
  };
}

function realSessionFor401() {
  const storage = fakeSessionStorage();
  const logoutCalls = [];
  const session = createAuthSession({
    clientAPI: {
      login: async () => ({
        accessToken: "tok-401",
        accessTokenExpiresIn: 600,
        refreshToken: "refresh-401",
        user: { id: "u1", companyId: "c1" },
      }),
      refresh: async () => { throw Object.assign(new Error("inesperado"), { code: "REFRESH_INVALID" }); },
      logout: async (...args) => { logoutCalls.push(args); return {}; },
    },
    storage,
    now: () => 0,
  });
  return { session, storage, logoutCalls };
}

test("401 em authorizedFetch encerra a sessão real uma única vez (tokens/storage limpos)", async () => {
  const { session, storage, logoutCalls } = realSessionFor401();
  const reasons = [];
  session.setOnSessionExpired((reason) => reasons.push(reason));
  await session.login("a@b.test", "senha");

  const sent = [];
  const ctx = {
    apiBase: "http://api",
    fetchImpl: async (url, init) => { sent.push(init); return { ok: false, status: 401 }; },
    session,
  };

  const first = await authorizedFetch(ctx, "/v1/users/me/visible-modules");
  const second = await authorizedFetch(ctx, "/v1/users/me/ui-preference");

  // A resposta volta para o chamador; a sessão é que foi encerrada.
  assert.equal(first.status, 401);
  assert.equal(second.status, 401);
  assert.deepEqual(reasons, ["UNAUTHORIZED"], "uma notificação só, mesmo com duas leituras");
  assert.equal(session.getAccessToken(), null);
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), null);
  assert.equal(session.isAuthenticated(), false);
  assert.equal(logoutCalls.length, 1, "/v1/auth/logout chamado uma vez, best-effort");
  // A segunda leitura já sai sem Authorization: nenhum token é reaproveitado.
  assert.equal(sent[0].headers.Authorization, "Bearer tok-401");
  assert.equal(sent[1].headers.Authorization, undefined);
});

test("authorizedFetch não encerra a sessão em 200 nem em 403", async () => {
  const { session, storage } = realSessionFor401();
  const reasons = [];
  session.setOnSessionExpired((reason) => reasons.push(reason));
  await session.login("a@b.test", "senha");

  for (const status of [200, 403]) {
    const ctx = {
      apiBase: "http://api",
      fetchImpl: async () => ({ ok: status === 200, status }),
      session,
    };
    await authorizedFetch(ctx, "/v1/finance/titles");
  }

  assert.deepEqual(reasons, []);
  assert.equal(session.getAccessToken(), "tok-401");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "refresh-401");
});

// P1 (parecer do PR #224): um 401 de requisição antiga não pode derrubar a
// sessão nova. authorizedFetch só encerra quando o token enviado ainda é o
// token vigente da sessão.
test("401 tardio da sessão A não encerra a sessão B aberta depois (P1)", async () => {
  const storage = fakeSessionStorage();
  const session = createAuthSession({
    clientAPI: {
      login: async (email) => ({
        accessToken: email === "a@b.test" ? "tok-a" : "tok-b",
        accessTokenExpiresIn: 600,
        refreshToken: email === "a@b.test" ? "ref-a" : "ref-b",
        user: { id: email },
      }),
      refresh: async () => { throw Object.assign(new Error("inesperado"), { code: "REFRESH_INVALID" }); },
      logout: async () => ({}),
    },
    storage,
    now: () => 0,
  });
  const reasons = [];
  session.setOnSessionExpired((reason) => reasons.push(reason));
  await session.login("a@b.test", "senha");

  // Requisição de A presa no transporte, com o token de A já no cabeçalho.
  let releaseA;
  const gateA = new Promise((resolve) => { releaseA = resolve; });
  const sent = [];
  const ctx = {
    apiBase: "http://api",
    fetchImpl: async (url, init) => {
      sent.push(init);
      await gateA;
      return { ok: false, status: 401 };
    },
    session,
  };
  const lateRequest = authorizedFetch(ctx, "/v1/users/me/visible-modules");
  await new Promise((resolve) => setTimeout(resolve, 0));

  // A sai e B entra na mesma aba antes da resposta de A chegar.
  await session.logout();
  await session.login("b@b.test", "senha");

  releaseA();
  const response = await lateRequest;

  assert.equal(sent[0].headers.Authorization, "Bearer tok-a");
  assert.equal(response.status, 401, "a resposta continua indo para o chamador");
  assert.equal(session.getAccessToken(), "tok-b", "a sessão de B não é encerrada");
  assert.equal(storage.getItem(REFRESH_TOKEN_KEY), "ref-b");
  assert.equal(session.isAuthenticated(), true);
  assert.deepEqual(reasons, [], "401 de A não notifica expiração na sessão de B");
});

test("401 sem token no envio não chama expire", async () => {
  const expired = [];
  const ctx = {
    apiBase: "http://api",
    fetchImpl: async () => ({ ok: false, status: 401 }),
    session: { getAccessToken: () => null, expire: (reason) => expired.push(reason) },
  };

  const response = await authorizedFetch(ctx, "/v1/users/me/visible-modules");

  assert.equal(response.status, 401);
  assert.deepEqual(expired, []);
});
