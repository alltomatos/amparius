import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
const require = createRequire(import.meta.url);
const { createCompanySwitch } = require("./company-switch.js");

// Correção de fluxo (decisão de Ronaldo, 29/11/2026) para a AUTH-01D.1:
// critérios de aceite (c), (d) e (e) do controle "Trocar de empresa" da tela
// principal, verificados contra orquestração real (session/clientAPI
// mockados, mas o módulo sob teste é o de produção).

function fakeSession(overrides) {
  return Object.assign({
    switchCompany: async () => { throw new Error("switchCompany não mockado"); },
  }, overrides);
}

function fakeClientAPI(overrides) {
  return Object.assign({
    listCompanies: async () => { throw new Error("listCompanies não mockado"); },
  }, overrides);
}

test("(c) switchTo bem-sucedido aciona onSwitched com o resultado da troca (novo companyId)", async () => {
  const switchCalls = [];
  const session = fakeSession({
    switchCompany: async (companyId) => {
      switchCalls.push(companyId);
      return { accessToken: "t2", refreshToken: "r2", user: { id: "u1", companyId } };
    },
  });
  let switchedWith = null;
  let blockedCalls = 0;
  const switcher = createCompanySwitch({
    session,
    clientAPI: fakeClientAPI(),
    onSwitched: (result) => { switchedWith = result; },
    onBlocked: () => { blockedCalls += 1; },
  });

  const outcome = await switcher.switchTo("c2");

  assert.deepEqual(outcome, { ok: true });
  assert.deepEqual(switchCalls, ["c2"]);
  assert.equal(switchedWith.user.companyId, "c2");
  assert.equal(blockedCalls, 0, "troca bem-sucedida não deve acionar o caminho de bloqueio");
});

test("(d) switchTo com COMPANY_NOT_ALLOWED aciona onBlocked e NUNCA onSwitched (sessão atual preservada)", async () => {
  const session = fakeSession({
    switchCompany: async () => { throw Object.assign(new Error("empresa não permitida"), { code: "COMPANY_NOT_ALLOWED", status: 403 }); },
  });
  let switchedCalls = 0;
  let blockedWith = null;
  const switcher = createCompanySwitch({
    session,
    clientAPI: fakeClientAPI(),
    onSwitched: () => { switchedCalls += 1; },
    onBlocked: (err) => { blockedWith = err; },
  });

  const outcome = await switcher.switchTo("c-estranha");

  assert.deepEqual(outcome, { ok: false, code: "COMPANY_NOT_ALLOWED" });
  assert.equal(switchedCalls, 0, "a troca bloqueada nunca deve recarregar/descartar o contexto da empresa atual");
  assert.equal(blockedWith.code, "COMPANY_NOT_ALLOWED");
});

test("(d) um erro diferente de COMPANY_NOT_ALLOWED propaga (não é tratado como bloqueio silencioso)", async () => {
  const session = fakeSession({
    switchCompany: async () => { throw Object.assign(new Error("sem rede"), { code: "OFFLINE", status: 0 }); },
  });
  const switcher = createCompanySwitch({ session, clientAPI: fakeClientAPI() });
  await assert.rejects(() => switcher.switchTo("c2"), (err) => err.code === "OFFLINE");
});

test("(e) a lista de empresas carregada fica só em memória do módulo, nunca em storage", async () => {
  const storageTouches = [];
  const originalSessionStorage = globalThis.sessionStorage;
  const originalLocalStorage = globalThis.localStorage;
  const spy = {
    getItem: (k) => { storageTouches.push(["get", k]); return null; },
    setItem: (k, v) => { storageTouches.push(["set", k, v]); },
    removeItem: (k) => { storageTouches.push(["remove", k]); },
  };
  globalThis.sessionStorage = spy;
  globalThis.localStorage = spy;
  try {
    const clientAPI = fakeClientAPI({
      listCompanies: async () => ({
        items: [
          { id: "c1", legalName: "Empresa 1", cnpj: "11.222.333/**-81" },
          { id: "c2", legalName: "Empresa 2", cnpj: "44.555.666/**-10" },
        ],
        nextCursor: null,
      }),
    });
    const switcher = createCompanySwitch({ session: fakeSession(), clientAPI });

    const loaded = await switcher.loadCompanies();

    assert.equal(loaded.length, 2);
    assert.deepEqual(switcher.listCompanies(), loaded);
    assert.deepEqual(storageTouches, [], "carregar/listar empresas não deve tocar sessionStorage/localStorage");
  } finally {
    globalThis.sessionStorage = originalSessionStorage;
    globalThis.localStorage = originalLocalStorage;
  }
});

test("createCompanySwitch exige session.switchCompany e clientAPI.listCompanies", () => {
  assert.throws(() => createCompanySwitch({ clientAPI: fakeClientAPI() }), /options\.session/);
  assert.throws(() => createCompanySwitch({ session: fakeSession() }), /options\.clientAPI/);
});

// P1.2: o refresh pode responder com a empresa ANTIGA (preventivo reaproveitado
// ou resposta fora de ordem). "ok:true" sem conferir a empresa resultante faria
// a UI limpar o cache e ativar a empresa errada.
test("(f) sucesso só vale se a sessão ativa estiver na empresa pedida", async () => {
  const session = fakeSession({
    switchCompany: async () => ({ accessToken: "t2", refreshToken: "r2", user: { id: "u1", companyId: "c2" } }),
    currentUser: () => ({ id: "u1", companyId: "c2" }),
  });
  let switchedCalls = 0;
  const switcher = createCompanySwitch({
    session,
    clientAPI: fakeClientAPI(),
    onSwitched: () => { switchedCalls += 1; },
  });

  const outcome = await switcher.switchTo("c2");

  assert.deepEqual(outcome, { ok: true });
  assert.equal(switchedCalls, 1);
});

test("(g) refresh que devolve a empresa antiga é recusado com TENANT_MISMATCH e não ativa", async () => {
  const session = fakeSession({
    switchCompany: async () => ({ accessToken: "t2", refreshToken: "r2", user: { id: "u1", companyId: "c1" } }),
    currentUser: () => ({ id: "u1", companyId: "c1" }),
  });
  let switchedCalls = 0;
  let blockedWith = null;
  const switcher = createCompanySwitch({
    session,
    clientAPI: fakeClientAPI(),
    onSwitched: () => { switchedCalls += 1; },
    onBlocked: (err) => { blockedWith = err; },
  });

  const outcome = await switcher.switchTo("c2");

  assert.deepEqual(outcome, { ok: false, code: "TENANT_MISMATCH" });
  assert.equal(switchedCalls, 0, "nunca ativa a empresa nova com a sessão na antiga");
  assert.equal(blockedWith.code, "TENANT_MISMATCH");
});

// QugfqMz2: troca de sess�o (logout/login sem reload) n�o pode herdar a lista
// de empresas da sess�o anterior. reset() limpa e invalida carga em voo.
test("reset descarta a lista da sess�o anterior", async () => {
  let items = [{ id: "c1", legalName: "Empresa 1" }];
  const switcher = createCompanySwitch({
    session: fakeSession(),
    clientAPI: fakeClientAPI({ listCompanies: async () => ({ items }) }),
  });

  await switcher.loadCompanies();
  assert.deepEqual(switcher.listCompanies().map((c) => c.id), ["c1"]);

  items = [{ id: "c2", legalName: "Empresa 2" }];
  switcher.reset();
  assert.deepEqual(switcher.listCompanies(), []);
});

test("resposta de load iniciada antes do reset n�o repovoa o cache", async () => {
  let resolveLoad;
  const pending = new Promise((resolve) => { resolveLoad = resolve; });
  const switcher = createCompanySwitch({
    session: fakeSession(),
    clientAPI: fakeClientAPI({ listCompanies: () => pending }),
  });

  const loading = switcher.loadCompanies();
  switcher.reset();
  resolveLoad({ items: [{ id: "antiga", legalName: "Empresa antiga" }] });
  await loading;

  assert.deepEqual(switcher.listCompanies(), []);
});

// SHjZNXBg (parecer 9e1bc2d, item 3): a troca estava em voo e o logout a
// encerrou (auth-session lanca SESSION_CLOSED em vez de aplicar o refresh).
// Nao ha sessao nem empresa anterior para preservar: recusa silenciosa, nunca
// onBlocked (o TenantSwitcher ja foi desmontado) e nunca onSwitched.
test("SESSION_CLOSED vindo da sessao e recusa silenciosa em switchTo", async () => {
  const session = fakeSession({
    switchCompany: async () => {
      throw Object.assign(new Error("sessao encerrada durante a troca"), { code: "SESSION_CLOSED" });
    },
  });
  let switchedCalls = 0;
  let blockedCalls = 0;
  const switcher = createCompanySwitch({
    session,
    clientAPI: fakeClientAPI(),
    onSwitched: () => { switchedCalls += 1; },
    onBlocked: () => { blockedCalls += 1; },
  });

  const outcome = await switcher.switchTo("c2");

  assert.deepEqual(outcome, { ok: false, code: "SESSION_CLOSED" });
  assert.equal(blockedCalls, 0, "nao ha tela/empresa ativa para reportar erro apos o logout");
  assert.equal(switchedCalls, 0, "nunca ativa a empresa nova numa sessao encerrada");
});