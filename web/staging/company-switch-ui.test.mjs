import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
const require = createRequire(import.meta.url);
const catalog = require("./auth-catalog.js");

// Correção de fluxo (decisão de Ronaldo, 29/11/2026): o controle "Trocar de
// empresa" da tela principal (index.html) — critério de aceite 3 ("mostrar a
// empresa ativa e um controle... disponível a qualquer momento, sem
// logout"). Harness de DOM falso no mesmo espírito de login.test.mjs.

function element(tag) {
  const el = {
    tag,
    children: [],
    disabled: false,
    hidden: false,
    textContent: "",
    attributes: {},
    set id(value) { this._id = value; },
    get id() { return this._id; },
    setAttribute(key, value) { this.attributes[key] = value; },
    getAttribute(key) { return this.attributes[key]; },
    appendChild(child) { this.children.push(child); return child; },
    append(...kids) { this.children.push(...kids); },
    replaceChildren(...kids) { this.children = kids; },
    addEventListener(event, handler) { this[event] = handler; },
  };
  return el;
}

function fakeStorage(initial) {
  const data = new Map(Object.entries(initial || {}));
  return {
    getItem: (k) => (data.has(k) ? data.get(k) : null),
    setItem: (k, v) => data.set(k, v),
    removeItem: (k) => data.delete(k),
  };
}

// `refreshReplies` é consumida em ordem: a 1ª chamada é sempre a renovação
// silenciosa feita no load (guard.ensureAuthenticated); chamadas seguintes
// são trocas de empresa explícitas feitas pelo clique num card.
function mountCompanySwitchUI({ storage, refreshReplies, listCompaniesResult } = {}) {
  const byId = new Map();
  const ids = [
    "company-switch", "company-switch-active", "company-switch-button", "company-switch-panel",
    "company-switch-alert", "company-switch-alert-text", "company-switch-hint", "company-switch-list",
    "company-switch-cancel",
  ];
  for (const id of ids) {
    const node = element("div");
    node.id = id;
    byId.set(id, node);
  }
  byId.get("company-switch").hidden = true;
  byId.get("company-switch-panel").hidden = true;

  const document_ = { getElementById: (id) => byId.get(id), createElement: element };
  const reloadCalls = [];
  const refreshCalls = [];
  const replies = (refreshReplies || []).slice();

  const windowRef = {
    document: document_,
    location: { reload() { reloadCalls.push(true); } },
    AMPARIUS_CONFIG: { apiBase: "http://api" },
    AmpariusAuthCatalog: catalog,
    AmpariusAuthSession: require("./auth-session.js"),
    AmpariusRouteGuard: require("./route-guard.js"),
    AmpariusCompanySwitch: require("./company-switch.js"),
    AmpariusClientAPIFactory: require("./client-api.js").createClientAPI,
    fetch: async (url, init) => {
      if (url.endsWith("/v1/auth/refresh")) {
        refreshCalls.push(JSON.parse(init.body));
        const next = replies.shift();
        if (next && next.__httpError) {
          return { ok: false, status: next.status, json: async () => next.body, text: async () => JSON.stringify(next.body) };
        }
        return { ok: true, status: 200, json: async () => next, text: async () => JSON.stringify(next) };
      }
      if (url.includes("/v1/companies")) {
        return { ok: true, status: 200, json: async () => listCompaniesResult, text: async () => JSON.stringify(listCompaniesResult) };
      }
      throw new Error("rota não mockada: " + url);
    },
  };

  storage = storage || fakeStorage();
  windowRef.sessionStorage = storage;

  // auth-session.js é carregado por `require()` normal (fora do vm), então
  // seu fallback `typeof sessionStorage` lê o global real do processo Node,
  // não o `window` do vm — exatamente como login.js (que também não passa
  // `storage` para createAuthSession), que só funciona em navegador real
  // porque ali o bare `sessionStorage` É `window.sessionStorage`. Replicamos
  // essa mesma condição global aqui.
  globalThis.sessionStorage = storage;
  const env = { window: windowRef };
  runInNewContext(readFileSync(new URL("./company-switch-ui.js", import.meta.url), "utf8"), env);

  async function flush(times = 4) {
    for (let i = 0; i < times; i += 1) await new Promise((resolve) => setTimeout(resolve, 0));
  }

  return { get: (id) => byId.get(id), reloadCalls, refreshCalls, flush };
}

test("sem refreshToken salvo: o controle permanece oculto (sem sessão para mostrar empresa ativa)", async () => {
  const harness = mountCompanySwitchUI({});
  await harness.flush();
  assert.equal(harness.get("company-switch").hidden, true);
});

test("com sessão válida: mostra a empresa ativa e só as OUTRAS empresas na lista de troca", async () => {
  const harness = mountCompanySwitchUI({
    storage: fakeStorage({ "amparius.auth.refreshToken": "r1" }),
    refreshReplies: [
      { accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1", companyId: "c1" } },
    ],
    listCompaniesResult: {
      items: [
        { id: "c1", legalName: "Empresa Ativa", cnpj: "11.222.333/**-81" },
        { id: "c2", legalName: "Empresa Dois", cnpj: "44.555.666/**-10" },
      ],
      nextCursor: null,
    },
  });
  await harness.flush();

  assert.equal(harness.get("company-switch").hidden, false);
  assert.equal(harness.get("company-switch-active").textContent, catalog.t("main.company.active_label") + ": Empresa Ativa");
  assert.equal(harness.get("company-switch-list").children.length, 1, "a empresa ativa não deve aparecer como opção de troca");
});

test("(c) escolher outra empresa chama refresh com o companyId novo e recarrega a página (sem logout)", async () => {
  const harness = mountCompanySwitchUI({
    storage: fakeStorage({ "amparius.auth.refreshToken": "r1" }),
    refreshReplies: [
      { accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1", companyId: "c1" } },
      { accessToken: "t2", accessTokenExpiresIn: 600, refreshToken: "r2", user: { id: "u1", companyId: "c2" } },
    ],
    listCompaniesResult: {
      items: [
        { id: "c1", legalName: "Empresa Ativa", cnpj: "11.222.333/**-81" },
        { id: "c2", legalName: "Empresa Dois", cnpj: "44.555.666/**-10" },
      ],
      nextCursor: null,
    },
  });
  await harness.flush();

  const otherButton = harness.get("company-switch-list").children[0].children[0];
  await otherButton.click();
  await harness.flush();

  assert.equal(harness.refreshCalls.length, 2);
  assert.equal(harness.refreshCalls[1].companyId, "c2");
  assert.deepEqual(harness.reloadCalls, [true]);
});

test("(d) COMPANY_NOT_ALLOWED na troca mostra o erro do catálogo e NÃO recarrega a página", async () => {
  const blocked = {
    __httpError: true,
    status: 403,
    body: { code: "COMPANY_NOT_ALLOWED", message: "Esta conta não tem acesso a esta empresa." },
  };
  const harness = mountCompanySwitchUI({
    storage: fakeStorage({ "amparius.auth.refreshToken": "r1" }),
    refreshReplies: [
      { accessToken: "t1", accessTokenExpiresIn: 600, refreshToken: "r1", user: { id: "u1", companyId: "c1" } },
      blocked,
    ],
    listCompaniesResult: {
      items: [
        { id: "c1", legalName: "Empresa Ativa", cnpj: "11.222.333/**-81" },
        { id: "c2", legalName: "Empresa Dois", cnpj: "44.555.666/**-10" },
      ],
      nextCursor: null,
    },
  });
  await harness.flush();

  const otherButton = harness.get("company-switch-list").children[0].children[0];
  await otherButton.click();
  await harness.flush();

  assert.deepEqual(harness.reloadCalls, [], "troca bloqueada nunca recarrega a página");
  assert.equal(harness.get("company-switch-alert").attributes["data-visible"], "true");
  assert.equal(harness.get("company-switch-alert-text").textContent, catalog.errorMessage("COMPANY_NOT_ALLOWED"));
});
