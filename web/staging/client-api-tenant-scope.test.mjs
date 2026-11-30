import { test } from "node:test";
import assert from "node:assert/strict";
import { createRequire } from "node:module";
const require = createRequire(import.meta.url);
const { createClientAPI } = require("./client-api.js");

// Critério de aceite 8: em nenhuma rota /v1 autenticada por Bearer o cliente
// pode enviar tenant_id/company_id por header ou corpo — o escopo vem só do
// token. Este teste chama todas as funções de negócio em modo bearer com um
// fetch real interceptado e escaneia cada chamada capturada (headers e corpo
// JSON, recursivamente) por qualquer chave que mencione tenant ou company.

function mockResponse(status, payload) {
  return {
    ok: status >= 200 && status < 300, status,
    json: async () => payload, text: async () => JSON.stringify(payload),
  };
}

function captureFetch(replies) {
  const calls = [];
  const fn = async (url, init) => {
    calls.push({ url, init });
    const next = replies.shift();
    if (next instanceof Error) throw next;
    return next;
  };
  fn.calls = calls;
  return fn;
}

function findLeakyKeys(value, path, hits) {
  if (value === null || typeof value !== "object") return;
  if (Array.isArray(value)) {
    value.forEach((item, index) => findLeakyKeys(item, `${path}[${index}]`, hits));
    return;
  }
  for (const [key, sub] of Object.entries(value)) {
    if (/tenant|company/i.test(key)) hits.push(`${path}.${key}`);
    findLeakyKeys(sub, `${path}.${key}`, hits);
  }
}

test("nenhuma chamada /v1 em modo bearer envia tenant_id/company_id em header ou corpo", async () => {
  const fetch = captureFetch([
    mockResponse(200, { items: [] }), // searchParties
    mockResponse(201, { id: "p1", kind: "person", name: "Ana", displayName: "Ana", document: "", status: "active" }), // createParty
    mockResponse(201, { deceased: { id: "d1", personId: "p1", deathAt: "2026-11-20T10:00:00Z" } }), // createDeceased
    mockResponse(201, { family_link: { id: "f1", relation: "child" } }), // createFamilyLink
    mockResponse(201, { id: "c1", legalName: "Exemplo Ltda", cnpj: "11222333000181" }), // createLegalEntity
    mockResponse(200, { items: [{ id: "c1", legalName: "Exemplo Ltda", cnpj: "11222333000181" }] }), // searchLegalEntities
    mockResponse(200, { id: "c1", legalName: "Exemplo Ltda", cnpj: "11222333000181", contacts: [], addresses: [], representatives: [] }), // getLegalEntity
    mockResponse(201, { id: "k1", partyId: "p1", kind: "email", value: "a@b.test", primary: false }), // addContact
    mockResponse(201, { id: "a1", partyId: "p1", street: "Rua Um", number: "10", city: "Fortaleza", state: "CE", zip: "60000000", primary: true }), // addAddress
    mockResponse(201, { id: "r1", companyId: "c1", personId: "p1", role: "administrator", displayName: "Maria" }), // addRepresentative
    mockResponse(200, { items: [{ id: "s1", name: "Missa", unit: "service" }] }), // searchServices
    mockResponse(200, { price_lists: [{ id: "l1", name: "Tabela", validFrom: "2026-11-10" }] }), // searchPriceLists
  ]);
  const api = createClientAPI({ apiBase: "http://api", accessToken: "tok", fetch });

  await api.searchParties("Pessoa");
  await api.createParty({ name: "Ana" });
  await api.createDeceased({ personId: "p1", deathAt: "2026-11-20T10:00:00Z" });
  await api.createFamilyLink({ deceasedId: "d1", personId: "p1", relation: "child" });
  await api.createLegalEntity({ legalName: "Exemplo Ltda", cnpj: "11222333000181" });
  await api.searchLegalEntities("Exemplo");
  await api.getLegalEntity("c1");
  await api.addContact("p1", { kind: "email", value: "a@b.test" });
  await api.addAddress("p1", { street: "Rua Um", number: "10", city: "Fortaleza", state: "CE", zip: "60000000" });
  await api.addRepresentative("c1", { personId: "p1", role: "administrator" });
  await api.searchServices("Missa");
  await api.searchPriceLists("2026-11-10");

  assert.equal(fetch.calls.length, 12, "todas as 12 chamadas de negócio devem ter ocorrido");

  const hits = [];
  for (const call of fetch.calls) {
    assert.ok(call.url.startsWith("http://api/v1/"), `rota ${call.url} deveria ser /v1 em modo bearer`);
    findLeakyKeys(call.init.headers, `${call.url} headers`, hits);
    // DEV_TENANT_HEADER/DEV_COMPANY_HEADER são só do modo dev; bearer nunca os usa.
    assert.equal(call.init.headers["X-Amparius-Development-Tenant-ID"], undefined);
    assert.equal(call.init.headers["X-Amparius-Development-Company-ID"], undefined);
    const expectedHeaderKeys = call.init.body ? "Accept,Authorization,Content-Type" : "Accept,Authorization";
    assert.equal(Object.keys(call.init.headers).sort().join(","), expectedHeaderKeys, `headers inesperados em ${call.url}`);
    if (call.init.body) findLeakyKeys(JSON.parse(call.init.body), `${call.url} body`, hits);
  }
  assert.deepEqual(hits, [], "nenhuma chamada deve mencionar tenant/company em header ou corpo");
});

test("rotas GET em modo bearer (sem corpo) também não têm Content-Type nem chave de tenant na query", async () => {
  const fetch = captureFetch([mockResponse(200, { items: [] })]);
  const api = createClientAPI({ apiBase: "http://api", accessToken: "tok", fetch });
  await api.searchParties("Pessoa");

  const { url, init } = fetch.calls[0];
  assert.equal(url, "http://api/v1/parties?q=Pessoa&limit=25");
  assert.equal(init.headers["Content-Type"], undefined);
  assert.ok(!/tenant|company/i.test(url));
});
