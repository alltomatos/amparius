import { loadMessages } from "./locales/load-app.js";
// Shell autenticado, carregado por import() depois do login (ADR 0052,
// decisão 7): o usuário deslogado paga só CW-01, não a navegação de módulos,
// TanStack Query nem o AppShell. A entrada publicada (src/app.js) mede o
// login; este chunk só é baixado quando `authenticated` vira true.
//
// Módulos licenciados na grade/barra usam
// GET /v1/users/me/visible-modules (autosserviço, já intersecta licença e
// permissão no servidor). A UI não consulta entitlements nem replica o mapa
// papel→permissão. Cadastros de identidade usa a permissão efetiva da sessão.
//
// Peso: este chunk é medido pelo fluxo `home-app` (budgets.json). Por isso ele
// NÃO importa o QueryClient do TanStack — o cache por tenant é criado sob
// demanda e limpo por import() na troca/logout (src/tenant/query.js).
import { Language, DEFAULT_LOCALE, normalizeLocale, translator } from "./i18n.js";
import { useEffect, useRef, useState } from "preact/hooks";
import { authorizedFetch } from "./session.js";
import { findModule, visibleModules } from "./modules.js";
import messages from "./locales/shell.pt-BR.json";
import { HelpButton } from "./help.js";
import { accessModuleId, legacyAccessRoute } from "./modules/configuracoes/access-route.js";
import { gateRoute, isRestricted } from "./company-gate.js";
import { Home } from "./Home.jsx";
import { ModuleShell } from "./ModuleShell.js";
import { AppShell } from "./AppShell.jsx";
import { fetchNavPreference } from "./tenant/ui-preference.js";
import { resetTenantSession } from "./tenant/switch-company.js";

function isLegacyAccessRoute(hash) {
  return hash === legacyAccessRoute || hash === "#/cadastros/menus";
}

export function parseRoute(hash) {
  const h2 = (isLegacyAccessRoute(hash) ? "#/cadastros/grupos" : hash || "#/").replace(/^#/, "");
  if (h2 === "/" || h2 === "") return { name: "home" };
  // Configurações > Empresa (#260): a sessão restrita cai aqui e o cadastro
  // da matriz é o caminho de saída do bloqueio.
  if (h2 === "/settings/company") return { name: "settings", tab: "company" };
  if (h2 === "/settings/navigation") return { name: "settings" };
  const registry = h2.match(/^\/cadastros(?:\/(usuarios|grupos))?$/);
  if (registry) return { name: "module", moduleId: accessModuleId, tab: registry[1] };
  const m = h2.match(/^\/m\/([^/]+)(?:\/([^/]+))?$/);
  if (m) return { name: "module", moduleId: m[1], tab: m[2] };
  return { name: "home" };
}

export function AuthenticatedApp({ ctx, switcher, userEmail, onLoggedOut, onSessionExpired }) {
  const [route, setRoute] = useState(parseRoute(location.hash));
  const [modules, setModules] = useState({ status: "loading", moduleCodes: [] });
  const [navMode, setNavMode] = useState("top");
  const [navStatus, setNavStatus] = useState("loading");
  const [language, setLanguage] = useState({ locale: DEFAULT_LOCALE, messages: {} });
  // dataVersion invalida módulos/preferência depois da troca de empresa.
  const [dataVersion, setDataVersion] = useState(0);
  const endingSession = useRef(false);
  // gntFjdb1: enquanto o encerramento corre, nao renderiza a rota atual - os
  // paineis mostrariam o erro do request que provocou a expiracao antes de o
  // login aparecer. O login entra quando o App troca o estado.
  const [ending, setEnding] = useState(false);
  // Sessão restrita sem empresa (#260-A2): o servidor só libera configuração
  // de empresa, ajuda e preferência; a navegação fica presa em
  // Configurações > Empresa até a promoção da sessão após o cadastro.
  const currentUser = ctx.session.currentUser?.();
  const restricted = isRestricted(currentUser);
  const restrictedRef = useRef(restricted);
  restrictedRef.current = restricted;

  useEffect(() => {
    function onHash() {
      if (isLegacyAccessRoute(location.hash)) history.replaceState(history.state, "", "#/cadastros/grupos");
      const target = gateRoute(location.hash, restrictedRef.current);
      if (target !== location.hash) history.replaceState(history.state, "", target);
      setRoute(parseRoute(target));
    }
    onHash();
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  useEffect(() => {
    let cancelled = false;
    loadVisibleModules(ctx, (state) => { if (!cancelled) setModules(state); });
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

  const visible = visibleModules(modules.moduleCodes, currentUser);
  const visibleIds = new Set(visible.map((m) => m.id));

  function goHome() {
    location.hash = "#/home";
  }
  function selectModule(id) {
    location.hash = findModule(id)?.route ?? `#/m/${id}`;
  }
  function changeTab(tab) {
    location.hash = `#/m/${route.moduleId}/${tab}`;
  }
  function changeSettingsTab(tab) {
    location.hash = `#/settings/${tab}`;
  }
  function currentCompanyId() {
    return ctx.session.currentUser?.()?.companyId || "";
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
  function handleCompanyPromoted() {
    // A sessão restrita virou sessão de empresa depois do cadastro da matriz:
    // relê visible-modules e a preferência da empresa nova, sem novo login.
    // O seletor de empresa estava escondido e monta agora, já com a lista.
    setModules({ status: "loading", moduleCodes: [] });
    setDataVersion((v) => v + 1);
  }
  async function endSession(finish) {
    // Encerramento local (cartão EoXkf3VN): a lista de empresas do seletor
    // vive em memória (company-switch.js) e o cache por tenant precisa ser
    // descartado. Uma falha da limpeza não pode impedir o fim da sessão, e o
    // reset do seletor acontece de qualquer jeito — senão a empresa da sessão
    // anterior reaparece no próximo login na mesma aba (cartão QugfqMz2).
    if (endingSession.current) return;
    endingSession.current = true;
    setEnding(true);
    try {
      await resetTenantSession().catch(() => {});
      switcher?.reset?.();
      if (finish) await finish();
    } finally {
      endingSession.current = false;
    }
  }

  function handleLogout() {
    return endSession(async () => {
      await ctx.session.logout();
      onLoggedOut?.();
    });
  }

  useEffect(() => {
    ctx.resetTenantSession = resetTenantSession;
    if (!ctx.session?.setOnSessionExpired) return;
    // 401/expiração: o auth-session já fez o logout local (epoch++ e storage
    // limpo) antes de notificar; aqui só resta limpar cache/lista e avisar o
    // App para voltar ao login, levando o idioma da tela para a faixa.
    return ctx.session.setOnSessionExpired(
      () => endSession(() => onSessionExpired?.(language.locale)),
    );
  }, [ctx, switcher, onSessionExpired, language.locale]);

  if (ending) return null;

  const t = translator(messages, language.messages);
  let body;
  if (route.name === "settings") {
    body = (
      <ModuleShell key="settings"
        moduleId="configuracoes"
        modulesError={modules.status === "error"}
        activeTab={route.tab}
        onTabChange={changeSettingsTab}
        allowed
        ctx={ctx}
        navMode={navMode}
        onNavModeChange={setNavMode}
        onLanguageChange={setLanguage}
        onCompanyPromoted={handleCompanyPromoted}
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
        <ModuleShell key={route.moduleId}
          moduleId={route.moduleId}
          allowed={visibleIds.has(route.moduleId)}
          activeTab={route.tab}
          onTabChange={changeTab}
          ctx={ctx}
          navMode={navMode}
          onNavModeChange={setNavMode}
          onLanguageChange={setLanguage}
          onCompanyPromoted={handleCompanyPromoted}
          preferenceLoading={navStatus === "loading"}
        />
      );
  } else {
    body = (
      <Home
        status={modules.status}
        help={(!route.moduleId || visibleIds.has(route.moduleId)) && <HelpButton screen="current" />}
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
        restricted={restricted}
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
  setModules((s) => ({ status: "loading", moduleCodes: s?.moduleCodes || [] }));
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
