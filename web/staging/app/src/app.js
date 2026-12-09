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
import loginMessages from "./locales/login.pt-BR.json";
import { Login } from "./Login.jsx";
import { destinationAfterLogin } from "./login-redirect.js";
import { createSwitchController } from "./tenant/switch-controller.js";

const Activation = lazy(() => import("./Activation.jsx"));
const AuthenticatedApp = lazy(() => import("./AuthenticatedApp.jsx"));

function App() {
  const [activation, setActivation] = useState(() => {
    const [route, query] = location.hash.split("?");
    if (route !== "#/ativar-conta") return null;
    const token = new URLSearchParams(query).get("token")?.trim() || "";
    history.replaceState(history.state, "", "#/ativar-conta");
    return { token };
  });
  const ctxRef = useBootstrap();
  const [authenticated, setAuthenticated] = useState(false);
  const [userEmail, setUserEmail] = useState("");
  // Sessão encerrada por 401/expiração (não por Sair): volta ao login com
  // aviso e com o e-mail da sessão já no campo, sem gravar nada novo.
  const [sessionExpired, setSessionExpired] = useState(false);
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
  // A rota de destino é resolvida na hora de entrar: enquanto deslogado o
  // hash não muda, então a sessão expirada em um módulo volta para ele (§3
  // critério 6) e um deep link é preservado.

  useEffect(() => {
    if (!ctxRef.current) return;
    setAuthenticated(ctxRef.current.session.isAuthenticated());
  }, [ctxRef.current]);

  const ctx = ctxRef.current;
  if (!ctx) return h("div", { class: "cw-skeleton" }, loginMessages["auth.login.boot"]);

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
    return h(Fragment, null, notice, h(AnonymousLogin, {
      ctx,
      catalog: window.AmpariusAuthCatalog,
      // Sem escrever no storage: o e-mail vem do estado da sessão encerrada.
      initialEmail: userEmail,
      sessionExpired,
      onAuthenticated: (email) => {
        setUserEmail(email || "");
        setSessionExpired(false);
        setAuthenticated(true);
        // Volta à rota pretendida (sessão expirada) ou à home.
        location.hash = destinationAfterLogin(location.hash);
      },
    }));
  }

  return h(Fragment, null, notice, h(
    Suspense,
    { fallback: h("div", { class: "cw-skeleton", "aria-busy": "true" }, loginMessages["auth.login.boot"]) },
    h(AuthenticatedApp, {
      ctx,
      switcher: ctxRef.switcher,
      userEmail,
      onLoggedOut: () => {
        setUserEmail("");
        setAuthenticated(false);
        location.hash = "#/";
      },
      onSessionExpired: () => {
        // D745hd8w: a URL nao fica na rota do modulo que expirou; volta para a
        // raiz/login. O auth-session ja encerrou a sessao local.
        setSessionExpired(true);
        setAuthenticated(false);
        location.hash = "#/";
      },
    }),
  ));
}

function AnonymousLogin(props) {
  const [language, setLanguage] = useState({ locale: DEFAULT_LOCALE, messages: {} });
  useEffect(() => {
    const suggested = navigator.language;
    const locale = normalizeLocale(suggested?.split("-")[0] === "es" ? "es-419" : suggested);
    if (locale === DEFAULT_LOCALE) return;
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
  const ref = { current: null };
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
  ref.current = window.__cwCtx;
  ref.switcher = window.__cwSwitcher;
  return ref;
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
