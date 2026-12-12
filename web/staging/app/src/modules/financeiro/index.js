// Módulo Financeiro (CW-03 §5): Caixa, Parcelas e Aprovações usam as rotas
// existentes. As abas "em breve" não fazem chamadas de rede.
//
// N4: cada aba visitada continua montada (wrapper `hidden`), então trocar de
// aba e voltar preserva o estado do painel (critério CW-03 #1). A montagem é
// preguiçosa: uma aba só faz sua busca quando é aberta pela primeira vez.
import { loadMessages } from "../../locales/load-finance.js";
import { DEFAULT_LOCALE, Language, translator, useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
import payableMessages from "../../locales/finance-payable.pt-BR.json";
import { h } from "preact";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { QueryClientProvider } from "@tanstack/preact-query";
import { HelpButton } from "../../help.js";
import { TabBar, ComingSoonPanel } from "../../TabBar.js";
import { getQueryClient } from "../../tenant/query.js";
import { ApprovalQueue } from "./ApprovalQueue.jsx";
import { Button } from "../../components/ui/button.jsx";
import { CaixaPanel } from "./CaixaPanel.jsx";
import { accessScope } from "../configuracoes/access-api.js";
import { TitleDetail } from "./TitleDetail.jsx";
import { TitlesTable } from "./TitlesTable.jsx";
import { FINANCEIRO_TABS, defaultTabId, recordVisited } from "./tabs.js";

function ParcelasPanel({ ctx, titleId }) {
  const t = useMessages(messages);
  const user = ctx.session.currentUser ? ctx.session.currentUser() : null;
  if (!user || !user.id || !user.companyId) {
    // Sem sessão resolvida ainda: nunca monta a tabela sem tenant/user —
    // a queryKey exige os dois (financeTitlesKey, ADR 0052 decisão 5).
    return h("div", { class: "cw-skeleton", "aria-busy": "true" }, t("finance.cash.loading"));
  }
  return h(
    QueryClientProvider,
    { client: getQueryClient() },
    titleId ? h(TitleDetail, {
      key: `${user.companyId}:${user.id}:${titleId}`, user, titleId, ctx,
    }) : h(TitlesTable, {
      // Remonta ao trocar empresa/usuário: nenhum estado de paginação, filtro
      // ou cursor do tenant anterior sobrevive (P1 da fatia 5).
      key: `${user.companyId}:${user.id}`,
      tenantId: user.companyId,
      userId: user.id,
      api: ctx.clientAPI,
      status: "all",
      linkDetails: user.effectivePermissions?.includes("finance:read"),
    }),
  );
}

const PAYABLE_LIST = "#/m/financeiro/contas-a-pagar";

function PayableActions({ ctx, scope, active, titleId, canWrite, onCreated, created }) {
  const t = useMessages(payableMessages);
  const [open, setOpen] = useState(false);
  const [Create, setCreate] = useState(null);
  const [failed, setFailed] = useState(false);
  const trigger = useRef(null);
  const sameScope = () => {
    const current = accessScope(ctx);
    return current?.tenantId === scope.tenantId && current.companyId === scope.companyId &&
      current.userId === scope.userId && ctx.session.currentUser?.()?.effectivePermissions?.includes("finance:write");
  };
  useEffect(() => {
    if (!active || titleId || !canWrite) setOpen(false);
  }, [active, titleId, canWrite]);
  const href = (id) => PAYABLE_LIST + "?id=" + encodeURIComponent(id);
  async function show() {
    setFailed(false);
    try {
      const { default: Form } = await import("./PayableCreate.jsx");
      if (sameScope() && trigger.current?.isConnected && !trigger.current.closest("[hidden]")) {
        setCreate(() => Form);
        setOpen(true);
      }
    } catch {
      setFailed(true);
    }
  }
  return h("div", { class: "mb-3 flex flex-wrap items-center justify-end gap-2" },
    !titleId && created && h("a", { href: href(created), class: "underline" }, t("finance.payable.created")),
    !titleId && canWrite && h(Button, { ref: trigger, type: "button", onClick: show }, t("finance.payable.create")),
    failed && h("p", { role: "alert" }, t("finance.payable.create_error")),
    active && !titleId && canWrite && open && Create && h(Create, {
      ctx, href, sameScope, trigger: trigger.current, onClose: () => setOpen(false),
      onSuccess: (id) => {
        setOpen(false);
        onCreated(id);
        window.location.hash = href(id);
      },
    }),
  );
}

function PayablePanel({ ctx, titleId, active }) {
  const t = useMessages(payableMessages);
  const user = ctx.session.currentUser?.();
  const scope = accessScope(ctx);
  const [created, setCreated] = useState(null);
  if (!scope) {
    return h("div", { class: "cw-skeleton", "aria-busy": "true" }, t("finance.payable.loading"));
  }
  if (!user.effectivePermissions?.includes("finance:read")) {
    return h("p", { role: "alert" }, t("finance.payable.denied"));
  }
  const key = JSON.stringify([scope.tenantId, scope.companyId, scope.userId]);
  return h(QueryClientProvider, { client: getQueryClient() },
    h(PayableActions, {
      key, ctx, scope, active, titleId, canWrite: user.effectivePermissions.includes("finance:write"),
      created: created?.key === key ? created.id : null,
      onCreated: (id) => {
        setCreated({ key, id });
        void getQueryClient().invalidateQueries({ queryKey: ["finance", "titles", scope.tenantId, scope.userId] });
      },
    }),
    h("div", { hidden: Boolean(titleId) }, h(TitlesTable, {
      key,
      ...scope,
      api: ctx.clientAPI,
      direction: "payable",
      linkDetails: true,
      listHref: PAYABLE_LIST,
      paused: Boolean(titleId),
    })),
    titleId && h(TitleDetail, {
      key: JSON.stringify([key, titleId]), user, titleId, ctx, listHref: PAYABLE_LIST, expectedDirection: "payable",
    }),
  );
}

function panelFor(tabId, ctx, detailId, active) {
  switch (tabId) {
    case "caixa":
      return h(CaixaPanel, { ctx, detailId });
    case "aprovacoes":
      return h(QueryClientProvider, { client: getQueryClient() }, h(ApprovalQueue, { ctx, detailId }));
    case "parcelas":
      return h(ParcelasPanel, { ctx, titleId: detailId });
    case "contas-a-pagar":
      return h(PayablePanel, { ctx, titleId: detailId, active });
    default:
      return h(ComingSoonPanel, null);
  }
}

export default function FinanceiroModule({ ctx, activeTab, onTabChange }) {
  const language = useContext(Language);
  const [localized, setLocalized] = useState(null);
  useEffect(() => {
    if (language.locale === DEFAULT_LOCALE) return;
    let active = true;
    loadMessages(language.locale).then((translations) => {
      if (active) setLocalized({ locale: language.locale, translations });
    }).catch(() => {});
    return () => { active = false; };
  }, [language.locale]);
  const financeLanguage = localized?.locale === language.locale
    ? { ...language, messages: { ...language.messages, ...localized.translations } }
    : language;
  const t = translator(messages, financeLanguage.messages);
  const [tab, detailId] = (activeTab || defaultTabId()).split("?id=");
  // Preserva as abas visitadas. A fila desmonta ao sair para fechar qualquer
  // confirmação e descartar o motivo digitado.
  const [visited, setVisited] = useState(() => [tab]);
  useEffect(() => {
    setVisited((current) => recordVisited(current, tab));
  }, [tab]);

  return h(Language.Provider, { value: financeLanguage }, h(
    "section",
    { class: "cw-module", "aria-label": t("finance.tabs.title") },
    h(TabBar, { tabs: FINANCEIRO_TABS.filter((item) => item.id !== "aprovacoes" || ctx.session.currentUser?.()?.effectivePermissions?.includes("finance:read")).map((item) => ({ ...item, label: t("finance.tabs." + item.id.replaceAll("-", "_")) })), activeTab: tab, onSelect: onTabChange }),
    h(
      "div",
      { class: "cw-module-content" },
      h("div", { class: "flex justify-end" }, h(HelpButton, { screen: "current" })),
      FINANCEIRO_TABS.filter((t) => (t.id === "aprovacoes" ? t.id === tab : visited.includes(t.id))).map((t) =>
        h("div", { key: t.id, hidden: t.id !== tab }, panelFor(t.id, ctx, t.id === tab ? detailId : undefined, t.id === tab)),
      ),
    ),
  ));
}

export const tabs = FINANCEIRO_TABS;
