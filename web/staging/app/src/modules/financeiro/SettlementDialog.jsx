import { useEffect, useRef, useState } from "preact/hooks";
import { useQuery } from "@tanstack/preact-query";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { formatCents } from "./format.js";
import { formatPaymentDate, METHODS, findOpenSession, parseSettlementAmount, paymentDateInput, paymentDateUTC, settlementAmountInput } from "./title-settlement.js";

export function SettlementDialog({ api, user, installment, approval, online, sameSession, t, onClose, onSuccess, onApproval, onConflict, onExpired }) {
  const [key] = useState(() => crypto.randomUUID());
  const [amount, setAmount] = useState(() => settlementAmountInput(installment.balance_cents));
  const [method, setMethod] = useState("");
  const [reference, setReference] = useState("");
  const [paidAt, setPaidAt] = useState(() => paymentDateInput());
  const [linkCash, setLinkCash] = useState(true);
  const [busy, setBusy] = useState(false);
  const [retryBody, setRetryBody] = useState(null);
  const [error, setError] = useState("");
  const sending = useRef(false);
  const attempt = useRef(null);
  const cash = useQuery({
    queryKey: ["settlement-open-cash", user.tenantId, user.companyId, user.id],
    queryFn: ({ signal }) => findOpenSession(api, user.id, signal),
    enabled: online && method === "cash" && !approval,
    staleTime: 0,
    retry: false,
  });

  const cashUnauthorized = cash.error?.status === 401;
  useEffect(() => { if (cashUnauthorized) void onExpired(); }, [cashUnauthorized]);
  const openSession = cash.isError ? null : cash.data;

  async function submit(event) {
    event.preventDefault();
    if (sending.current || !online || !sameSession() || navigator.onLine === false) return;
    const cents = parseSettlementAmount(amount);
    const date = paymentDateUTC(paidAt);
    const body = retryBody || approval?.body || {
      installment_id: installment.id,
      amount_cents: cents,
      method,
      reference: reference.trim() || undefined,
      paid_at: date,
      cash_session_id: method === "cash" && linkCash ? openSession?.id : undefined,
    };
    if (!body.amount_cents || !METHODS.includes(body.method) || body.paid_at === null) {
      setError(t("invalid"));
      return;
    }
    const request = approval ? { ...body, approval_id: approval.id } : body;
    sending.current = true;
    setBusy(true);
    setError("");
    try {
      // Uma resposta conclusiva permite corrigir o formulário e enviar um corpo
      // diferente com outra chave. Uma falha ambígua conserva o corpo e a chave.
      const fingerprint = JSON.stringify(request, (_, value) => typeof value === "bigint" ? value.toString() : value);
      if (attempt.current?.fingerprint !== fingerprint) {
        attempt.current = { fingerprint, key: attempt.current ? crypto.randomUUID() : key };
      }
      await api.settleInstallment(request, attempt.current.key);
      if (sameSession()) onSuccess();
    } catch (failure) {
      if (!sameSession()) return;
      if (failure.status === 401) {
        onExpired();
      } else if (failure.code === "APPROVAL_REQUIRED" && failure.approvalId) {
        onApproval({ id: failure.approvalId, body });
      } else if (failure.code === "APPROVAL_NOT_GRANTED") {
        setError(t("approvalPending"));
      } else if (failure.code === "FINANCE_CONFLICT") {
        setRetryBody(null);
        setError(await onConflict(installment.id));
      } else if (failure.status === 0 || !failure.status || failure.status >= 500) {
        setRetryBody(body);
        setError(t("uncertain"));
      } else {
        setRetryBody(null);
        setError(t(failure.status === 403 ? "writeDenied" : "submitError"));
      }
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  return (
    <Dialog open onOpenChange={(open) => { if (!open && !sending.current) onClose(); }}>
      <DialogContent showCloseButton={false} className="max-h-[90dvh] overflow-auto">
        <DialogTitle>{t("settle")}</DialogTitle>
        <DialogDescription>{t("installment")} {installment.number}</DialogDescription>
        <form class="grid gap-3" onSubmit={submit}>
          {approval && <div class="grid gap-1">
            <p>{t("approvalId")}: <code>{approval.id}</code></p>
            <p>{t("amount")}: {formatCents(approval.body.amount_cents)}</p>
            <p>{t("method")}: {t(approval.body.method)}</p>
            {approval.body.paid_at && <p>{t("paidAt")}: {formatPaymentDate(approval.body.paid_at)}</p>}
          </div>}
          {!approval && <fieldset disabled={busy || Boolean(retryBody)} class="grid gap-3">
            <label class="grid gap-1">{t("inputAmount")}
              <Input required inputMode="decimal" value={amount} onInput={(event) => setAmount(event.currentTarget.value)} />
            </label>
            <label class="grid gap-1">{t("method")}
              <select required class="rounded-md border bg-background p-2" value={method} onChange={(event) => setMethod(event.currentTarget.value)}>
                <option value="">{t("choose")}</option>
                {METHODS.map((value) => <option key={value} value={value}>{t(value)}</option>)}
              </select>
            </label>
            <label class="grid gap-1">{t("reference")}
              <Input maxLength={200} value={reference} onInput={(event) => setReference(event.currentTarget.value)} />
            </label>
            <label class="grid gap-1">{t("paidAt")}
              <Input type="datetime-local" step="1" value={paidAt} onInput={(event) => setPaidAt(event.currentTarget.value)} />
            </label>
            {method === "cash" && openSession && <label class="flex items-center gap-2">
              <input type="checkbox" checked={linkCash} onChange={(event) => setLinkCash(event.currentTarget.checked)} />
              {t("linkCash")}
            </label>}
          </fieldset>}
          {!online && <p role="status">{t("offline")}</p>}
          {error && <p role="alert">{error}</p>}
          <div class="flex flex-wrap justify-end gap-2">
            <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t("cancel")}</Button>
            <Button type="submit" disabled={busy || !online || (method === "cash" && cash.isFetching && !retryBody)}>
              {t(busy ? "sending" : "confirm")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
