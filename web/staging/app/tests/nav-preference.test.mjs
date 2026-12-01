// CW-04 (§8): preferência de navegação — GET/PUT reais no servidor.
// Sem estado local como verdade: falha é falha (o teste negativo garante que
// nada é aplicado quando o PUT não confirma).
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  fetchNavPreference,
  saveNavPreference,
  normalizeNavMode,
  PREFERENCE_PATH,
} from "../src/tenant/ui-preference.js";

function fakeCtx(responder) {
  const calls = [];
  return {
    calls,
    apiBase: "",
    fetchImpl: async (url, init) => {
      calls.push({ url, init });
      return responder(url, init);
    },
    session: { getAccessToken: () => "tok" },
  };
}

test("fetchNavPreference lê o valor do servidor (GET autenticado)", async () => {
  const ctx = fakeCtx(async () => ({ ok: true, status: 200, json: async () => ({ navMode: "sidebar" }) }));
  const result = await fetchNavPreference(ctx);

  assert.equal(result.status, "success");
  assert.equal(result.navMode, "sidebar");
  assert.equal(ctx.calls[0].url, PREFERENCE_PATH);
  assert.equal(ctx.calls[0].init.method, undefined, "leitura é GET");
  assert.equal(ctx.calls[0].init.headers.Authorization, "Bearer tok");
});

test("fetchNavPreference reporta erro do servidor sem inventar valor", async () => {
  const ctx = fakeCtx(async () => ({ ok: false, status: 500 }));
  const result = await fetchNavPreference(ctx);

  assert.equal(result.status, "error");
  assert.equal(result.code, "HTTP_500");
  assert.equal(result.navMode, "top", "cai no padrão visual, mas o status é de erro");
});

test("fetchNavPreference reporta falha de rede como erro", async () => {
  const ctx = fakeCtx(async () => {
    throw new Error("offline");
  });
  const result = await fetchNavPreference(ctx);
  assert.equal(result.status, "error");
  assert.equal(result.code, "NETWORK");
});

test("saveNavPreference grava com PUT e só então confirma", async () => {
  const ctx = fakeCtx(async () => ({ ok: true, status: 204 }));
  const result = await saveNavPreference(ctx, "sidebar");

  assert.deepEqual(result, { ok: true, navMode: "sidebar" });
  assert.equal(ctx.calls[0].init.method, "PUT");
  assert.equal(ctx.calls[0].init.headers["Content-Type"], "application/json");
  assert.deepEqual(JSON.parse(ctx.calls[0].init.body), { navMode: "sidebar" });
});

test("saveNavPreference com 500 devolve ok:false (nunca otimista)", async () => {
  const ctx = fakeCtx(async () => ({ ok: false, status: 500 }));
  const result = await saveNavPreference(ctx, "sidebar");
  assert.equal(result.ok, false);
  assert.equal(result.code, "HTTP_500");
});

test("valor fora do contrato vira o padrão top (não inventa terceiro modo)", () => {
  assert.equal(normalizeNavMode("sidebar"), "sidebar");
  assert.equal(normalizeNavMode("top"), "top");
  assert.equal(normalizeNavMode("grid"), "top");
  assert.equal(normalizeNavMode(undefined), "top");
});
