// Entrada congelada (P1.1/E da fatia 3): a entrada publicada (src/app.js) paga
// só o login; home, menu e shell autenticado só entram pelo import() de
// AuthenticatedApp. Nada disso pode voltar para app.js nem para Login.jsx.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const app = readFileSync("src/app.js", "utf8");
const login = readFileSync("src/Login.jsx", "utf8");

const SHELL = ["AuthenticatedApp", "AppShell", "ModuleGrid", "ModuleIconBar", "TenantSwitcher", "Home"];

function staticImports(source) {
  const names = [];
  for (const match of source.matchAll(/import\s+(?:[^"']+?\s+from\s+)?["']([^"']+)["']/g)) {
    names.push(match[1]);
  }
  return names;
}

test("app.js só alcança o shell autenticado por import() dinâmico", () => {
  const dynamic = /import\(\s*["']\.\/AuthenticatedApp\.jsx["']\s*\)/.test(app);
  assert.ok(dynamic, "app.js deve carregar AuthenticatedApp por import()");

  const statics = staticImports(app);
  for (const name of SHELL) {
    assert.ok(
      !statics.some((spec) => spec.includes(name)),
      `app.js importa ${name} estaticamente: o login passaria a pagar o shell`,
    );
  }
});

test("app.js não importa o cache por tenant nem o TanStack", () => {
  const statics = staticImports(app);
  assert.ok(!statics.some((spec) => spec.includes("tenant/query")), "query.js não entra no login");
  assert.ok(!statics.some((spec) => spec.includes("@tanstack")), "TanStack não entra no login");
});

test("Login.jsx não puxa shell, home nem grade", () => {
  const statics = staticImports(login);
  for (const name of SHELL) {
    assert.ok(
      !statics.some((spec) => spec.includes(name)),
      `Login.jsx importa ${name}: a tela de login cresceria à toa`,
    );
  }
});
