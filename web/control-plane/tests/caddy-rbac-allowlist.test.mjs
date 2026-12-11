import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const caddy = readFileSync(new URL("../../../deploy/staging/Caddyfile", import.meta.url), "utf8");
const raw = caddy.match(/@rbac_admin expression `[\s\S]*?\.matches\("([^"]+)"\)/)?.[1];
const allow = raw && new RegExp(raw);
const id = "0123abcd-0123-4abc-8def-0123456789ab";
const u = `/v1/identity/users/${id}`;

test("allowlist @rbac_admin encontrada", () => assert.ok(allow));

const open = [
  ["GET", "/v1/identity/users"], ["GET", u], ["GET", `${u}/groups`],
  ["POST", "/v1/identity/users"], ["POST", `${u}/reset-password`], ["POST", `${u}/revoke-sessions`],
  ["PATCH", u], ["PUT", `${u}/groups/${id}`], ["DELETE", `${u}/groups/${id}`],
];
const closed = [
  ["PUT", u], ["DELETE", u], ["PATCH", `${u}/groups`], ["GET", `${u}/reset-password`],
  ["GET", `${u}/x`], ["POST", `${u}/finance-scope`], ["DELETE", `${u}/finance-scope`], ["PATCH", `${u}/finance-scope`], ["POST", "/v1/identity/finance-scope/selectable-companies"], ["GET", "/v1/identity/finance-scope"], ["GET", `${u}/groups/${id}`], ["GET", "/v1/identity/users/not-a-uuid"],
  ["POST", "/v1/auth/invite"], ["POST", "/v1/identity/recovery/request"], ["POST", "/v1/identity/recovery/complete"],
  ["GET", "/_dev/"], ["POST", `${u}/reset-passwords`],
];

for (const [m, p] of open) test(`libera ${m} ${p}`, () => assert.ok(allow.test(`${m} ${p}`)));
for (const [m, p] of closed) test(`mantem fechada ${m} ${p}`, () => assert.ok(!allow.test(`${m} ${p}`)));

test("upstream unico e porta vigente 18082", () => {
  const ups = [...caddy.matchAll(/reverse_proxy (127\.0\.0\.1:\d+)/g)].map((x) => x[1]);
  assert.ok(ups.length > 0);
  assert.deepEqual([...new Set(ups)], ["127.0.0.1:18082"]);
});

test("recovery/* nao esta liberada no Caddyfile", () => assert.ok(!/recovery/.test(caddy)));
