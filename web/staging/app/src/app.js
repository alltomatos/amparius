// Ponto de entrada publicado (src/app.js): bootstrap da sessão + CW-01.
//
// O shell autenticado NÃO entra neste bundle: sai por import() em
// `./AuthenticatedApp.jsx` (ADR 0052, decisão 7, "forma da entrada"). Assim a
// entrada final — o que o usuário deslogado baixa — é medida como login e não
// paga AppShell, grade de módulos nem TanStack Query antes de autenticar.
import { Fragment, h, render } from "preact";
import { Suspense, lazy } from "preact/compat";
import { useEffect, useState } from "preact/hooks";
import { DEFAULT_LOCALE, Language, normalizeLocale } from "./i18n.js";
import { bootstrapSession } from "./session.js";
import { restoreSession } from "./session-restore.js";
import loginMessages from "./locales/login.pt-BR.json";
import { Login } from "./Login.jsx";
import { expiryNavigation, loginDestination } from "./login-redirect.js";
import { createSwitchController } from "./tenant/switch-controller.js";

const Activation = lazy(() => import("./Activation.jsx"));
const AuthenticatedApp = lazy(() => import("./AuthenticatedApp.jsx"));

// Memória de navegação (nunca storage): destino guardado na expiração para o
// próximo login voltar ao módulo; Sair limpa para cair na home.
let savedLoginDestination = null;

function App() {
  const [activation, setActivation] = useState(() => {
    const [route, query] = location.hash.split("?");
    if (route !== "#/ativar-conta") return null;
    const token = new URLSearchParams(query).get("token")?.trim() || "";
    history.replaceState(history.state, "", "#/ativar-conta");
    return { token };
  });
  const ctx = useBootstrap();
  const [authenticated, setAuthenticated] = useState(false);
  // "restoring" enquanto o refreshToken do sessionStorage é trocado por um
  // accessToken (F5). Sem esse estado o login pisca antes da restauração.
  const [boot, setBoot] = useState("restoring");
  const [userEmail, setUserEmail] = useState("");
  // Sessão encerrada por 401/expiração (não por Sair): volta ao login com
  // aviso e com o e-mail da sessão já no campo, sem gravar nada novo.
  const [sessionExpired, setSessionExpired] = useState(false);
  // Idioma da tela no momento da expiração: o login anônimo usa o mesmo, para
  // a faixa não cair no idioma do navegador quando a preferência é outra.
  const [sessionLocale, setSessionLocale] = useState(null);
  const [rateLimit, setRateLimit] = useState(null);
  useEffect(() => {
    const notify = (event) => setRateLimit({ seconds: event.detail });
    window.addEventListener("amparius:rate-limit", notify);
    return () => window.removeEventListener("amparius:rate-limit", notify);
  }, []);
  const notice = rateLimit && h("div", { class: "fixed inset-x-4 top-4 z-[100] mx-auto flex max-w-lg items-center gap-3 rounded-md border bg-background p-3 shadow-md" },
    h("span", { role: "status" }, `Muitas solicitações.${rateLimit.seconds == null
      ? " Aguarde e tente novamente."
      : ` Tente novamente em ${rateLimit.seconds} s.`}`),
    h("button", { type: "button", class: "underline", onClick: () => setRateLimit(null) }, "Fechar"));
  // Memória de navegação: guardada na expiração (expiryNavigation) e usada no
  // login; Sair limpa e cai na home. O hash sozinho não é mais a memória.
  // Qr8O3EIX: no reload o accessToken (só em memória) morreu; com refreshToken
  // no sessionStorage a sessão é restaurada em silêncio ANTES de decidir entre
  // login e app (auth-01d §3.2/§3.3). O estado "restoring" segura o login para
  // não piscar a tela.
  useEffect(() => {
    if (!ctx || activation) {
      setBoot("ready");
      return undefined;
    }
    let active = true;
    restoreSession(ctx.session).then((outcome) => {
      if (!active) return;
      if (outcome === "expired") {
        // Mesma navegação do onSessionExpired (faixa + destino em memória),
        // mas aqui a AuthenticatedApp ainda não montou para ouvir o expire().
        const origin = history.state?.helpOrigin ?? location.hash;
        const { redirectTo, destination } = expiryNavigation(origin);
        savedLoginDestination = destination;
        setSessionExpired(true);
        location.hash = redirectTo;
      }
      setAuthenticated(ctx.session.isAuthenticated());
      if (ctx.session.isAuthenticated()) setUserEmail(ctx.session.currentUser()?.email || "");
      setBoot("ready");
    }).catch(() => {
      if (active) setBoot("ready");
    });
    return () => { active = false; };
  }, [ctx, activation]);

  function loggedOut() {
    setUserEmail("");
    savedLoginDestination = null;
    setSessionLocale(null);
    setAuthenticated(false);
    location.hash = "#/";
  }
  const [peerVersion, setPeerVersion] = useState(0);
  useEffect(() => {
    if (!ctx?.session.setOnPeerSession) return undefined;
    let generation = 0;
    const unsubscribe = ctx.session.setOnPeerSession(async () => {
      const update = ++generation;
      setPeerVersion(-1);
      window.__cwSwitcher?.reset?.();
      await ctx.resetTenantSession?.().catch(() => {});
      if (update !== generation) return;
      if (ctx.session.isAuthenticated()) {
        setUserEmail(ctx.session.currentUser()?.email || "");
        setAuthenticated(true);
      } else loggedOut();
      setSessionExpired(false);
      setPeerVersion(update);
    });
    return () => {
      generation += 1;
      unsubscribe();
    };
  }, [ctx]);

  if (!ctx) return h("div", { class: "cw-skeleton" }, loginMessages["auth.login.boot"]);

  if (peerVersion < 0) return null;

  if (activation) {
    return h(Suspense, { fallback: h("div", { class: "cw-skeleton", role: "status" }, loginMessages["auth.login.boot"]) },
      h(Activation, { token: activation.token, session: ctx.session, onAuthenticated: (user) => {
        history.replaceState(history.state, "", "#/");
        setUserEmail(user?.email || "");
        setAuthenticated(true);
        setActivation(null);
      } }));
  }

  if (!authenticated) {
    if (boot === "restoring") {
      return h("div", { class: "cw-skeleton", "aria-busy": "true" }, loginMessages["auth.login.boot"]);
    }
    return h(Fragment, null, notice, h(AnonymousLogin, {
      ctx,
      catalog: window.AmpariusAuthCatalog,
      // Sem escrever no storage: o e-mail vem do estado da sessão encerrada.
      initialEmail: userEmail,
      initialLocale: sessionLocale,
      sessionExpired,
      onAuthenticated: (email) => {
        setUserEmail(email || "");
        setSessionExpired(false);
        setSessionLocale(null);
        setAuthenticated(true);
        // Volta à rota guardada na expiração; Sair/login direto vão à home.
        location.hash = loginDestination(savedLoginDestination, location.hash);
        savedLoginDestination = null;
      },
    }));
  }

  return h(Fragment, null, notice, h(
    Suspense,
    { fallback: h("div", { class: "cw-skeleton", "aria-busy": "true" }, loginMessages["auth.login.boot"]) },
    h(AuthenticatedApp, {
      key: peerVersion,
      ctx,
      switcher: window.__cwSwitcher,
      userEmail,
      onLoggedOut: loggedOut,
      onSessionExpired: (locale) => {
        // D745hd8w + R1: guarda a rota em memoria e manda a URL para a raiz;
        // o login bem-sucedido volta a ela. Nada vai para storage.
        const origin = history.state?.helpOrigin ?? location.hash;
        const { redirectTo, destination } = expiryNavigation(origin);
        savedLoginDestination = destination;
        setSessionLocale(locale || null);
        setSessionExpired(true);
        setAuthenticated(false);
        location.hash = redirectTo;
      },
    }),
  ));
}

function AnonymousLogin({ initialLocale, ...props }) {
  const startLocale = normalizeLocale(initialLocale || "");
  const [language, setLanguage] = useState({ locale: startLocale, messages: {} });
  useEffect(() => {
    const suggested = initialLocale || navigator.language;
    const locale = normalizeLocale(String(suggested || "").split("-")[0] === "es" ? "es-419" : suggested);
    setLanguage({ locale, messages: {} });
    if (locale === DEFAULT_LOCALE) return undefined;
    let active = true;
    import("./locales/load-login.js").then(({ loadMessages }) => loadMessages(locale)).then((messages) => {
      if (active) setLanguage({ locale, messages });
    }).catch(() => {});
    return () => { active = false; };
  }, []);
  useEffect(() => {
    document.documentElement.lang = language.locale;
    return () => { document.documentElement.lang = DEFAULT_LOCALE; };
  }, [language.locale]);
  return h(Language.Provider, { value: language }, h(Login, props));
}

function useBootstrap() {
  if (!window.__cwCtx) {
    try {
      window.__cwCtx = bootstrapSession(window);
      window.__cwSwitcher = createSwitchController(window, window.__cwCtx);
      // O detalhe de usuário resolve o nome da empresa pela lista já carregada
      // pelo seletor (cache em memória de company-switch.js), sem nova chamada.
      window.__cwCtx.switcher = window.__cwSwitcher;
    } catch {
      window.__cwCtx = null;
    }
  }
  return window.__cwCtx;
}

function help(event) {
  const trigger = event.target.closest?.("[data-help]");
  if (!trigger && event.type === "click" || event.type === "keydown" && event.key !== "F1") return;
  if (event.key) event.preventDefault();
  import("./help-panel.js").then(module => module.activateHelp(event, trigger)).catch(() => {});
}
for (const type of ["click", "keydown", "hashchange"]) window.addEventListener(type, help);
render(h(App), document.getElementById("app"));
if (/\/(help|ajuda)\//.test(location.href)) help({ target: document });
