import { createContext } from "preact";
import { useContext } from "preact/hooks";

export const DEFAULT_LOCALE = "pt-BR";
export const locales = {
  "pt-BR": "Português (Brasil)",
  "pt-PT": "Português (Portugal)",
  "es-419": "Español (Latinoamérica)",
};

export function normalizeLocale(value) {
  return Object.hasOwn(locales, value) ? value : DEFAULT_LOCALE;
}

export const Language = createContext({ locale: DEFAULT_LOCALE, messages: {} });

export function translator(defaults, messages = {}) {
  return (key, values = {}, fallback = key) => (messages[key] ?? defaults[key] ?? fallback)
    .replace(/\{(\w+)\}/g, (match, name) => values[name] ?? match);
}

export function useMessages(defaults) {
  return translator(defaults, useContext(Language).messages);
}
