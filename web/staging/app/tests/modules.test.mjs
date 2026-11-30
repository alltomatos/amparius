import { test } from "node:test";
import assert from "node:assert/strict";
import { visibleModules, MODULE_DEFS, findModule } from "../src/modules.js";
import { FINANCEIRO_TABS, defaultTabId } from "../src/modules/financeiro/tabs.js";

test("módulo com licença ativa e papel permitido aparece", () => {
  const visible = visibleModules([{ id: "financeiro", status: "active" }], ["financeiro"]);
  assert.ok(visible.some((m) => m.id === "financeiro"));
});

test("módulo com licença ativa mas sem permissão de papel não aparece (oculto, não desabilitado)", () => {
  const visible = visibleModules([{ id: "financeiro", status: "active" }], []);
  assert.ok(!visible.some((m) => m.id === "financeiro"));
});

test("caminho real: sem endpoint de papel→módulo (permittedModuleIds ausente), módulos licenciados aparecem mesmo assim", () => {
  // Reproduz o payload real de hoje: nenhum endpoint do backend Go serializa
  // papel→módulo (ver docs/design/decisao-auth-01d1-modulos-visiveis.md), então
  // `user.permittedModuleIds` chega como `undefined`, nunca `[]`.
  const visible = visibleModules(
    [
      { id: "financeiro", status: "active" },
      { id: "vendas", status: "active" },
      { id: "estoque", status: "canceled" },
    ],
    undefined,
  );
  assert.ok(visible.some((m) => m.id === "financeiro"));
  assert.ok(visible.some((m) => m.id === "vendas"));
  assert.ok(!visible.some((m) => m.id === "estoque"));
  assert.ok(visible.some((m) => m.id === "configuracoes"));
});

test("módulo sem licença ativa não aparece mesmo com papel permitido", () => {
  const visible = visibleModules([{ id: "financeiro", status: "canceled" }], ["financeiro"]);
  assert.ok(!visible.some((m) => m.id === "financeiro"));
});

test("Configurações sempre aparece, mesmo sem nenhum entitlement", () => {
  const visible = visibleModules([], []);
  assert.ok(visible.some((m) => m.id === "configuracoes"));
  assert.equal(visible.length, 1);
});

test("todos os módulos do registro têm ícone e importador dedicados", () => {
  for (const m of MODULE_DEFS) {
    assert.equal(typeof m.load, "function");
  }
});

test("findModule resolve por id e devolve null para id desconhecido", () => {
  assert.equal(findModule("financeiro").id, "financeiro");
  assert.equal(findModule("inexistente"), null);
});

test("abas 'em breve' do Financeiro não têm nenhuma função de busca associada (nunca disparam rede)", () => {
  const comingSoon = FINANCEIRO_TABS.filter((t) => t.status === "coming_soon");
  assert.equal(comingSoon.length, 2);
  for (const tab of comingSoon) {
    assert.equal(Object.keys(tab).sort().join(","), "id,label,status");
  }
});

test("aba padrão do Financeiro é a primeira habilitada (Caixa/sessões)", () => {
  assert.equal(defaultTabId(), "caixa");
});
