import { getQueryClient } from "../../tenant/query.js";
import { useEffect, useRef, useState } from "preact/hooks";
import { QueryClientProvider, useQuery, useQueryClient } from "@tanstack/preact-query";
import { accessScope } from "../configuracoes/access-api.js";
import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance-approvals.pt-BR.json";
import { bankAccountLabel, bankAccountsKey, loadBankAccounts } from "./bank-accounts.js";
import { indeterminateAuthor, toleranceLabel, useToleranceText } from "./ToleranceSnapshot.jsx";
import { activeItems } from "./cash-batch.js";
import { batchKey, useBatchReconciliation, useSessionLabels } from "./cash-batch-data.js";
import { formatCents } from "./format.js";
import { formatPaymentDate, TITLE_LIST } from "./title-settlement.js";

const APPROVAL_QUEUE = "#/m/financeiro/aprovacoes";
const LIMITED = "limited";
const kindKeys = {
  payment_release: ["kind_payment_release", "finance:approve_payment"],
  cash_close: ["kind_cash_close", "finance:approve_cash"],
  cash_batch: ["kind_cash_batch", "finance:approve_cash_batch"],
};
const decisions = ["approved", "rejected"];
const statuses = ["pending", ...decisions];
const errorKeys = {
  COMPANY_NOT_ALLOWED: "error_company_not_allowed",
  CASH_CLOSE_AUTHOR_INDETERMINATE: "author_indeterminate",
  SELF_APPROVAL_NOT_ALLOWED: "error_self_approval",
  APPROVAL_ALREADY_DECIDED: "error_already_decided",
};
const blockedReasonKeys = {
  __proto__: null,
  cash_session_not_pending: "session_not_pending",
  cash_session_already_linked: "session_linked",
  amount_snapshot_changed: "snapshot_changed",
  cash_session_missing: "session_missing",
  cash_batch_not_pending: "batch_not_pending",
  cash_batch_missing: "batch_missing",
};
const pageSize = 20;
const cashApproval = (row) => row.kind === "cash_close" || row.kind === "cash_batch";
const isBatch = (row) => row?.kind === "cash_batch";
const isRequester = (row, userId) => row.requested_by === userId || (cashApproval(row) && row.performed_by === userId);
const abbreviated = (id) => id ? id.slice(0, 8) : "—";
const typeLabel = (row, t) => t(kindKeys[row.kind]?.[0] || "kind_other");
const detailLink = (row) => APPROVAL_QUEUE + "?id=" + encodeURIComponent(row.approval_id);

export function ApprovalQueue({ ctx, detailId: detailRoute }) {
  const translate = useMessages(messages);
  const t = (key, values) => translate("finance.approvals." + key, values);
  const user = ctx.session.currentUser?.();
  if (!user?.effectivePermissions?.includes("finance:read")) return <p role="alert">{t("denied")}</p>;
  const scope = accessScope(ctx);
  if (!scope) return <p role="status">{t("waiting")}</p>;
  const params = new URLSearchParams(detailRoute ? "id=" + detailRoute : "");
  return <Queue key={JSON.stringify([scope, detailRoute])} ctx={ctx} user={user} scope={scope} t={t}
    detailId={params.get("id")} titleId={params.get("titulo")} fromPayable={params.get("origem") === "contas-a-pagar"} />;
}

function DecisionButtons({ row, user, blocked, onDecision, t }) {
  const toleranceText = useToleranceText();
  if (row.status !== "pending") return null;
  const permission = kindKeys[row.kind]?.[1];
  const unavailable = row.actionable === false;
  const reason = unavailable ? row.blocked_reason === indeterminateAuthor ? toleranceText.blocked()
    : t(blockedReasonKeys[row.blocked_reason] ?? "not_decidable_reason")
    : !permission || !user.effectivePermissions.includes(permission)
    ? t("error_cannot_decide")
    : isRequester(row, user.id) ? t("self_reason")
      : row.company_id !== user.companyId ? t("error_company_not_allowed") : "";
  const disabled = Boolean(reason) || blocked;
  return <div class="flex min-w-0 max-w-full flex-wrap gap-2">
    {decisions.map((value) => (
      <Button key={value} size="sm" variant="outline" disabled={disabled}
        title={reason || undefined} onClick={(event) => {
          if (!disabled) onDecision(row, value, event.currentTarget);
        }}>{t("decision_" + value)}</Button>
    ))}
    {reason && <span class="min-w-0 max-w-full whitespace-normal break-words text-sm">{unavailable && <Badge variant="secondary">{t("not_actionable")}</Badge>} {reason}</span>}
  </div>;
}

function CashApprovalReference({ row, ctx, scope, online, t, compact }) {
  const api = ctx.clientAPI;
  const batch = useQuery({
    queryKey: batchKey(scope, "detail", row.subject_id),
    queryFn: ({ signal }) => api.getCashBatch(row.subject_id, signal),
    enabled: online && isBatch(row) && Boolean(row.subject_id && api.getCashBatch),
    retry: false,
  });
  const points = useQuery({
    queryKey: batchKey(scope, "points"),
    queryFn: ({ signal }) => api.listCashPoints({ signal }),
    enabled: online && Boolean(api.listCashPoints),
    retry: false,
  });
  const ids = isBatch(row)
    ? (row.status === "rejected" ? batch.data?.items || [] : activeItems(batch.data)).map((item) => item.sessionId)
    : [row.subject_id];
  const visibleIds = compact ? ids.slice(0, 1) : ids;
  const labels = useSessionLabels(ctx, scope, visibleIds, new Map((points.isError ? [] : points.data || [])
    .map((point) => [point.id, point])), { enabled: online });
  const references = [...new Set(visibleIds.map(labels).filter(Boolean).map((parts) => {
    const date = row.kind === "cash_close" ? parts.abertura : parts.fechamento;
    return [parts.ponto, date !== "—" && date].filter(Boolean).join(" · ");
  }).filter(Boolean))];
  return references.join("; ") || t("cash_reference_unavailable");
}

function Queue({ ctx, user, scope, detailId, titleId, fromPayable, t }) {
  const toleranceText = useToleranceText();
  const api = ctx.clientAPI;
  const cache = useQueryClient();
  const [status, setStatus] = useState("pending");
  const [kind, setKind] = useState("");
  const [activeOnly, setActiveOnly] = useState(true);
  const [page, setPage] = useState(0);
  const [online, setOnline] = useState(() => navigator.onLine);
  const [confirmation, setConfirmation] = useState(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState("");
  const [retryAt, setRetryAt] = useState(0);
  const sending = useRef(false);
  const trigger = useRef(null);
  const prefix = ["finance-approvals", scope.tenantId, scope.companyId, scope.userId];
  const queryStatus = status;
  const list = useQuery({
    queryKey: [...prefix, queryStatus],
    queryFn: () => api.listApprovals({ status: queryStatus || undefined }),
    retry: false,
    enabled: online && !detailId,
  });
  const detail = useQuery({
    queryKey: [...prefix, "detail", detailId],
    queryFn: ({ signal }) => api.getApproval(detailId, signal),
    retry: false,
    refetchOnMount: "always",
    enabled: online && Boolean(detailId),
  });
  const source = detailId ? detail : list;
  const reconcile = useBatchReconciliation(online, () => source.refetch({ throwOnError: true }));
  const row = detail.isSuccess ? detail.data : null;
  const companies = useQuery({
    queryKey: [...prefix, "companies"],
    queryFn: () => api.listCompanies(),
    enabled: online && Boolean(source.data) && !source.isError && Boolean(api.listCompanies),
    retry: false,
  });
  const companyName = (id) => companies.data?.items.find((item) => item.id === id)?.legalName || "—";

  useEffect(() => {
    const update = () => setOnline(navigator.onLine);
    window.addEventListener("online", update);
    window.addEventListener("offline", update);
    return () => {
      window.removeEventListener("online", update);
      window.removeEventListener("offline", update);
    };
  }, []);
  useEffect(() => {
    if (source.error?.status === 429) throttle(source.error);
  }, [source.error]);
  useEffect(() => {
    if (!retryAt) return;
    const timer = setTimeout(() => setRetryAt(0), Math.max(0, retryAt - Date.now()));
    return () => clearTimeout(timer);
  }, [retryAt]);

  function throttle(error) {
    if (error.retryAfter > 0) setRetryAt(Date.now() + Math.min(error.retryAfter, 2147483) * 1000);
  }

  function openDecision(row, value, button) {
    trigger.current = button;
    setFeedback("");
    setNote("");
    setConfirmation({ id: row.approval_id, value });
  }

  const rows = list.data || [];
  const target = detailId ? (row?.approval_id === confirmation?.id ? row : null)
    : rows.find((item) => item.approval_id === confirmation?.id);
  const awaitingDetail = detailId && (!detail.isFetchedAfterMount || detail.fetchStatus !== "idle");
  const blocked = !online || retryAt > 0 || busy || reconcile.blocked || source.isError || source.isFetching || awaitingDetail;
  const cannotConfirm = blocked || target?.status !== "pending" || target.actionable === false;
  async function submit(event) {
    event.preventDefault();
    const active = accessScope(ctx);
    if (sending.current || cannotConfirm || !reconcile.canSend() ||
        target.company_id !== scope.companyId || isRequester(target, scope.userId) ||
        !ctx.session.currentUser?.()?.effectivePermissions?.includes(kindKeys[target.kind]?.[1]) ||
        active?.tenantId !== scope.tenantId || active?.companyId !== scope.companyId || active?.userId !== scope.userId) return;
    sending.current = true;
    setBusy(true);
    setFeedback("");
    try {
      await api.decideApproval(target.approval_id, { decision: confirmation.value, note: note.trim() || undefined });
      setConfirmation(null);
      setFeedback(t("feedback_" + confirmation.value));
      await refresh();
    } catch (error) {
      if (error.status === 429) throttle(error);
      setFeedback(t(errorKeys[error.code] ||
        { 429: LIMITED, 403: "error_forbidden", 404: "error_not_found" }[error.status] || "error_generic"));
      if ([403, 404, 409].includes(error.status)) {
        setConfirmation(null);
        await refresh();
      } else if (!error.status || error.status >= 500) {
        await reconcile.reconcile();
      }
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  async function refresh() {
    await Promise.all([
      cache.invalidateQueries({ queryKey: prefix }),
      cache.invalidateQueries({ queryKey: batchKey(scope) }),
    ]);
  }
  const accountId = row?.kind === "payment_release" ? row.bank_account_id : null;
  const accountCompany = row?.company_id;
  const canLoadAccount = Boolean(accountId && accountCompany && api.listBankAccounts);
  const accounts = useQuery({
    queryKey: bankAccountsKey(scope.tenantId, scope.userId, scope.companyId, accountCompany, "all"),
    queryFn: ({ signal }) => loadBankAccounts(api, accountCompany, { status: null }, signal),
    enabled: online && canLoadAccount && !source.isError,
    retry: false,
  });
  const account = accounts.isError ? null : accounts.data?.find((item) => item.id === accountId);
  const accountName = account ? bankAccountLabel(account) : online && canLoadAccount && accounts.isPending
    ? t("loading") : t("account_unavailable");
  if (source.error?.status === 403) return <p role="alert">{t("denied")}</p>;
  const filtered = rows.filter((item) => (!status || item.status === status) &&
    (!kind || item.kind === kind) && (!activeOnly || item.company_id === scope.companyId));
  if (status === "pending") filtered.sort((a, b) => (a.actionable === false) - (b.actionable === false));
  const lastPage = Math.floor(Math.max(0, filtered.length - 1) / pageSize);
  const currentPage = Math.min(page, lastPage);
  const defaults = status === "pending" && !kind && activeOnly;
  function reset() {
    setStatus("pending");
    setKind("");
    setActiveOnly(true);
    setPage(0);
  }
  const renderActions = (item) => <DecisionButtons row={item} user={user} blocked={blocked} onDecision={openDecision} t={t} />;
  const renderStatus = (item) => <Badge variant={item.status === "approved" ? "default" : "secondary"}>{t("status_" + (statuses.includes(item.status) ? item.status : "unknown"))}</Badge>;
  const title = t("title");

  return <section class="grid gap-4 p-4" aria-label={title}>
    <h2 tabIndex={-1} class="text-lg font-semibold">{detailId ? t("title_detail") : title}</h2>
    {detailId && <a class="underline" href={APPROVAL_QUEUE}>{t("back_to_queue")}</a>}
    {!online && <p role="status">{t("offline")}</p>}
    {feedback && !confirmation && <p role="status" tabIndex={-1}>{feedback}</p>}
    {source.isError && (detailId && source.error.status === 404 ? <p role="alert">{t("not_found")}</p> : <div role="alert">
      <p>{source.error.status === 429 ? t(LIMITED) : t("error_load")}</p>
      <Button variant="outline" disabled={!online || retryAt > 0 || source.isFetching} onClick={() => reconcile.reconcile()}>{t("retry")}</Button>
    </div>)}
    {reconcile.failed && source.error?.status === 404 && online && <Button variant="outline"
      onClick={() => reconcile.reconcile()}>{t("retry")}</Button>}
    {online && source.isPending && <p class="animate-pulse rounded bg-muted p-3" aria-busy="true">{t("loading")}</p>}
    {source.data && !source.isError && (detailId ? row ? <div class="grid gap-3">
      <div>{renderStatus(row)}</div>
      <dl class="grid gap-2 sm:grid-cols-2">
        {[
          ["field_type", typeLabel(row, t)], ["field_amount", formatCents(row.amount_cents)],
          ...(accountId ? [["field_bank_account", accountName]] : []),
          ["field_company", companyName(row.company_id)],
          ...(cashApproval(row)
            ? [["field_reference", <CashApprovalReference row={row} ctx={ctx} scope={scope} online={online} t={t} />],
              ["field_tolerance", toleranceText.label(row.tolerance_applied_cents, row.tolerance_applied_level)]]
            : [["field_reference", row.subject_id], ["field_requested_by", row.requested_by_name || abbreviated(row.requested_by)]]),
          ["field_requested_at", formatPaymentDate(row.requested_at)],
          ...(row.decided_by ? [
            ...(!cashApproval(row) ? [["field_decided_by", row.decided_by_name || abbreviated(row.decided_by)]] : []),
            ["field_decided_at", formatPaymentDate(row.decided_at)],
          ] : []),
          ...[["field_expected", row.expected_amount_cents], ["field_counted", row.counted_amount_cents], ["field_difference", row.difference_amount_cents]]
            .filter(([, value]) => value != null).map(([key, value]) => [key, formatCents(value)]),
        ].map(([label, value]) => <div key={label}><dt class="font-medium">{t(label)}</dt><dd class="break-all">{value}</dd></div>)}
      </dl>
      {row.subject_type === "installment" && <div>
        {decisions.includes(row.status) && <p>{t(row.status + "_hint")}</p>}
        <a class="underline" href={titleId ? (fromPayable ? "#/m/financeiro/contas-a-pagar" : TITLE_LIST) + "?id=" + encodeURIComponent(titleId) : TITLE_LIST}>{titleId ? t("back_to_title") : t("go_to_installments")}</a>
      </div>}
      {isBatch(row) && row.status === "rejected" && row.subject_id && <a class="underline"
        href={"#/m/financeiro/caixa?id=batch:" + encodeURIComponent(row.subject_id) + "&rejeicao=" + encodeURIComponent(row.approval_id)}>
        {t("return_to_batch")}
      </a>}
      {renderActions(row)}
    </div> : <p>{t("not_found")}</p> : <>
      <div class="flex flex-wrap items-center gap-3">
        <label>{t("filter_status")} <select class="rounded border p-1" value={status} onChange={(event) => { setStatus(event.currentTarget.value); setPage(0); }}>
          {statuses.map((value) => <option key={value} value={value}>{t("filter_" + value)}</option>)}<option value="">{t("filter_all")}</option>
        </select></label>
        <label>{t("filter_kind")} <select class="rounded border p-1" value={kind} onChange={(event) => { setKind(event.currentTarget.value); setPage(0); }}>
          <option value="">{t("filter_all_kinds")}</option>
          {Object.entries(kindKeys).map(([value, [key]]) => <option key={value} value={value}>{t(key)}</option>)}
        </select></label>
        <label><input type="checkbox" checked={!activeOnly} onChange={(event) => { setActiveOnly(!event.currentTarget.checked); setPage(0); }} /> {t("filter_all_companies")}</label>
      </div>
      {filtered.length ? <Table>
        <TableHeader><TableRow>{["table_type", "table_amount", "table_company", "table_request", "table_status", "table_actions"].map((key) =>
          <TableHead key={key} scope="col">{t(key)}</TableHead>)}</TableRow></TableHeader>
        <TableBody>{filtered.slice(currentPage * pageSize, (currentPage + 1) * pageSize).map((item) => <TableRow key={item.approval_id}>
          <TableCell><Badge variant="outline">{typeLabel(item, t)}</Badge></TableCell>
          <TableCell>{formatCents(item.amount_cents)}{item.difference_amount_cents != null && <div>{t("difference_inline", { value: formatCents(item.difference_amount_cents) })}</div>}</TableCell>
          <TableCell>{companyName(item.company_id)}</TableCell>
          <TableCell>{cashApproval(item)
            ? <CashApprovalReference row={item} ctx={ctx} scope={scope} online={online} t={t} compact />
            : item.requested_by_name || abbreviated(item.requested_by)}<div>{formatPaymentDate(item.requested_at)}</div></TableCell>
          <TableCell>{renderStatus(item)}</TableCell>
          <TableCell><a class="underline" href={detailLink(item)}>{t("view_detail")}</a>{renderActions(item)}</TableCell>
        </TableRow>)}</TableBody>
      </Table> : <div>
        <p>{defaults ? t("empty_pending") : t("empty_filtered")}</p>
        {!defaults && <Button variant="outline" onClick={reset}>{t("clear_filters")}</Button>}
      </div>}
      {lastPage > 0 && <nav aria-label={t("pages_label")} class="flex items-center gap-2">
        <Button variant="outline" disabled={!currentPage} onClick={() => setPage(currentPage - 1)}>{t("prev")}</Button>
        <span>{currentPage + 1} de {lastPage + 1}</span>
        <Button variant="outline" disabled={currentPage === lastPage} onClick={() => setPage(currentPage + 1)}>{t("next")}</Button>
      </nav>}
    </>)}
    {confirmation && <Dialog open onOpenChange={(open) => { if (!open && !sending.current) setConfirmation(null); }}>
      <DialogContent showCloseButton={false} onCloseAutoFocus={(event) => {
        event.preventDefault();
        (trigger.current?.isConnected && !trigger.current.disabled ? trigger.current : document.querySelector('[aria-label="' + title + '"] h2'))?.focus();
      }}>
        <DialogTitle>{t("confirm_title_" + confirmation.value)}</DialogTitle>
        <DialogDescription>{t(confirmation.value === "approved" && target?.kind === "cash_close"
          ? "confirm_desc_approved_cash_close"
          : "confirm_desc_" + confirmation.value)}</DialogDescription>
        <form class="grid gap-3" onSubmit={submit}>
          <label class="grid gap-1">{t("confirm_note")}
            <textarea class="rounded border p-2" value={note} disabled={busy} onInput={(event) => setNote(event.currentTarget.value)} />
          </label>
          {(feedback || !online) && <p role="alert">{!online ? t("offline") : feedback}</p>}
          <div class="flex flex-wrap gap-2">
            <Button type="button" variant="outline" disabled={busy} onClick={() => setConfirmation(null)}>{t("confirm_cancel")}</Button>
            <Button type="submit" disabled={cannotConfirm}>
              {busy ? t("sending") : t("confirm_button_" + confirmation.value)}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>}
  </section>;
}

export default function ApprovalPanel(props) {
  return <QueryClientProvider client={getQueryClient()}><ApprovalQueue {...props} /></QueryClientProvider>;
}
