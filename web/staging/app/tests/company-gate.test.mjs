// #260 FIN-UI-00: gate da sessão restrita no shell autenticado.
import assert from "node:assert/strict";
import { test } from "node:test";
import { COMPANY_ROUTE, gateRoute, isRestricted } from "../src/company-gate.js";

test("sessão restrita é token sem empresa ou marcado pelo servidor", () => {
  assert.equal(isRestricted({ id: "u", companyId: null, restricted: true }), true);
  assert.equal(isRestricted({ id: "u", companyId: null }), true);
  assert.equal(isRestricted({ id: "u", companyId: "company", restricted: true }), true);
  assert.equal(isRestricted({ id: "u", companyId: "company", restricted: false }), false);
  assert.equal(isRestricted(null), false);
});

test("com sessão restrita qualquer rota cai em Configurações > Empresa", () => {
  assert.equal(gateRoute("#/m/financeiro", true), COMPANY_ROUTE);
  assert.equal(gateRoute("#/", true), COMPANY_ROUTE);
  assert.equal(gateRoute("#/settings/company", true), COMPANY_ROUTE);
});

test("sem restrição o hash é preservado", () => {
  assert.equal(gateRoute("#/m/financeiro", false), "#/m/financeiro");
  assert.equal(gateRoute("#/settings/company", false), "#/settings/company");
  assert.equal(gateRoute("", false), "#/");
});
