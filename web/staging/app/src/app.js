// Ponto de entrada publicado (src/app.js): bootstrap da sessão + CW-01.
//
// O shell autenticado NÃO entra neste bundle: sai por import() em
// `./AuthenticatedApp.jsx` (ADR 0052, decisão 7, "forma da entrada"). Assim a
// entrada final — o que o usuário deslogado baixa — é medida como login e não
// paga AppShell, grade de módulos nem TanStack Query antes de autenticar.
import { h, render } from "preact";
import { Suspense, lazy } from "preact/compat";
import { useEffect, useState } from "preact/hooks";
import { bootstrapSession } from "./session.js";
import { Login } from "./Login.jsx";
import { destinationAfterLogin } from "./login-redirect.js";
import { createSwitchController } from "./tenant/switch-controller.js";

const AuthenticatedApp = lazy(() => import("./AuthenticatedApp.jsx"));

function App() {
  const ctxRef = useBootstrap();
  const [authenticated, setAuthenticated] = useState(false);
  const [userEmail, setUserEmail] = useState("");
  // Rota pretendida capturada no primeiro render, antes do login (§3 critério 6).
  const [loginDestination] = useState(() => destinationAfterLogin(location.hash));

  useEffect(() => {
    if (!ctxRef.current) return;
    setAuthenticated(ctxRef.current.session.isAuthenticated());
  }, [ctxRef.current]);

  const ctx = ctxRef.current;
  if (!ctx) return h("div", { class: "cw-skeleton" }, "Carregando…");

  if (!authenticated) {
    return h(Login, {
      ctx,
      catalog: window.AmpariusAuthCatalog,
      onAuthenticated: (email) => {
        setUserEmail(email || "");
        setAuthenticated(true);
        // Volta à rota pretendida (sessão expirada) ou à home.
        location.hash = loginDestination;
      },
    });
  }

  return h(
    Suspense,
    { fallback: h("div", { class: "cw-skeleton", "aria-busy": "true" }, "Carregando…") },
    h(AuthenticatedApp, {
      ctx,
      switcher: ctxRef.switcher,
      userEmail,
      onLoggedOut: () => {
        setUserEmail("");
        setAuthenticated(false);
        location.hash = "#/";
      },
    }),
  );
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

render(h(App), document.getElementById("app"));
