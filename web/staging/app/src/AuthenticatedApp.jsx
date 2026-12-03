import { loadMessages } from "./locales/load-app.js";
// Shell autenticado, carregado por import() depois do login (ADR 0052,
// decisão 7): o usuário deslogado paga só CW-01, não a navegação de módulos,
// TanStack Query nem o AppShell. A entrada publicada (src/app.js) mede o
// login; este chunk só é baixado quando `authenticated` vira true.
//
// Visibilidade: a grade/barra usam SOMENTE
// GET /v1/users/me/visible-modules (autosserviço, já intersecta licença e
// permissão no servidor). A UI não consulta entitlements nem replica o mapa
// papel→permissão.
//
// Peso: este chunk é medido pelo fluxo `home-app` (budgets.json). Por isso ele
// NÃO importa o QueryClient do TanStack — o cache por tenant é criado sob
// demanda e limpo por import() na troca/logout (src/tenant/query.js).
import { Language, DEFAULT_LOCALE, normalizeLocale, translator } from "./i18n.js";
import { useEffect, useState } from "preact/hooks";
import { authorizedFetch } from "./session.js";
import { visibleModules } from "./modules.js";
import messages from "./locales/shell.pt-BR.json";
import { Home } from "./Home.jsx";
import { ModuleShell } from "./ModuleShell.js";
import { AppShell } from "./AppShell.jsx";
import { fetchNavPreference } from "./tenant/ui-preference.js";
import { resetTenantSession } from "./tenant/switch-company.js";

export function parseRoute(hash) {
  const h2 = (hash || "#/").replace(/^#/, "");
  if (h2 === "/" || h2 === "") return { name: "home" };
  if (h2 === "/settings/navigation") return { name: "settings" };
  if (h2 === "/settings/access") return { name: "settings", tab: "access" };
  const m = h2.match(/^\/m\/([^/]+)(?:\/([^/]+))?$/);
  if (m) return { name: "module", moduleId: m[1], tab: m[2] };
  return { name: "home" };
}

export function AuthenticatedApp({ ctx, switcher, userEmail, onLoggedOut }) {
  const [route, setRoute] = useState(parseRoute(location.hash));
  const [modules, setModules] = useState({ status: "loading", moduleCodes: [] });
  const [navMode, setNavMode] = useState("top");
  const [navStatus, setNavStatus] = useState("loading");
  const [language, setLanguage] = useState({ locale: DEFAULT_LOCALE, messages: {} });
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
    let cancelled = false;
    loadVisibleModules(ctx, setModules);
    setNavStatus("loading");
    fetchNavPreference(ctx).then(async (result) => {
      if (cancelled) return;
      if (result.status === "success") setNavMode(result.navMode);
      const locale = normalizeLocale(result.locale);
      try {
        const messages = await loadMessages(locale);
        if (!cancelled) setLanguage({ locale, messages });
      } catch {
        if (!cancelled) setLanguage({ locale: DEFAULT_LOCALE, messages: {} });
      }
      if (cancelled) return;
      setNavStatus(result.status === "success" ? "idle" : "error");
    });
    return () => {
      cancelled = true;
    };
  }, [ctx, dataVersion]);

  useEffect(() => {
    document.documentElement.lang = language.locale;
    return () => { document.documentElement.lang = DEFAULT_LOCALE; };
  }, [language.locale]);

  const visible = visibleModules(modules.moduleCodes);
  const visibleIds = new Set(visible.map((m) => m.id));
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
  function currentCompanyId() {
    const user = ctx.session.currentUser ? ctx.session.currentUser() : null;
    return (user && user.companyId) || "";
  }
  function handleCompanyChanged() {
    // O cache já foi cancelado e limpo no ponto único da troca
    // (src/tenant/switch-company.js), dentro do TenantSwitcher. Aqui só se
    // recarrega o que depende da empresa: visible-modules e a preferência.
    // Mantém a grade em "loading" até a resposta da nova empresa; nunca exibe
    // os módulos da anterior (critério 1 de CW-05).
    setModules({ status: "loading", moduleCodes: [] });
    setDataVersion((v) => v + 1);
  }
  async function handleLogout() {
    await resetTenantSession();
    await ctx.session.logout();
    if (typeof onLoggedOut === "function") onLoggedOut();
  }

  const t = translator(messages, language.messages);
  let body;
  if (route.name === "settings") {
    body = (
      <ModuleShell
        moduleId="configuracoes"
        activeTab={route.tab}
        allowed
        ctx={ctx}
        navMode={navMode}
        onNavModeChange={setNavMode}
        onLanguageChange={setLanguage}
        preferenceLoading={navStatus === "loading"}
      />
    );
  } else if (route.name === "module") {
    body =
      modules.status === "loading" ? (
        <div class="p-6 text-sm text-muted-foreground opacity-60" aria-busy="true">
          {t("shell.module.loading")}
        </div>
      ) : (
        <ModuleShell
          moduleId={route.moduleId}
          allowed={visibleIds.has(route.moduleId)}
          activeTab={route.tab}
          onTabChange={changeTab}
          ctx={ctx}
          navMode={navMode}
          onNavModeChange={setNavMode}
          onLanguageChange={setLanguage}
          preferenceLoading={navStatus === "loading"}
        />
      );
  } else {
    body = (
      <Home
        status={modules.status}
        modules={visible}
        onSelect={selectModule}
        onRetry={() => loadVisibleModules(ctx, setModules)}
      />
    );
  }

  return (
    <Language.Provider value={language}>
      <AppShell
        modules={visible}
        modulesLoading={modules.status === "loading" || navStatus === "loading"}
        activeModule={route.moduleId}
        navMode={navMode}
        onSelectModule={selectModule}
        onGoHome={goHome}
        switcher={switcher}
        user={{ email: userEmail }}
        activeCompanyId={currentUser && currentUser.companyId}
        currentCompanyId={currentCompanyId}
        onCompanyChanged={handleCompanyChanged}
        onLogout={handleLogout}
      >
        {body}
      </AppShell>
    </Language.Provider>
  );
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

export default AuthenticatedApp;
