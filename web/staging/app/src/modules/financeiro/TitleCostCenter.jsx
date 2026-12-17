import { useId, useState } from "preact/hooks";
import { useInfiniteQuery, useQueryClient } from "@tanstack/preact-query";
import { Button } from "../../components/ui/button.jsx";
import { CategoryDialog } from "./CategoryDialog.jsx";
import { CostCenterFields, centerText as t } from "./CostCenterFields.jsx";
import { categoryError, useCategoryText } from "./categories.js";
import { reasons } from "./TitleCategory.jsx";
import { formatPaymentDate } from "./title-settlement.js";

function centerLabel(id, name, status) {
  if (!id) return t("none");
  if (!name) return t("missing");
  return status === "inactive" ? name + " (" + t("inactive") + ")" : name;
}

function changeError(error) {
  switch (error.code?.split(".").at(-1)) {
    case "FINANCE_COMPANY_MISMATCH": return error.details?.company_id ? "switchCompany" : "noCompany";
    case "IDEMPOTENCY_CONFLICT": return "idempotency";
    case "FINANCE_SCOPE_DENIED": return "denied";
  }
  if (error.status === 404) return "missing";
  if (error.status === 400) return "validation";
  return categoryError(error);
}

function ChangeCenter({ ctx, snapshot, trigger, close, save, disabled, refresh }) {
  const category = useCategoryText();
  const [destination, setDestination] = useState(null);
  const [reason, setReason] = useState("");
  const current = centerLabel(snapshot.cost_center_id, snapshot.cost_center_name, snapshot.cost_center_status);
  return <CategoryDialog title={t("change")} description={t("description")} close={close}
    trigger={trigger} helpScreen={null} errorKey={changeError}
    errorText={(key) => t(key) || category(key)} onConflict={refresh}
    disabled={disabled || !reason || !destination || destination.id === (snapshot.cost_center_id || "")}
    save={save} lockOnUncertain getData={() => ({
      cost_center_id: destination.id || null, expected_version: snapshot.version, reason_code: reason,
    })}>
    <CostCenterFields ctx={ctx} companyId={snapshot.company_id} value={destination?.id ?? snapshot.cost_center_id ?? ""}
      currentLabel={current} onChange={(id, name) => setDestination({ id, name })} />
    <label class="grid gap-1">{category("reason")}
      <select name="reason" required class="rounded-md border bg-background p-2" value={reason}
        onChange={(event) => setReason(event.currentTarget.value)}>
        <option value="">{category("choose")}</option>
        {reasons.map((code) => <option key={code} value={code}>{t(code) || category(code)}</option>)}
      </select>
    </label>
    <p aria-live="polite">{category("from")} {current} → {category("to")}{" "}
      {destination ? centerLabel(destination.id, destination.name) : current}</p>
  </CategoryDialog>;
}

function History({ api, titleId, queryKey }) {
  const category = useCategoryText();
  const query = useInfiniteQuery({
    queryKey, initialPageParam: 0, retry: false,
    queryFn: ({ pageParam, signal }) => api.getTitleCostCenterHistory(titleId, {
      offset: pageParam, limit: 50,
    }, signal),
    getNextPageParam: (page) => page.next_offset ?? undefined,
  });
  const rows = query.data?.pages.flatMap((page) => page.items) || [];
  if (query.isPending) return <p role="status">{t("loadingHistory")}</p>;
  const status = query.error?.status;
  return <>
    {query.isError && <p role="alert">{t(status === 403 ? "denied" : status === 404 ? "missingHistory" : "loadError")}</p>}
    {!query.isError && rows.length === 0 && <p>{t("emptyHistory")}</p>}
    {status !== 403 && status !== 404 && rows.length > 0 && <ul class="grid gap-2">
      {rows.map((row, index) => <li key={index}>
        <time dateTime={row.occurred_at}>{formatPaymentDate(row.occurred_at)}</time>
        {" · "}{row.actor_name || t("missingActor")}
        <div>{centerLabel(row.before_cost_center_id, row.before_cost_center_name)} →{" "}
          {centerLabel(row.after_cost_center_id, row.after_cost_center_name, row.after_cost_center_status)}
          {" · "}{t(row.reason_code) || (reasons.includes(row.reason_code) ? category(row.reason_code) : t("unknownReason"))}</div>
      </li>)}
    </ul>}
    {status !== 403 && status !== 404 && (query.isError || query.hasNextPage) &&
      <Button variant="outline" disabled={query.isFetching}
        onClick={() => query.hasNextPage ? query.fetchNextPage() : query.refetch()}>
        {t(query.isError ? "retry" : "more")}
      </Button>}
  </>;
}

export default function TitleCostCenter({ ctx, title, user, scope, canWrite, online, update, refresh }) {
  const [dialog, setDialog] = useState(null);
  const [historyOpen, setHistoryOpen] = useState(false);
  const blockId = useId();
  const historyId = useId();
  const client = useQueryClient();
  const api = ctx.clientAPI;
  const historyKey = [...scope, "cost-center-history"];
  const blocked = title.status === "cancelled" ? t("cancelled") :
    !online ? t("offline") : !title.company_id ? t("noCompany") : null;
  const canChange = canWrite && api.reclassifyTitleCostCenter && api.listCostCenters;
  const canRead = user.effectivePermissions.includes("finance:read") && api.getTitleCostCenterHistory;
  return <div class="grid gap-2">
    <div class="flex flex-wrap items-center gap-2">
      <span>{t("label")}: {centerLabel(title.cost_center_id, title.cost_center_name, title.cost_center_status)}</span>
      {canChange && <Button variant="outline" aria-disabled={Boolean(blocked)}
        aria-describedby={blocked ? blockId : undefined}
        onClick={(event) => { if (!blocked) setDialog({ title, trigger: event.currentTarget }); }}>{t("change")}</Button>}
      {canChange && blocked && <span id={blockId}>{blocked}</span>}
      {canRead && <Button variant="outline" aria-expanded={historyOpen} aria-controls={historyId}
        onClick={() => setHistoryOpen(!historyOpen)}>{t("history")}</Button>}
    </div>
    {canRead && <div id={historyId} hidden={!historyOpen}>
      {historyOpen && <History api={api} titleId={title.id} queryKey={historyKey} />}
    </div>}
    {dialog && <ChangeCenter ctx={ctx} snapshot={dialog.title} trigger={dialog.trigger}
      close={() => setDialog(null)} refresh={refresh}
      disabled={!canChange || Boolean(blocked) || dialog.title.version !== title.version}
      save={async (body, key) => {
        if (!navigator.onLine) throw new Error();
        const result = await api.reclassifyTitleCostCenter(title.id, body, key);
        update(result);
        void client.resetQueries({ queryKey: historyKey, exact: true });
        void client.invalidateQueries({ queryKey: ["finance", "titles"] });
      }} />}
  </div>;
}
