import { test } from "node:test";
import assert from "node:assert/strict";
import { createHelpLoader } from "../../../control-plane/help.mjs";

const page = { helpId: "demo", indexVersion: 1, locale: "pt-BR", sections: [] };
const response = (status, body, headers) => new Response(body && JSON.stringify(body), { status, headers });

test("revalida o mesmo idioma com ETag e reutiliza a página no 304", async () => {
  let calls = 0;
  const load = createHelpLoader({ request: (path, init) => {
    assert.equal(path, "/v1/help/demo?locale=pt-BR");
    if (++calls === 1) return response(200, page, { ETag: '"v1"' });
    assert.equal(init.headers["If-None-Match"], '"v1"');
    return response(304, null);
  } });
  assert.deepEqual(await load("demo", "pt-BR"), { status: "ready", page });
  assert.deepEqual(await load("demo", "pt-BR"), { status: "ready", page });
});

test("HELP_NOT_FOUND e indisponibilidade sem cópia local têm resultados distintos", async () => {
  const missing = createHelpLoader({ request: () => response(404, { code: "HELP_NOT_FOUND" }) });
  const unavailable = createHelpLoader({ request: () => response(503) });
  assert.equal((await missing("demo", "pt-BR")).status, "missing");
  assert.equal((await unavailable("demo", "pt-BR")).status, "unavailable");
});

test("falha de API usa catálogo local com avisos de versão e de idioma", async () => {
  const fallback = { ...page, localeFallback: true };
  const load = createHelpLoader({
    request: () => response(503, null, { "X-Help-Index-Version": "2" }),
    staticPage: async () => ({ page: fallback, asOf: 0 }),
    now: () => 1,
  });
  assert.deepEqual(await load("demo", "es-419"), {
    status: "ready", page: fallback, offline: true, stale: true, asOf: 0,
  });
});

test("login lê o catálogo estático sem exigir API", async () => {
  const load = createHelpLoader({ staticPage: async () => ({ page, asOf: 0 }), now: () => 0 });
  assert.equal((await load("demo", "pt-BR")).offline, false);
});
