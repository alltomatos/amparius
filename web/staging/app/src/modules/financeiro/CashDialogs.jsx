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
  errorCode,
  newIdempotencyKey,
  parseAmountToCents,
  previewDifference,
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
      const points = await api.listCashPoints();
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
              aria-invalid={error ? "true" : undefined}
              aria-describedby={error ? "cash-open-error" : undefined}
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
export function CloseSessionDialog({ open, onOpenChange, api, session, onClosed, returnFocusRef }) {
  const t = useMessages(messages);
  const [counted, setCounted] = useState("");
  const [note, setNote] = useState("");
  const [step, setStep] = useState("form");
  const [approval, setApproval] = useState(null);
  const [error, setError] = useState(null);
  const [saving, setSaving] = useState(false);
  const [idempotencyKey, setIdempotencyKey] = useState(() => newIdempotencyKey());
  const invalidFields = error && error.code !== "CASH_SESSION_NOT_OPENER";

  useEffect(() => {
    if (!open) return;
    setCounted("");
    setNote("");
    setStep("form");
    setApproval(null);
    setError(null);
    setSaving(false);
    setIdempotencyKey(newIdempotencyKey());
  }, [open]);

  const parsed = parseAmountToCents(counted, { t });
  const difference = parsed.error ? null : previewDifference(parsed.cents, session && session.expectedAmountCents);

  // Foco do passo de confirmação: ao revisar uma diferença ≠ 0, o foco vai
  // para o botão de confirmação; ao voltar, volta ao campo do valor contado.
  // Sem isso, quem usa teclado perde a posição ao trocar de passo.
  const countedRef = useRef(null);
  const confirmRef = useRef(null);
  const previousStepRef = useRef("form");
  useEffect(() => {
    if (step === "confirm") {
      if (confirmRef.current?.isConnected) confirmRef.current.focus();
    } else if (previousStepRef.current === "confirm") {
      if (countedRef.current?.isConnected) countedRef.current.focus();
    }
    previousStepRef.current = step;
  }, [step]);

  async function send(cents) {
    setSaving(true);
    setError(null);
    try {
      const closed = await api.closeCashSession(session.id, {
        countedAmountCents: cents,
        note: note.trim(),
        idempotencyKey,
      });
      if (typeof onClosed === "function") onClosed(closed);
      onOpenChange(false);
    } catch (err) {
      // Diferença acima da tolerância não é falha: o servidor criou o pedido
      // de aprovação e manteve a sessão aberta. A tela informa e leva à fila;
      // repetir o fechamento aqui só duplicaria a tentativa.
      const created = cashCloseApproval(err);
      if (created) {
        const localDifference = previewDifference(cents, session && session.expectedAmountCents);
        setApproval({
          id: created.approvalId,
          differenceCents: created.differenceCents === null ? localDifference : created.differenceCents,
        });
        setStep("approval");
        return;
      }
      const code = errorCode(err);
      setError({ code, message: writeErrorMessage(err, t) });
      if (code === "IDEMPOTENCY_CONFLICT") setIdempotencyKey(newIdempotencyKey());
      setStep("form");
    } finally {
      setSaving(false);
    }
  }

  async function submit(event) {
    event.preventDefault();
    if (step === "approval") return;
    if (parsed.error) {
      setError({ message: parsed.error });
      return;
    }
    if (difference !== null && difference !== 0n) {
      setStep("confirm");
      setError(null);
      return;
    }
    await send(parsed.cents);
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
            <div class="flex items-center gap-3 pr-8"><DialogTitle>{t("finance.dialog.close")}</DialogTitle><HelpButton screen="erp.finance.cash.close" /></div>
            <DialogDescription>
              {t("finance.dialog.close_hint")}
            </DialogDescription>
          </DialogHeader>

          <p class="text-sm">
            {t("finance.dialog.expected")} <span class="tabular-nums font-medium">{formatCents(session && session.expectedAmountCents)}</span>
          </p>

          {step === "form" ? (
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
                  aria-invalid={invalidFields ? "true" : undefined}
                  aria-describedby={error ? "cash-close-error" : undefined}
                  onInput={(event) => setCounted(event.currentTarget.value)}
                />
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
          ) : step === "approval" ? (
            <div class="grid gap-3 rounded-lg border p-4" role="status">
              <p class="text-sm font-medium">{t("finance.dialog.approval_title")}</p>
              {approval && approval.differenceCents !== null && approval.differenceCents !== undefined ? (
                <p class="text-sm">
                  {t("finance.dialog.approval_before")} <DifferenceCell value={approval.differenceCents} />{" "}
                  {t("finance.dialog.approval_after")}
                </p>
              ) : (
                <p class="text-sm">{t("finance.dialog.approval_plain")}</p>
              )}
              {approval ? (
                <a
                  class={buttonVariants({ variant: "outline", size: "sm" }) + " w-fit"}
                  href={"#/m/financeiro/aprovacoes?id=" + encodeURIComponent(approval.id)}
                >
                  {t("finance.dialog.approval_queue")}
                </a>
              ) : null}
            </div>
          ) : (
            <div class="grid gap-2 rounded-lg border p-4" role="group" aria-label={t("finance.dialog.confirm_label")}>
              <p class="text-sm">
                {t("finance.dialog.difference_before")} <DifferenceCell value={difference} /> {t("finance.dialog.difference_after")}
              </p>
              <p class="text-sm text-muted-foreground">
                {t("finance.dialog.counted_label")} <span class="tabular-nums">{formatCents(parsed.cents)}</span> · {t("finance.dialog.expected_label")}{" "}
                <span class="tabular-nums">{formatCents(session && session.expectedAmountCents)}</span>
              </p>
            </div>
          )}

          <FormError error={error} id="cash-close-error" />

          <DialogFooter>
            {step === "approval" ? (
              <Button type="button" onClick={() => onOpenChange(false)}>
                {t("finance.dialog.dismiss")}
              </Button>
            ) : step === "confirm" ? (
              <Button type="button" variant="outline" onClick={() => setStep("form")} disabled={saving}>
                {t("finance.dialog.back")}
              </Button>
            ) : (
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
                {t("finance.dialog.cancel")}
              </Button>
            )}
            {step === "approval" ? null : step === "confirm" ? (
              <Button ref={confirmRef} type="button" onClick={() => send(parsed.cents)} disabled={saving}>
                {saving ? t("finance.dialog.closing") : t("finance.dialog.confirm")}
              </Button>
            ) : (
              <Button type="submit" disabled={saving}>
                {saving ? t("finance.dialog.closing") : t("finance.dialog.close")}
              </Button>
            )}
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
