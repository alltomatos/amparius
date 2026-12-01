// Guarda do alias `@/*` (ADR 0052, decisão 3): components.json, jsconfig.json e
// o plugin do esbuild têm de resolver o mesmo arquivo. Roda no `node --test`.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { build } from "esbuild";
import { atAliasPlugin, resolveAtImport } from "../scripts/esbuild-at-alias.mjs";

const appDir = process.cwd();

test("@/tenant/query resolve para src/tenant/query.js", () => {
  const resolved = resolveAtImport("@/tenant/query", appDir);
  assert.ok(resolved, "resolveAtImport devolveu null");
  assert.match(resolved.replace(/\\/g, "/"), /\/src\/tenant\/query\.js$/);
});

test("esbuild compila um import @/ usando o plugin do build", async () => {
  const result = await build({
    stdin: {
      contents: 'import { getQueryClient } from "@/tenant/query"; console.log(getQueryClient);',
      resolveDir: appDir,
      sourcefile: "alias-probe.js",
    },
    bundle: true,
    write: false,
    format: "esm",
    metafile: true,
    external: ["@tanstack/preact-query"],
    plugins: [atAliasPlugin({ rootDir: appDir })],
  });
  const inputs = Object.keys(result.metafile.inputs).map((p) => p.replace(/\\/g, "/"));
  assert.ok(
    inputs.some((p) => p.endsWith("src/tenant/query.js")),
    `tenant/query.js não entrou no bundle: ${inputs.join(", ")}`,
  );
});

test("components.json, jsconfig.json e o plugin concordam no alias de utils", () => {
  const components = JSON.parse(readFileSync("components.json", "utf8"));
  const jsconfig = JSON.parse(readFileSync("jsconfig.json", "utf8"));
  assert.equal(components.aliases.utils, "@/lib/utils");
  assert.equal(components.aliases.ui, "@/components/ui");
  assert.deepEqual(jsconfig.compilerOptions.paths["@/*"], ["./src/*"]);

  const resolved = resolveAtImport(components.aliases.utils, appDir);
  assert.ok(resolved);
  assert.match(resolved.replace(/\\/g, "/"), /\/src\/lib\/utils\.js$/);
});

test("alias inexistente falha em vez de devolver caminho inventado", () => {
  assert.equal(resolveAtImport("@/nao-existe", appDir), null);
});
