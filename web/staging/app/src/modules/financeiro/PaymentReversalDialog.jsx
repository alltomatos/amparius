import { useEffect, useRef, useState } from "preact/hooks";
import { useQuery } from "@tanstack/preact-query";
import messages from "../../locales/finance.pt-BR.json";
import { useMessages } from "../../i18n.js";
import { Button } from "../../components/ui/button.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { newIdempotencyKey } from "./cash.js";
import { formatCents } from "./format.js";

const reasons = ["duplicidade", "valor_incorreto", "forma_incorreta", "conta_incorreta",
  "erro_operacional", "solicitacao_cliente", "outro"];
const errors = new Set(["VALIDATION_ERROR", "FINANCE_REFERENCE_NOT_FOUND",
  "REVERSAL_NOT_LATEST", "REVERSAL_ALREADY_EXISTS", "REVERSAL_CASH_SESSION_IN_BATCH",
  "IDEMPOTENCY_CONFLICT", "FINANCE_CONFLICT", "FINANCE_UNAVAILABLE", "FINANCE_SCOPE_UNAVAILABLE"]);

const statusLabels = { open: "open", partially_paid: "partial", paid: "paid" };
const isCents = (amount) => typeof amount === "bigint" && amount >= 0n;

function estimateImpact(item, title, installments, restored) {
  if (title?.id !== item.title_id || !isCents(title.balance_cents) || !isCents(title.amount_cents) ||
      !isCents(restored) || !Array.isArray(installments)) return null;
  // A rota retorna ate 100 parcelas sem indicar se existem outras.
  if (installments.length >= 100) return null;
  const target = installments.find((row) => row.id === item.installment_id);
  if (!target || !isCents(target.amount_cents) ||
      installments.some((row) => !isCents(row.amount_cents) || !isCents(row.balance_cents) ||
        !Object.hasOwn(statusLabels, row.status)) ||
      installments.reduce((sum, row) => sum + row.balance_cents, 0n) !== title.balance_cents ||
      installments.reduce((sum, row) => sum + row.amount_cents, 0n) !== title.amount_cents) return null;
  const installmentBalance = target.balance_cents + restored;
  if (installmentBalance > target.amount_cents) return null;
  const installmentStatus = installmentBalance === 0n ? "paid"
    : installmentBalance === target.amount_cents ? "open" : "partially_paid";
  const statuses = installments.map((row) => row === target ? installmentStatus : row.status);
  const titleStatus = statuses.every((status) => status === "paid") ? "paid"
    : statuses.some((status) => status !== "open") ? "partially_paid" : "open";
  return { installmentBalance, installmentStatus, titleBalance: title.balance_cents + restored, titleStatus };
}

export function PaymentReversalDialog({ api, item, scopeKey, t, onClose, onRefresh, restoreFocus }) {
  const [reason, setReason] = useState("");
  const [note, setNote] = useState("");
  const [online, setOnline] = useState(navigator.onLine !== false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const sending = useRef(false);
  const attempt = useRef(null);
  const label = (key) => t("reverse." + key);
  const noteInvalid = Array.from(note).length > 500;
  const translate = useMessages(messages);
  const restored = item.settlement_id
    ? isCents(item.principal_paid_cents) && isCents(item.principal_written_off_cents)
      ? item.principal_paid_cents + item.principal_written_off_cents : null
    : item.principal_amount_cents;
  const preview = useQuery({
    queryKey: [...scopeKey, "reversal-impact", item.id],
    enabled: online && Boolean(item.title_id && item.installment_id),
    staleTime: 0,
    gcTime: 0,
    retry: false,
    queryFn: async () => {
      const [title, installments] = await Promise.all([
        api.getTitle(item.title_id), api.listTitleInstallments(item.title_id),
      ]);
      return estimateImpact(item, title, installments, restored);
    },
  });
  const loading = online && preview.isFetching;
  const impact = online && preview.isSuccess && !loading ? preview.data : null;
  const status = (value) => translate("finance.titles." + statusLabels[value]);

  useEffect(() => {
    const update = () => setOnline(navigator.onLine !== false);
    window.addEventListener("online", update);
    window.addEventListener("offline", update);
    return () => {
      window.removeEventListener("online", update);
      window.removeEventListener("offline", update);
    };
  }, []);

  function change(set, value) {
    attempt.current = null;
    setError("");
    set(value);
  }

  async function submit(event) {
    event.preventDefault();
    if (sending.current || loading || navigator.onLine === false || noteInvalid || !reasons.includes(reason)) return;
    sending.current = true;
    setBusy(true);
    setError("");
    const body = { reason_code: reason, note: note || undefined };
    attempt.current ??= newIdempotencyKey();
    try {
      const reversal = await api.reversePayment(item.id, body, attempt.current);
      onRefresh(reversal);
    } catch (failure) {
      const status = failure?.status;
      const code = failure?.code;
      if (status && status < 500) attempt.current = null;
      setError([401, 403].includes(status) ? String(status)
        : errors.has(code) ? code
        : ({ 400: "VALIDATION_ERROR", 404: "FINANCE_REFERENCE_NOT_FOUND",
          409: "FINANCE_CONFLICT", 503: "FINANCE_UNAVAILABLE" })[status] || "network");
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  return <Dialog open onOpenChange={(value) => { if (!value && !sending.current) onClose(); }}>
    <DialogContent showCloseButton={false} className="max-h-[90dvh] overflow-auto"
      onCloseAutoFocus={(event) => { event.preventDefault(); restoreFocus(); }}>
      <DialogTitle>{label("title")}</DialogTitle>
      <DialogDescription>{label("effect")}</DialogDescription>
      <dl>
        <dt>{t("amount")}</dt><dd>{formatCents(item.amount_cents)}</dd>
        {isCents(restored) && <><dt>{label("restored")}</dt><dd>{formatCents(restored)}</dd></>}
      </dl>
      {impact ? <dl aria-label={label("projection")}>
        <dt>{label("titleBalance")}</dt><dd>{formatCents(impact.titleBalance)}</dd>
        <dt>{label("titleStatus")}</dt><dd>{status(impact.titleStatus)}</dd>
        <dt>{label("installmentBalance")}</dt><dd>{formatCents(impact.installmentBalance)}</dd>
        <dt>{label("installmentStatus")}</dt><dd>{status(impact.installmentStatus)}</dd>
      </dl> : <p role="status">{label(loading ? "previewLoading" : "previewUnavailable")}</p>}
      <form class="grid gap-3" aria-busy={busy} onSubmit={submit}>
        <label class="grid gap-1">{label("reason")}
          <select required disabled={busy} value={reason} class="rounded-md border bg-background p-2"
            onChange={(event) => change(setReason, event.currentTarget.value)}>
            <option value="">{label("choose")}</option>
            {reasons.map((code) => <option key={code} value={code}>{label(code)}</option>)}
          </select>
        </label>
        <label class="grid gap-1">{label("note")}
          <textarea disabled={busy} value={note} aria-invalid={noteInvalid}
            class="rounded-md border bg-background p-2" onInput={(event) => change(setNote, event.currentTarget.value)} />
        </label>
        {!online && <p role="status">{label("offline")}</p>}
        {(noteInvalid || error) && <p role="alert">{label(noteInvalid ? "VALIDATION_ERROR" : error)}</p>}
        <div class="flex flex-wrap gap-2">
          <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{label("cancel")}</Button>
          <Button type="submit" variant="destructive" disabled={busy || loading || !online || !reason || noteInvalid}>{label("confirm")}</Button>
          <Button type="button" variant="outline" data-help="erp.finance.payments.reversal">{label("help")}</Button>
        </div>
      </form>
    </DialogContent>
  </Dialog>;
}
