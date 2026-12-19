// Seleção de sessões fechadas e criação atômica do lote (#277 §1.2.2/§1.2.3).
// Mínimo de duas sessões é regra da UI web (o Go só exige um item ativo).
// `GET cash-sessions?status=closed` não filtra elegibilidade: tratamos como
// candidatos e deixamos o servidor decidir, tudo ou nada.
import { useEffect, useId, useRef, useState } from "preact/hooks";
import { useQueryClient } from "@tanstack/preact-query";
import { Button } from "../../components/ui/button.jsx";
import { MIN_SESSIONS_TO_CREATE, batchErrorView, newBatchKey } from "./cash-batch.js";
import { useCashLookup } from "./cash-batch-data.js";
import { Feedback, useBatchText } from "./CashBatchParts.jsx";

export function CashBatchCreate({ ctx, scope, online, onCancel, onCreated }) {
  const t = useBatchText();
  const client = useQueryClient();
  const api = ctx.clientAPI;
  const lookup = useCashLookup(ctx, scope, { status: "closed", enabled: online });
  const [selected, setSelected] = useState([]);
  const [feedback, setFeedback] = useState(null);
  const [flagged, setFlagged] = useState(null);
  const [busy, setBusy] = useState(false);
  const sending = useRef(false);
  const keyRef = useRef({ signature: "", key: "" });
  const headingId = useId();
  const hintId = useId();
  const headingRef = useRef(null);
  useEffect(() => { headingRef.current?.focus(); }, []);

  const candidates = lookup.pending ? [] : lookup.candidates();
  const candidateIds = new Set(candidates.map((session) => session.id));
  // Seleção só vale para candidatas ainda presentes depois de recarregar.
  const chosen = selected.filter((id) => candidateIds.has(id));
  const enough = chosen.length >= MIN_SESSIONS_TO_CREATE;

  function label(sessionId) {
    const parts = lookup.labelParts(sessionId);
    return parts && parts.ponto ? t("finance.cashBatch.session.label", parts) : t("finance.cashBatch.session.unknown");
  }

  function toggle(id) {
    setFlagged(null);
    setSelected((current) => current.includes(id) ? current.filter((value) => value !== id) : [...current, id]);
  }

  // Idempotency-Key nova a cada seleção diferente; repetir a MESMA seleção
  // (queda de rede) reusa a chave e devolve o mesmo lote.
  function keyFor(ids) {
    const signature = [...ids].sort().join("|");
    if (keyRef.current.signature !== signature) keyRef.current = { signature, key: newBatchKey() };
    return keyRef.current.key;
  }

  async function submit(event) {
    event.preventDefault();
    if (sending.current) return;
    if (!online) { setFeedback({ kind: "error", key: "finance.cashBatch.offlineBlocked", values: {} }); return; }
    if (!enough) return;
    sending.current = true;
    setBusy(true);
    setFeedback(null);
    try {
      const batch = await api.createCashBatch({ sessionIds: chosen, idempotencyKey: keyFor(chosen) });
      void client.invalidateQueries({ queryKey: ["finance", "cash-batch"] });
      onCreated(batch);
    } catch (err) {
      const view = batchErrorView(err, {
        online: navigator.onLine !== false, context: "create", resolveSession: (id) => chosen.includes(id) ? lookup.labelParts(id) : null,
      });
      setFeedback({ kind: "error", ...view });
      setFlagged(view.sessionId || null);
      // Seleção preservada; candidatos relidos para refletir a elegibilidade.
      if (view.flag === "reload") void lookup.refetch();
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  return <form class="grid gap-3" aria-labelledby={headingId} aria-busy={busy || lookup.pending} onSubmit={submit}>
    <h3 id={headingId} ref={headingRef} tabIndex={-1} class="font-semibold outline-none">{t("finance.cashBatch.selection.title")}</h3>
    <p class="text-sm text-muted-foreground">{t("finance.cashBatch.selection.hint")}</p>
    {!online && <p role="status">{t("finance.cashBatch.offlineBlocked")}</p>}
    <Feedback feedback={feedback} t={t} />
    {lookup.pending && online && <p class="cw-skeleton" role="status" aria-busy="true">{t("finance.cashBatch.selection.loading")}</p>}
    {lookup.isError && <p role="alert">{t(batchErrorView(lookup.error, { online }).key)}{" "}
      <Button type="button" variant="outline" onClick={() => lookup.refetch()}>{t("finance.cashBatch.retry")}</Button></p>}
    {!lookup.pending && !lookup.isError && candidates.length < MIN_SESSIONS_TO_CREATE &&
      <p role="status">{t("finance.cashBatch.selection.empty")}</p>}
    {lookup.truncated && <p role="status" class="text-sm text-muted-foreground">{t("finance.cashBatch.selection.truncated")}</p>}
    {candidates.length > 0 && <fieldset class="grid gap-2">
      <legend class="sr-only">{t("finance.cashBatch.selection.title")}</legend>
      {candidates.map((session) => {
        const isFlagged = flagged === session.id;
        return <div key={session.id} class={"flex flex-wrap items-center gap-2 rounded-md border p-2" + (isFlagged ? " border-destructive" : "")}>
          <label class="flex items-center gap-2 text-sm">
            <input type="checkbox" checked={chosen.includes(session.id)} disabled={busy}
              aria-invalid={isFlagged || undefined} onChange={() => toggle(session.id)} />
            <span>{label(session.id)}</span>
          </label>
          {isFlagged && <>
            <span class="text-sm font-medium text-destructive">{t("finance.cashBatch.selection.flagged")}</span>
            <Button type="button" variant="outline" size="sm" onClick={() => toggle(session.id)}>
              {t("finance.cashBatch.selection.remove")}</Button>
          </>}
        </div>;
      })}
    </fieldset>}
    {!enough && !lookup.pending && candidates.length >= MIN_SESSIONS_TO_CREATE &&
      <p id={hintId} class="text-sm text-muted-foreground">{t("finance.cashBatch.selection.minHint")}</p>}
    <div class="flex flex-wrap gap-2">
      <Button type="submit" disabled={!enough || busy || !online} aria-describedby={!enough ? hintId : undefined}>
        {t("finance.cashBatch.selection.create")}</Button>
      <Button type="button" variant="outline" disabled={busy} onClick={onCancel}>{t("finance.cashBatch.selection.cancel")}</Button>
    </div>
  </form>;
}
