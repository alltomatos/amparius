// CW-04 (§8): preferência de navegação do usuário — fonte autoritativa é o
// servidor (`GET/PUT /v1/users/me/ui-preference`, migration 0044, grant na
// 0045). Não há estado local como verdade: sem localStorage, sem cache
// otimista. Falha de leitura/gravação é falha, mostrada ao usuário.
//
// Fica separado de NavPreferenceToggle.jsx de propósito: o shell autenticado
// só precisa LER a preferência (GET); o componente com os cartões de escolha
// vive no chunk do módulo Configurações.
import { normalizeLocale } from "../i18n.js";
import { authorizedFetch } from "../session.js";

export const NAV_MODES = ["top", "sidebar"];
export const DEFAULT_NAV_MODE = "top";
export const PREFERENCE_PATH = "/v1/users/me/ui-preference";

/** Valor fora do contrato vira o padrão; nunca inventa um terceiro modo. */
export function normalizeNavMode(value) {
  return value === "sidebar" ? "sidebar" : DEFAULT_NAV_MODE;
}

/**
 * @returns {Promise<{status:"success"|"error", navMode:string, code?:string}>}
 */
export async function fetchNavPreference(ctx) {
  try {
    const res = await authorizedFetch(ctx, PREFERENCE_PATH);
    if (!res || !res.ok) {
      return { status: "error", navMode: DEFAULT_NAV_MODE, code: `HTTP_${res ? res.status : 0}` };
    }
    const payload = await res.json();
    return { status: "success", navMode: normalizeNavMode(payload?.navMode), locale: normalizeLocale(payload?.locale) };
  } catch {
    return { status: "error", navMode: DEFAULT_NAV_MODE, code: "NETWORK" };
  }
}

/**
 * Grava e só então considera aplicado (nunca otimista).
 * @returns {Promise<{ok:boolean, navMode:string, code?:string}>}
 */
export async function saveNavPreference(ctx, navMode) {
  const value = normalizeNavMode(navMode);
  try {
    const res = await authorizedFetch(ctx, PREFERENCE_PATH, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ navMode: value }),
    });
    if (!res || !res.ok) return { ok: false, navMode: value, code: `HTTP_${res ? res.status : 0}` };
    return { ok: true, navMode: value };
  } catch {
    return { ok: false, navMode: value, code: "NETWORK" };
  }
}

export async function saveLocalePreference(ctx, locale) {
  const res = await authorizedFetch(ctx, PREFERENCE_PATH, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ locale }),
  });
  if (!res?.ok) throw new Error(`HTTP ${res?.status}`);
  const payload = await res.json();
  if (payload?.locale !== locale) throw new Error("Unexpected locale");
  return payload.locale;
}
