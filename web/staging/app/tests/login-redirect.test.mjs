// CW-01 §3 critério 6: sessão expirada volta para a rota pretendida.
import { test } from "node:test";
import assert from "node:assert/strict";
import { POST_LOGIN_HASH, destinationAfterLogin, expiryNavigation, loginDestination } from "../src/login-redirect.js";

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

// R1 (parecer PR #233): expiracao guarda a rota em memoria e manda a URL para o
// login/raiz; o login seguinte volta a rota guardada. Sair nao guarda destino.
test("R1: expirar em um modulo manda a URL para a raiz e guarda a rota", () => {
  const nav = expiryNavigation("#/m/financeiro/aprovacoes");
  assert.deepEqual(nav, { redirectTo: "#/", destination: "#/m/financeiro/aprovacoes" });
});

test("R1: depois do login volta para a rota guardada", () => {
  assert.equal(loginDestination("#/m/financeiro/aprovacoes", "#/"), "#/m/financeiro/aprovacoes");
  assert.equal(loginDestination("#/settings/navigation", "#/"), "#/settings/navigation");
});

test("R1: expirar na home ou na raiz guarda a home", () => {
  assert.deepEqual(expiryNavigation("#/home"), { redirectTo: "#/", destination: POST_LOGIN_HASH });
  assert.deepEqual(expiryNavigation("#/"), { redirectTo: "#/", destination: POST_LOGIN_HASH });
});

test("R1: ancora e hash estranho caem na home e nunca navegam para fora", () => {
  assert.equal(expiryNavigation("#recuperar").destination, POST_LOGIN_HASH);
  assert.equal(expiryNavigation("https://exemplo.test/fora").destination, POST_LOGIN_HASH);
  assert.equal(loginDestination("https://exemplo.test/fora", "#/"), POST_LOGIN_HASH);
  assert.equal(loginDestination("//exemplo.test", "#/"), POST_LOGIN_HASH);
});

test("R1: Sair nao deixa destino guardado e o login cai na home", () => {
  assert.equal(loginDestination(null, "#/"), POST_LOGIN_HASH);
  assert.equal(loginDestination(null, "#/m/financeiro/titulos"), "#/m/financeiro/titulos");
});
