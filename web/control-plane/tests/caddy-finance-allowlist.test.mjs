import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const caddy = readFileSync(new URL("../../../deploy/staging/Caddyfile", import.meta.url), "utf8");

// Blocos de matcher do Caddyfile: "@nome { method X ... path/path_regexp Y }".
const blocks = [...caddy.matchAll(/(?:^|\n)\t@([a-z0-9_]+) \{([\s\S]*?)\n\t\}/g)].map(([, name, body]) => {
  const method = body.match(/^\s*method\s+(\w+)\s*$/m)?.[1];
  const paths = body.match(/^\s*path\s+(.+)$/m)?.[1].trim().split(/\s+/);
  const regex = body.match(/^\s*path_regexp\s+(.+)$/m)?.[1].trim();
  return { name, method, paths, regex };
});

function allows(method, path) {
  return blocks.some(
    (b) => b.method === method && (b.paths?.includes(path) || (b.regex && new RegExp(b.regex).test(path))),
  );
}

const financeList = blocks.find((b) => b.name === "finance_list");

test("matcher @finance_list encontrado", () => assert.ok(financeList));

test("libera GET /v1/finance/titles/duplicates", () => {
  assert.ok(financeList.paths.includes("/v1/finance/titles/duplicates"));
  assert.ok(allows("GET", "/v1/finance/titles/duplicates"));
});

const open = [
  ["GET", "/v1/finance/titles"],
  ["GET", "/v1/parties"],
  ["GET", "/v1/finance/cash-sessions"],
];
const closed = [
  ["GET", "/v1/finance/titles/duplicates/0123abcd-0123-4abc-8def-0123456789ab"],
  ["GET", "/v1/finance/titles/duplicates/x"],
  ["GET", "/v1/finance/titles/duplicatesX"],
  ["POST", "/v1/finance/titles/duplicates"],
  ["PUT", "/v1/finance/titles/duplicates"],
  ["DELETE", "/v1/finance/titles/duplicates"],
  ["GET", "/v1/finance/payment-thresholds/duplicates"],
];

for (const [m, p] of open) test(`continua liberando ${m} ${p}`, () => assert.ok(allows(m, p)));
for (const [m, p] of closed) test(`mantem fechada ${m} ${p}`, () => assert.ok(!allows(m, p)));
