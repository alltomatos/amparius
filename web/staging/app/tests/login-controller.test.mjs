import { test } from "node:test";
import assert from "node:assert/strict";
import { createLoginFlow } from "../src/login-controller.js";

function fakeSession(results) {
  const calls = [];
  return {
    calls,
    async login(email, password, companyId) {
      calls.push({ email, password, companyId });
      return results[calls.length - 1];
    },
  };
}

test("login com uma empresa só autentica direto", async () => {
  const session = fakeSession([{ accessToken: "a", refreshToken: "r", user: { id: "u1", companyId: "c1" } }]);
  const flow = createLoginFlow(session);
  const result = await flow.submit({ email: "dono@x.com", password: "senha" });
  assert.equal(result.status, "authenticated");
  assert.equal(result.user.companyId, "c1");
  assert.equal(session.calls.length, 1);
});

test("company_selection_required não é descartado: devolve as empresas sem sessão", async () => {
  const companies = [
    { id: "c1", legalName: "Funerária A", cnpj: "**********0199" },
    { id: "c2", legalName: "Funerária B", cnpj: "**********0288" },
  ];
  const session = fakeSession([{ status: "company_selection_required", companies }]);
  const flow = createLoginFlow(session);
  const result = await flow.submit({ email: "dono@x.com", password: "senha" });
  assert.equal(result.status, "company_selection_required");
  assert.deepEqual(result.companies, companies);
  assert.equal(result.user, undefined);
});

test("o fluxo reenvia a empresa escolhida com companyId (mesmo fluxo da tela antiga)", async () => {
  const companies = [{ id: "c1", legalName: "Funerária A" }, { id: "c2", legalName: "Funerária B" }];
  const session = fakeSession([
    { status: "company_selection_required", companies },
    { accessToken: "a", refreshToken: "r", user: { id: "u1", companyId: "c2" } },
  ]);
  const flow = createLoginFlow(session);

  const first = await flow.submit({ email: "dono@x.com", password: "senha" });
  assert.equal(first.status, "company_selection_required");

  const second = await flow.submit({ email: "dono@x.com", password: "senha", companyId: first.companies[1].id });
  assert.equal(second.status, "authenticated");
  assert.equal(second.user.companyId, "c2");
  assert.deepEqual(session.calls[1], { email: "dono@x.com", password: "senha", companyId: "c2" });
});

test("erros da sessão sobem para o componente tratar (nunca autentica em silêncio)", async () => {
  const session = {
    async login() {
      const err = new Error("credenciais");
      err.code = "INVALID_CREDENTIALS";
      throw err;
    },
  };
  const flow = createLoginFlow(session);
  await assert.rejects(() => flow.submit({ email: "x@y.com", password: "z" }), (err) => err.code === "INVALID_CREDENTIALS");
});
