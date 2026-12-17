import { createHelpLoader, openHelp } from "../../../control-plane/help.mjs";
import { authorizedFetch } from "./session.js";
import { screens } from "./screens.js";

export function helpScreen(route, allowed) {
  if (route.name === "settings") return "erp.settings";
  if (route.name !== "module") return "erp.home";
  if (!allowed) return null;
  switch (route.moduleId) {
    case "financeiro": return /^contas-a-pagar(?:\?|$)/.test(route.tab || "") ? "erp.finance.payables"
      : /^pagamentos(?:\?|$)/.test(route.tab || "") ? "erp.finance.payments"
      : /^contas-a-receber(?:\?|$)/.test(route.tab || "") ? "erp.finance.receivables"
      : /^aprovacoes(?:\?|$)/.test(route.tab || "") ? "erp.finance.approvals"
      : /^categorias(?:\?|$)/.test(route.tab || "") ? "erp.finance.categories"
      : /^contas-bancarias(?:\?|$)/.test(route.tab || "") ? "erp.finance.bank-accounts"
      : /^parcelas(?:\?|$)/.test(route.tab || "") ? "erp.finance.titles"
      : /^(?:caixa(?:\?|$)|$)/.test(route.tab || "") ? "erp.finance.cash" : "erp.finance";
    case "access_control": return route.tab === "usuarios" ? "erp.access.users" : "erp.access.groups";
    case "configuracoes": return "erp.settings";
    case "funerario": return "erp.funeral";
    case "cadastros": return "erp.catalog";
    case "estoque": return "erp.inventory";
    default: return null;
  }
}

const loaders = new WeakMap();
let panel;

export function activateHelp(event, trigger) {
  const ctx = window.__cwCtx;
  if (!ctx || panel?.open) return;
  if (event.key === "F1") {
    const parent = event.target.closest?.('[role="dialog"]') || document.querySelector('[role="dialog"][data-state="open"]');
    trigger = [...(parent || document).querySelectorAll("[data-help]")].find(button => button.getClientRects().length);
  }
  const deep = event.type !== "click" && event.key !== "F1";
  const value = deep ? /^#\/(?:help|ajuda)\/([a-z0-9-]+)$/.exec(location.hash)?.[1]
    || /^\/ajuda\/([a-z0-9-]+)$/.exec(location.pathname)?.[1] : trigger?.dataset.help;
  // O diálogo fornece seu próprio screenId por data-help, inclusive no F1.
  if (value) panel = showHelp({ value, trigger: trigger || document.activeElement, deep, ctx, authenticated: ctx.session.isAuthenticated() });
}

async function staticPage(id, locale, signal) {
  for (const language of new Set([locale, "pt-BR"])) {
    const response = await fetch("/dist/help-" + HELP_CATALOG_HASH + "/" + id + "." + language + ".json", { signal, cache: "force-cache" });
    if (!response.ok || !response.headers.get("Content-Type")?.includes("application/json")) continue;
    const page = await response.json();
    if (page.helpId === id && !page.retired) return {
      page: { ...page, localeFallback: language !== locale }, asOf: Date.parse(page.updatedAt),
    };
  }
  return null;
}

export function showHelp({ value, trigger, deep, ctx, authenticated }) {
  const [, moduleId, tab] = /^#\/m\/([^/]+)(?:\/([^/]+))?/.exec(location.hash) || [];
  const access = /^#\/cadastros(?:\/(grupos|usuarios))?$/.exec(location.hash);
  const screen = value !== "current" ? value : helpScreen({
    name: moduleId || access ? "module" : location.hash === "#/settings/navigation" ? "settings" : "home",
    moduleId: access ? "access_control" : moduleId,
    tab: access ? access[1] : tab,
  }, true);
  const id = deep ? value : screens.find(row => row.screenId === screen)?.helpId;
  if (!id) return null;
  let load = loaders.get(ctx);
  if (!load) {
    load = {
      anonymous: createHelpLoader({ staticPage }),
      authenticated: createHelpLoader({ staticPage, request: (path, init) => authorizedFetch(ctx, path, init) }),
    };
    loaders.set(ctx, load);
  }
  const originHash = deep ? "" : location.hash;
  const originUrl = deep ? "/" : location.href;
  const request = authenticated ? load.authenticated : load.anonymous;
  let helpHash;
  const dialog = openHelp({
    id, trigger, locale: document.documentElement.lang || "pt-BR",
    load: (pageId, locale, signal) => {
      const next = "#/ajuda/" + pageId;
      if (helpHash !== next) {
        helpHash = next;
        history.replaceState({ helpOrigin: originHash }, "", (deep ? "/" : "") + next);
      }
      return request(pageId, locale, signal);
    },
    onClose: () => {
      window.removeEventListener("hashchange", closeOnExpiry);
      if (helpHash && location.hash === helpHash) history.replaceState(null, "", originUrl);
    },
  });
  function closeOnExpiry() {
    if (!ctx.session.isAuthenticated() && location.hash !== helpHash) dialog.close();
  }
  window.addEventListener("hashchange", closeOnExpiry);
  return dialog;
}
