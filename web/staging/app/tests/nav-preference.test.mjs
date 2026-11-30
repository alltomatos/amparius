import { test } from "node:test";
import assert from "node:assert/strict";
import { fetchNavPreference, saveNavPreference } from "../src/NavPreferenceToggle.js";

function fakeCtx(responder) {
  return {
    apiBase: "",
    fetchImpl: responder,
    session: { getAccessToken: () => "tok" },
  };
}

test("fetchNavPreference lê o valor do servidor quando o endpoint existe", async () => {
  const ctx = fakeCtx(async () => ({ ok: true, status: 200, json: async () => ({ navMode: "sidebar" }) }));
  const result = await fetchNavPreference(ctx);
  assert.equal(result.navMode, "sidebar");
  assert.equal(result.mocked, false);
});

test("fetchNavPreference cai para mock local quando o endpoint ainda não existe (404)", async () => {
  const ctx = fakeCtx(async () => ({ ok: false, status: 404 }));
  const result = await fetchNavPreference(ctx);
  assert.equal(result.mocked, true);
});

test("saveNavPreference reporta falha sem aplicar nada quando o servidor rejeita (nunca otimista)", async () => {
  const ctx = fakeCtx(async () => ({ ok: false, status: 500 }));
  const result = await saveNavPreference(ctx, "sidebar");
  assert.equal(result.ok, false);
});

test("saveNavPreference com 404 grava no mock local e reporta sucesso mocado", async () => {
  global.localStorage = {
    _store: {},
    setItem(k, v) { this._store[k] = v; },
    getItem(k) { return this._store[k]; },
  };
  const ctx = fakeCtx(async () => ({ ok: false, status: 404 }));
  const result = await saveNavPreference(ctx, "sidebar");
  assert.equal(result.ok, true);
  assert.equal(result.mocked, true);
  delete global.localStorage;
});
