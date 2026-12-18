import { ToleranceSnapshot, indeterminateAuthor, useToleranceText } from "./ToleranceSnapshot.jsx";
import { HelpButton } from "../../help.js";
// Diálogos de escrita do caixa (Financeiro, fatia 5): abrir sessão, registrar
// movimento e fechar com confirmação de diferença.
//
// Regras que valem nos três:
// - Idempotency-Key gerada aqui (crypto.randomUUID) e REUSADA enquanto a
//   tentativa não conclui: repetir depois de timeout não duplica a operação.
//   Só troca a chave quando o backend responde IDEMPOTENCY_CONFLICT (aí o
//   conteúdo realmente mudou).
// - Erro de domínio vira texto honesto (writeErrorMessage), nunca "erro 409".
// - Sem Tooltip do Radix (decisão do ADR 0052) e sem style= inline: o layout
//   é todo classe externa do Tailwind/shadcn.
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
import { useQuery } from "@tanstack/preact-query";
import { useEffect, useRef, useState } from "preact/hooks";

import { Button, buttonVariants } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Label } from "../../components/ui/label.jsx";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "../../components/ui/dialog.jsx";
import { DifferenceCell } from "./CashDifference.jsx";
import {
  cashCloseApproval,
  centsToInput,
  errorCode,
  newIdempotencyKey,
  parseAmountToCents,
  previewDifference,
  toCents,
  writeErrorMessage,
} from "./cash.js";
import { formatCents } from "./format.js";

function FormError({ error, id }) {
  if (!error) return null;
  return (
    <p id={id} role="alert" class="text-sm text-destructive">
      {error.message}
    </p>
  );
}

/** Abrir sessão de caixa: POST /v1/finance/cash-sessions. */
export function OpenCashDialog({ open, onOpenChange, api, user, onOpened, onViewOpenSessions, returnFocusRef }) {
  const t = useMessages(messages);
  const [amount, setAmount] = useState("");
  const [error, setError] = useState(null);
  const [saving, setSaving] = useState(false);
  const [idempotencyKey, setIdempotencyKey] = useState(() => newIdempotencyKey());

  const [pointId, setPointId] = useState("");
  const submitting = useRef(false);
  const availability = useQuery({
    queryKey: ["finance", "cash-sessions", "opening", user.companyId, user.id],
    enabled: open,
    staleTime: 0,
    queryFn: async ({ signal }) => {
      const points = await api.listCashPoints({ signal });
      const occupied = new Set();
      let cursor = null;
      do {
        signal.throwIfAborted();
        const page = await api.listCashSessions({ status: "open", cursor });
        for (const session of page.items) {
          if (session.userId === user.id) occupied.add(session.pointId);
        }
        cursor = page.nextCursor;
      } while (cursor);
      return {
        occupied,
        points: points.filter((point) => point.company_id === user.companyId && point.status === "active"),
      };
    },
  });
  const points = availability.data?.points ?? [];
  const canSubmit = !availability.isFetching && !availability.isError &&
    points.some((point) => point.id === pointId) && !availability.data?.occupied.has(pointId) &&
    error?.code !== "CASH_SESSION_ALREADY_OPEN";

  function changeOpen(next) {
    if (!submitting.current) onOpenChange(next);
  }

  useEffect(() => {
    if (!open) return;
    setPointId("");
    setAmount("");
    setError(null);
    setSaving(false);
    setIdempotencyKey(newIdempotencyKey());
  }, [open]);

  async function submit(event) {
    event.preventDefault();
    if (submitting.current || !canSubmit) return;
    const parsed = parseAmountToCents(amount, { t });
    if (parsed.error) {
      setError({ message: parsed.error });
      return;
    }
    submitting.current = true;
    setSaving(true);
    setError(null);
    try {
      const session = await api.openCashSession({
        pointId,
        openingAmountCents: parsed.cents,
        idempotencyKey,
      });
      if (typeof onOpened === "function") onOpened(session);
      onOpenChange(false);
    } catch (err) {
      const code = errorCode(err);
      setError({ code, message: writeErrorMessage(err, t) });
      if (code === "IDEMPOTENCY_CONFLICT") setIdempotencyKey(newIdempotencyKey());
      if (["CASH_POINT_INACTIVE", "CASH_POINT_COMPANY_REQUIRED", "FINANCE_COMPANY_MISMATCH",
        "FINANCE_REFERENCE_NOT_FOUND"].includes(code)) {
        setPointId("");
        setIdempotencyKey(newIdempotencyKey());
        await availability.refetch();
      }
    } finally {
      submitting.current = false;
      setSaving(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={changeOpen}>
      <DialogContent
        closeLabel={t("finance.dialog.dismiss")}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          if (returnFocusRef?.current?.isConnected) returnFocusRef.current.focus();
        }}
      >
        <form class="grid gap-4" onSubmit={submit} noValidate>
          <DialogHeader>
            <div class="flex items-center gap-3 pr-8"><DialogTitle>{t("finance.dialog.open_title")}</DialogTitle><HelpButton screen="erp.finance.cash.open" /></div>
            <DialogDescription>
              {t("finance.dialog.open_hint")}
            </DialogDescription>
          </DialogHeader>

          <div class="grid gap-2">
            <Label for="cash-opening-point">{t("finance.cash.point_label")}</Label>
            <select
              id="cash-opening-point"
              class="border-input bg-background min-h-9 rounded-md border px-3 text-sm"
              value={pointId}
              aria-describedby={error?.code === "CASH_POINT_INACTIVE" ? "cash-open-error" : undefined}
              disabled={saving || !points.length || availability.isFetching || availability.isError}
              onChange={(event) => {
                setPointId(event.currentTarget.value);
                setError(null);
              }}
            >
              <option value="">{t("finance.cash.point_placeholder")}</option>
              {points.map((point) => {
                const occupied = availability.data.occupied.has(point.id);
                return <option key={point.id} value={point.id} disabled={occupied}>
                  {point.name} ({point.code}){occupied ? t("finance.cash.point_occupied_suffix") : ""}
                </option>;
              })}
            </select>
            {availability.isFetching ? <p role="status">{t("finance.cash.points_loading")}</p> : null}
            {availability.isError ? <p role="alert">{t("finance.cash.points_error")}</p> : null}
            {availability.isSuccess && !points.length ? <p>{t("finance.cash.points_empty")}</p> : null}
          </div>

          <div class="grid gap-2">
            <Label for="cash-opening-amount">{t("finance.dialog.opening_amount")}</Label>
            <Input
              id="cash-opening-amount"
              name="opening_amount"
              inputMode="decimal"
              autoComplete="off"
              placeholder="0,00"
              value={amount}
              aria-invalid={error && error.code !== "CASH_POINT_INACTIVE" ? "true" : undefined}
              aria-describedby={error && error.code !== "CASH_POINT_INACTIVE" ? "cash-open-error" : undefined}
              onInput={(event) => setAmount(event.currentTarget.value)}
            />
          </div>

          <FormError error={error} id="cash-open-error" />

          {error && error.code === "CASH_SESSION_ALREADY_OPEN" ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => {
                onOpenChange(false);
                if (typeof onViewOpenSessions === "function") onViewOpenSessions();
              }}
            >
              {t("finance.dialog.view_open")}
            </Button>
          ) : null}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
              {t("finance.dialog.cancel")}
            </Button>
            <Button type="submit" disabled={saving || !canSubmit}>
              {saving ? t("finance.dialog.opening") : t("finance.dialog.open_session")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Registrar entrada/saída: POST /v1/finance/cash-movements. */
export function MovementDialog({ open, onOpenChange, api, sessionId, onCreated, returnFocusRef }) {
  const t = useMessages(messages);
  const [kind, setKind] = useState("in");
  const [amount, setAmount] = useState("");
  const [reason, setReason] = useState("");
  const [error, setError] = useState(null);
  const [saving, setSaving] = useState(false);
  const [idempotencyKey, setIdempotencyKey] = useState(() => newIdempotencyKey());
  const invalidFields = error && error.code !== "CASH_SESSION_NOT_OPENER";

  useEffect(() => {
    if (!open) return;
    setKind("in");
    setAmount("");
    setReason("");
    setError(null);
    setSaving(false);
    setIdempotencyKey(newIdempotencyKey());
  }, [open]);

  async function submit(event) {
    event.preventDefault();
    const parsed = parseAmountToCents(amount, { positive: true, t });
    if (parsed.error) {
      setError({ message: parsed.error });
      return;
    }
    const trimmed = reason.trim();
    if (!trimmed) {
      setError({ message: t("finance.cash.reason_required") });
      return;
    }
    setSaving(true);
    setError(null);
    try {
      const movement = await api.recordCashMovement({
        sessionId,
        kind,
        amountCents: parsed.cents,
        reason: trimmed,
        idempotencyKey,
      });
      if (typeof onCreated === "function") onCreated(movement);
      onOpenChange(false);
    } catch (err) {
      const code = errorCode(err);
      setError({ code, message: writeErrorMessage(err, t) });
      if (code === "IDEMPOTENCY_CONFLICT") setIdempotencyKey(newIdempotencyKey());
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        closeLabel={t("finance.dialog.dismiss")}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          if (returnFocusRef?.current?.isConnected) returnFocusRef.current.focus();
        }}
      >
        <form class="grid gap-4" onSubmit={submit} noValidate>
          <DialogHeader>
            <div class="flex items-center gap-3 pr-8"><DialogTitle>{t("finance.dialog.movement")}</DialogTitle><HelpButton screen="erp.finance.cash.movement" /></div>
            <DialogDescription>
              {t("finance.dialog.movement_hint")}
            </DialogDescription>
          </DialogHeader>

          <div class="grid gap-2">
            <span class="text-sm font-medium">{t("finance.dialog.kind")}</span>
            <div role="group" aria-label={t("finance.dialog.kind_label")} class="flex gap-2">
              <Button
                type="button"
                size="sm"
                variant={kind === "in" ? "secondary" : "outline"}
                aria-pressed={kind === "in" ? "true" : "false"}
                onClick={() => setKind("in")}
              >
                {t("finance.dialog.in")}
              </Button>
              <Button
                type="button"
                size="sm"
                variant={kind === "out" ? "secondary" : "outline"}
                aria-pressed={kind === "out" ? "true" : "false"}
                onClick={() => setKind("out")}
              >
                {t("finance.dialog.out")}
              </Button>
            </div>
          </div>

          <div class="grid gap-2">
            <Label for="cash-movement-amount">{t("finance.dialog.amount")}</Label>
            <Input
              id="cash-movement-amount"
              name="amount"
              inputMode="decimal"
              autoComplete="off"
              placeholder="0,00"
              value={amount}
              aria-invalid={invalidFields ? "true" : undefined}
              aria-describedby={error ? "cash-movement-error" : undefined}
              onInput={(event) => setAmount(event.currentTarget.value)}
            />
          </div>

          <div class="grid gap-2">
            <Label for="cash-movement-reason">{t("finance.dialog.reason")}</Label>
            <Input
              id="cash-movement-reason"
              name="reason"
              autoComplete="off"
              placeholder={t("finance.dialog.reason_example")}
              value={reason}
              aria-invalid={invalidFields ? "true" : undefined}
              aria-describedby={error ? "cash-movement-error" : undefined}
              onInput={(event) => setReason(event.currentTarget.value)}
            />
          </div>

          <FormError error={error} id="cash-movement-error" />

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
              {t("finance.dialog.cancel")}
            </Button>
            <Button type="submit" disabled={saving}>
              {saving ? t("finance.cash.registering") : t("finance.dialog.movement")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/**
 * Fechar sessão: POST /v1/finance/cash-sessions/{id}/close.
 * Com diferença diferente de zero, o envio exige um segundo passo explícito —
 * o fechamento nunca "resolve" a diferença em silêncio: ela é persistida.
 */
export function CloseSessionDialog({ open, onOpenChange, api, session, onClosed, returnFocusRef, approval, onApprovalStale, onApprovalCreated }) {
  const t = useMessages(messages);
  const toleranceText = useToleranceText();
  // approval.id existe quando a tela já sabe que o fechamento foi aprovado:
  // o diálogo vira "concluir" e envia approval_id com o valor aprovado.
  const concluding = Boolean(approval && approval.id);
  const approvedCounted = approval && approval.countedAmountCents !== null && approval.countedAmountCents !== undefined
    ? approval.countedAmountCents
    : null;
  const [counted, setCounted] = useState("");
  const [note, setNote] = useState("");
  const [step, setStep] = useState("form");
  const [approvalState, setApprovalState] = useState(null);
  const [error, setError] = useState(null);
  const [saving, setSaving] = useState(false);
  const [idempotencyKey, setIdempotencyKey] = useState(() => newIdempotencyKey());
  const [updatedExpected, setUpdatedExpected] = useState(null);
  const [review, setReview] = useState(null);
  const [receipt, setReceipt] = useState(null);
  const sending = useRef(false);
  const invalidFields = error && error.code !== "CASH_SESSION_NOT_OPENER";

  useEffect(() => {
    if (!open) return;
    setCounted(concluding && approvedCounted !== null ? centsToInput(approvedCounted) : "");
    setNote("");
    setUpdatedExpected(null);
    setReview(null);
    setReceipt(null);
    setStep("form");
    setApprovalState(null);
    setError(null);
    setSaving(false);
    setIdempotencyKey(newIdempotencyKey());
  }, [open]);

  const parsed = parseAmountToCents(counted, { t });
  const expected = updatedExpected ?? session?.expectedAmountCents;
  const difference = parsed.error ? null : previewDifference(parsed.cents, expected);

  // Foco do passo de confirmação: ao revisar uma diferença ≠ 0, o foco vai
  // para o botão de confirmação; ao voltar, volta ao campo do valor contado.
  // Sem isso, quem usa teclado perde a posição ao trocar de passo.
  const countedRef = useRef(null);
  const confirmRef = useRef(null);
  const previousStepRef = useRef("form");
  useEffect(() => {
    if (step === "confirm" || step === "receipt") {
      if (confirmRef.current?.isConnected) confirmRef.current.focus();
    } else if (previousStepRef.current === "confirm") {
      if (countedRef.current?.isConnected) countedRef.current.focus();
    }
    previousStepRef.current = step;
  }, [step]);

  async function send(cents, effectiveApprovalId, confirmedDifference, previewExpected) {
    if (sending.current) return;
    sending.current = true;
    setSaving(true);
    setError(null);
    let freshDifference = confirmedDifference ?? previewDifference(cents, previewExpected);
    try {
      if (effectiveApprovalId) {
        const latest = await api.getCashSession(session.id);
        freshDifference = previewDifference(cents, latest.expectedAmountCents);
        if (confirmedDifference !== undefined && freshDifference === null) {
          setError({ message: t("finance.detail.error") });
          return;
        }
        if (confirmedDifference !== undefined && freshDifference !== confirmedDifference) {
          setReview({ cents, effectiveApprovalId, difference: freshDifference, expected: latest.expectedAmountCents });
          setStep("confirm");
          setError({ message: t("finance.dialog.expected_changed") });
          return;
        }
      }
      const closed = await api.closeCashSession(session.id, {
        countedAmountCents: cents,
        note: note.trim(),
        idempotencyKey,
        ...(effectiveApprovalId ? { approvalId: effectiveApprovalId } : {}),
        ...(!effectiveApprovalId && previewExpected != null ? { expectedAmountCents: previewExpected } : {}),
      });
      if (typeof onClosed === "function") onClosed(closed);
      const recorded = closed?.differenceAmountCents;
      if (freshDifference !== null && recorded != null && recorded !== freshDifference) {
        setReceipt({ confirmed: freshDifference, recorded });
        setStep("receipt");
      } else {
        onOpenChange(false);
      }
    } catch (err) {
      // Diferença acima da tolerância não é falha: o servidor criou (ou
      // reusou) o pedido de aprovação e manteve a sessão aberta. A tela lê o
      // desfecho e leva à fila; repetir o fechamento aqui só duplicaria a
      // tentativa (pK2PIlMh).
      const created = cashCloseApproval(err);
      if (created) {
        let detail = null;
        try {
          detail = await api.getApproval(created.approvalId);
        } catch {
          // Sem o detalhe, a tela ainda informa o pedido e leva à fila.
        }
        setApprovalState({
          id: created.approvalId,
          status: detail && typeof detail.status === "string" ? detail.status : "pending",
          countedCents: detail && detail.counted_amount_cents !== null && detail.counted_amount_cents !== undefined
            ? detail.counted_amount_cents
            : cents,
          differenceCents: detail && detail.difference_amount_cents !== null && detail.difference_amount_cents !== undefined
            ? detail.difference_amount_cents
            : (created.differenceCents === null ? freshDifference : created.differenceCents),
          tolerance_applied_cents: (detail ?? err.details)?.tolerance_applied_cents,
          tolerance_applied_level: (detail ?? err.details)?.tolerance_applied_level,
          note: detail?.note,
          blocked: detail?.actionable === false,
          blockedReason: detail?.blocked_reason,
        });
        // O close definitivo com approval_id usa uma chave nova (ADR 0058
        // §6.1); a chave do 409 fica com o pedido de aprovação.
        setIdempotencyKey(newIdempotencyKey());
        setStep("approval");
        await onApprovalCreated();
        return;
      }
      const code = errorCode(err);
      if (!effectiveApprovalId && err.status === 409 && code === "CASH_EXPECTED_CHANGED") {
        const nextExpected = toCents(err.details?.expected_amount_cents);
        if (nextExpected !== null) {
          setUpdatedExpected(nextExpected);
          setReview({ cents, difference: previewDifference(cents, nextExpected), expected: nextExpected });
          setStep("confirm");
          setIdempotencyKey(newIdempotencyKey());
          setError({ message: t("finance.dialog.expected_changed") });
          return;
        }
      }
      if (effectiveApprovalId && err.status === 409 && code === "APPROVAL_NOT_GRANTED") {
        onApprovalStale(effectiveApprovalId);
        setCounted(centsToInput(cents));
        setApprovalState(null);
        setError({ message: t("finance.detail.approval_stale_hint") });
        setIdempotencyKey(newIdempotencyKey());
      } else {
        setError({ code, message: writeErrorMessage(err, t) });
        if (code === "IDEMPOTENCY_CONFLICT") setIdempotencyKey(newIdempotencyKey());
      }
      setStep("form");
    } finally {
      sending.current = false;
      setSaving(false);
    }
  }

  async function submit(event) {
    event.preventDefault();
    if (step !== "form") return;
    if (parsed.error) {
      setError({ message: parsed.error });
      return;
    }
    if (concluding) {
      await send(parsed.cents, approval.id, difference ?? undefined);
      return;
    }
    if (difference !== null && difference !== 0n) {
      setReview({ cents: parsed.cents, difference, expected });
      setStep("confirm");
      return;
    }
    await send(parsed.cents, undefined, difference, expected);
  }

  return (
    <Dialog open={open} onOpenChange={(next) => { if (!sending.current) onOpenChange(next); }}>
      <DialogContent
        closeLabel={t("finance.dialog.dismiss")}
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          if (returnFocusRef?.current?.isConnected) returnFocusRef.current.focus();
        }}
      >
        <form class="grid gap-4" onSubmit={submit} noValidate>
          <DialogHeader>
            <div class="flex items-center gap-3 pr-8">
              <DialogTitle>{concluding ? t("finance.dialog.approval_conclude_title") : t("finance.dialog.close")}</DialogTitle>
              <HelpButton screen="erp.finance.cash.close" />
            </div>
            <DialogDescription>
              {concluding ? t("finance.dialog.approval_conclude_hint") : t("finance.dialog.close_hint")}
            </DialogDescription>
          </DialogHeader>

          <p class="text-sm">
            {t("finance.dialog.expected")} <span class="tabular-nums font-medium">{formatCents(step === "confirm" ? review.expected : expected)}</span>
          </p>

          {step === "receipt" ? (
            <div role="alert" class="grid gap-2 rounded-lg border p-4 text-sm">
              <p>{t("finance.dialog.closed_difference_changed")}</p>
              <p>{t("finance.dialog.confirmed_difference")} <DifferenceCell value={receipt.confirmed} /></p>
              <p>{t("finance.dialog.recorded_difference")} <DifferenceCell value={receipt.recorded} /></p>
            </div>
          ) : step === "form" ? (
            <div class="grid gap-4">
              <div class="grid gap-2">
                <Label for="cash-counted-amount">{t("finance.dialog.counted")}</Label>
                <Input
                  ref={countedRef}
                  id="cash-counted-amount"
                  name="counted_amount"
                  inputMode="decimal"
                  autoComplete="off"
                  placeholder="0,00"
                  value={counted}
                  disabled={concluding}
                  aria-invalid={invalidFields ? "true" : undefined}
                  aria-describedby={error ? "cash-close-error" : undefined}
                  onInput={(event) => setCounted(event.currentTarget.value)}
                />
                {concluding ? (
                  <div class="grid gap-1">
                    <p class="text-xs text-muted-foreground">{t("finance.dialog.approval_counted_locked")}</p>
                    <ToleranceSnapshot record={approval} />
                  </div>
                ) : null}
              </div>

              <div class="grid gap-2">
                <Label for="cash-close-note">{t("finance.dialog.note")}</Label>
                <Input
                  id="cash-close-note"
                  name="note"
                  autoComplete="off"
                  placeholder={t("finance.dialog.note_example")}
                  value={note}
                  onInput={(event) => setNote(event.currentTarget.value)}
                />
              </div>

              {difference !== null ? (
                <p class="text-sm text-muted-foreground">
                  {t("finance.dialog.forecast")} <DifferenceCell value={difference} />
                </p>
              ) : null}
            </div>
          ) : step === "approval" && approvalState ? (
            <div class="grid gap-3 rounded-lg border p-4" role="status">
              <p class="text-sm font-medium">
                {approvalState.status === "approved"
                  ? t("finance.dialog.approval_granted_title")
                  : approvalState.status === "rejected"
                    ? t("finance.dialog.approval_rejected_title")
                    : t("finance.dialog.approval_title")}
              </p>
              {approvalState.differenceCents !== null && approvalState.differenceCents !== undefined ? (
                <p class="text-sm">
                  {t("finance.dialog.approval_before")} <DifferenceCell value={approvalState.differenceCents} />{" "}
                  {approvalState.status === "approved"
                    ? t("finance.dialog.approval_granted_after")
                    : approvalState.status === "rejected"
                      ? t("finance.dialog.approval_rejected_after")
                      : t("finance.dialog.approval_after")}
                </p>
              ) : (
                <p class="text-sm">
                  {approvalState.status === "approved"
                    ? t("finance.dialog.approval_granted_plain")
                    : approvalState.status === "rejected"
                      ? t("finance.dialog.approval_rejected_plain")
                      : t("finance.dialog.approval_plain")}
                </p>
              )}
              <ToleranceSnapshot record={approvalState} />
              {approvalState.note && <p class="text-sm text-muted-foreground">{t("finance.dialog.approval_note")} {approvalState.note}</p>}
              {approvalState.blockedReason === indeterminateAuthor && <p>{toleranceText.blocked()}</p>}
              <a
                class={buttonVariants({ variant: "outline", size: "sm" }) + " w-fit"}
                href={"#/m/financeiro/aprovacoes?id=" + encodeURIComponent(approvalState.id)}
                onClick={() => onOpenChange(false)}
              >
                {t("finance.dialog.approval_queue")}
              </a>
            </div>
          ) : (
            <div class="grid gap-2 rounded-lg border p-4" role="group" aria-label={t("finance.dialog.confirm_label")}>
              <p class="text-sm">
                {t("finance.dialog.difference_before")} <DifferenceCell value={review.difference} /> {t("finance.dialog.difference_after")}
              </p>
              <p class="text-sm text-muted-foreground">
                {t("finance.dialog.counted_label")} <span class="tabular-nums">{formatCents(review.cents)}</span> · {t("finance.dialog.expected_label")}{" "}
                <span class="tabular-nums">{formatCents(review.expected)}</span>
              </p>
            </div>
          )}

          <FormError error={error} id="cash-close-error" />

          <DialogFooter>
            {step === "receipt" ? (
              <Button ref={confirmRef} type="button" onClick={() => onOpenChange(false)}>
                {t("finance.dialog.dismiss")}
              </Button>
            ) : step === "approval" ? (
              approvalState && approvalState.status === "rejected" ? (
                <Button
                  type="button"
                  variant="outline"
                  onClick={() => {
                    setStep("form");
                    setApprovalState(null);
                    setError(null);
                  }}
                  disabled={saving}
                >
                  {t("finance.dialog.back")}
                </Button>
              ) : (
                <Button type="button" disabled={saving} onClick={() => onOpenChange(false)}>
                  {t("finance.dialog.dismiss")}
                </Button>
              )
            ) : step === "confirm" ? (
              <Button type="button" variant="outline" onClick={() => setStep("form")} disabled={saving}>
                {t("finance.dialog.back")}
              </Button>
            ) : (
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
                {t("finance.dialog.cancel")}
              </Button>
            )}
            {step === "receipt" ? null : step === "approval" ? (
              approvalState && !approvalState.blocked && approvalState.status === "approved" ? (
                <Button type="button" onClick={() => send(approvalState.countedCents, approvalState.id, approvalState.differenceCents ?? undefined)} disabled={saving}>
                  {saving ? t("finance.dialog.closing") : t("finance.dialog.approval_conclude")}
                </Button>
              ) : null
            ) : step === "confirm" ? (
              <Button ref={confirmRef} type="button" onClick={() => send(review.cents, review.effectiveApprovalId, review.difference, review.expected)} disabled={saving}>
                {saving ? t("finance.dialog.closing") : t("finance.dialog.confirm")}
              </Button>
            ) : (
              <Button type="submit" disabled={saving}>
                {saving ? t("finance.dialog.closing") : concluding ? t("finance.dialog.approval_conclude") : t("finance.dialog.close")}
              </Button>
            )}
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
