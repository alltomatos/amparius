import { useEffect, useRef, useState } from "preact/hooks";
import { useQuery } from "@tanstack/preact-query";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { formatCents } from "./format.js";
import { bankAccountLabel, bankAccountsKey, isElectronicMethod, loadBankAccounts } from "./bank-accounts.js";
import { formatPaymentDate, METHODS, findOpenSession, parseSettlementAmount, paymentDateInput, paymentDateUTC, settlementAmountInput } from "./title-settlement.js";

export function SettlementDialog({ api, user, tenantId, companyId, installment, approval, previewTitleId, onPreviewDenied, online, sameSession, t, onClose, onSuccess, onApproval, onConflict, onExpired }) {
  const [key] = useState(() => crypto.randomUUID());
  const [amount, setAmount] = useState(() => settlementAmountInput(installment.balance_cents));
  const [method, setMethod] = useState("");
  const [reference, setReference] = useState("");
  const resuming = Boolean(approval && !approval.body);
  const persistedAccountId = approval?.bank_account_id || approval?.bankAccountId || approval?.body?.bank_account_id || null;
  const [accountChoice, setAccountChoice] = useState({});
  const [cashOmissionAt, setCashOmissionAt] = useState(null);
  const [paidAt, setPaidAt] = useState(() => resuming ? "" : paymentDateInput());
  const [linkCash, setLinkCash] = useState(true);
  const [busy, setBusy] = useState(false);
  const [retryBody, setRetryBody] = useState(null);
  const [error, setError] = useState("");
  const [blocked, setBlocked] = useState(false);
  const sending = useRef(false);
  const attempt = useRef(null);
  const [full, setFull] = useState(true);
  const [preview, setPreview] = useState(null);
  const [revision, setRevision] = useState(0);
  const canListAccounts = Boolean(companyId && typeof api.listBankAccounts === "function" &&
    user.effectivePermissions?.includes("finance:read"));
  const accounts = useQuery({
    queryKey: bankAccountsKey(tenantId, user.id, user.companyId, companyId, "active"),
    queryFn: ({ signal }) => loadBankAccounts(api, companyId, { status: "active" }, signal),
    enabled: online && canListAccounts,
    retry: false,
  });
  const listPending = online && canListAccounts && accounts.isPending;
  const listFailed = online && canListAccounts && accounts.isError;
  const activeAccounts = (listFailed ? [] : accounts.data || []).filter((item) =>
    item.status === "active" && (item.kind === "checking" || item.kind === "savings"));
  const persistedAvailable = activeAccounts.some((item) => item.id === persistedAccountId);
  const electronic = isElectronicMethod(method);
  const choiceIsCurrent = accountChoice.errorAt === accounts.errorUpdatedAt;
  const chosenId = choiceIsCurrent ? accountChoice.id : persistedAccountId;
  const mustChooseAgain = Boolean(persistedAccountId && accounts.errorUpdatedAt && !choiceIsCurrent);
  const selectValue = mustChooseAgain || (chosenId && !activeAccounts.some((item) => item.id === chosenId))
    ? "__choose__" : chosenId || "";
  const omitWithCash = method === "cash" && Boolean(persistedAccountId);
  const accountBlocked = !retryBody && ((omitWithCash && cashOmissionAt !== accounts.errorUpdatedAt) ||
    (electronic && (selectValue === "__choose__" || (Boolean(persistedAccountId) && accounts.isFetching))));
  const selectedAccountId = electronic && selectValue !== "__choose__" ? selectValue || undefined : undefined;
  const showAccountSelector = electronic && (canListAccounts || persistedAccountId) && !(listFailed && !persistedAccountId);
  const previewDate = (retryBody || approval?.body)?.paid_at ?? paymentDateUTC(paidAt);
  const previewAmount = resuming ? approval.amount_cents
    : (retryBody || approval?.body)?.amount_cents ?? (full ? undefined : parseSettlementAmount(amount));
  // Repetir um POST de resultado incerto deve conservar a chave e o corpo.
  // Uma nova consulta pode encontrar a parcela j? quitada pelo primeiro POST.
  const needsPreview = Boolean(previewTitleId && !retryBody && (!resuming || paidAt));
  const canPreview = needsPreview && online && previewDate && previewAmount !== null;
  const currentPreview = preview?.revision === revision ? preview : null;
  const composition = currentPreview?.data;
  const previewReady = composition?.payment_amount_cents > 0n &&
    (!resuming || composition.payment_amount_cents === approval.amount_cents);
  const previewCallbacks = useRef(null);
  previewCallbacks.current = { sameSession, onExpired, onPreviewDenied };

  function invalidatePreview() {
    setPreview(null);
    setRevision((value) => value + 1);
  }

  useEffect(() => {
    if (!canPreview) {
      if (!retryBody) setPreview(null);
      return;
    }
    const controller = new AbortController();
    const timer = setTimeout(async () => {
      try {
        const data = await api.previewSettlement(previewTitleId, installment.id, {
          payment_amount_cents: previewAmount,
          paid_at: previewDate,
        }, controller.signal);
        if (!controller.signal.aborted && previewCallbacks.current.sameSession()) {
          setPreview({ revision, data });
        }
      } catch (failure) {
        if (controller.signal.aborted || !previewCallbacks.current.sameSession()) return;
        if (failure.status === 401) return void previewCallbacks.current.onExpired();
        if (failure.status === 403) return previewCallbacks.current.onPreviewDenied();
        setPreview({ revision, error: failure.status || 0 });
      }
    }, 250);
    return () => {
      clearTimeout(timer);
      controller.abort();
    };
  }, [api, canPreview, previewTitleId, installment.id, previewAmount, previewDate, revision, retryBody]);

  const cash = useQuery({
    queryKey: ["settlement-open-cash", user.tenantId, user.companyId, user.id],
    queryFn: ({ signal }) => findOpenSession(api, user.id, signal),
    enabled: online && method === "cash" && (!approval || resuming),
    staleTime: 0,
    retry: false,
  });

  const cashUnauthorized = cash.error?.status === 401;
  useEffect(() => { if (cashUnauthorized) void onExpired(); }, [cashUnauthorized]);
  const openSession = cash.isError ? null : cash.data;

  async function submit(event) {
    event.preventDefault();
    if (sending.current || blocked || !online || !sameSession() || navigator.onLine === false) return;
    if (needsPreview && (!canPreview || !previewReady)) return;
    if (accountBlocked) {
      setError(t("bankAccountChoose"));
      return;
    }
    const cents = resuming ? approval.amount_cents : needsPreview
      ? (full ? composition.total_due_cents : composition.payment_amount_cents)
      : parseSettlementAmount(amount);
    const date = needsPreview ? previewDate : paymentDateUTC(paidAt);
    const body = retryBody || approval?.body || {
      installment_id: installment.id,
      amount_cents: cents,
      method,
      reference: reference.trim() || undefined,
      ...(!resuming || date !== undefined ? { paid_at: date } : {}),
      cash_session_id: method === "cash" && linkCash ? openSession?.id : undefined,
      ...(selectedAccountId ? { bank_account_id: selectedAccountId } : {}),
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
        onApproval({
          id: failure.approvalId, body,
          bankAccountId: failure.details?.bank_account_id || body.bank_account_id || null,
        });
      } else if (failure.code === "APPROVAL_NOT_GRANTED") {
        setError(t("approvalPending"));
      } else if (failure.code === "FINANCE_CONFLICT") {
        setRetryBody(null);
        if (resuming) setBlocked(true);
        invalidatePreview();
        setError(await onConflict(installment.id));
      } else if (["APPROVAL_REQUESTER_MISMATCH", "APPROVAL_ALREADY_USED"].includes(failure.code)) {
        if (resuming) setBlocked(true);
        setError(t(failure.code));
      } else if (failure.code === "IDEMPOTENCY_CONFLICT") {
        setRetryBody(null);
        if (resuming) setBlocked(true);
        setError(t(failure.code));
      } else if (["BANK_ACCOUNT_INACTIVE", "BANK_ACCOUNT_COMPANY_REQUIRED", "FINANCE_COMPANY_MISMATCH",
        "FINANCE_AMOUNT_LIMIT_EXCEEDED", "FINANCE_SCOPE_DENIED", "FINANCE_REFERENCE_NOT_FOUND"].includes(failure.code)) {
        setRetryBody(null);
        setError(t(failure.code));
        if (["BANK_ACCOUNT_INACTIVE", "FINANCE_REFERENCE_NOT_FOUND"].includes(failure.code)) void accounts.refetch?.();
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
        <DialogTitle>{t(resuming ? "resumePayable" : "settle")}</DialogTitle>
        <DialogDescription>{t("installment")} {installment.number}</DialogDescription>
        <form class="grid gap-3" onSubmit={submit}>
          {approval && <div class="grid gap-1">
            <p>{t("approvalId")}: <code>{approval.id}</code></p>
            <p>{t(resuming ? "approvedAmount" : "amount")}: {formatCents(resuming ? approval.amount_cents : approval.body.amount_cents)}</p>
            {!resuming && <p>{t("method")}: {t(approval.body.method)}</p>}
            {approval.body?.paid_at && <p>{t("paidAt")}: {formatPaymentDate(approval.body.paid_at)}</p>}
          </div>}
          {(!approval || resuming) && <fieldset disabled={busy || blocked || Boolean(retryBody)} class="grid gap-3">
            {previewTitleId && !resuming && <label class="grid gap-1">{t("previewMode")}
              <select class="rounded-md border bg-background p-2" value={full ? "full" : "partial"}
                onChange={(event) => { invalidatePreview(); setFull(event.currentTarget.value === "full"); }}>
                <option value="full">{t("previewFull")}</option>
                <option value="partial">{t("previewPartial")}</option>
              </select>
            </label>}
            {!resuming && (!previewTitleId || !full) && <label class="grid gap-1">{t("inputAmount")}
              <Input required inputMode="decimal" value={amount} onInput={(event) => { invalidatePreview(); setAmount(event.currentTarget.value); }} />
            </label>}
            <label class="grid gap-1">{t("method")}
              <select required class="rounded-md border bg-background p-2" value={method} onChange={(event) => setMethod(event.currentTarget.value)}>
                <option value="">{t("choose")}</option>
                {METHODS.map((value) => <option key={value} value={value}>{t(value)}</option>)}
              </select>
            </label>
            {omitWithCash && <label class="flex items-center gap-2">
              <input type="checkbox" checked={cashOmissionAt === accounts.errorUpdatedAt}
                onChange={(event) => setCashOmissionAt(event.currentTarget.checked ? accounts.errorUpdatedAt : null)} />
              {t("settleWithoutAccount")}
            </label>}
            {showAccountSelector && <div class="grid gap-1">
              <label class="grid gap-1">{t("account")}
                <select name="bankAccount" class="rounded-md border bg-background p-2" value={selectValue}
                  disabled={listPending}
                  onChange={(event) => {
                    setAccountChoice({ id: event.currentTarget.value, errorAt: accounts.errorUpdatedAt });
                  }}>
                  {selectValue === "__choose__" && <option value="__choose__" disabled>
                    {listPending ? t("accountsLoading") : t("chooseAccount")}
                  </option>}
                  {activeAccounts.map((item) => <option key={item.id} value={item.id}>{bankAccountLabel(item)}</option>)}
                  <option value="">{persistedAccountId ? t("settleWithoutAccount") : t("noAccount")}</option>
                </select>
              </label>
              {listPending && <p role="status">{t("accountsLoading")}</p>}
              {!listPending && listFailed && <p role="status">{t("bankAccountListFailed")}</p>}
              {!listPending && persistedAccountId && !persistedAvailable && <p role="alert">{t("bankAccountUnavailable")}</p>}
            </div>}
            {electronic && listFailed && !persistedAccountId && <p role="status">{t("bankAccountListFailedNoAccount")}</p>}
            <label class="grid gap-1">{t("reference")}
              <Input maxLength={200} value={reference} onInput={(event) => setReference(event.currentTarget.value)} />
            </label>
            <label class="grid gap-1">{t(resuming ? "optionalPaidAt" : "paidAt")}
              <Input type="datetime-local" step="1" value={paidAt} onInput={(event) => { invalidatePreview(); setPaidAt(event.currentTarget.value); }} />
            </label>
            {method === "cash" && openSession && <label class="flex items-center gap-2">
              <input type="checkbox" checked={linkCash} onChange={(event) => setLinkCash(event.currentTarget.checked)} />
              {t("linkCash")}
            </label>}
          </fieldset>}
          {previewTitleId && composition && <section aria-label={t("previewOfficial")}>
            <p class="font-semibold">{t("previewOfficial")}</p>
            <dl class="grid grid-cols-2 gap-x-3">
              {Object.entries({
                previewPrincipal: composition.principal_before_cents,
                previewPenalty: composition.penalty_total_cents,
                previewInterest: composition.interest_total_cents,
                previewDiscount: composition.discount_total_cents,
                previewTotal: composition.total_due_cents,
              }).map(([label, value]) => <><dt key={label}>{t(label)}</dt><dd>{formatCents(value)}</dd></>)}
              <dt>{t("previewLate")}</dt><dd>{composition.days_late}</dd>
              {composition.grace_days > 0 && <><dt>{t("previewGrace")}</dt><dd>{composition.grace_days}</dd></>}
              {composition.rule_id && <><dt>{t("previewRule")}</dt><dd class="break-all">{composition.rule_id} (v{composition.rule_version})</dd></>}
            </dl>
            {!previewReady && <p role="alert">{t(resuming ? "resumePreviewConflict" : "previewZero")}</p>}
          </section>}
          {canPreview && !currentPreview && <p role="status">{t("previewLoading")}</p>}
          {needsPreview && online && !canPreview && <p role="status">{t("preview400")}</p>}
          {canPreview && currentPreview?.error !== undefined && <p role="alert">
            {t(resuming && currentPreview.error === 409 ? "resumePreviewConflict"
              : [400, 404, 409, 422, 503].includes(currentPreview.error) ? "preview" + currentPreview.error : "previewError")}
            {" "}<Button type="button" variant="outline" onClick={invalidatePreview}>{t("retry")}</Button>
          </p>}
          {!online && <p role="status">{t("offline")}</p>}
          {error && <p role="alert">{error}</p>}
          <div class="flex flex-wrap justify-end gap-2">
            <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t("cancel")}</Button>
            <Button type="submit" disabled={busy || blocked || !online || accountBlocked || (needsPreview && (!canPreview || !previewReady)) || (method === "cash" && cash.isFetching && !retryBody)}>
              {t(busy ? "sending" : "confirm")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>
  );
}
