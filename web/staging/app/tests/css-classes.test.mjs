// CSS sem classe morta e sem classe fantasma (bug do login CW-01).
//
// O visual antigo usava cw-login-input/field/field-icon/sr-only/split/
// form-panel/spinner, que NUNCA existiram em styles.css: o card sumia e os
// rótulos vazavam. Este teste olha os dois lados:
//   (a) toda classe `.cw-*` definida no CSS é usada em src/ (sem código morto);
//   (b) toda classe `cw-*` usada em src/ está definida (sem classe fantasma).
// Fragmentos de template (`cw-module-bar--${mode}`) entram como prefixo.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";

const SRC_DIR = "src";
const CSS_PATH = join(SRC_DIR, "styles.css");

function walk(dir) {
  if (!existsSync(dir)) return [];
  return readdirSync(dir).flatMap((name) => {
    const full = join(dir, name);
    return statSync(full).isDirectory() ? walk(full) : [full];
  });
}

const css = readFileSync(CSS_PATH, "utf8");
const defined = new Set([...css.matchAll(/\.(cw-[A-Za-z0-9_-]+)/g)].map((match) => match[1]));

const sourceFiles = walk(SRC_DIR).filter((file) => /\.(jsx?|mjs)$/.test(file) && file !== CSS_PATH);
// ids/for não são classes: `id="cw-email"` não pode entrar como classe fantasma.
const source = sourceFiles
  .map((file) => readFileSync(file, "utf8"))
  .join("\n")
  .replace(/\bid\s*[:=]\s*["'][^"']*["']/g, "")
  .replace(/\bfor\s*[:=]\s*["'][^"']*["']/g, "");
const usedTokens = new Set([...source.matchAll(/\bcw-[A-Za-z0-9_-]*/g)].map((match) => match[0]));

const fragments = [...usedTokens].filter((token) => token.endsWith("-"));
const concrete = [...usedTokens].filter((token) => !token.endsWith("-"));

function isCoveredByFragment(name) {
  return fragments.some((fragment) => name.startsWith(fragment));
}

test("(a) nenhuma classe .cw-* definida no CSS ficou sem uso em src/", () => {
  const dead = [...defined].filter((name) => !concrete.includes(name) && !isCoveredByFragment(name));
  assert.deepEqual(dead, [], `classes mortas em ${CSS_PATH}:\n- ${dead.join("\n- ")}`);
});

test("(b) nenhuma classe cw-* usada em src/ está ausente do CSS", () => {
  const missing = concrete.filter((name) => !defined.has(name) && !isCoveredByFragment(name));
  assert.deepEqual(missing, [], `classes sem definição em ${CSS_PATH}:\n- ${missing.join("\n- ")}`);
});
