import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
const require = createRequire(import.meta.url);
const { createAuthSession, REFRESH_TOKEN_KEY } = require("./auth-session.js");
const { createRouteGuard } = require("./route-guard.js");
const { createClientAPI } = require("./client-api.js");

// Critério de aceite 7: o guarda de rota não pode chamar nenhuma API de
// negócio antes de confirmar autenticação. Comprovado por interceptação real
// de fetch (não por inspeção de código): se `run` (que chama /v1/parties, uma
// rota de negócio protegida) disparasse antes da hora, apareceria como uma
// chamada de rede capturada.

function mockResponse(status, payload) {
  return {
    ok: status >= 200 && status < 300, status,
    json: async () => payload, text: async () => JSON.stringify(payload),
  };
}

function captureFetch(replies) {
  const calls = [];
  const fn = async (url, init) => {
    calls.push({ url, init });
    const next = replies.shift();
    if (next instanceof Error) throw next;
    return next;
  };
  fn.calls = calls;
  return fn;
}

function fakeStorage(initial) {
  const data = new Map(Object.entries(initial || {}));
  return {
    getItem: (key) => (data.has(key) ? data.get(key) : null),
    setItem: (key, value) => data.set(key, value),
    removeItem: (key) => data.delete(key),
  };
}

function spyRun(fn) {
  const wrapped = async (...args) => { wrapped.calls += 1; return fn(...args); };
  wrapped.calls = 0;
  return wrapped;
}

test("sem accessToken e sem refreshToken: guard não chama nem renovação nem a rota de negócio", async () => {
  const fetch = captureFetch([]);
  const authAPI = createClientAPI({ apiBase: "http://api", fetch });
  const businessAPI = createClientAPI({ apiBase: "http://api", accessToken: "irrelevante-pois-nao-deve-ser-usado", fetch });
  const storage = fakeStorage();
  const session = createAuthSession({ clientAPI: authAPI, storage, now: () => 0 });
  const guard = createRouteGuard({ session });

  const run = spyRun(() => businessAPI.searchParties("x"));
  const outcome = await guard.guard(run);

  assert.deepEqual(outcome, { allowed: false });
  assert.equal(run.calls, 0, "a rota de negócio nunca deve ser chamada sem sessão válida");
  assert.equal(fetch.calls.length, 0, "nenhuma chamada de rede deve ocorrer sem accessToken e sem refreshToken");
});

test("com refreshToken salvo mas accessToken ausente (recarregou a página): renova em silêncio antes de liberar a rota de negócio", async () => {
  const fetch = captureFetch([
    mockResponse(200, { accessToken: "novo-token", accessTokenExpiresIn: 600, refreshToken: "r2", user: { id: "u1" } }),
    mockResponse(200, { items: [{ id: "p1", kind: "person", name: "Pessoa", displayName: "Pessoa", document: "1", status: "active" }] }),
  ]);
  const authAPI = createClientAPI({ apiBase: "http://api", fetch });
  const storage = fakeStorage({ [REFRESH_TOKEN_KEY]: "r1" });
  const session = createAuthSession({ clientAPI: authAPI, storage, now: () => 0 });
  const guard = createRouteGuard({ session });

  const businessAPI = createClientAPI({ apiBase: "http://api", accessToken: "novo-token", fetch });
  const run = spyRun(() => businessAPI.searchParties("x"));
  const outcome = await guard.guard(run);

  assert.equal(outcome.allowed, true);
  assert.equal(run.calls, 1);
  assert.equal(fetch.calls.length, 2, "renovação e rota de negócio, nessa ordem, nunca a de negócio primeiro");
  assert.equal(fetch.calls[0].url, "http://api/v1/auth/refresh");
  assert.equal(fetch.calls[1].url, "http://api/v1/parties?q=x&limit=25");
});

test("refreshToken inválido: a renovação falha e a rota de negócio nunca é chamada", async () => {
  const fetch = captureFetch([
    mockResponse(401, { code: "REFRESH_INVALID", message: "sessão expirada" }),
  ]);
  const authAPI = createClientAPI({ apiBase: "http://api", fetch });
  const storage = fakeStorage({ [REFRESH_TOKEN_KEY]: "r1" });
  let unauthenticatedCalls = 0;
  const session = createAuthSession({ clientAPI: authAPI, storage, now: () => 0 });
  const guard = createRouteGuard({ session, onUnauthenticated: () => { unauthenticatedCalls += 1; } });

  const businessAPI = createClientAPI({ apiBase: "http://api", accessToken: "nao-deveria-existir", fetch });
  const run = spyRun(() => businessAPI.searchParties("x"));
  const outcome = await guard.guard(run);

  assert.deepEqual(outcome, { allowed: false });
  assert.equal(unauthenticatedCalls, 1);
  assert.equal(run.calls, 0, "a rota de negócio nunca deve ser chamada quando a renovação falha");
  assert.equal(fetch.calls.length, 1, "só a tentativa de renovação deve chegar à rede, nenhuma chamada de negócio");
  assert.equal(fetch.calls[0].url, "http://api/v1/auth/refresh");
});

test("ensureAuthenticated sozinho também respeita a ordem: nunca autentica sem renovação ou accessToken válido", async () => {
  const fetch = captureFetch([]);
  const authAPI = createClientAPI({ apiBase: "http://api", fetch });
  const storage = fakeStorage();
  const session = createAuthSession({ clientAPI: authAPI, storage, now: () => 0 });
  const guard = createRouteGuard({ session, tryRefreshOnLoad: false });

  assert.equal(await guard.ensureAuthenticated(), false);
  assert.equal(fetch.calls.length, 0);
});
