// Ponto de entrada: roteador por hash (sem React Router, ADR 0050) ligando
// CW-01 (login) a CW-02/03/04 dentro do AppShell (CW-05/06).
import { h, render } from "preact";
import { useEffect, useState } from "preact/hooks";
import { bootstrapSession } from "./session.js";
import { visibleModules } from "./modules.js";
import { ModuleGrid } from "./ModuleGrid.js";
import { ModuleShell } from "./ModuleShell.js";
import { AppShell } from "./AppShell.js";
import { Login } from "./Login.js";
import { createSwitchController } from "./TenantSwitcher.js";
import { fetchNavPreference } from "./NavPreferenceToggle.js";

function parseRoute(hash) {
  const h2 = (hash || "#/").replace(/^#/, "");
  if (h2 === "/" || h2 === "") return { name: "home" };
  if (h2 === "/settings/navigation") return { name: "settings" };
  const m = h2.match(/^\/m\/([^/]+)(?:\/([^/]+))?$/);
  if (m) return { name: "module", moduleId: m[1], tab: m[2] };
  return { name: "home" };
}

function App() {
  const ctxRef = useBootstrap();
  const [authenticated, setAuthenticated] = useState(false);
  const [route, setRoute] = useState(parseRoute(location.hash));
  const [modules, setModules] = useState({ status: "loading", items: [] });
  const [navMode, setNavMode] = useState("top");

  useEffect(() => {
    function onHash() {
      setRoute(parseRoute(location.hash));
    }
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  useEffect(() => {
    if (!ctxRef.current) return;
    setAuthenticated(ctxRef.current.session.isAuthenticated());
  }, [ctxRef.current]);

  useEffect(() => {
    if (!authenticated || !ctxRef.current) return;
    loadModules(ctxRef.current, setModules);
    fetchNavPreference(ctxRef.current).then((r) => setNavMode(r.navMode));
  }, [authenticated]);

  const ctx = ctxRef.current;
  if (!ctx) return h("div", { class: "cw-skeleton" }, "Carregando…");

  if (!authenticated) {
    return h(Login, {
      ctx,
      catalog: window.AmpariusAuthCatalog,
      onAuthenticated: () => {
        setAuthenticated(true);
        location.hash = "#/home";
      },
    });
  }

  const visible = visibleModules(modules.entitlements, modules.permittedModuleIds);
  const switcher = ctxRef.switcher;

  function goHome() {
    location.hash = "#/home";
  }
  function selectModule(id) {
    location.hash = `#/m/${id}`;
  }
  function changeTab(tab) {
    location.hash = `#/m/${route.moduleId}/${tab}`;
  }

  let body;
  if (route.name === "settings") {
    body = h(ModuleShell, { moduleId: "configuracoes", ctx, navMode, onNavModeChange: setNavMode });
  } else if (route.name === "module") {
    body = h(ModuleShell, { moduleId: route.moduleId, activeTab: route.tab, onTabChange: changeTab, ctx, navMode, onNavModeChange: setNavMode });
  } else {
    body = h(ModuleGrid, {
      status: modules.status,
      modules: visible,
      onSelect: selectModule,
      onRetry: () => loadModules(ctx, setModules),
    });
  }

  return h(AppShell, {
    modules: visible,
    activeModule: route.moduleId,
    navMode,
    onSelectModule: selectModule,
    onGoHome: goHome,
    switcher,
    user: ctx.session.currentUser && ctx.session.currentUser(),
    children: body,
  });
}

function useBootstrap() {
  const ref = { current: null };
  if (!window.__cwCtx) {
    try {
      window.__cwCtx = bootstrapSession(window);
      window.__cwSwitcher = createSwitchController(window, window.__cwCtx);
    } catch {
      window.__cwCtx = null;
    }
  }
  ref.current = window.__cwCtx;
  ref.switcher = window.__cwSwitcher;
  return ref;
}

async function loadModules(ctx, setModules) {
  setModules({ status: "loading", items: [] });
  try {
    const user = ctx.session.currentUser ? ctx.session.currentUser() : null;
    const companyId = user && user.companyId;
    const entitlementsRes = await fetchEntitlements(ctx, companyId);
    setModules({
      status: "success",
      entitlements: entitlementsRes.entitlements,
      permittedModuleIds: entitlementsRes.permittedModuleIds,
    });
  } catch {
    setModules({ status: "error", entitlements: [], permittedModuleIds: [] });
  }
}

// Lê `/v1/companies/{companyId}/entitlements` (§10.3 do desenho). Nenhum
// endpoint do backend hoje serializa papel→módulo (não existe
// `permittedModuleIds` em lugar algum do backend Go nem no PR #125 —
// confirmado pelo Analista de Sistemas em 2026-11-30; falta o endpoint
// agregado GET /v1/users/me/visible-modules, ver
// docs/design/decisao-auth-01d1-modulos-visiveis.md). Por isso
// `user.permittedModuleIds` é sempre `undefined` em runtime hoje; repassamos
// esse `undefined` (sem normalizar para `[]`) para `visibleModules`, que
// trata a ausência de dado de papel como "sem filtro de papel" (mostra todo
// módulo licenciado) em vez de ocultar tudo. Ver modules.js para o fallback.
async function fetchEntitlements(ctx, companyId) {
  if (!companyId) return { entitlements: [], permittedModuleIds: undefined };
  const res = await ctx.fetchImpl(`${ctx.apiBase}/v1/companies/${companyId}/entitlements`, {
    headers: { Authorization: `Bearer ${ctx.session.getAccessToken()}` },
  });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const payload = await res.json();
  const user = ctx.session.currentUser ? ctx.session.currentUser() : null;
  return {
    entitlements: payload.entitlements || payload.items || [],
    permittedModuleIds: user && user.permittedModuleIds,
  };
}

render(h(App), document.getElementById("app"));
