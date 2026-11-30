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
 * status "active"). Configurações ignora entitlement. Nunca retorna um
 * módulo "desabilitado": a ausência na lista é o próprio ocultamento.
 *
 * Filtro por papel (provisório): nenhum endpoint do backend hoje serializa
 * papel→módulo (confirmado pelo Analista de Sistemas em 2026-11-30 contra o
 * PR #125 e docs/design/decisao-auth-01d1-modulos-visiveis.md — o endpoint
 * agregado GET /v1/users/me/visible-modules ainda não existe). Por isso
 * `permittedModuleIds` chega como `undefined`/`null` em runtime, nunca um
 * array real. Quando for `undefined`/`null`, NÃO há dado de papel disponível
 * e o filtro de papel é pulado (mostra todo módulo licenciado) — é
 * estritamente melhor que ocultar tudo. Só quando `permittedModuleIds` for
 * de fato um array (quando o endpoint existir) o filtro de papel passa a
 * valer, intersectando com a licença. Remover este fallback quando o
 * endpoint agregado for publicado e o papel passar a ser sempre um array.
 *
 * @param {{id:string, status:string}[]} entitlements
 * @param {string[]|undefined|null} permittedModuleIds
 */
export function visibleModules(entitlements, permittedModuleIds) {
  const active = new Set(
    (entitlements || []).filter((e) => e.status === "active").map((e) => e.id),
  );
  const roleDataAvailable = Array.isArray(permittedModuleIds);
  const permitted = new Set(permittedModuleIds || []);
  return MODULE_DEFS.filter((m) => {
    if (m.alwaysVisible) return true;
    if (!active.has(m.id)) return false;
    return roleDataAvailable ? permitted.has(m.id) : true;
  });
}

export function findModule(id) {
  return MODULE_DEFS.find((m) => m.id === id) || null;
}
