import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
const require = createRequire(import.meta.url);
const { t, errorMessage, CATALOG } = require("./auth-catalog.js");

test("t devolve o texto fixo da chave do catálogo", () => {
  assert.equal(t("auth.login.email_label"), "E-mail");
  assert.equal(t("auth.login.password_label"), "Senha");
  assert.equal(t("auth.login.submit_button"), "Entrar");
});

test("t devolve a própria chave quando não encontrada (nunca lança)", () => {
  assert.equal(t("chave.inexistente"), "chave.inexistente");
});

test("errorMessage monta a chave errors.AUTH.<code> para todos os códigos do contrato auth-login-v1", () => {
  const contractCodes = [
    "INVALID_CREDENTIALS",
    "ACCOUNT_LOCKED",
    "ACCOUNT_PENDING_AUTH",
    "COMPANY_NOT_ALLOWED",
    "VALIDATION_ERROR",
    "AUTHENTICATION_UNAVAILABLE",
  ];
  for (const code of contractCodes) {
    const message = errorMessage(code);
    assert.notEqual(message, "errors.AUTH." + code, `código ${code} sem texto no catálogo`);
    assert.ok(message.length > 0);
  }
});

test("INVALID_CREDENTIALS e resolução ambígua de tenant usam exatamente o mesmo texto (anti-enumeração)", () => {
  // O backend já devolve o mesmo code (INVALID_CREDENTIALS) para e-mail
  // inexistente, senha incorreta e resolução ambígua sem candidato único
  // (docs/contracts/auth-login-v1.md). Não existe uma segunda chave de
  // catálogo para "ambíguo" — por design, para nunca divergir do texto de
  // credenciais inválidas.
  assert.equal(errorMessage("INVALID_CREDENTIALS"), errorMessage("AMBIGUOUS_TENANT_RESOLUTION"));
});

test("catálogo não tem entradas vazias", () => {
  for (const [key, value] of Object.entries(CATALOG)) {
    assert.ok(typeof value === "string" && value.trim().length > 0, `chave ${key} vazia`);
  }
});
