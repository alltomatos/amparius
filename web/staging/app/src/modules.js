// Registro dos módulos do client web (CW-02/05/06, §4/§6/§7/§9 do desenho).
//
// Para módulos licenciados, a visibilidade vem do endpoint de autosserviço
// GET /v1/users/me/visible-modules (docs/contracts/control-plane-visible-modules-v1.md),
// que já entrega os códigos de módulo do control plane filtrados por licença
// ativa E permissão de leitura do papel, decididos no servidor. O cliente
// traduz código do backend → módulo da UI. A administração de identidade
// usa a concessão efetiva da empresa ativa e fica fora dos entitlements.
//
// `load` é sempre um import() dinâmico: o chunk de um módulo só é referenciado
// quando `load()` é chamado pela navegação, nunca no carregamento inicial —
// isso é o que garante que um módulo sem licença/papel nunca baixa o bundle
// (requisito 6, critério de aceite CW-02 #3).
import { accessModuleId, accessRoute, canAccess } from "./modules/configuracoes/access-route.js";

export const MODULE_DEFS = [
  { id: "financeiro", label: "Financeiro", entitlementCodes: ["finance"], load: () => import("./modules/financeiro/index.js") },
  { id: "funerario", label: "Funerário", entitlementCodes: ["funeral"], load: () => import("./modules/funerario/index.js") },
  { id: "cadastros", label: "Catálogo", entitlementCodes: ["catalog"], load: () => import("./modules/cadastros/index.js") },
  // Definido, mas só aparece se o backend devolver "inventory" — o que hoje
  // não acontece: não existe permissão de leitura de estoque na política RBAC.
  // Não inventar permissão aqui (a decisão é do servidor).
  { id: "estoque", label: "Estoque", entitlementCodes: ["inventory"], load: () => import("./modules/estoque/index.js") },
  { id: accessModuleId, label: "Cadastros", route: accessRoute, load: () => import("./modules/configuracoes/AccessAdmin.jsx") },
  // Configurações sempre aparece, não depende de entitlement (§4).
  { id: "configuracoes", label: "Configurações", load: () => import("./modules/configuracoes/index.jsx"), alwaysVisible: true },
];

// Mapa explícito código de módulo do control plane → id da UI, DERIVADO de
// MODULE_DEFS[].entitlementCodes (fonte única — não há segunda lista para
// divergir). O payload do contrato traz `id` como UUID da licença e o código
// em `module`; filtrar por `id` nunca funcionou (só "configuracoes" aparecia).
// Código fora deste mapa é ignorado pela navegação (ex.: `party`, `identity`,
// `fiscal`).
export const ENTITLEMENT_MODULE_TO_UI = buildModuleMap(MODULE_DEFS);

function buildModuleMap(defs) {
  const map = {};
  for (const def of defs) {
    for (const code of def.entitlementCodes || []) {
      if (map[code] && map[code] !== def.id) {
        throw new Error(`código de entitlement duplicado entre módulos: ${code}`);
      }
      map[code] = def.id;
    }
  }
  return map;
}

/**
 * visibleModules decide quais módulos aparecem na grade/barra (CW-02/05/06).
 *
 * @param {string[]} moduleCodes códigos devolvidos por visible-modules
 *   (ex.: ["finance", "funeral"]). A ausência de um código é o próprio
 *   ocultamento. Entrada que não é array é tratada como "nenhum módulo"
 *   (fail-closed); o estado de erro/loading é responsabilidade do chamador.
 */
export function visibleModules(moduleCodes, user) {
  const codes = Array.isArray(moduleCodes) ? moduleCodes : [];
  const granted = new Set();
  for (const code of codes) {
    const uiId = ENTITLEMENT_MODULE_TO_UI[code];
    if (uiId) granted.add(uiId);
  }
  return MODULE_DEFS.filter((m) => m.alwaysVisible || granted.has(m.id) || (m.id === accessModuleId && canAccess(user)));
}

export function findModule(id) {
  return MODULE_DEFS.find((m) => m.id === id) || null;
}
