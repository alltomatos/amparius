// CW-01 §3 critério 6: sessão expirada volta para a rota pretendida.
import { test } from "node:test";
import assert from "node:assert/strict";
import { POST_LOGIN_HASH, destinationAfterLogin } from "../src/login-redirect.js";

test("rota interna do SPA é preservada depois do login", () => {
  assert.equal(destinationAfterLogin("#/m/financeiro/titulos"), "#/m/financeiro/titulos");
  assert.equal(destinationAfterLogin("#/settings/navigation"), "#/settings/navigation");
});

test("home e hash vazio caem na home", () => {
  assert.equal(destinationAfterLogin("#/home"), POST_LOGIN_HASH);
  assert.equal(destinationAfterLogin("#/"), POST_LOGIN_HASH);
  assert.equal(destinationAfterLogin(""), POST_LOGIN_HASH);
  assert.equal(destinationAfterLogin(undefined), POST_LOGIN_HASH);
});

test("âncora fora do SPA não vira destino (nunca navega para fora)", () => {
  assert.equal(destinationAfterLogin("#recuperar"), POST_LOGIN_HASH);
  assert.equal(destinationAfterLogin("https://exemplo.test/fora"), POST_LOGIN_HASH);
  assert.equal(destinationAfterLogin("//exemplo.test"), POST_LOGIN_HASH);
});
