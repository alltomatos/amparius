import { useEffect, useRef, useState } from "preact/hooks";
import { useQuery, useQueryClient } from "@tanstack/preact-query";
import { accessScope } from "../configuracoes/access-api.js";
import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
import { formatCents } from "./format.js";
import { formatPaymentDate, TITLE_LIST } from "./title-settlement.js";

const APPROVAL_QUEUE = "#/m/financeiro/aprovacoes";
const LIMITED = "finance.approvals.limited";
const statusKeys = {
  pending: "finance.approvals.status_pending",
  approved: "finance.approvals.status_approved",
  rejected: "finance.approvals.status_rejected",
};
const kindKeys = {
  payment_release: ["finance.approvals.kind_payment_release", "finance:approve_payment"],
  cash_close: ["finance.approvals.kind_cash_close", "finance:approve_cash"],
  cash_batch: ["finance.approvals.kind_cash_batch", "finance:approve_cash_batch"],
};
const decisionKeys = {
  approved: "finance.approvals.decision_approved",
  rejected: "finance.approvals.decision_rejected",
};
const errorKeys = {
  COMPANY_NOT_ALLOWED: "finance.approvals.error_company_not_allowed",
  SELF_APPROVAL_NOT_ALLOWED: "finance.approvals.error_self_approval",
  APPROVAL_ALREADY_DECIDED: "finance.approvals.error_already_decided",
};
const pageSize = 20;
const abbreviated = (id) => id ? id.slice(0, 8) : "—";
const typeLabel = (row, t) => t(kindKeys[row.kind]?.[0] || "finance.approvals.kind_other");
const detailLink = (row) => APPROVAL_QUEUE + "?id=" + encodeURIComponent(row.approval_id);

export function ApprovalQueue({ ctx, detailId: detailRoute }) {
  const t = useMessages(messages);
  const user = ctx.session.currentUser?.();
  if (!user?.effectivePermissions?.includes("finance:read")) return <p role="alert">{t("finance.approvals.denied")}</p>;
  const scope = accessScope(ctx);
  if (!scope) return <p role="status">{t("finance.approvals.waiting")}</p>;
  const params = new URLSearchParams(detailRoute ? "id=" + detailRoute : "");
  return <Queue key={JSON.stringify([scope, detailRoute])} ctx={ctx} user={user} scope={scope}
    detailId={params.get("id")} titleId={params.get("titulo")} />;
}

function DecisionButtons({ row, user, blocked, onDecision, t }) {
  if (row.status !== "pending") return null;
  const permission = kindKeys[row.kind]?.[1];
  const unavailable = row.actionable === false;
  const reason = unavailable ? t("finance.approvals." + row.blocked_reason, {}, t("finance.approvals.error_cannot_decide"))
    : !permission || !user.effectivePermissions.includes(permission)
    ? t("finance.approvals.error_cannot_decide")
    : row.requested_by === user.id ? t("finance.approvals.self_reason")
      : row.company_id !== user.companyId ? t("finance.approvals.error_company_not_allowed") : "";
  const disabled = Boolean(reason) || blocked;
  return <div class="flex flex-wrap gap-2">
    {Object.entries(decisionKeys).map(([value, key]) => (
      <Button key={value} size="sm" variant="outline" disabled={disabled}
        title={reason || undefined} onClick={(event) => {
          if (!disabled) onDecision(row, value, event.currentTarget);
        }}>{t(key)}</Button>
    ))}
    {reason && <span class="text-sm">{unavailable && <Badge variant="secondary">{t("finance.approvals.not_actionable")}</Badge>} {reason}</span>}
  </div>;
}

function Queue({ ctx, user, scope, detailId, titleId }) {
  const t = useMessages(messages);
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
  const queryStatus = detailId ? "" : status;
  const list = useQuery({
    queryKey: [...prefix, queryStatus],
    queryFn: () => api.listApprovals({ status: queryStatus || undefined }),
    retry: false,
    enabled: online,
  });
  const companies = useQuery({
    queryKey: [...prefix, "companies"],
    queryFn: () => api.listCompanies(),
    enabled: online && Boolean(list.data) && !list.isError && Boolean(api.listCompanies),
    retry: false,
  });
  const companyName = (id) => companies.data?.items.find((item) => item.id === id)?.legalName || abbreviated(id);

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
    if (list.error?.status === 429) throttle(list.error);
  }, [list.error]);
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
  const target = rows.find((row) => row.approval_id === confirmation?.id);
  const blocked = !online || retryAt > 0 || busy || list.isError || list.isFetching;
  async function submit(event) {
    event.preventDefault();
    const active = accessScope(ctx);
    if (sending.current || blocked || !navigator.onLine || !target || target.status !== "pending" || target.actionable === false ||
        target.company_id !== scope.companyId || target.requested_by === scope.userId ||
        !ctx.session.currentUser?.()?.effectivePermissions?.includes(kindKeys[target.kind]?.[1]) ||
        active?.tenantId !== scope.tenantId || active?.companyId !== scope.companyId || active?.userId !== scope.userId) return;
    sending.current = true;
    setBusy(true);
    setFeedback("");
    try {
      await api.decideApproval(target.approval_id, { decision: confirmation.value, note: note.trim() || undefined });
      setConfirmation(null);
      setFeedback(confirmation.value === "approved"
        ? t("finance.approvals.feedback_approved")
        : t("finance.approvals.feedback_rejected"));
      await cache.invalidateQueries({ queryKey: prefix });
    } catch (error) {
      if (error.status === 429) throttle(error);
      setFeedback(errorKeys[error.code]
        ? t(errorKeys[error.code])
        : (error.status === 429 ? t(LIMITED) : error.status === 403
          ? t("finance.approvals.error_forbidden")
          : error.status === 404 ? t("finance.approvals.error_not_found") : t("finance.approvals.error_generic")));
      if ([403, 404, 409].includes(error.status)) {
        setConfirmation(null);
        await cache.invalidateQueries({ queryKey: prefix });
      }
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  if (list.error?.status === 403) return <p role="alert">{t("finance.approvals.denied")}</p>;
  const row = detailId && rows.find((item) => item.approval_id === detailId);
  const filtered = rows.filter((item) => (!status || item.status === status) &&
    (!kind || item.kind === kind) && (!activeOnly || item.company_id === scope.companyId));
  const lastPage = Math.max(0, Math.ceil(filtered.length / pageSize) - 1);
  const currentPage = Math.min(page, lastPage);
  const defaults = status === "pending" && !kind && activeOnly;
  function reset() {
    setStatus("pending");
    setKind("");
    setActiveOnly(true);
    setPage(0);
  }
  const renderActions = (item) => <DecisionButtons row={item} user={user} blocked={blocked} onDecision={openDecision} t={t} />;
  const renderStatus = (item) => <Badge variant={item.status === "approved" ? "default" : "secondary"}>{t(statusKeys[item.status] || "finance.approvals.status_unknown")}</Badge>;
  const title = t("finance.approvals.title");

  return <section class="grid gap-4 p-4" aria-label={title}>
    <h2 tabIndex={-1} class="text-lg font-semibold">{detailId ? t("finance.approvals.title_detail") : title}</h2>
    {detailId && <a class="underline" href={APPROVAL_QUEUE}>{t("finance.approvals.back_to_queue")}</a>}
    {!online && <p role="status">{t("finance.approvals.offline")}</p>}
    {feedback && !confirmation && <p role="status" tabIndex={-1}>{feedback}</p>}
    {list.isError && <div role="alert">
      <p>{list.error.status === 429 ? t(LIMITED) : t("finance.approvals.error_load")}</p>
      <Button variant="outline" disabled={!online || retryAt > 0 || list.isFetching} onClick={() => list.refetch()}>{t("finance.approvals.retry")}</Button>
    </div>}
    {online && list.isPending && <p class="animate-pulse rounded bg-muted p-3" aria-busy="true">{t("finance.approvals.loading")}</p>}
    {list.data && !list.isError && (detailId ? row ? <div class="grid gap-3">
      <div>{renderStatus(row)}</div>
      <dl class="grid gap-2 sm:grid-cols-2">
        {[
          [t("finance.approvals.field_type"), typeLabel(row, t)], [t("finance.approvals.field_amount"), formatCents(row.amount_cents)],
          [t("finance.approvals.field_company"), companyName(row.company_id)], [t("finance.approvals.field_reference"), row.subject_id],
          [t("finance.approvals.field_requested_by"), row.requested_by_name || abbreviated(row.requested_by)], [t("finance.approvals.field_requested_at"), formatPaymentDate(row.requested_at)],
          ...(row.decided_by ? [[t("finance.approvals.field_decided_by"), row.decided_by_name || abbreviated(row.decided_by)], [t("finance.approvals.field_decided_at"), formatPaymentDate(row.decided_at)]] : []),
          ...[["field_expected", row.expected_amount_cents], ["field_counted", row.counted_amount_cents], ["field_difference", row.difference_amount_cents]]
            .filter(([, value]) => value != null).map(([key, value]) => [t("finance.approvals." + key), formatCents(value)]),
        ].map(([label, value]) => <div key={label}><dt class="font-medium">{label}</dt><dd class="break-all">{value}</dd></div>)}
      </dl>
      {row.subject_type === "installment" && <div>
        {row.status === "approved" && <p>{t("finance.approvals.approved_hint")}</p>}
        {row.status === "rejected" && <p>{t("finance.approvals.rejected_hint")}</p>}
        <a class="underline" href={titleId ? TITLE_LIST + "?id=" + encodeURIComponent(titleId) : TITLE_LIST}>{titleId ? t("finance.approvals.back_to_title") : t("finance.approvals.go_to_installments")}</a>
      </div>}
      {renderActions(row)}
    </div> : <p>{t("finance.approvals.not_found")}</p> : <>
      <div class="flex flex-wrap items-center gap-3">
        <label>{t("finance.approvals.filter_status")} <select class="rounded border p-1" value={status} onChange={(event) => { setStatus(event.currentTarget.value); setPage(0); }}>
          <option value="pending">{t("finance.approvals.filter_pending")}</option><option value="approved">{t("finance.approvals.filter_approved")}</option>
          <option value="rejected">{t("finance.approvals.filter_rejected")}</option><option value="">{t("finance.approvals.filter_all")}</option>
        </select></label>
        <label>{t("finance.approvals.filter_kind")} <select class="rounded border p-1" value={kind} onChange={(event) => { setKind(event.currentTarget.value); setPage(0); }}>
          <option value="">{t("finance.approvals.filter_all_kinds")}</option>
          {Object.entries(kindKeys).map(([value, [key]]) => <option key={value} value={value}>{t(key)}</option>)}
        </select></label>
        <label><input type="checkbox" checked={!activeOnly} onChange={(event) => { setActiveOnly(!event.currentTarget.checked); setPage(0); }} /> {t("finance.approvals.filter_all_companies")}</label>
      </div>
      {filtered.length ? <Table>
        <TableHeader><TableRow>{["table_type", "table_amount", "table_company", "table_request", "table_status", "table_actions"].map((key) =>
          <TableHead key={key} scope="col">{t("finance.approvals." + key)}</TableHead>)}</TableRow></TableHeader>
        <TableBody>{filtered.slice(currentPage * pageSize, (currentPage + 1) * pageSize).map((item) => <TableRow key={item.approval_id}>
          <TableCell><Badge variant="outline">{typeLabel(item, t)}</Badge></TableCell>
          <TableCell>{formatCents(item.amount_cents)}{item.difference_amount_cents != null && <div>{t("finance.approvals.difference_inline", { value: formatCents(item.difference_amount_cents) })}</div>}</TableCell>
          <TableCell>{companyName(item.company_id)}</TableCell>
          <TableCell>{item.requested_by_name || abbreviated(item.requested_by)}<div>{formatPaymentDate(item.requested_at)}</div></TableCell>
          <TableCell>{renderStatus(item)}</TableCell>
          <TableCell><a class="underline" href={detailLink(item)}>{t("finance.approvals.view_detail")}</a>{renderActions(item)}</TableCell>
        </TableRow>)}</TableBody>
      </Table> : <div>
        <p>{defaults ? t("finance.approvals.empty_pending") : t("finance.approvals.empty_filtered")}</p>
        {!defaults && <Button variant="outline" onClick={reset}>{t("finance.approvals.clear_filters")}</Button>}
      </div>}
      {lastPage > 0 && <nav aria-label={t("finance.approvals.pages_label")} class="flex items-center gap-2">
        <Button variant="outline" disabled={!currentPage} onClick={() => setPage(currentPage - 1)}>{t("finance.approvals.prev")}</Button>
        <span>{currentPage + 1} de {lastPage + 1}</span>
        <Button variant="outline" disabled={currentPage === lastPage} onClick={() => setPage(currentPage + 1)}>{t("finance.approvals.next")}</Button>
      </nav>}
    </>)}
    {confirmation && <Dialog open onOpenChange={(open) => { if (!open && !sending.current) setConfirmation(null); }}>
      <DialogContent showCloseButton={false} onCloseAutoFocus={(event) => {
        event.preventDefault();
        (trigger.current?.isConnected && !trigger.current.disabled ? trigger.current : document.querySelector('[aria-label="' + title + '"] h2'))?.focus();
      }}>
        <DialogTitle>{confirmation.value === "approved" ? t("finance.approvals.confirm_title_approved") : t("finance.approvals.confirm_title_rejected")}</DialogTitle>
        <DialogDescription>{confirmation.value === "approved" ? t("finance.approvals.confirm_desc_approved") : t("finance.approvals.confirm_desc_rejected")}</DialogDescription>
        <form class="grid gap-3" onSubmit={submit}>
          <label class="grid gap-1">{t("finance.approvals.confirm_note")}
            <textarea class="rounded border p-2" value={note} disabled={busy} onInput={(event) => setNote(event.currentTarget.value)} />
          </label>
          {(feedback || !online) && <p role="alert">{!online ? t("finance.approvals.offline") : feedback}</p>}
          <div class="flex flex-wrap gap-2">
            <Button type="button" variant="outline" disabled={busy} onClick={() => setConfirmation(null)}>{t("finance.approvals.confirm_cancel")}</Button>
            <Button type="submit" disabled={blocked || !target || target.status !== "pending" || target.actionable === false}>
              {busy ? t("finance.approvals.sending") : (confirmation.value === "approved" ? t("finance.approvals.confirm_button_approved") : t("finance.approvals.confirm_button_rejected"))}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>}
  </section>;
}
