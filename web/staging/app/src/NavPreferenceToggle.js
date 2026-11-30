// CW-04 (§8): preferência de navegação (ícones no topo × sidebar).
//
// O endpoint `GET/PUT /v1/users/me/ui-preference` existe desde AUTH-01D
// (migration 0044, autocorreção de grant na 0045) e é a fonte autoritativa.
// O fallback de localStorage abaixo só permanece para uma instalação antiga
// que ainda responda 404: é cache explicitamente rotulado, nunca fonte de
// verdade.
import { h } from "preact";
import { useState } from "preact/hooks";
import { authorizedFetch } from "./session.js";

const CACHE_KEY = "amparius.nav-preference.cache";
const PENDING_BACKEND_NOTE =
  "Preferência salva localmente (cache): este servidor ainda não publicou o endpoint de preferência.";

export async function fetchNavPreference(ctx) {
  try {
    const res = await authorizedFetch(ctx, "/v1/users/me/ui-preference");
    if (res.status === 404) return { navMode: readCache(), mocked: true };
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const payload = await res.json();
    return { navMode: payload.navMode || "top", mocked: false };
  } catch {
    return { navMode: readCache(), mocked: true };
  }
}

export async function saveNavPreference(ctx, navMode) {
  try {
    const res = await authorizedFetch(ctx, "/v1/users/me/ui-preference", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ navMode }),
    });
    if (res.status === 404) {
      writeCache(navMode);
      return { ok: true, mocked: true };
    }
    if (!res.ok) return { ok: false, mocked: false };
    return { ok: true, mocked: false };
  } catch {
    return { ok: false, mocked: false };
  }
}

function readCache() {
  try {
    return localStorage.getItem(CACHE_KEY) || "top";
  } catch {
    return "top";
  }
}

function writeCache(navMode) {
  try {
    localStorage.setItem(CACHE_KEY, navMode);
  } catch {
    // sem persistência local disponível; segue só em memória nesta sessão.
  }
}

export function NavPreferenceToggle({ ctx, initial, onApplied }) {
  const [state, setState] = useState({ value: initial, status: "idle", mocked: false, error: null });

  async function selectAndSave(next) {
    if (next === state.value) return;
    setState((s) => Object.assign({}, s, { status: "loading" }));
    const result = await saveNavPreference(ctx, next);
    if (!result.ok) {
      setState((s) => Object.assign({}, s, { status: "error", error: "Não foi possível salvar." }));
      return;
    }
    setState({ value: next, status: "idle", mocked: result.mocked, error: null });
    onApplied(next);
  }

  return h(
    "div",
    { class: "cw-nav-preference" },
    h(
      "div",
      { role: "radiogroup", "aria-label": "Preferência de navegação" },
      ["top", "sidebar"].map((mode) =>
        h(
          "button",
          {
            key: mode,
            type: "button",
            role: "radio",
            "aria-checked": state.value === mode ? "true" : "false",
            disabled: state.status === "loading",
            class: `cw-nav-option${state.value === mode ? " cw-nav-option--selected" : ""}`,
            onClick: () => selectAndSave(mode),
          },
          mode === "top" ? "Ícones no topo (padrão)" : "Menu lateral",
        ),
      ),
    ),
    state.status === "error" && h("p", { role: "alert", class: "cw-error-text" }, state.error),
    state.mocked && h("p", { class: "cw-hint-text" }, PENDING_BACKEND_NOTE),
  );
}
