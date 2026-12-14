import payableMessages from "../../locales/finance-payable.pt-BR.json";
import { h } from "preact";
import { QueryClientProvider } from "@tanstack/preact-query";
import { getQueryClient } from "../../tenant/query.js";
import { Button } from "../../components/ui/button.jsx";
import { accessScope } from "../configuracoes/access-api.js";
import { TitleDetail } from "./TitleDetail.jsx";
import { TitlesTable } from "./TitlesTable.jsx";

import { useMessages } from "../../i18n.js";
import { useEffect, useRef, useState } from "preact/hooks";

const LIST_ROOT = "#/m/financeiro/";

function PayableActions({ ctx, scope, active, titleId, canWrite, onCreated, created, direction, listHref }) {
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
  const href = (id) => listHref + "?id=" + encodeURIComponent(id);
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
    !titleId && canWrite && h(Button, { ref: trigger, type: "button", onClick: show }, t(direction === "receivable" ? "finance.receivable.create" : "finance.payable.create")),
    failed && h("p", { role: "alert" }, t("finance.payable.create_error")),
    active && !titleId && canWrite && open && Create && h(Create, {
      ctx, href, sameScope, direction, trigger: trigger.current, onClose: () => setOpen(false),
      onSuccess: (id) => {
        setOpen(false);
        onCreated(id);
        window.location.hash = href(id);
      },
    }),
  );
}

export default function PayablePanel({ ctx, titleId, active, direction = "payable" }) {
  const t = useMessages(payableMessages);
  const listHref = LIST_ROOT + (direction === "receivable" ? "contas-a-receber" : "contas-a-pagar");
  const user = ctx.session.currentUser?.();
  const scope = accessScope(ctx);
  const [created, setCreated] = useState(null);
  if (!scope) {
    return h("div", { class: "cw-skeleton", "aria-busy": "true" }, t("finance.payable.loading"));
  }
  if (!user.effectivePermissions?.includes("finance:read")) {
    return h("p", { role: "alert" }, t(direction === "receivable" ? "finance.receivable.denied" : "finance.payable.denied"));
  }
  const key = JSON.stringify([scope.tenantId, scope.companyId, scope.userId]);
  return h(QueryClientProvider, { client: getQueryClient() },
    h(PayableActions, {
      key, ctx, scope, active, titleId, direction, listHref, canWrite: user.effectivePermissions.includes("finance:write"),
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
      direction,
      linkDetails: true,
      listHref,
      paused: Boolean(titleId),
    })),
    titleId && h(TitleDetail, {
      key: JSON.stringify([key, titleId]), user, titleId, ctx, listHref, expectedDirection: direction,
    }),
  );
}
