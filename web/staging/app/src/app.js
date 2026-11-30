// Ponto de entrada: roteador por hash (sem React Router, ADR 0050) ligando
// CW-01 (login) a CW-02/03/04 dentro do AppShell (CW-05/06).
//
// Visibilidade: a grade/barra usam SOMENTE
// GET /v1/users/me/visible-modules (autosserviço, já intersecta licença e
// permissão no servidor). A UI não consulta mais /v1/companies/{id}/entitlements
// nem replica o mapa papel→permissão.
import { h, render } from "preact";
import { useEffect, useState } from "preact/hooks";
import { bootstrapSession, authorizedFetch } from "./session.js";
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
  const [userEmail, setUserEmail] = useState("");
  const [route, setRoute] = useState(parseRoute(location.hash));
  const [modules, setModules] = useState({ status: "loading", moduleCodes: [] });
  const [navMode, setNavMode] = useState("top");
  // dataVersion invalida módulos/preferência depois da troca de empresa.
  const [dataVersion, setDataVersion] = useState(0);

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
    loadVisibleModules(ctxRef.current, setModules);
    fetchNavPreference(ctxRef.current).then((r) => setNavMode(r.navMode));
  }, [authenticated, dataVersion]);

  const ctx = ctxRef.current;
  if (!ctx) return h("div", { class: "cw-skeleton" }, "Carregando…");

  if (!authenticated) {
    return h(Login, {
      ctx,
      catalog: window.AmpariusAuthCatalog,
      onAuthenticated: (email) => {
        setUserEmail(email || "");
        setAuthenticated(true);
        location.hash = "#/home";
      },
    });
  }

  const visible = visibleModules(modules.moduleCodes);
  const visibleIds = new Set(visible.map((m) => m.id));
  const switcher = ctxRef.switcher;
  const currentUser = ctx.session.currentUser ? ctx.session.currentUser() : null;

  function goHome() {
    location.hash = "#/home";
  }
  function selectModule(id) {
    location.hash = `#/m/${id}`;
  }
  function changeTab(tab) {
    location.hash = `#/m/${route.moduleId}/${tab}`;
  }
  function handleCompanyChanged() {
    // Mantém a grade em "loading" até visible-modules da nova empresa chegar;
    // nunca exibe os módulos da empresa anterior (critério 1 de CW-05).
    setModules({ status: "loading", moduleCodes: [] });
    setDataVersion((v) => v + 1);
  }
  async function handleLogout() {
    await ctx.session.logout();
    setAuthenticated(false);
    setUserEmail("");
    setModules({ status: "loading", moduleCodes: [] });
    location.hash = "#/";
  }

  let body;
  if (route.name === "settings") {
    body = h(ModuleShell, {
      moduleId: "configuracoes",
      allowed: true,
      ctx,
      navMode,
      onNavModeChange: setNavMode,
    });
  } else if (route.name === "module") {
    body =
      modules.status === "loading"
        ? h("div", { class: "cw-skeleton", "aria-busy": "true" }, "Carregando módulo…")
        : h(ModuleShell, {
            moduleId: route.moduleId,
            allowed: visibleIds.has(route.moduleId),
            activeTab: route.tab,
            onTabChange: changeTab,
            ctx,
            navMode,
            onNavModeChange: setNavMode,
          });
  } else {
    body = h(ModuleGrid, {
      status: modules.status,
      modules: visible,
      onSelect: selectModule,
      onRetry: () => loadVisibleModules(ctx, setModules),
    });
  }

  return h(AppShell, {
    modules: visible,
    modulesLoading: modules.status === "loading",
    activeModule: route.moduleId,
    navMode,
    onSelectModule: selectModule,
    onGoHome: goHome,
    switcher,
    user: { email: userEmail },
    activeCompanyId: currentUser && currentUser.companyId,
    onCompanyChanged: handleCompanyChanged,
    onLogout: handleLogout,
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

async function loadVisibleModules(ctx, setModules) {
  setModules((s) => ({ status: "loading", moduleCodes: s && s.moduleCodes ? s.moduleCodes : [] }));
  try {
    const res = await authorizedFetch(ctx, "/v1/users/me/visible-modules");
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const payload = await res.json();
    const moduleCodes = Array.isArray(payload.modules) ? payload.modules : [];
    setModules({ status: "success", moduleCodes });
  } catch {
    setModules({ status: "error", moduleCodes: [] });
  }
}

render(h(App), document.getElementById("app"));
