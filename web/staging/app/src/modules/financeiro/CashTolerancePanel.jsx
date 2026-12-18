import { useEffect, useRef, useState } from "preact/hooks";
import { useQuery, useQueryClient } from "@tanstack/preact-query";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { HelpButton } from "../../help.js";
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance-cash-tolerance.pt-BR.json";
import { accessScope } from "../configuracoes/access-api.js";
import { parseAmountToCents } from "./cash.js";
import { formatCents, formatDueDate } from "./format.js";
import { configureTolerance, listCashTolerances, saveCashTolerance } from "./cash-tolerances.js";
import { useToleranceText } from "./ToleranceSnapshot.jsx";

const dateInSaoPaulo = () => new Intl.DateTimeFormat("sv-SE", { timeZone: "America/Sao_Paulo" }).format(new Date());
const selectClass = "min-w-0 w-full rounded-md border bg-background p-2";
const companyPrefix = "company:";

// Probe de disponibilidade da configuração granular para uma empresa. 403/404
// significam "indisponível"; qualquer outra falha é incerteza e propaga.
async function probeGranular(ctx, companyId, onDate, signal) {
  try {
    await listCashTolerances(ctx, { scope: "session", onDate, companyId }, signal);
    return true;
  } catch (error) {
    if (error.status === 404 || error.status === 403) return false;
    throw error;
  }
}

export function CashTolerancePanel({ ctx, scope }) {
  const translate = useMessages(messages);
  const toleranceText = useToleranceText();
  const t = (key, values) => translate("finance.tolerance." + key, values);
  const cache = useQueryClient();
  const prefix = ["finance", "cash-tolerances", scope.tenantId, scope.userId, scope.companyId];
  const permissions = ctx.session.currentUser?.()?.effectivePermissions || [];
  // A permissão da sessão só descreve a empresa ativa e a organização. Para outra
  // empresa a concessão efetiva é decidida pelo servidor (empresa-alvo); a UI
  // oferece a ação e trata o 403 localmente.
  const activeGrant = permissions.includes(configureTolerance);
  const canWriteCompany = (companyId) => companyId && companyId !== scope.companyId
    ? permissions.includes("finance:read") || activeGrant
    : activeGrant;
  const [kind, setKind] = useState("session");
  const [onDate, setOnDate] = useState(dateInSaoPaulo);
  const [target, setTarget] = useState("");
  const [editing, setEditing] = useState(null);
  const [review, setReview] = useState(null);
  const [notice, setNotice] = useState(null);
  const [saving, setSaving] = useState(false);
  const pending = useRef(false);
  const formRef = useRef(null);
  const opener = useRef(null);
  const saveRef = useRef(null);
  const hadReview = useRef(false);
  const initialDate = useRef(onDate);
  const capability = useQuery({
    queryKey: [...prefix, "company"],
    queryFn: ({ signal }) => probeGranular(ctx, scope.companyId, initialDate.current, signal),
    retry: false,
  });
  const granular = capability.data === true && !capability.isError;
  const points = useQuery({
    queryKey: [...prefix, "points"],
    queryFn: async ({ signal }) => (await ctx.clientAPI.listCashPoints({ signal }))
      .filter((point) => point.company_id === scope.companyId),
    enabled: granular && kind === "session",
    retry: false,
  });
  const companies = useQuery({
    queryKey: [...prefix, "companies"],
    queryFn: async () => {
      const items = [];
      let cursor;
      do {
        const page = await ctx.clientAPI.listCompanies({ cursor });
        items.push(...(page.items || []));
        cursor = page.nextCursor;
      } while (cursor);
      return items;
    },
    enabled: granular && permissions.includes("context:read") && typeof ctx.clientAPI?.listCompanies === "function",
    retry: false,
  });
  const companyName = (id) => {
    const entry = companies.data?.find((item) => item.id === id);
    const text = entry && [entry.legalName, entry.cnpj].filter(Boolean).join(" · ");
    return text || (id === scope.companyId ? t("origin.active") : t("origin.company"));
  };
  const pickedCompany = target === "company" ? scope.companyId
    : target.startsWith(companyPrefix) ? target.slice(companyPrefix.length) : "";
  const selectedPoint = granular && kind === "session" && points.data?.find((point) => point.id === target);
  const companyId = granular && (pickedCompany || selectedPoint) ? (pickedCompany || scope.companyId) : undefined;
  const pointId = selectedPoint ? target : undefined;
  const level = pointId ? "point" : companyId ? "company" : "tenant";
  const targetLabel = pointId ? t("point_prefix") + " " + selectedPoint.name
    : companyId ? companyName(companyId) : t("origin.tenant");
  const canWrite = companyId ? canWriteCompany(companyId) : activeGrant;
  const list = useQuery({
    queryKey: [...prefix, kind, onDate, companyId, pointId],
    queryFn: ({ signal }) => listCashTolerances(ctx, { scope: kind, onDate, companyId, pointId }, signal),
    enabled: Boolean(onDate),
    retry: false,
  });
  const rows = (list.data?.items || []).filter((item) =>
    (item.company_id ?? undefined) === companyId && (item.point_id ?? undefined) === pointId);
  const ready = Boolean(onDate && list.isSuccess && !list.isFetching);
  useEffect(() => {
    if (editing) formRef.current?.querySelector("input")?.focus();
    else if (opener.current?.isConnected) opener.current.focus();
  }, [editing]);
  // "Voltar sem enviar" remove o botão focado: devolve o foco a Salvar, de onde a revisão partiu.
  useEffect(() => {
    if (review) hadReview.current = true;
    else if (hadReview.current) {
      hadReview.current = false;
      if (saveRef.current?.isConnected) saveRef.current.focus();
    }
  }, [review]);

  const errorText = (error) => ({ CASH_TOLERANCE_OVERLAP: t("err.overlap"), VERSION_CONFLICT: t("err.version") })[error?.code]
    || ({ 400: t("err.400"), 401: t("err.401"), 403: t("err.403"), 404: t("err.404") })[error?.status];
  const rangeText = (from, to) => to ? t("range.closed", { from: formatDueDate(from), to: formatDueDate(to) })
    : t("range.open", { from: formatDueDate(from) });

  function edit(event, rule = null) {
    opener.current = event.currentTarget;
    setNotice(null);
    setReview(null);
    // O alvo é fixado na abertura: nada que mude depois altera a origem da gravação.
    setEditing({ rule, target: { kind, level, companyId, pointId, label: targetLabel } });
  }
  function close() {
    setEditing(null);
    setReview(null);
  }
  // Revalida, no envio, que o nível fixado ainda existe. Nunca troca a origem.
  async function targetStillAvailable(fixed) {
    if (!fixed.companyId) return true;
    try {
      const fresh = await cache.fetchQuery({
        queryKey: [...prefix, "fresh", fixed.companyId], staleTime: 0, gcTime: 0, retry: false,
        queryFn: ({ signal }) => probeGranular(ctx, fixed.companyId, dateInSaoPaulo(), signal),
      });
      if (!fresh) { setNotice({ text: t("err.target_changed") }); return false; }
      if (fixed.pointId) {
        const current = (await ctx.clientAPI.listCashPoints({})).find((point) => point.id === fixed.pointId);
        if (!current || current.company_id !== fixed.companyId) { setNotice({ text: t("err.target_changed") }); return false; }
      }
      return true;
    } catch {
      setNotice({ text: t("err.target_unconfirmed") });
      return false;
    }
  }
  function validate(event) {
    event.preventDefault();
    if (!editing || pending.current || !ready || review) return;
    const fixed = editing.target;
    const current = accessScope(ctx);
    const allowed = fixed.companyId ? canWriteCompany(fixed.companyId) : activeGrant;
    if (!current || current.tenantId !== scope.tenantId || current.companyId !== scope.companyId ||
        current.userId !== scope.userId || !allowed) return;
    const { rule } = editing;
    const form = new FormData(event.currentTarget);
    const from = rule?.valid_from ?? form.get("from");
    const to = form.get("to") || null;
    const parsed = rule ? {} : parseAmountToCents(form.get("amount"));
    if (!from || parsed.error || (to && to < from) ||
        (rule?.valid_to && (!to || to > rule.valid_to))) {
      setNotice({ text: parsed.error || t("err.dates") });
      return;
    }
    if (navigator.onLine === false) {
      setNotice({ text: t("err.offline") });
      return;
    }
    setNotice(null);
    const draft = { from, to, amountCents: parsed.cents };
    // Regra da organização afeta todas as empresas sem regra própria: pede confirmação.
    if (fixed.level === "tenant") setReview(draft);
    else void commit(draft);
  }
  async function commit(draft) {
    if (!editing || pending.current) return;
    const { rule, target: fixed } = editing;
    pending.current = true;
    setSaving(true);
    const { from, to } = draft;
    let recoveryDate;
    try {
      if (!(await targetStillAvailable(fixed))) { setReview(null); return; }
      const result = await saveCashTolerance(ctx, rule, {
        scope: fixed.kind, companyId: fixed.companyId, pointId: fixed.pointId, amountCents: draft.amountCents, from, to,
      });
      setNotice({ text: rule && result.version === rule.version ? t("ok.kept") : t("ok.saved"), success: true });
      recoveryDate = rule ? to ?? from : from;
    } catch (error) {
      const uncertain = !error?.status || error.status >= 500 || error.status === 408;
      setNotice({ text: errorText(error) || (uncertain ? t("err.uncertain") : t("err.generic")) });
      if (uncertain || error.code === "VERSION_CONFLICT" || error.code === "CASH_TOLERANCE_OVERLAP" || error.status === 404) {
        recoveryDate = rule && !uncertain ? onDate : to && rule ? to : from;
      }
      if (error.status === 404 && fixed.companyId) setTarget("");
    } finally {
      if (recoveryDate) {
        close();
        setOnDate(recoveryDate);
        void cache.invalidateQueries({ queryKey: prefix });
      }
      pending.current = false;
      setSaving(false);
    }
  }

  return <section aria-label={t("title")} class="grid min-w-0 gap-3 rounded-md border p-3 sm:p-4">
    <div class="flex flex-wrap items-center gap-2"><h3 class="font-semibold">{t("title")}</h3><HelpButton screen="erp.finance.cash.tolerance" /></div>
    <fieldset disabled={Boolean(editing)} class="grid min-w-0 gap-3 sm:grid-cols-3">
      <label class="grid min-w-0 gap-1">{t("kind")}<select class={selectClass} value={kind} onChange={(event) => {
        setKind(event.currentTarget.value); setTarget(""); setNotice(null);
      }}>
        <option value="session">{t("kind.session")}</option>
        <option value="batch">{t("kind.batch")}</option>
      </select></label>
      <label class="grid min-w-0 gap-1">{t("on_date")}<Input className="min-w-0" type="date" value={onDate}
        onInput={(event) => { setOnDate(event.currentTarget.value); setNotice(null); }} /></label>
      {granular && <label class="grid min-w-0 gap-1">{t("origin")}<select class={selectClass} value={target}
        onChange={(event) => { setTarget(event.currentTarget.value); setNotice(null); }}>
        <option value="">{t("origin.tenant")}</option>
        {companies.data?.length
          ? companies.data.map((item) => <option key={item.id} value={companyPrefix + item.id}>
            {companyName(item.id)}{item.id === scope.companyId ? " (" + t("origin.active") + ")" : ""}</option>)
          : <option value={companyPrefix + scope.companyId}>{t("origin.active")}</option>}
        {kind === "session" && points.data?.map((point) => <option key={point.id} value={point.id}>{point.name}</option>)}
      </select></label>}
    </fieldset>
    {capability.isError && <p role="status">{t("capability_error")}</p>}
    {granular && kind === "session" && points.isError && <p role="status">{t("points_error")}</p>}
    {onDate && list.isPending && <p role="status">{t("loading")}</p>}
    {list.isError && <div role="alert" class="grid gap-2">
      <p>{errorText(list.error) || t("list_error")}</p>
      <div><Button type="button" variant="outline" onClick={() => list.refetch()}>{t("retry")}</Button></div>
    </div>}
    {ready && <>
      <p class="text-sm">{t("effective", { value: toleranceText.label(list.data.effective?.amount_cents, list.data.effective?.level) })}</p>
      {!rows.length && <p class="text-sm">{t("none")}</p>}
      {rows.length > 0 && <ul class="grid gap-2">
        {rows.map((item) => <li key={item.id} class="flex flex-wrap items-center justify-between gap-2 rounded-md border p-2">
          <div class="min-w-0">
            <p>{toleranceText.label(item.amount_cents, level)}</p>
            <p class="text-sm text-muted-foreground">{rangeText(item.valid_from, item.valid_to)} · {t("version", { version: item.version })}</p>
          </div>
          {canWrite && <Button type="button" variant="outline" disabled={Boolean(editing)} onClick={(event) => edit(event, item)}>{t("edit")}</Button>}
        </li>)}
      </ul>}
      {canWrite
        ? <div><Button type="button" disabled={Boolean(editing)} onClick={(event) => edit(event)}>{t("new")}</Button></div>
        : <p class="text-sm text-muted-foreground">{t("read_only")}</p>}
    </>}
    {notice && <p role={notice.success ? "status" : "alert"}>{notice.text}</p>}
    {editing && <form ref={formRef} aria-label={editing.rule ? t("edit") : t("new")} onSubmit={validate}
      onKeyDown={(event) => { if (event.key === "Escape" && !pending.current) close(); }} class="grid min-w-0 gap-3 rounded-md border p-3">
      <p class="text-sm">{t("scope_line", { target: editing.target.label })}</p>
      <fieldset disabled={saving || Boolean(review)} class="grid min-w-0 gap-3 sm:grid-cols-3">
        {!editing.rule && <>
          <label class="grid min-w-0 gap-1">{t("amount")}<Input name="amount" inputMode="decimal" required /></label>
          <label class="grid min-w-0 gap-1">{t("from")}<Input type="date" name="from" defaultValue={onDate} required /></label>
        </>}
        <label class="grid min-w-0 gap-1">{t("to")}<Input type="date" name="to"
          defaultValue={editing.rule?.valid_to ?? ""} /></label>
      </fieldset>
      {review && <div role="group" aria-label={t("confirm.title")} class="grid gap-1 rounded-md border p-3">
        <p class="font-semibold">{t("confirm.title")}</p>
        <p>{t("scope_line", { target: editing.target.label })}</p>
        <p>{t("confirm.reach")}</p>
        {!editing.rule && <p>{t("confirm.value", { value: formatCents(review.amountCents) })}</p>}
        <p>{t("confirm.range", { range: rangeText(review.from, review.to) })}</p>
        <div class="flex flex-wrap gap-2">
          <Button type="button" variant="outline" disabled={saving} onClick={() => setReview(null)}>{t("confirm.back")}</Button>
          <Button type="button" disabled={saving} onClick={() => commit(review)}>{saving ? t("saving") : t("confirm.action")}</Button>
        </div>
      </div>}
      {!review && <div class="flex flex-wrap gap-2">
        <Button type="button" variant="outline" disabled={saving} onClick={close}>{t("cancel")}</Button>
        <Button ref={saveRef} type="submit" disabled={saving || !ready}>{saving ? t("saving") : t("save")}</Button>
      </div>}
    </form>}
  </section>;
}
