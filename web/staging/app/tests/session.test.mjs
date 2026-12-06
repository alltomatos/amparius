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
