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
import { useEffect, useRef, useState } from "preact/hooks";

import { Button } from "../../components/ui/button.jsx";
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
export function OpenCashDialog({ open, onOpenChange, api, onOpened, onViewOpenSessions, returnFocusRef }) {
  const [amount, setAmount] = useState("");
  const [error, setError] = useState(null);
  const [saving, setSaving] = useState(false);
  const [idempotencyKey, setIdempotencyKey] = useState(() => newIdempotencyKey());

  useEffect(() => {
    if (!open) return;
    setAmount("");
    setError(null);
    setSaving(false);
    setIdempotencyKey(newIdempotencyKey());
  }, [open]);

  async function submit(event) {
    event.preventDefault();
    const parsed = parseAmountToCents(amount);
    if (parsed.error) {
      setError({ message: parsed.error });
      return;
    }
    setSaving(true);
    setError(null);
    try {
      const session = await api.openCashSession({
        openingAmountCents: parsed.cents,
        idempotencyKey,
      });
      if (typeof onOpened === "function") onOpened(session);
      onOpenChange(false);
    } catch (err) {
      const code = errorCode(err);
      setError({ code, message: writeErrorMessage(err) });
      if (code === "IDEMPOTENCY_CONFLICT") setIdempotencyKey(newIdempotencyKey());
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          if (returnFocusRef && returnFocusRef.current) returnFocusRef.current.focus();
        }}
      >
        <form class="grid gap-4" onSubmit={submit} noValidate>
          <DialogHeader>
            <DialogTitle>Abrir caixa</DialogTitle>
            <DialogDescription>
              O valor de abertura é o dinheiro que está na gaveta neste momento. Só pode existir um caixa aberto por
              usuário.
            </DialogDescription>
          </DialogHeader>

          <div class="grid gap-2">
            <Label for="cash-opening-amount">Valor de abertura (R$)</Label>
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
              Ver sessões abertas
            </Button>
          ) : null}

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
              Cancelar
            </Button>
            <Button type="submit" disabled={saving}>
              {saving ? "Abrindo…" : "Abrir sessão"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Registrar entrada/saída: POST /v1/finance/cash-movements. */
export function MovementDialog({ open, onOpenChange, api, sessionId, onCreated, returnFocusRef }) {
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
    const parsed = parseAmountToCents(amount, { positive: true });
    if (parsed.error) {
      setError({ message: parsed.error });
      return;
    }
    const trimmed = reason.trim();
    if (!trimmed) {
      setError({ message: "Informe o motivo do movimento." });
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
      setError({ code, message: writeErrorMessage(err) });
      if (code === "IDEMPOTENCY_CONFLICT") setIdempotencyKey(newIdempotencyKey());
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          if (returnFocusRef && returnFocusRef.current) returnFocusRef.current.focus();
        }}
      >
        <form class="grid gap-4" onSubmit={submit} noValidate>
          <DialogHeader>
            <DialogTitle>Registrar movimento</DialogTitle>
            <DialogDescription>
              Entrada é dinheiro que entra na gaveta; saída é dinheiro que sai. O motivo fica no histórico da sessão.
            </DialogDescription>
          </DialogHeader>

          <div class="grid gap-2">
            <span class="text-sm font-medium">Tipo</span>
            <div role="group" aria-label="Tipo do movimento" class="flex gap-2">
              <Button
                type="button"
                size="sm"
                variant={kind === "in" ? "secondary" : "outline"}
                aria-pressed={kind === "in" ? "true" : "false"}
                onClick={() => setKind("in")}
              >
                Entrada
              </Button>
              <Button
                type="button"
                size="sm"
                variant={kind === "out" ? "secondary" : "outline"}
                aria-pressed={kind === "out" ? "true" : "false"}
                onClick={() => setKind("out")}
              >
                Saída
              </Button>
            </div>
          </div>

          <div class="grid gap-2">
            <Label for="cash-movement-amount">Valor (R$)</Label>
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
            <Label for="cash-movement-reason">Motivo</Label>
            <Input
              id="cash-movement-reason"
              name="reason"
              autoComplete="off"
              placeholder="Ex.: sangria para o cofre"
              value={reason}
              aria-invalid={invalidFields ? "true" : undefined}
              aria-describedby={error ? "cash-movement-error" : undefined}
              onInput={(event) => setReason(event.currentTarget.value)}
            />
          </div>

          <FormError error={error} id="cash-movement-error" />

          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
              Cancelar
            </Button>
            <Button type="submit" disabled={saving}>
              {saving ? "Registrando…" : "Registrar movimento"}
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
  const [counted, setCounted] = useState("");
  const [note, setNote] = useState("");
  const [step, setStep] = useState("form");
  const [error, setError] = useState(null);
  const [saving, setSaving] = useState(false);
  const [idempotencyKey, setIdempotencyKey] = useState(() => newIdempotencyKey());
  const invalidFields = error && error.code !== "CASH_SESSION_NOT_OPENER";

  useEffect(() => {
    if (!open) return;
    setCounted("");
    setNote("");
    setStep("form");
    setError(null);
    setSaving(false);
    setIdempotencyKey(newIdempotencyKey());
  }, [open]);

  const parsed = parseAmountToCents(counted);
  const difference = parsed.error ? null : previewDifference(parsed.cents, session && session.expectedAmountCents);

  // Foco do passo de confirmação: ao revisar uma diferença ≠ 0, o foco vai
  // para "Confirmar fechamento"; ao voltar, volta ao campo do valor contado.
  // Sem isso, quem usa teclado perde a posição ao trocar de passo.
  const countedRef = useRef(null);
  const confirmRef = useRef(null);
  const previousStepRef = useRef("form");
  useEffect(() => {
    if (step === "confirm") {
      if (confirmRef.current) confirmRef.current.focus();
    } else if (previousStepRef.current === "confirm") {
      if (countedRef.current) countedRef.current.focus();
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
      const code = errorCode(err);
      setError({ code, message: writeErrorMessage(err) });
      if (code === "IDEMPOTENCY_CONFLICT") setIdempotencyKey(newIdempotencyKey());
      setStep("form");
    } finally {
      setSaving(false);
    }
  }

  async function submit(event) {
    event.preventDefault();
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
        onCloseAutoFocus={(event) => {
          event.preventDefault();
          if (returnFocusRef && returnFocusRef.current) returnFocusRef.current.focus();
        }}
      >
        <form class="grid gap-4" onSubmit={submit} noValidate>
          <DialogHeader>
            <DialogTitle>Fechar caixa</DialogTitle>
            <DialogDescription>
              Informe o valor contado na gaveta. O sistema compara com o esperado e registra a diferença; ela não é
              corrigida automaticamente.
            </DialogDescription>
          </DialogHeader>

          <p class="text-sm">
            Esperado nesta sessão: <span class="tabular-nums font-medium">{formatCents(session && session.expectedAmountCents)}</span>
          </p>

          {step === "form" ? (
            <div class="grid gap-4">
              <div class="grid gap-2">
                <Label for="cash-counted-amount">Valor contado (R$)</Label>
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
                <Label for="cash-close-note">Observação (opcional)</Label>
                <Input
                  id="cash-close-note"
                  name="note"
                  autoComplete="off"
                  placeholder="Ex.: conferência com o gerente"
                  value={note}
                  onInput={(event) => setNote(event.currentTarget.value)}
                />
              </div>

              {difference !== null ? (
                <p class="text-sm text-muted-foreground">
                  Diferença prevista: <DifferenceCell value={difference} />
                </p>
              ) : null}
            </div>
          ) : (
            <div class="grid gap-2 rounded-lg border p-4" role="group" aria-label="Confirmação de fechamento com diferença">
              <p class="text-sm">
                A diferença de <DifferenceCell value={difference} /> será registrada no fechamento desta sessão.
              </p>
              <p class="text-sm text-muted-foreground">
                Contado: <span class="tabular-nums">{formatCents(parsed.cents)}</span> · Esperado:{" "}
                <span class="tabular-nums">{formatCents(session && session.expectedAmountCents)}</span>
              </p>
            </div>
          )}

          <FormError error={error} id="cash-close-error" />

          <DialogFooter>
            {step === "confirm" ? (
              <Button type="button" variant="outline" onClick={() => setStep("form")} disabled={saving}>
                Voltar
              </Button>
            ) : (
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={saving}>
                Cancelar
              </Button>
            )}
            {step === "confirm" ? (
              <Button ref={confirmRef} type="button" onClick={() => send(parsed.cents)} disabled={saving}>
                {saving ? "Fechando…" : "Confirmar fechamento"}
              </Button>
            ) : (
              <Button type="submit" disabled={saving}>
                {saving ? "Fechando…" : "Fechar caixa"}
              </Button>
            )}
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
