import { test } from "node:test";
import assert from "node:assert/strict";
import {
  visibleModules,
  MODULE_DEFS,
  ENTITLEMENT_MODULE_TO_UI,
  findModule,
} from "../src/modules.js";
import { FINANCEIRO_TABS, defaultTabId, recordVisited } from "../src/modules/financeiro/tabs.js";

// Payload REAL do contrato GET /v1/companies/{companyId}/entitlements
// (docs/contracts/control-plane-context-v1.md, copiado em 30/11/2026). O `id`
// é o UUID da licença; o código do módulo está em `module`. Foi esse formato
// que quebrou a grade original (filtrava por e.id e só via "configuracoes").
const CONTRACT_ENTITLEMENTS = {
  items: [
    { id: null, module: "identity", moduleName: "Identity", kind: "core", status: "active" },
    { id: null, module: "party", moduleName: "Party", kind: "core", status: "active" },
    { id: null, module: "catalog", moduleName: "Catalog", kind: "core", status: "active" },
    { id: null, module: "finance", moduleName: "Financeiro", kind: "core", status: "active" },
    { id: null, module: "fiscal", moduleName: "Fiscal", kind: "core", status: "active" },
    {
      id: "0192f0aa-3333-7a2b-8c3d-4e5f60718293",
      module: "funeral",
      moduleName: "Funerária",
      kind: "optional",
      status: "active",
    },
    {
      id: "0192f0aa-4444-7a2b-8c3d-4e5f60718293",
      module: "inventory",
      moduleName: "Estoque",
      kind: "optional",
      status: "active",
    },
    {
      id: "0192f0aa-5555-7a2b-8c3d-4e5f60718293",
      module: "cemetery",
      moduleName: "Cemitério",
      kind: "optional",
      status: "inactive",
    },
  ],
  nextCursor: null,
};

// Resposta real do endpoint novo para um usuário manager com o payload acima:
// o servidor já removeu identity/fiscal (sem permissão de leitura) e
// inventory/cemetery (sem permissão / licença inativa).
const CONTRACT_VISIBLE_MODULES_MANAGER = { modules: ["party", "catalog", "finance", "funeral"] };

function codesFromEntitlements(payload) {
  return payload.items.filter((item) => item.status === "active").map((item) => item.module);
}

function labels(modules) {
  return modules.map((m) => m.label);
}

test("payload real do contrato mostra Financeiro, Funerário e Catálogo licenciados", () => {
  // Prova que o campo `module` (não `id`) é o que identifica o módulo. Em
  // produção o frontend NÃO lê este payload: recebe a resposta já filtrada de
  // visible-modules (teste abaixo), que aplica licença E permissão no servidor.
  const visible = visibleModules(codesFromEntitlements(CONTRACT_ENTITLEMENTS));
  const ids = visible.map((m) => m.id);
  for (const expected of ["financeiro", "funerario", "cadastros", "configuracoes"]) {
    assert.ok(ids.includes(expected), `esperado ${expected} na grade: ${ids}`);
  }
  assert.equal(visible[0].label, "Financeiro");
});

test("payload real do contrato: id da licença (UUID) não é usado como id de módulo", () => {
  // Se o código voltasse a filtrar por `e.id`, nenhum item casaria com os ids
  // da UI e só "configuracoes" apareceria.
  const withOnlyIds = CONTRACT_ENTITLEMENTS.items.map((item) => item.id).filter(Boolean);
  const visible = visibleModules(withOnlyIds);
  assert.deepEqual(labels(visible), ["Configurações"]);
});

test("resposta real de visible-modules para manager não mostra Estoque nem Vendas", () => {
  const visible = visibleModules(CONTRACT_VISIBLE_MODULES_MANAGER.modules);
  assert.deepEqual(labels(visible).sort(), ["Catálogo", "Configurações", "Financeiro", "Funerário"].sort());
  assert.ok(!visible.some((m) => m.id === "estoque"));
  assert.ok(!visible.some((m) => m.id === "vendas"));
});

test("Estoque está definido e só aparece quando o backend devolve inventory (licença + papel)", () => {
  assert.equal(ENTITLEMENT_MODULE_TO_UI.inventory, "estoque");
  assert.ok(!visibleModules(CONTRACT_VISIBLE_MODULES_MANAGER.modules).some((m) => m.id === "estoque"));
  assert.ok(visibleModules(["inventory"]).some((m) => m.id === "estoque"));
});

test("Vendas saiu da grade: não existe código de entitlement nem módulo backend", () => {
  assert.ok(!MODULE_DEFS.some((m) => m.id === "vendas"));
  assert.equal(ENTITLEMENT_MODULE_TO_UI.vendas, undefined);
  assert.ok(!visibleModules(["vendas", "finance"]).some((m) => m.id === "vendas"));
});

test("Configurações sempre aparece; entrada inválida é fail-closed", () => {
  assert.deepEqual(labels(visibleModules([])), ["Configurações"]);
  assert.deepEqual(labels(visibleModules(undefined)), ["Configurações"]);
  assert.deepEqual(labels(visibleModules("finance")), ["Configurações"]);
});

test("código de backend desconhecido é ignorado (sem inventar módulo de UI)", () => {
  assert.deepEqual(labels(visibleModules(["party", "identity", "sync", "bi"])), ["Configurações"]);
});

test("entitlementCodes é a fonte única do mapa código→módulo (sem lista paralela)", () => {
  const declared = new Set();
  for (const m of MODULE_DEFS) {
    assert.equal(typeof m.load, "function");
    if (m.alwaysVisible || m.id === "access_control") {
      assert.equal(m.entitlementCodes, undefined, `${m.id} não deveria ter código`);
      continue;
    }
    assert.ok(Array.isArray(m.entitlementCodes) && m.entitlementCodes.length > 0, `${m.id} sem código`);
    for (const code of m.entitlementCodes) {
      assert.ok(!declared.has(code), `código ${code} repetido em mais de um módulo`);
      declared.add(code);
      assert.equal(ENTITLEMENT_MODULE_TO_UI[code], m.id, `${code} deveria apontar para ${m.id}`);
    }
  }
  assert.deepEqual(Object.keys(ENTITLEMENT_MODULE_TO_UI).sort(), [...declared].sort());
});

test("findModule resolve por id e devolve null para id desconhecido", () => {
  assert.equal(findModule("financeiro").id, "financeiro");
  assert.equal(findModule("inexistente"), null);
});

test("Pagamentos é 'em breve' e nenhuma aba 'em breve' tem função de busca (nunca dispara rede)", () => {
  const pagamentos = FINANCEIRO_TABS.find((t) => t.id === "pagamentos");
  assert.equal(pagamentos.status, "coming_soon");
  const comingSoon = FINANCEIRO_TABS.filter((t) => t.status === "coming_soon");
  assert.equal(comingSoon.length, 1);
  assert.equal(FINANCEIRO_TABS.find((t) => t.id === "contas-a-receber").status, "ready");
  for (const tab of comingSoon) {
    assert.equal(Object.keys(tab).sort().join(","), "id,label,status");
  }
});

test("aba padrão do Financeiro é a primeira habilitada (Caixa/sessões)", () => {
  assert.equal(defaultTabId(), "caixa");
});

test("troca de aba preserva as abas visitadas (painel não é desmontado)", () => {
  let visited = ["caixa"];
  visited = recordVisited(visited, "parcelas");
  assert.deepEqual(visited, ["caixa", "parcelas"]);
  visited = recordVisited(visited, "caixa");
  assert.deepEqual(visited, ["caixa", "parcelas"]);
  visited = recordVisited(visited, "contas-a-pagar");
  assert.deepEqual(visited, ["caixa", "parcelas", "contas-a-pagar"]);
});
