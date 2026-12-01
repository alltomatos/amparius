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

test("bootstrap falha alto sem os scripts clássicos, em vez de seguir sem rede", () => {
  assert.throws(() => bootstrapSession({ AMPARIUS_CONFIG: {} }), /client-api\.js e auth-session\.js/);
});
