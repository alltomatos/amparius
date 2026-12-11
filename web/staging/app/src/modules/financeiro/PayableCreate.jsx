import { useEffect, useRef, useState } from "preact/hooks";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { useMessages } from "../../i18n.js";
import { authorizedFetch } from "../../session.js";
import { parseSettlementAmount } from "./title-settlement.js";
import { payableBody } from "./payable-create.js";
import messages from "./payable-create.pt-BR.json";

export default function PayableCreate({ ctx, href, sameScope, onClose, onSuccess, trigger }) {
  const t = useMessages(messages);
  const [draft, setDraft] = useState({ party: "", amount: "", due: "", origin: "purchase", description: "", rows: null });
  const [term, setTerm] = useState("");
  const [selected, setSelected] = useState(null);
  const [search, setSearch] = useState({});
  const [warning, setWarning] = useState(null);
  const [busy, setBusy] = useState(false);
  const [locked, setLocked] = useState(false);
  const [error, setError] = useState("");
  const attempt = useRef(null);
  const sending = useRef(false);
  const lookup = useRef();
  const searching = useRef(0);
  const mounted = useRef(true);
  useEffect(() => () => {
    mounted.current = false;
    lookup.current?.abort();
  }, []);

  function update(patch) {
    if ("party" in patch || "amount" in patch || "due" in patch) {
      lookup.current?.abort();
      setWarning(null);
    }
    setDraft((current) => ({ ...current, ...patch }));
  }

  async function findParties() {
    const id = ++searching.current;
    setSearch({ busy: true });
    try {
      const items = await ctx.clientAPI.searchParties(term, { limit: 25 });
      if (mounted.current && sameScope() && id === searching.current) setSearch({ items });
    } catch {
      if (mounted.current && sameScope() && id === searching.current) setSearch({ error: true });
    }
  }

  async function checkDuplicates(body) {
    const { party_id, amount_cents, due_date } = body;
    lookup.current?.abort();
    if (!party_id || !amount_cents || !due_date || !sameScope()) return;
    const controller = new AbortController();
    lookup.current = controller;
    try {
      const query = new URLSearchParams({ party_id, amount_cents, due_date });
      const response = await authorizedFetch(ctx, "/v1/finance/titles/duplicates?" + query, { signal: controller.signal });
      const result = response.ok ? await response.json() : response.status === 400 ? null : { unavailable: true };
      if (!controller.signal.aborted && sameScope()) setWarning(result);
    } catch {
      if (!controller.signal.aborted && sameScope()) setWarning({ unavailable: true });
    }
  }

  function checkDraft() {
    void checkDuplicates({ party_id: draft.party, amount_cents: parseSettlementAmount(draft.amount), due_date: draft.due });
  }

  async function submit(event) {
    event.preventDefault();
    if (sending.current || !sameScope()) return;
    const { body, error: validation } = payableBody(draft);
    if (validation) return setError(validation);
    const serialized = JSON.stringify(body);
    if (attempt.current?.body !== serialized) attempt.current = { body: serialized, key: crypto.randomUUID() };
    sending.current = true;
    setBusy(true);
    setError("");
    void checkDuplicates(body);
    try {
      const response = await authorizedFetch(ctx, "/v1/finance/titles", {
        method: "POST",
        headers: { "Content-Type": "application/json", "Idempotency-Key": attempt.current.key },
        body: serialized,
      });
      if (!mounted.current || !sameScope()) return;
      if (response.status === 201) {
        const title = await response.json();
        if (!title?.id) throw new Error();
        if (!mounted.current || !sameScope()) return;
        attempt.current = null;
        onSuccess(title.id);
        return;
      }
      setLocked(![400, 403, 404, 409, 503].includes(response.status));
      setError(({ 400: "validation", 403: "denied", 404: "missing", 409: "conflict", 503: "unavailable" })[response.status] || "uncertain");
    } catch {
      if (mounted.current && sameScope()) {
        setLocked(true);
        setError("uncertain");
      }
    } finally {
      sending.current = false;
      if (mounted.current) setBusy(false);
    }
  }

  function field(label, value, change, props) {
    return <label class="grid gap-1">{t(label)}<Input value={value} onInput={(event) => change(event.currentTarget.value)} {...props} /></label>;
  }

  const selectClass = "rounded-md border bg-background p-2";
  const { rows } = draft;
  return <Dialog open onOpenChange={(open) => { if (!open && !sending.current) onClose(); }}>
    <DialogContent showCloseButton={false} className="max-h-[90dvh] overflow-auto"
      onCloseAutoFocus={(event) => { event.preventDefault(); trigger.focus(); }}>
      <DialogTitle>{t("title")}</DialogTitle>
      <DialogDescription>{t("intro")}</DialogDescription>
      <form class="grid gap-3" onSubmit={submit}>
        <fieldset class="grid gap-3" disabled={busy || locked}>
          {field("party", term, (value) => { searching.current++; setSearch({}); setTerm(value); }, {
            onKeyDown: (event) => { if (event.key === "Enter") { event.preventDefault(); void findParties(); } },
          })}
          <Button type="button" variant="outline" disabled={!term.trim() || search.busy} onClick={findParties}>{t(search.busy ? "searching" : "search")}</Button>
          {search.error && <p role="alert">{t("searchError")}</p>}
          {search.items?.length === 0 && <p role="status">{t("empty")}</p>}
          <label class="grid gap-1">{t("results")}
            <select class={selectClass} value={draft.party} onBlur={checkDraft} onChange={(event) => {
              const party = event.currentTarget.value;
              setSelected(search.items?.find((item) => item.id === party) || selected);
              update({ party });
            }}>
              <option value="">{t("none")}</option>
              {selected && !search.items?.some((item) => item.id === selected.id) && <option value={selected.id}>{selected.name}</option>}
              {search.items?.map((item) => <option key={item.id} value={item.id}>{item.name}{item.document ? " · " + item.document : ""}</option>)}
            </select>
          </label>
          {field("amount", draft.amount, (amount) => update({ amount }), { inputMode: "decimal", required: true, onBlur: checkDraft })}
          {field("date", draft.due, (due) => update({ due }), { type: "date", required: true, onBlur: checkDraft })}
          <label class="grid gap-1">{t("status")}<Input readOnly value={t("open")} /></label>
          <label class="grid gap-1">{t("origin")}
            <select class={selectClass} value={draft.origin} onChange={(event) => update({ origin: event.currentTarget.value })}>
              <option value="purchase">{t("purchase")}</option><option value="manual">{t("manual")}</option>
            </select>
          </label>
          {field("description", draft.description, (description) => update({ description }), { maxLength: 500 })}
          <label class="grid gap-1">{t("payment")}
            <select class={selectClass} value={rows ? "split" : "single"} onChange={(event) => update({
              rows: event.currentTarget.value === "split" ? [{ amount: "", due: draft.due }, { amount: "", due: draft.due }] : null,
            })}><option value="single">{t("single")}</option><option value="split">{t("split")}</option></select>
          </label>
          {rows?.map((row, index) => {
            const change = (patch) => update({ rows: rows.map((item, i) => i === index ? { ...item, ...patch } : item) });
            return <fieldset key={index} class="grid gap-2 rounded-md border p-3">
              <legend>{t("number")} {index + 1}</legend>
              {field("amount", row.amount, (amount) => change({ amount }), { inputMode: "decimal", required: true })}
              {field("date", row.due, (due) => change({ due }), { type: "date", required: true })}
              <Button type="button" variant="outline" disabled={rows.length <= 2} onClick={() => update({ rows: rows.filter((_, i) => i !== index) })}>{t("remove")}</Button>
            </fieldset>;
          })}
          {rows && <Button type="button" variant="outline" onClick={() => update({ rows: [...rows, { amount: "", due: draft.due }] })}>{t("add")}</Button>}
        </fieldset>
        {warning?.unavailable && <p role="status">{t("duplicateUnavailable")}</p>}
        {warning?.count > 0 && <div role="status">
          <p>{t("duplicates")} ({warning.count})</p>
          {warning.title_ids?.map((id, index) => <a class="block underline" key={id} href={href(id)} onClick={(event) => { if (sending.current) event.preventDefault(); else onClose(); }}>{t("duplicateLink")} {index + 1}</a>)}
        </div>}
        {error && <p role="alert">{t(error)}</p>}
        <div class="flex justify-end gap-2">
          <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t("cancel")}</Button>
          <Button type="submit" disabled={busy}>{t(busy ? "saving" : "save")}</Button>
        </div>
      </form>
    </DialogContent>
  </Dialog>;
}
