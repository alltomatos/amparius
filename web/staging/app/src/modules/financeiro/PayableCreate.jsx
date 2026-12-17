import { getQueryClient } from "../../tenant/query.js";
import { CostCenterFields } from "./CostCenterFields.jsx";
import { CategoryFields } from "./CategoryFields.jsx";
import { useCategoryOnline, useCategoryText } from "./categories.js";
import { useEffect, useRef, useState } from "preact/hooks";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { HelpButton } from "../../help.js";
import { useMessages } from "../../i18n.js";
import { authorizedFetch } from "../../session.js";
import { parseSettlementAmount } from "./title-settlement.js";
import { payableBody } from "./payable-create.js";
import messages from "./payable-create.pt-BR.json";

export default function PayableCreate({ ctx, href, sameScope, onClose, onSuccess, trigger, direction = "payable" }) {
  const receivable = direction === "receivable";
  const t = useMessages(messages);
  const [draft, setDraft] = useState({ party: "", amount: "", due: "", origin: receivable ? "manual" : "purchase", description: "", rows: null });
  const [term, setTerm] = useState("");
  const [selected, setSelected] = useState(null);
  const [search, setSearch] = useState({});
  const online = useCategoryOnline();
  const categoryText = useCategoryText();
  const companyId = ctx.session.currentUser?.()?.companyId;
  const [center, setCenter] = useState(null);
  const centerId = center?.companyId === companyId ? center?.id : "";
  const [category, setCategory] = useState("");
  const [warning, setWarning] = useState(null);
  const [busy, setBusy] = useState(false);
  const [locked, setLocked] = useState(false);
  const [error, setError] = useState("");
  const partySearch = useRef(null);
  const attempt = useRef(null);
  const sending = useRef(false);
  const lookup = useRef(new AbortController());
  const requests = useRef(new Map());
  const activeQuery = useRef("");
  const searching = useRef(0);
  const mounted = useRef(true);
  useEffect(() => () => {
    mounted.current = false;
    lookup.current.abort();
  }, []);

  function update(patch) {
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

  const cents = parseSettlementAmount(draft.amount);
  const query = draft.party && cents && draft.due
    ? new URLSearchParams({ party_id: draft.party, amount_cents: cents, due_date: draft.due, ...(receivable ? { direction } : {}) }).toString()
    : "";
  activeQuery.current = query;

  async function checkDraft() {
    if (!query || !sameScope()) return;
    if (!requests.current.has(query)) {
      requests.current.set(query, authorizedFetch(ctx, "/v1/finance/titles/duplicates?" + query, {
        signal: lookup.current.signal,
      }).then((response) => response.ok ? response.json() : response.status === 400 ? null : { unavailable: true })
        .catch(() => ({ unavailable: true })));
    }
    const result = await requests.current.get(query);
    if (mounted.current && sameScope() && activeQuery.current === query) {
      setWarning({ query, result });
    }
  }

  useEffect(() => {
    const timer = setTimeout(checkDraft, 300);
    return () => clearTimeout(timer);
  }, [query]);

  async function submit(event) {
    event.preventDefault();
    if (sending.current || !online || !navigator.onLine || !sameScope()) return;
    if (!attempt.current) {
      const { body, error: validation } = payableBody(draft, direction);
      if (validation) return setError(validation);
      if (centerId) body.cost_center_id = centerId;
      if (category) body.category_id = category;
      attempt.current = { body: JSON.stringify(body), key: crypto.randomUUID() };
    }
    sending.current = true;
    setBusy(true);
    setError("");
    void checkDraft();
    try {
      const response = await authorizedFetch(ctx, "/v1/finance/titles", {
        method: "POST",
        headers: { "Content-Type": "application/json", "Idempotency-Key": attempt.current.key },
        body: attempt.current.body,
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
      const definitive = [400, 403, 404, 409].includes(response.status);
      if (definitive) attempt.current = null;
      setLocked(!definitive);
      if (response.status === 409) {
        const details = await response.json().catch(() => null);
        if (!mounted.current || !sameScope()) return;
        if (details?.code?.split(".").at(-1) === "CATEGORY_INACTIVE") {
          setCategory("");
          setError("categoryInactive");
          void getQueryClient().invalidateQueries({ queryKey: ["finance", "categories"] });
          return;
        }
      }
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

  function field(label, value, change, props, number) {
    return <label class="grid gap-1">{t(label)}{number}<Input value={value} onInput={(event) => change(event.currentTarget.value)} {...props} /></label>;
  }

  const selectClass = "rounded-md border bg-background p-2";
  const { rows } = draft;
  const duplicate = warning?.query === query ? warning.result : null;
  return <Dialog open onOpenChange={(open) => { if (!open && !sending.current) onClose(); }}>
    <DialogContent showCloseButton={false} className="flex max-h-[90dvh] flex-col"
      onOpenAutoFocus={(event) => { event.preventDefault(); if (partySearch.current?.isConnected) partySearch.current.focus(); }}
      onCloseAutoFocus={(event) => { event.preventDefault(); if (trigger.isConnected) trigger.focus(); }}>
      <div class="flex items-center gap-3"><DialogTitle>{t(receivable ? "receivableTitle" : "title")}</DialogTitle><HelpButton screen={receivable ? "erp.finance.receivables" : "erp.finance.payables"} /></div>
      <DialogDescription>{t(receivable ? "receivableIntro" : "intro")}</DialogDescription>
      <form class="flex min-h-0 flex-col gap-3" onSubmit={submit}>
        {duplicate?.unavailable && <p role="status">{t("duplicateUnavailable")}</p>}
        {duplicate?.count > 0 && <div role="status" class="max-h-24 shrink-0 overflow-auto">
          <p>{t("duplicates")} ({duplicate.count})</p>
          {duplicate.title_ids?.map((id, index) => <a class="block underline" key={id} href={href(id)} onClick={(event) => { if (sending.current) event.preventDefault(); else onClose(); }}>{t("duplicateLink")} {index + 1}</a>)}
        </div>}
        <div class="overflow-auto p-1" data-scroll>
          <fieldset class="grid gap-3" disabled={busy || locked}>
            {field("party", term, (value) => { searching.current++; setSearch({}); setTerm(value); }, {
              ref: partySearch,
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
            {field(rows ? "total" : "amount", draft.amount, (amount) => update({ amount }), { inputMode: "decimal", required: true, onBlur: checkDraft })}
            {field(rows ? "firstDue" : "date", draft.due, (due) => update({ due }), { type: "date", required: true, onBlur: checkDraft })}
            <label class="grid gap-1">{t("status")}<Input readOnly value={t("open")} /></label>
            <label class="grid gap-1">{t("origin")}
              <select class={selectClass} value={draft.origin} onChange={(event) => update({ origin: event.currentTarget.value })}>
                {!receivable && <option value="purchase">{t("purchase")}</option>}<option value="manual">{t("manual")}</option>
              </select>
            </label>
            {!online ? <p>{categoryText("offlineAssignment")}</p> : ctx.clientAPI.listCategories &&
              <CategoryFields ctx={ctx} companyId={ctx.session.currentUser?.()?.companyId}
                value={category} onChange={setCategory} />}
            {companyId && ctx.clientAPI.listCostCenters && <CostCenterFields ctx={ctx} companyId={companyId}
              value={centerId || ""} onChange={(id) => setCenter({ companyId, id })} />}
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
                {field("rowAmount", row.amount, (amount) => change({ amount }), { inputMode: "decimal", required: true }, index + 1)}
                {field("rowDue", row.due, (due) => change({ due }), { type: "date", required: true }, index + 1)}
                <Button type="button" variant="outline" disabled={rows.length <= 2} onClick={() => update({ rows: rows.filter((_, i) => i !== index) })}>{t("remove")}</Button>
              </fieldset>;
            })}
            {rows && <Button type="button" variant="outline" onClick={() => update({ rows: [...rows, { amount: "", due: draft.due }] })}>{t("add")}</Button>}
          </fieldset>
        </div>
        {error && <p role="alert">{error === "categoryInactive" ? categoryText("inactiveError") : t(error)}</p>}
        <div class="flex justify-end gap-2">
          <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{t("cancel")}</Button>
          <Button type="submit" disabled={busy || !online}>{t(busy ? "saving" : "save")}</Button>
        </div>
      </form>
    </DialogContent>
  </Dialog>;
}
