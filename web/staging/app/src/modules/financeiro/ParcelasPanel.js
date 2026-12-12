import messages from "../../locales/finance.pt-BR.json";
import { h } from "preact";
import { QueryClientProvider } from "@tanstack/preact-query";
import { getQueryClient } from "../../tenant/query.js";
import { TitleDetail } from "./TitleDetail.jsx";
import { TitlesTable } from "./TitlesTable.jsx";

import { useMessages } from "../../i18n.js";

export default function ParcelasPanel({ ctx, titleId }) {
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
