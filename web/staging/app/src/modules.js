// Registro dos módulos do client web (CW-02/05/06, §4/§6/§7/§9 do desenho).
//
// `load` é sempre um import() dinâmico: o chunk de um módulo só é referenciado
// quando `load()` é chamado pela navegação, nunca no carregamento inicial —
// isso é o que garante que um módulo sem licença/papel nunca baixa o bundle
// (requisito 6, critério de aceite CW-02 #3).
export const MODULE_DEFS = [
  { id: "financeiro", label: "Financeiro", load: () => import("./modules/financeiro/index.js") },
  { id: "funerario", label: "Funerário", load: () => import("./modules/funerario/index.js") },
  { id: "cadastros", label: "Cadastros", load: () => import("./modules/cadastros/index.js") },
  { id: "estoque", label: "Estoque", load: () => import("./modules/estoque/index.js") },
  { id: "vendas", label: "Vendas", load: () => import("./modules/vendas/index.js") },
  // Configurações sempre aparece, não depende de entitlement (§4).
  { id: "configuracoes", label: "Configurações", load: () => import("./modules/configuracoes/index.js"), alwaysVisible: true },
];

/**
 * visibleModules decide quais módulos aparecem na grade/barra (CW-02/05/06).
 * Um módulo só aparece com licença ativa (`entitlements` contém o id com
 * status "active") E o papel do usuário incluindo esse módulo
 * (`permittedModuleIds`). Configurações ignora entitlement. Nunca retorna
 * um módulo "desabilitado": a ausência na lista é o próprio ocultamento.
 *
 * @param {{id:string, status:string}[]} entitlements
 * @param {string[]} permittedModuleIds
 */
export function visibleModules(entitlements, permittedModuleIds) {
  const active = new Set(
    (entitlements || []).filter((e) => e.status === "active").map((e) => e.id),
  );
  const permitted = new Set(permittedModuleIds || []);
  return MODULE_DEFS.filter((m) => {
    if (m.alwaysVisible) return true;
    return active.has(m.id) && permitted.has(m.id);
  });
}

export function findModule(id) {
  return MODULE_DEFS.find((m) => m.id === id) || null;
}
