import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

// Critério de aceite 3: nenhuma string de interface fixa fora do catálogo
// (auth-catalog.js) nos arquivos novos desta fatia. Duas verificações:
//
//   1. login.html: todo texto visível das telas é preenchido em runtime por
//      login.js a partir do catálogo, então o markup deve estar vazio. As
//      duas únicas exceções são o <title> da página e o link de "pular para
//      o conteúdo" — convenção já usada por web/staging/index.html (shell da
//      página, fora do catálogo de telas de autenticação, existe antes de
//      qualquer script carregar).
//   2. login.js / auth-session.js / route-guard.js: nenhuma atribuição a
//      `.textContent` pode ser um literal de string não vazio — só
//      `catalog.t(...)`, `catalog.errorMessage(...)`, variáveis ou `""` (um
//      reset) são aceitos.

function readHere(name) {
  return readFileSync(new URL("./" + name, import.meta.url), "utf8");
}

test("login.html não tem texto visível fixo fora de <title> e do link 'pular para o conteúdo'", () => {
  const html = readFileSync(new URL("./login.html", import.meta.url), "utf8");
  const violations = [];
  for (const [whole, tag, textContent] of html.matchAll(/<(\w+)\b[^>]*>([^<]*)<\/\1>/g)) {
    const text = textContent.trim();
    if (!text) continue;
    if (tag === "title") continue; // shell da página, convenção de index.html.
    if (tag === "a" && whole.includes('class="skip-link"')) continue; // idem.
    if (whole.includes('aria-hidden="true"')) continue; // ícone decorativo, não é texto de interface (docs/design §5.2).
    violations.push(`<${tag}>${text}</${tag}>`);
  }
  assert.deepEqual(violations, []);
});

function findLiteralTextContentAssignments(source, fileLabel) {
  const violations = [];
  for (const [, expr] of source.matchAll(/\.textContent\s*=\s*([^;]+);/g)) {
    const trimmed = expr.trim();
    const literal = trimmed.match(/^(["'])((?:(?!\1).)*)\1$/);
    if (literal && literal[2].length > 0) {
      violations.push(`${fileLabel}: .textContent = ${trimmed}`);
    }
  }
  return violations;
}

test("login.js só atribui .textContent a partir do catálogo (nunca um literal fixo não vazio)", () => {
  assert.deepEqual(findLiteralTextContentAssignments(readHere("login.js"), "login.js"), []);
});

test("auth-session.js e route-guard.js não manipulam .textContent (não tocam DOM)", () => {
  assert.deepEqual(findLiteralTextContentAssignments(readHere("auth-session.js"), "auth-session.js"), []);
  assert.deepEqual(findLiteralTextContentAssignments(readHere("route-guard.js"), "route-guard.js"), []);
  assert.ok(!/\.textContent/.test(readHere("auth-session.js")));
  assert.ok(!/\.textContent/.test(readHere("route-guard.js")));
});

test("login.js, auth-session.js e route-guard.js não usam innerHTML nem alert()/confirm() com texto fixo", () => {
  for (const file of ["login.js", "auth-session.js", "route-guard.js"]) {
    const source = readHere(file);
    assert.ok(!/innerHTML/.test(source), `${file} não deveria usar innerHTML`);
    assert.ok(!/\balert\(|\bconfirm\(/.test(source), `${file} não deveria usar alert()/confirm() nativos`);
  }
});
