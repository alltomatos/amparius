// Guarda de `ref` por componente copiado (ADR 0052, decisão 3).
//
// O registry é escrito para React 19 (onde `ref` é prop comum); sob Preact o
// ref não chega ao DOM. Todo componente exportado em src/components/ui tem de
// encaminhar a ref — inclusive quando o registry publica o binding como
// `export function` ou `export const X = (props) => ...`. Este teste cobre o
// componente NOVO sem depender de alguém lembrar de escrever o caso em
// ui-primitives.test.jsx.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";

function walk(dir) {
  if (!existsSync(dir)) return [];
  return readdirSync(dir).flatMap((name) => {
    const full = join(dir, name);
    return statSync(full).isDirectory() ? walk(full) : [full];
  });
}

function exportedNames(text) {
  const names = new Set();
  for (const match of text.matchAll(/export\s*\{([^}]*)\}/g)) {
    for (const raw of match[1].split(",")) {
      const piece = raw.trim();
      if (piece) names.add(piece.split(/\s+as\s+/).pop().trim());
    }
  }
  for (const match of text.matchAll(/export\s+(?:async\s+)?function\s+([A-Za-z_$][\w$]*)/g)) names.add(match[1]);
  for (const match of text.matchAll(/export\s+(?:const|let|var)\s+([A-Za-z_$][\w$]*)/g)) names.add(match[1]);
  return names;
}

function declaredAsFunction(text, name) {
  const fn = new RegExp(`(?:^|\\n)\\s*(?:export\\s+)?(?:async\\s+)?function\\s+${name}\\s*\\(`);
  const arrow = new RegExp(
    `(?:^|\\n)\\s*(?:export\\s+)?const\\s+${name}\\s*=\\s*(?:async\\s*)?(?:\\([^)]*\\)|[A-Za-z_$][\\w$]*)\\s*=>`,
  );
  return fn.test(text) || arrow.test(text);
}

const files = walk("src/components/ui").filter((file) => /\.jsx?$/.test(file));

test("todo componente copiado em src/components/ui encaminha ref", () => {
  assert.ok(files.length > 0, "nenhum componente em src/components/ui");
  const missing = [];
  for (const file of files) {
    const text = readFileSync(file, "utf8");
    for (const name of exportedNames(text)) {
      if (!/^[A-Z]/.test(name)) continue;
      const forwarded = new RegExp(`const\\s+${name}\\s*=\\s*React\\.forwardRef\\(`).test(text);
      if (declaredAsFunction(text, name) && !forwarded) {
        missing.push(`${file.replace(/\\/g, "/")}: ${name}`);
      }
    }
  }
  assert.deepEqual(missing, [], `componentes sem forwardRef:\n- ${missing.join("\n- ")}`);
});
