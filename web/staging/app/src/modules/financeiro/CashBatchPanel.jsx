// Lote de tesouraria (#277): lista, criação e detalhe numa única rota lazy
// (import() por rota — orçamento do Financeiro). Operação EXCLUSIVAMENTE
// online: nenhum envio é enfileirado; ao reconectar a tela relê o servidor.
import { useEffect, useId, useRef, useState } from "preact/hooks";
import { useQuery, useQueryClient } from "@tanstack/preact-query";
import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { formatDateTime } from "./format.js";
import {
  BATCH_LIST_LIMIT, BATCH_STATUSES, WRITE_PERMISSION, activeItems, batchErrorView, hasPermission, listState,
  useBatchOnline,
} from "./cash-batch.js";
import { batchKey, useCashLookup } from "./cash-batch-data.js";
import { Feedback, statusLabel, useBatchText } from "./CashBatchParts.jsx";
import { CashBatchCreate } from "./CashBatchCreate.jsx";
import { CashBatchDetail } from "./CashBatchDetail.jsx";

function BatchList({ ctx, scope, canWrite, online, reconnected, onOpen, onNew, notice }) {
  const t = useBatchText();
  const api = ctx.clientAPI;
  const [status, setStatus] = useState("");
  const headingId = useId();
  const query = useQuery({
    queryKey: batchKey(scope, "list", status),
    enabled: online,
    queryFn: ({ signal }) => api.listCashBatches({ status: status || undefined, limit: BATCH_LIST_LIMIT, signal }),
    retry: false,
  });
  const lookup = useCashLookup(ctx, scope, { status: "closed", enabled: online });
  const state = listState(query.data, scope.companyId, BATCH_LIST_LIMIT);
  const failure = query.isError ? batchErrorView(query.error, { online }) : null;
  return <section class="grid gap-3" aria-labelledby={headingId}>
    <div class="flex flex-wrap items-end justify-between gap-3">
      <div class="grid gap-1">
        <h3 id={headingId} class="font-semibold">{t("finance.cashBatch.title")}</h3>
        <p class="text-sm text-muted-foreground">{t("finance.cashBatch.description")}</p>
      </div>
      {canWrite && <Button type="button" disabled={!online} onClick={onNew}>{t("finance.cashBatch.list.newButton")}</Button>}
    </div>
    {!canWrite && <p class="text-sm text-muted-foreground">{t("finance.cashBatch.readOnly")}</p>}
    {!online && <p role="status">{t("finance.cashBatch.offlineBlocked")}</p>}
    {reconnected && online && <p role="status">{t("finance.cashBatch.reconnected")}</p>}
    {notice && <Feedback feedback={{ kind: "status", key: notice }} t={t} />}
    <label class="grid max-w-xs gap-1 text-sm">{t("finance.cashBatch.list.filter")}
      <select class="rounded-md border bg-background p-2" value={status}
        onChange={(event) => setStatus(event.currentTarget.value)}>
        <option value="">{t("finance.cashBatch.list.all")}</option>
        {BATCH_STATUSES.map((value) => <option key={value} value={value}>{t("finance.cashBatch.status." + value)}</option>)}
      </select>
    </label>
    {query.isPending && online && <p class="cw-skeleton" role="status" aria-busy="true">{t("finance.cashBatch.loading")}</p>}
    {failure && <div role="alert" class="grid gap-2">
      <p>{t(failure.key, failure.values)}</p>
      <div><Button type="button" variant="outline" onClick={() => query.refetch()}>{t("finance.cashBatch.retry")}</Button></div>
    </div>}
    {query.isSuccess && state.empty && <p role="status">{t("finance.cashBatch.list.empty")}</p>}
    {query.isSuccess && state.truncated && <p role="status" class="text-sm text-muted-foreground">{t("finance.cashBatch.list.truncatedHint")}</p>}
    {query.isSuccess && state.items.length > 0 && <ul class="grid gap-2" aria-label={t("finance.cashBatch.title")}>
      {state.items.map((batch) => {
        const sessions = activeItems(batch);
        const names = sessions.map((item) => lookup.labelParts(item.sessionId)).filter(Boolean)
          .map((parts) => parts.ponto + " " + parts.fechamento).join("; ");
        const summary = names || t("finance.cashBatch.list.sessionsCount", { count: sessions.length });
        return <li key={batch.id} class="flex flex-wrap items-center justify-between gap-2 rounded-md border p-3">
          <div class="grid gap-1 text-sm">
            <span><Badge variant="outline">{statusLabel(batch.status, t)}</Badge></span>
            <span>{t("finance.cashBatch.list.sessionsCount", { count: sessions.length })}{names ? " — " + names : ""}</span>
            <span class="text-muted-foreground">{batch.closedAt
              ? t("finance.cashBatch.list.closedAt") + ": " + formatDateTime(batch.closedAt)
              : t("finance.cashBatch.list.noClosedAt")}</span>
          </div>
          <Button type="button" variant="outline" size="sm"
            aria-label={t("finance.cashBatch.list.rowLabel", { summary })}
            onClick={() => onOpen(batch.id)}>{t("finance.cashBatch.list.open")}</Button>
        </li>;
      })}
    </ul>}
  </section>;
}

export default function CashBatchPanel({ ctx, scope, user }) {
  const t = useBatchText();
  const online = useBatchOnline();
  const client = useQueryClient();
  const [view, setView] = useState({ name: "list" });
  const [notice, setNotice] = useState(null);
  const canWrite = hasPermission(user, WRITE_PERMISSION);
  const wasOnline = useRef(online);
  const [reconnected, setReconnected] = useState(false);
  useEffect(() => {
    // Reconciliação no servidor: ao reconectar, relê tudo antes de novo envio.
    if (online && !wasOnline.current) {
      setReconnected(true);
      void client.invalidateQueries({ queryKey: ["finance", "cash-batch"] });
    }
    if (!online) setReconnected(false);
    wasOnline.current = online;
  }, [online]);
  const common = { ctx, scope, user, canWrite, online, reconnected };
  if (view.name === "create") {
    return <CashBatchCreate {...common}
      onCancel={() => setView({ name: "list" })}
      onCreated={(batch) => { setNotice("finance.cashBatch.list.created"); setView({ name: "detail", id: batch.id }); }} />;
  }
  if (view.name === "detail") {
    return <CashBatchDetail {...common} batchId={view.id} notice={notice}
      onBack={() => { setNotice(null); setView({ name: "list" }); }} />;
  }
  return <BatchList {...common} notice={notice}
    onOpen={(id) => { setNotice(null); setView({ name: "detail", id }); }}
    onNew={() => { setNotice(null); setView({ name: "create" }); }} />;
}
