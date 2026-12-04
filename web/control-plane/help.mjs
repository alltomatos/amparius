const validId = id => /^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(id || "");
const week = 7 * 86400000;

export function createHelpLoader({ request, staticPage, now = Date.now }) {
  const cache = new Map();
  return async (id, locale, signal) => {
    if (!validId(id)) return { status: "missing" };
    const key = id + "." + locale;
    const previous = cache.get(key);
    let remoteVersion = 0;
    try {
      if (request) {
        const response = await request("/v1/help/" + id + "?locale=" + encodeURIComponent(locale), {
          signal, headers: previous?.etag ? { "If-None-Match": previous.etag } : {},
        });
        remoteVersion = Number(response.headers.get("X-Help-Index-Version"));
        if (response.status === 304 && previous) {
          previous.asOf = now();
          return { status: "ready", page: previous.page };
        }
        if (response.status === 404 && (await response.json()).code === "HELP_NOT_FOUND") {
          cache.delete(key);
          return { status: "missing" };
        }
        if (!response.ok) throw new Error("Help HTTP " + response.status);
        const page = await response.json();
        if (page.helpId !== id || !Array.isArray(page.sections)) throw new Error("Invalid help page");
        cache.set(key, { page, asOf: now(), etag: response.headers.get("ETag") });
        return { status: "ready", page };
      }
    } catch {
      signal?.throwIfAborted();
    }
    const local = previous || (staticPage && await staticPage(id, locale, signal).catch(() => null));
    if (!local) return { status: request ? "unavailable" : "missing" };
    return {
      status: "ready", page: local.page, offline: Boolean(request),
      stale: local.page.indexVersion < remoteVersion || now() - local.asOf > week,
      asOf: local.asOf,
    };
  };
}

function node(tag, text) {
  const element = document.createElement(tag);
  if (text != null) element.textContent = text;
  return element;
}

function renderBlocks(parent, blocks, link) {
  const spans = (target, values) => {
    for (const { t, v, href } of values) {
      target.append(t === "link" && validId(href) ? link(href, v)
        : t === "strong" || t === "code" ? node(t, v) : document.createTextNode(v));
    }
    return target;
  };
  for (const block of blocks) {
    if (block.type === "paragraph") parent.append(spans(node("p"), block.spans));
    if (block.type === "list") {
      const list = node(block.ordered ? "ol" : "ul");
      for (const item of block.items) list.append(spans(node("li"), item));
      parent.append(list);
    }
    if (block.type === "callout") {
      const callout = node("blockquote");
      renderBlocks(callout, block.blocks, link);
      parent.append(callout);
    }
    if (block.type === "table") {
      const table = node("table");
      const row = (cells, tag) => {
        const tr = node("tr");
        for (const cell of cells) tr.append(spans(node(tag), cell));
        return tr;
      };
      table.createTHead().append(row(block.columns, "th"));
      const body = table.createTBody();
      for (const cells of block.rows) body.append(row(cells, "td"));
      const tableScroll = node("div");
      tableScroll.className = "context-help-table";
      tableScroll.tabIndex = 0;
      tableScroll.append(table);
      parent.append(tableScroll);
    }
  }
}

export function openHelp({ id, trigger, locale, load, onClose }) {
  const dialog = node("dialog");
  dialog.className = "context-help";
  dialog.setAttribute("aria-label", "Ajuda contextual");
  const header = node("header");
  const title = node("h2", "Ajuda");
  const close = node("button", "Fechar");
  close.type = "button";
  close.autofocus = true;
  close.onclick = () => dialog.close();
  header.append(title, close);
  const content = node("div");
  content.className = "context-help-content";
  content.setAttribute("aria-live", "polite");
  dialog.append(header, content);
  (trigger?.closest('[role="dialog"], dialog') || document.body).append(dialog);
  let pending;
  // Escape deve fechar apenas a ajuda, inclusive sobre um diálogo Radix.
  const escape = event => {
    if (event.key !== "Escape") return;
    event.preventDefault();
    event.stopImmediatePropagation();
    dialog.close();
  };
  window.addEventListener("keydown", escape, true);
  dialog.addEventListener("close", () => {
    window.removeEventListener("keydown", escape, true);
    pending?.abort();
    dialog.remove();
    if (trigger?.isConnected) trigger.focus();
    onClose?.();
  }, { once: true });

  async function show(helpId) {
    pending?.abort();
    const controller = new AbortController();
    pending = controller;
    title.textContent = "Ajuda";
    const skeleton = node("p", "Carregando ajuda…");
    skeleton.className = "context-help-skeleton";
    content.replaceChildren(skeleton);
    content.scrollTop = 0;
    const result = await load(helpId, locale, controller.signal).catch(() => ({ status: "unavailable" }));
    if (controller.signal.aborted || !dialog.open) return;
    content.replaceChildren();
    const link = (relatedId, label) => {
      const button = node("button", label);
      button.type = "button";
      button.className = "context-help-link";
      button.onclick = () => { close.focus(); show(relatedId); };
      return button;
    };
    if (result.status !== "ready") {
      content.append(node("p", result.status === "missing"
        ? "Ainda não há página para esta tela." : "A ajuda está indisponível no momento."));
      const support = node("a", "Falar com o suporte");
      support.href = "mailto:suporte@amparius.com";
      content.append(support);
      return;
    }
    const { page } = result;
    title.textContent = page.title;
    content.lang = page.locale;
    if (result.offline) content.append(node("p", "Conexão com a ajuda indisponível · mostrando conteúdo local."));
    if (result.stale) content.append(node("p", "Conteúdo local de " + new Intl.DateTimeFormat(locale).format(result.asOf)));
    if (page.localeFallback) content.append(node("p", locale + " indisponível · mostrando " + page.locale));
    content.append(node("p", "Versão " + page.version + " · " + page.updatedAt));
    for (const section of page.sections) {
      content.append(node("h3", section.heading));
      renderBlocks(content, section.blocks, link);
    }
    content.append(node("footer", "Conteúdo de ajuda · versão " + page.version));
  }
  dialog.showModal();
  show(id);
  return dialog;
}
