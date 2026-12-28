// Detalhe do lote (#277): composição, contagem cega por forma, fechamento,
// decisão (link para a fila), importação e cancelamento. Toda escrita usa o
// expected_version da última leitura (nunca um campo digitável) e nada é
// reenviado sozinho em conflito: a tela relê e deixa a pessoa revisar.
import { useEffect, useId, useMemo, useRef, useState } from "preact/hooks";
import { useQuery, useQueryClient } from "@tanstack/preact-query";
import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { centsToInput, parseAmountToCents } from "./cash.js";
import { DifferenceCell } from "./CashDifference.jsx";
import { formatCents, formatDateTime } from "./format.js";
import {
  activeItems, allMethodsCounted, approvalHref, batchCloseApproval, batchErrorView, buildCountPayload, canCloseBatch,
  isCancellable, isEditable, methodKey, toleranceView,
} from "./cash-batch.js";
import { batchKey, useBatchReconciliation, useCashLookup, useSessionLabels } from "./cash-batch-data.js";
import { Feedback, statusLabel, useBatchText } from "./CashBatchParts.jsx";

function toleranceText(view, cents, t) {
  if (view.kind === "none") return t("finance.cashBatch.toleranceLevel.none");
  if (view.kind === "level") {
    return t("finance.cashBatch.toleranceLevel.withAmount", {
      valor: formatCents(cents), level: t("finance.cashBatch.toleranceLevel." + view.level),
    });
  }
  return t("finance.cashBatch.toleranceLevel.unknownLegacy");
}

function ConfirmDialog({ open, title, body, confirm, cancel, busy, disabled, onConfirm, onClose, restoreRef, fallbackRef }) {
  return <Dialog open={open} onOpenChange={(value) => { if (!value && !busy) onClose(); }}>
    <DialogContent showCloseButton={false}
      onCloseAutoFocus={(event) => { event.preventDefault();
        const trigger = restoreRef?.current;
        (trigger?.isConnected && !trigger.disabled ? trigger : fallbackRef?.current)?.focus(); }}>
      <DialogTitle>{title}</DialogTitle>
      <DialogDescription>{body}</DialogDescription>
      <div class="flex flex-wrap gap-2">
        {/* Foco inicial no botão seguro; o de perigo exige clique/Enter explícito. */}
        <Button type="button" variant="outline" autoFocus disabled={busy} onClick={onClose}>{cancel}</Button>
        <Button type="button" variant="destructive" disabled={busy || disabled} onClick={onConfirm}>{confirm}</Button>
      </div>
    </DialogContent>
  </Dialog>;
}

export function CashBatchDetail({ ctx, scope, canWrite, online, reconnected, batchId, rejectionId, notice, onBack }) {
  const t = useBatchText();
  const client = useQueryClient();
  const api = ctx.clientAPI;
  const key = batchKey(scope, "detail", batchId);
  const query = useQuery({
    queryKey: key, enabled: online, retry: false, refetchOnMount: "always",
    queryFn: ({ signal }) => api.getCashBatch(batchId, signal),
  });
  const batch = query.data;
  const closedLookup = useCashLookup(ctx, scope, { status: "closed", enabled: online, fresh: true });
  const openLookup = useCashLookup(ctx, scope, { status: "open", enabled: online && batch?.status === "closed", fresh: true });
  const companies = useQuery({
    queryKey: batchKey(scope, "companies"),
    enabled: online && Boolean(batch && api.listCompanies),
    queryFn: () => api.listCompanies(),
    retry: false,
  });
  const companyLabel = companies.isSuccess && companies.data.items.find((item) => item.id === batch?.companyId)?.legalName;
  const rejection = useQuery({
    queryKey: batchKey(scope, "rejection", rejectionId),
    enabled: online && Boolean(rejectionId && api.getApproval),
    queryFn: ({ signal }) => api.getApproval(rejectionId, signal),
    retry: false,
  });
  const rejected = batch?.status === "draft" && !activeItems(batch).length && rejection.isSuccess &&
    rejection.data.status === "rejected" && rejection.data.kind === "cash_batch" &&
    rejection.data.subject_id === batchId && rejection.data.company_id === batch.companyId;
  const addPicker = useRef(null);
  const selectionHeading = useRef(null);
  const focusedRejection = useRef(false);
  const reconcile = useBatchReconciliation(online, async () => {
    const { data } = await query.refetch({ throwOnError: true });
    if (data.status === "draft") await closedLookup.refetch();
    if (data.status === "closed") await openLookup.refetch();
  });
  const labels = useSessionLabels(ctx, scope,
    [...(batch?.items || []).map((item) => item.sessionId), batch?.destinationSessionId],
    closedLookup.points.isError ? new Map() : closedLookup.pointsById,
    { known: closedLookup.sessionsById, enabled: online });
  const [draft, setDraft] = useState({ methods: {}, items: {} });
  const [feedback, setFeedback] = useState(notice ? { kind: "status", key: notice } : null);
  const [pending, setPending] = useState(null);
  const [destination, setDestination] = useState("");
  const [addSessionId, setAddSessionId] = useState("");
  const [invalidTarget, setInvalidTarget] = useState(null);
  const [confirm, setConfirm] = useState(null);
  const [busy, setBusy] = useState(false);
  const sending = useRef(false);
  const mounted = useRef(true);
  const restoreRef = useRef(null);
  const headingRef = useRef(null);
  const headingId = useId();
  useEffect(() => () => { mounted.current = false; }, []);
  useEffect(() => { headingRef.current?.focus(); }, []);

  const writable = canWrite && online && !busy && !reconcile.blocked && query.isSuccess && !query.isFetching;
  const editable = isEditable(batch);
  const sessions = activeItems(batch);
  const counted = allMethodsCounted(batch);

  useEffect(() => {
    if (!batch) return;
    const ids = new Set(activeItems(batch).map((item) => item.sessionId));
    setDraft((current) => Object.keys(current.items).every((id) => ids.has(id)) ? current : ({
      ...current, items: Object.fromEntries(Object.entries(current.items).filter(([id]) => ids.has(id))),
    }));
  }, [batch]);

  function sessionLabel(sessionId) {
    const parts = labels(sessionId);
    if (parts?.ponto) return t("finance.cashBatch.session.label", parts);
    if (parts && parts.fechamento !== "—") return t("finance.cashBatch.session.dateOnly", parts);
    return t("finance.cashBatch.session.unknown");
  }

  async function run(fn, { context = "action", reread = false, done } = {}) {
    if (sending.current || !writable || !reconcile.canSend()) return false;
    if (!online || navigator.onLine === false) {
      setFeedback({ kind: "error", key: "finance.cashBatch.offlineBlocked", values: {} });
      return false;
    }
    sending.current = true;
    setBusy(true);
    setFeedback(null);
    let ok = false;
    try {
      const result = await fn();
      if (!mounted.current) return false;
      void client.invalidateQueries({ queryKey: batchKey(scope, "list") });
      if (reread) {
        await reconcile.reconcile(() => query.refetch({ throwOnError: true }));
      } else {
        client.setQueryData(key, result);
      }
      if (mounted.current) {
        ok = true;
        done?.(result);
      }
    } catch (err) {
      if (!mounted.current) return false;
      const approval = batchCloseApproval(err);
      if (approval) {
        setPending(approval);
        setFeedback({
          kind: "status", key: "finance.cashBatch.toleranceExceeded",
          values: { level: toleranceText(toleranceView(approval.toleranceCents, approval.toleranceLevel), approval.toleranceCents, t) },
        });
        await reconcile.reconcile();
      } else {
        const view = batchErrorView(err, { online: navigator.onLine !== false, context });
        setFeedback({ kind: "error", ...view });
        // Conflito/estado inválido/resposta incerta: relê, nunca reenvia.
        if (view.flag === "reload" || !err.status || err.status >= 500 || (context === "import" && err.status === 404)) {
          await reconcile.reconcile();
        }
      }
    } finally {
      sending.current = false;
      if (mounted.current) setBusy(false);
    }
    return ok;
  }

  function setMethodDraft(method, patch) {
    setDraft((current) => ({ ...current, methods: { ...current.methods, [method]: { ...current.methods[method], ...patch } } }));
  }

  function saveCount(event) {
    event.preventDefault();
    const methods = {};
    for (const [method, edit] of Object.entries(draft.methods)) {
      const text = String(edit.text ?? "").trim();
      if (!text && !String(edit.justification || "").trim()) continue;
      if (text) {
        const parsed = parseAmountToCents(text);
        if (parsed.error) {
          setFeedback({ kind: "error", key: "finance.cashBatch.count.invalidAmount", values: {} });
          return;
        }
        methods[method] = { cents: parsed.cents, justification: edit.justification };
      } else {
        methods[method] = { cents: null, justification: edit.justification };
      }
    }
    const payload = buildCountPayload(batch, { methods, items: draft.items });
    if (!payload.methods.length && !payload.items.length) {
      setFeedback({ kind: "status", key: "finance.cashBatch.count.nothingToSend", values: {} });
      return;
    }
    void run(() => api.countCashBatch(batchId, { expectedVersion: batch.version, ...payload }), {
      reread: true,
      done: () => {
        const sentMethods = new Set(payload.methods.map((method) => method.method));
        const sentItems = new Set(payload.items.map((item) => item.sessionId));
        setDraft((current) => ({
          methods: Object.fromEntries(Object.entries(current.methods).filter(([method]) => !sentMethods.has(method))),
          items: Object.fromEntries(Object.entries(current.items).filter(([id]) => !sentItems.has(id))),
        }));
        setFeedback({ kind: "status", key: "finance.cashBatch.count.saved", values: {} });
      },
    });
  }

  async function close() {
    if (!canCloseBatch(batch)) return;
    await run(() => api.closeCashBatch(batchId, { expectedVersion: batch.version }), {
      done: () => setFeedback({ kind: "status", key: "finance.cashBatch.closed", values: {} }),
    });
    if (mounted.current) setConfirm(null);
  }

  function addSession() {
    if (!canAdd) return;
    void run(() => api.addCashBatchSession(batchId, { sessionId: addSessionId, expectedVersion: batch.version }), {
      context: "add",
      reread: true,
      done: () => { setAddSessionId(""); setFeedback({ kind: "status", key: "finance.cashBatch.addSession.added", values: {} }); },
    });
  }

  async function release(sessionId) {
    if (!editable || !sessions.some((item) => item.sessionId === sessionId)) return false;
    const ok = await run(() => api.releaseCashBatchSession(batchId, sessionId, { expectedVersion: batch.version }), {
      reread: true,
      done: () => setFeedback({ kind: "status", key: "finance.cashBatch.release.released", values: {} }),
    });
    if (mounted.current) setConfirm(null);
    return ok;
  }

  async function cancel() {
    if (!isCancellable(batch)) return false;
    const ok = await run(() => api.cancelCashBatch(batchId, { expectedVersion: batch.version }), {
      done: () => setFeedback({ kind: "status", key: "finance.cashBatch.cancel.done", values: {} }),
    });
    if (mounted.current) setConfirm(null);
    return ok;
  }

  function importBatch() {
    if (!canImport) return;
    void run(() => api.importCashBatch(batchId, { destinationSessionId: destination }), { context: "import" });
  }

  const loadFailure = useMemo(() => query.isError ? { kind: "error", ...batchErrorView(query.error, { online }) } : null, [query.error, online]);
  const destinations = batch?.status === "closed" ? openLookup.destinations(batch) : [];
  const addable = editable ? closedLookup.candidates().filter((session) => !sessions.some((item) => item.sessionId === session.id)) : [];
  const cashCounted = batch?.methods.find((method) => method.method === "cash")?.countedCents ?? 0n;
  const canAdd = writable && closedLookup.ready && addable.some((session) => session.id === addSessionId);
  const canImport = writable && openLookup.ready && destinations.some((session) => session.id === destination);
  useEffect(() => {
    if (addSessionId && closedLookup.ready && editable && !addable.some((session) => session.id === addSessionId)) {
      setAddSessionId("");
      setInvalidTarget("finance.cashBatch.addSession.changed");
    }
    if (destination && openLookup.ready && batch?.status === "closed" && !destinations.some((session) => session.id === destination)) {
      setDestination("");
      setInvalidTarget("finance.cashBatch.import.destinationChanged");
    }
  }, [addSessionId, destination, editable, batch, closedLookup.sessions.data, closedLookup.points.data,
    openLookup.sessions.data, openLookup.points.data, closedLookup.ready, openLookup.ready]);

  const importedDestination = labels(batch?.destinationSessionId) ?? openLookup.labelParts(batch?.destinationSessionId);
  useEffect(() => {
    if (rejected && !focusedRejection.current && writable && closedLookup.ready) {
      focusedRejection.current = true;
      (addPicker.current?.disabled ? selectionHeading.current : addPicker.current)?.focus();
    }
  }, [rejected, writable, closedLookup.ready]);

  return <section class="grid gap-4" aria-labelledby={headingId} aria-busy={query.isPending || busy}>
    <div class="flex flex-wrap items-center gap-3">
      <Button type="button" variant="outline" size="sm" onClick={onBack}>{t("finance.cashBatch.back")}</Button>
      <h3 id={headingId} ref={headingRef} tabIndex={-1} class="font-semibold outline-none">{t("finance.cashBatch.detail.title")}</h3>
      {batch && <>
        <Badge variant="outline">{statusLabel(batch.status, t)}</Badge>
        <span class="text-sm">{t("finance.cashBatch.detail.company")}: {companyLabel || t(batch.companyId === scope.companyId
          ? "finance.cashBatch.detail.activeCompany" : "finance.cashBatch.detail.companyUnavailable")}</span>
      </>}
      <Button type="button" variant="outline" size="sm" disabled={!online || busy || query.isFetching}
        onClick={() => reconcile.reconcile()}>{t("finance.cashBatch.refresh")}</Button>
    </div>
    {!online && <p role="status">{t("finance.cashBatch.offlineBlocked")}</p>}
    {reconnected && online && !reconcile.blocked && <p role="status">{t("finance.cashBatch.reconnected")}</p>}
    <div aria-live="polite">
      <Feedback feedback={feedback} t={t}>
        {pending && <a class="underline" href={approvalHref(pending.approvalId)}>{t("finance.cashBatch.detail.approval")}</a>}
      </Feedback>
    </div>
    {query.isPending && online && <p class="cw-skeleton" role="status">{t("finance.cashBatch.loading")}</p>}
    <Feedback feedback={loadFailure} t={t}>
      <div><Button type="button" variant="outline" disabled={!online} onClick={() => reconcile.reconcile()}>{t("finance.cashBatch.retry")}</Button></div>
    </Feedback>
    {reconcile.failed && !loadFailure && <p role="alert">{t("finance.common.genericError")}</p>}
    {batch && <>
      {rejected && <p role="status">{t("finance.cashBatch.rejected")}</p>}
      {batch.status === "imported" && <div role="status">
        <p>{t("finance.cashBatch.imported", { destino: importedDestination?.ponto
          ? importedDestination.ponto + " · " + importedDestination.abertura : t("finance.cashBatch.session.unknown") })}</p>
        <p>{cashCounted === 0n ? t("finance.cashBatch.imported.noCashMovement")
          : t("finance.cashBatch.import.amount") + ": " + formatCents(cashCounted)}</p>
      </div>}
      {batch.status === "pending_approval" && <p role="status">{t("finance.cashBatch.detail.pending")}{" "}
        {batch.approvalId && <a class="underline" href={approvalHref(batch.approvalId)}>{t("finance.cashBatch.detail.approval")}</a>}</p>}
      {(batch.status === "pending_approval" || batch.requiresApproval || batch.toleranceAppliedLevel != null || batch.toleranceAppliedCents != null) &&
        <p class="text-sm">{t("finance.cashBatch.detail.tolerance")}: {toleranceText(toleranceView(batch.toleranceAppliedCents, batch.toleranceAppliedLevel), batch.toleranceAppliedCents, t)}</p>}
      {batch.crossCompanyHistoricalCount > 0 && <p class="text-sm text-muted-foreground">
        {t("finance.cashBatch.detail.crossCompany", { count: batch.crossCompanyHistoricalCount })}</p>}

      <section class="grid gap-2" aria-label={t("finance.cashBatch.detail.sessions")}>
        <h4 class="font-medium" ref={selectionHeading} tabIndex={-1}>{t("finance.cashBatch.detail.sessions")}</h4>
        {!sessions.length && <p>{t("finance.cashBatch.detail.noActiveSessions")}</p>}
        <ul class="grid gap-2">
          {sessions.map((item) => {
            const label = sessionLabel(item.sessionId);
            const needsNote = item.differenceCents != null && item.differenceCents !== 0n;
            const noteId = "item-note-" + item.sessionId;
            return <li key={item.sessionId} class="grid gap-2 rounded-md border p-3 text-sm">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span>{label}</span>
                {editable && canWrite && <Button type="button" variant="outline" size="sm" disabled={!writable}
                  aria-label={t("finance.cashBatch.release.aria", { label })}
                  onClick={(event) => { restoreRef.current = event.currentTarget; setConfirm({ kind: "release", sessionId: item.sessionId, label }); }}>
                  {t("finance.cashBatch.release.button")}</Button>}
              </div>
              {item.expectedCents != null && <dl class="grid grid-cols-3 gap-2">
                <div><dt class="text-muted-foreground">{t("finance.cashBatch.count.expected")}</dt><dd class="tabular-nums">{formatCents(item.expectedCents)}</dd></div>
                <div><dt class="text-muted-foreground">{t("finance.cashBatch.count.counted_amount")}</dt><dd class="tabular-nums">{formatCents(item.countedCents)}</dd></div>
                <div><dt class="text-muted-foreground">{t("finance.cashBatch.count.difference")}</dt><dd><DifferenceCell class="max-w-full flex-wrap" value={item.differenceCents} /></dd></div>
              </dl>}
              {item.justification && <p class="text-muted-foreground">{item.justification}</p>}
              {editable && canWrite && needsNote && <label class="grid gap-1">
                {t("finance.cashBatch.count.itemJustification", { label })}
                <input class="rounded-md border bg-background p-2" value={draft.items[item.sessionId] ?? ""}
                  aria-describedby={!item.justification ? noteId : undefined} disabled={busy}
                  onInput={(event) => { const value = event.currentTarget.value; setDraft((c) => ({ ...c, items: { ...c.items, [item.sessionId]: value } })); }} />
                {!item.justification && <span id={noteId} class="text-xs text-muted-foreground">{t("finance.cashBatch.count.justificationRequired")}</span>}
              </label>}
            </li>;
          })}
        </ul>
        {batch.items.some((item) => item.releasedAt) && <ul class="grid gap-1 text-sm text-muted-foreground">
          {batch.items.filter((item) => item.releasedAt).map((item) => <li key={item.sessionId}>
            {sessionLabel(item.sessionId)} · {t("finance.cashBatch.release.released")}
          </li>)}
        </ul>}
        {editable && canWrite && <div class="flex flex-wrap items-end gap-2">
          <label class="grid gap-1 text-sm">{t("finance.cashBatch.addSession.choose")}
            <select ref={addPicker} class="rounded-md border bg-background p-2" value={addSessionId} disabled={!writable || !closedLookup.ready || !addable.length}
              onChange={(event) => { setInvalidTarget(null); setAddSessionId(event.currentTarget.value); }}>
              <option value="">—</option>
              {addable.map((session) => <option key={session.id} value={session.id}>{(() => {
                const parts = closedLookup.labelParts(session.id);
                return parts?.ponto ? t("finance.cashBatch.session.label", parts) : t("finance.cashBatch.session.unknown");
              })()}</option>)}
            </select>
          </label>
          <Button type="button" variant="outline" disabled={!canAdd} onClick={addSession}>
            {t("finance.cashBatch.addSession.button")}</Button>
          {invalidTarget === "finance.cashBatch.addSession.changed" && <p role="status">{t(invalidTarget)}</p>}
          {!addable.length && !closedLookup.pending && <span class="text-sm text-muted-foreground">{t("finance.cashBatch.addSession.none")}</span>}
        </div>}
      </section>

      <form class="grid gap-3" onSubmit={saveCount} aria-label={t("finance.cashBatch.detail.methods")}>
        <h4 class="font-medium">{t("finance.cashBatch.detail.methods")}</h4>
        <p class="text-sm text-muted-foreground">{t("finance.cashBatch.detail.blindHint")}</p>
        {!batch.methods.length && <p>{t("finance.cashBatch.detail.noMethods")}</p>}
        <table class="block w-full text-left text-sm md:table" role="table">
          <thead class="sr-only md:not-sr-only md:table-header-group" role="rowgroup">
            <tr role="row">
              <th scope="col" class="p-2">{t("finance.cashBatch.detail.methods")}</th>
              <th scope="col" class="p-2">{t("finance.cashBatch.detail.totals")}</th>
              <th scope="col" class="p-2">{t("finance.cashBatch.count.adjustments")}</th>
            </tr>
          </thead>
          <tbody class="grid gap-2 md:table-row-group" role="rowgroup">
          {batch.methods.map((method) => {
            const name = t("finance.cashBatch.method." + methodKey(method.method));
            const edit = draft.methods[method.method] || {};
            const inputId = "count-" + method.method;
            const hintId = inputId + "-hint";
            const noteHintId = inputId + "-note";
            const needsNote = method.counted && method.differenceCents != null && method.differenceCents !== 0n && !method.justification;
            return <tr key={method.method} role="row" class="grid gap-2 rounded-md border p-3 md:table-row">
              <th scope="row" class="block align-top font-normal md:table-cell md:p-2">
              <div class="flex items-center justify-between gap-2">
                <strong>{name}</strong>
                {method.counted ? <Badge variant="secondary">{t("finance.cashBatch.count.counted")}</Badge>
                  : <Badge variant="outline">{t("finance.cashBatch.count.pending")}</Badge>}
              </div>
              </th>
              <td role="cell" class="block align-top md:table-cell md:p-2">
              {method.counted && <dl class="grid grid-cols-3 gap-2">
                <div><dt class="text-muted-foreground">{t("finance.cashBatch.count.expected")}</dt><dd class="tabular-nums">{formatCents(method.expectedCents)}</dd></div>
                <div><dt class="text-muted-foreground">{t("finance.cashBatch.count.counted_amount")}</dt><dd class="tabular-nums">{formatCents(method.countedCents)}</dd></div>
                <div><dt class="text-muted-foreground">{t("finance.cashBatch.count.difference")}</dt><dd><DifferenceCell class="max-w-full flex-wrap" value={method.differenceCents} /></dd></div>
              </dl>}
              {method.counted && method.justification && <p class="text-muted-foreground">{method.justification}</p>}
              </td>
              <td role="cell" class="block align-top md:table-cell md:p-2">
              {editable && canWrite && <div class="grid min-w-0 gap-1">
                <label class="grid gap-1" for={inputId}>{method.counted
                  ? t("finance.cashBatch.count.edit", { method: name }) : t("finance.cashBatch.count.input", { method: name })}</label>
                <input id={inputId} class="rounded-md border bg-background p-2" inputMode="decimal" autoComplete="off"
                  value={edit.text ?? ""} disabled={!writable}
                  placeholder={method.counted ? centsToInput(method.countedCents) : ""}
                  aria-describedby={hintId + (needsNote ? " " + noteHintId : "")}
                  onInput={(event) => setMethodDraft(method.method, { text: event.currentTarget.value })} />
                <span id={hintId} class="text-xs text-muted-foreground">{t("finance.cashBatch.count.inputHint")}</span>
                <label class="grid gap-1" for={inputId + "-j"}>{t("finance.cashBatch.count.justification", { method: name })}</label>
                <input id={inputId + "-j"} class="rounded-md border bg-background p-2" value={edit.justification ?? ""}
                  disabled={!writable} aria-describedby={needsNote ? noteHintId : undefined}
                  onInput={(event) => setMethodDraft(method.method, { justification: event.currentTarget.value })} />
                {needsNote && <span id={noteHintId} class="text-xs text-muted-foreground">{t("finance.cashBatch.count.justificationRequired")}</span>}
              </div>}
              </td>
            </tr>;
          })}
          </tbody>
        </table>
        {editable && canWrite && <div><Button type="submit" variant="outline" disabled={!writable}>{t("finance.cashBatch.count.save")}</Button></div>}
      </form>

      {counted && <section aria-label={t("finance.cashBatch.detail.totals")} class="grid gap-1 text-sm">
        <h4 class="font-medium">{t("finance.cashBatch.detail.totals")}</h4>
        <dl class="grid max-w-md grid-cols-3 gap-2">
          <div><dt class="text-muted-foreground">{t("finance.cashBatch.count.expected")}</dt><dd class="tabular-nums">{formatCents(batch.expectedCents)}</dd></div>
          <div><dt class="text-muted-foreground">{t("finance.cashBatch.count.counted_amount")}</dt><dd class="tabular-nums">{formatCents(batch.countedCents)}</dd></div>
          <div><dt class="text-muted-foreground">{t("finance.cashBatch.count.difference")}</dt><dd><DifferenceCell class="max-w-full flex-wrap" value={batch.differenceCents} /></dd></div>
        </dl>
      </section>}

      {batch.closedAt && <p class="text-sm text-muted-foreground">{t("finance.cashBatch.list.closedAt")}: {formatDateTime(batch.closedAt)}</p>}

      {editable && canWrite && <div class="grid gap-1">
        {!counted && <p class="text-sm text-muted-foreground" id="close-blocked">{t("finance.cashBatch.close.blockedIncomplete")}</p>}
        <div><Button type="button" disabled={!writable || !canCloseBatch(batch)}
          aria-describedby={!counted ? "close-blocked" : undefined} onClick={(event) => { restoreRef.current = event.currentTarget; setConfirm({ kind: "close" }); }}>{t("finance.cashBatch.close.button")}</Button></div>
      </div>}

      {batch.status === "closed" && canWrite && <section class="grid gap-2" aria-label={t("finance.cashBatch.import.button")}>
        <p class="text-sm text-muted-foreground">{t("finance.cashBatch.import.hint")}</p>
        {!destinations.length && !openLookup.pending && <p role="status">{t("finance.cashBatch.import.none")}</p>}
        {invalidTarget === "finance.cashBatch.import.destinationChanged" && <p role="status">{t(invalidTarget)}</p>}
        <div class="flex flex-wrap items-end gap-2">
          <label class="grid gap-1 text-sm">{t("finance.cashBatch.import.choose")}
            <select class="rounded-md border bg-background p-2" value={destination} disabled={!writable || !openLookup.ready || !destinations.length}
              onChange={(event) => { setInvalidTarget(null); setDestination(event.currentTarget.value); }}>
              <option value="">—</option>
              {destinations.map((session) => {
                const parts = openLookup.labelParts(session.id);
                return <option key={session.id} value={session.id}>{parts?.ponto
                  ? parts.ponto + " · " + parts.abertura : t("finance.cashBatch.session.unknown")}</option>;
              })}
            </select>
          </label>
          <Button type="button" disabled={!canImport} onClick={importBatch}>{t("finance.cashBatch.import.button")}</Button>
        </div>
      </section>}

      {canWrite && isCancellable(batch) && <div>
        <Button type="button" variant="outline" disabled={!writable}
          onClick={(event) => { restoreRef.current = event.currentTarget; setConfirm({ kind: "cancel" }); }}>
          {t("finance.cashBatch.cancel.button")}</Button>
      </div>}
    </>}

    <ConfirmDialog open={confirm?.kind === "close"} busy={busy} disabled={!writable || !canCloseBatch(batch)}
      restoreRef={restoreRef} fallbackRef={headingRef}
      title={t("finance.cashBatch.close.confirmTitle")} body={t("finance.cashBatch.close.confirmBody")}
      confirm={t("finance.cashBatch.close.confirm")} cancel={t("finance.cashBatch.cancel.keep")}
      onClose={() => setConfirm(null)} onConfirm={close} />
    <ConfirmDialog open={confirm?.kind === "release"} busy={busy}
      disabled={!writable || !editable || !sessions.some((item) => item.sessionId === confirm?.sessionId)} restoreRef={restoreRef} fallbackRef={headingRef}
      title={t("finance.cashBatch.release.confirmTitle")}
      body={t("finance.cashBatch.release.confirmBody", { label: confirm?.label || "" })}
      confirm={t("finance.cashBatch.release.confirm")} cancel={t("finance.cashBatch.cancel.keep")}
      onClose={() => setConfirm(null)} onConfirm={() => release(confirm.sessionId)} />
    <ConfirmDialog open={confirm?.kind === "cancel"} busy={busy} disabled={!writable || !isCancellable(batch)} restoreRef={restoreRef} fallbackRef={headingRef}
      title={t("finance.cashBatch.cancel.confirmTitle")} body={t("finance.cashBatch.cancel.confirmBody")}
      confirm={t("finance.cashBatch.cancel.confirm")} cancel={t("finance.cashBatch.cancel.keep")}
      onClose={() => setConfirm(null)} onConfirm={cancel} />
  </section>;
}
