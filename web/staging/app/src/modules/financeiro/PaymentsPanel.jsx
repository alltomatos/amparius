import { useEffect, useRef, useState } from "preact/hooks";
import { QueryClientProvider, useInfiniteQuery } from "@tanstack/preact-query";
import { getQueryClient } from "../../tenant/query.js";
import { accessScope } from "../configuracoes/access-api.js";
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
import { Button } from "../../components/ui/button.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import PaymentExport from "./PaymentExport.jsx";
import PaymentDetail, { PaymentFeedback } from "./PaymentDetail.jsx";
import { useCompanyLabel } from "./company-labels.js";
import { formatCents, formatDateTime } from "./format.js";

const listHref = "#/m/financeiro/pagamentos";
const methods = ["cash", "pix", "bank_transfer", "card", "boleto"];
const directions = ["payable", "receivable"];

function PaymentList({ ctx, scopeKey, companyIds, detailId, active, t }) {
  const companyLabels = useCompanyLabel(ctx, { active: active && !detailId });
  const [filters, setFilters] = useState({});
  const [invalid, setInvalid] = useState(false);
  const trigger = useRef(null);
  const form = useRef(null);
  useEffect(() => {
    if (!detailId && active && trigger.current) {
      (trigger.current.isConnected ? trigger.current : form.current)?.focus();
      trigger.current = null;
    }
  }, [detailId, active]);

  const query = useInfiniteQuery({
    queryKey: [...scopeKey, "list", filters],
    enabled: active && !detailId,
    initialPageParam: null,
    queryFn: ({ pageParam, signal }) => ctx.clientAPI.listPayments({ ...filters, cursor: pageParam }, signal),
    getNextPageParam: (lastPage) => lastPage.nextCursor ?? undefined,
    retry: false,
  });

  function apply(event) {
    event.preventDefault();
    const next = Object.fromEntries([...new FormData(event.currentTarget)].filter(([, value]) => value));
    const badRange = Boolean(next.paid_from && next.paid_to && next.paid_from > next.paid_to);
    setInvalid(badRange);
    if (!badRange) setFilters(next);
  }

  function select(name, options, label = t, { loading = false } = {}) {
    return <label>{t(name)} <select name={name} disabled={loading} aria-busy={loading || undefined}
      class="rounded-md border bg-background px-2 py-1">
      {loading ? <option value="">{t("companyLoading")}</option> : <>
        <option value="">{t("all")}</option>
        {options.map((option) => <option key={option} value={option}>{label(option)}</option>)}
      </>}
    </select></label>;
  }

  const items = query.data?.pages.flatMap((page) => page.items) ?? [];
  return <>
    <div hidden={Boolean(detailId)}>
      <form ref={form} tabIndex={-1} onSubmit={apply} class="mb-3 flex flex-wrap items-end gap-3">
        {["paid_from", "paid_to"].map((name) => <label key={name}>{t(name)} <input
          name={name} type="date" aria-invalid={invalid} class="rounded-md border bg-background px-2 py-1" /></label>)}
        {select("method", methods)}
        {select("direction", directions)}
        {companyIds.length > 0 && select("company_id", companyIds, companyLabels.label, { loading: companyLabels.pending })}
        <Button type="submit">{t("apply")}</Button>
      </form>
      <PaymentExport api={ctx.clientAPI} filters={filters} t={t} />
      {invalid && <p role="alert">{t("invalid")}</p>}
      <PaymentFeedback query={query} t={t} retry={() => query.isFetchNextPageError ? query.fetchNextPage() : query.refetch()} />
      {query.isSuccess && items.length === 0 && <p role="status">{t("empty")}</p>}
      {items.length > 0 && (!query.isError || query.isFetchNextPageError) && <Table>
        <TableHeader><TableRow>{["date", "party", "method", "direction", "amount", "status", "detail"].map((field) =>
          <TableHead scope="col" key={field}>{t(field)}</TableHead>)}</TableRow></TableHeader>
        <TableBody>{items.map((item) => <TableRow key={item.id}>
          <TableCell>{formatDateTime(item.paid_at)}</TableCell>
          <TableCell>{item.party_name || t("unknown")}</TableCell>
          <TableCell>{t(item.method, item.method)}</TableCell>
          <TableCell>{t(item.direction, item.direction)}</TableCell>
          <TableCell>{formatCents(item.amount_cents)}</TableCell>
          <TableCell>{t(item.reversed ? "reversed" : "settled")}</TableCell>
          <TableCell><a class="underline" href={listHref + "?id=" + encodeURIComponent(item.id)}
            onClick={(event) => { trigger.current = event.currentTarget; }}>
            {t("open")} {item.id.slice(0, 8)}
          </a></TableCell>
        </TableRow>)}</TableBody>
      </Table>}
      {query.hasNextPage && !query.isError && <Button type="button" variant="outline"
        aria-busy={query.isFetchingNextPage} aria-disabled={query.isFetching}
        onClick={() => { if (!query.isFetching) void query.fetchNextPage(); }}>{t("more")}</Button>}
    </div>
    {detailId && active && <PaymentDetail key={detailId} api={ctx.clientAPI}
      scopeKey={scopeKey} id={detailId} listHref={listHref} t={t}
      canReverse={ctx.session.currentUser()?.effectivePermissions?.includes("finance:reverse_payment")} />}
  </>;
}

export default function PaymentsPanel({ ctx, detailId, active = true }) {
  const translate = useMessages(messages);
  const t = (key, fallback) => translate("finance.payments." + key, {}, fallback);
  const user = ctx.session.currentUser?.();
  const scope = accessScope(ctx);
  if (!scope) return <p role="status" aria-busy="true">{t("loading")}</p>;
  if (!user.effectivePermissions?.includes("finance:read")) return <p role="alert">{t("error403")}</p>;
  const scopeKey = ["finance", "payments", scope.tenantId, scope.userId, scope.companyId];
  // A sessão retorna as empresas financeiras autorizadas, sem distinguir
  // escopo global de restrito. O servidor aplica o recorte em toda consulta.
  return <QueryClientProvider client={getQueryClient()}>
    <PaymentList key={JSON.stringify(scopeKey)} ctx={ctx} scopeKey={scopeKey}
      companyIds={user.financeCompanyIds ?? []} detailId={detailId} active={active} t={t} />
  </QueryClientProvider>;
}
