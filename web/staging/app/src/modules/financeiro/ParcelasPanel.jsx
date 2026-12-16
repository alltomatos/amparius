import { useCategoryText } from "./categories.js";
import { useRef, useEffect, useState } from "preact/hooks";
import { QueryClientProvider, useInfiniteQuery, useQueryClient } from "@tanstack/preact-query";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { getQueryClient } from "../../tenant/query.js";
import { accessScope } from "../configuracoes/access-api.js";
import { PaymentFeedback } from "./PaymentDetail.jsx";
import { TitleDetail } from "./TitleDetail.jsx";
import { useCompanyLabel } from "./company-labels.js";
import { formatCents, formatDueDate } from "./format.js";

const statuses = { open: "Em aberto", partially_paid: "Parcial", paid: "Paga", cancelled: "Cancelada" };
const directions = { payable: "A pagar", receivable: "A receber" };
const feedback = {
  loading: "Carregando parcelas…",
  offline: "Consulta de parcelas indisponível offline.",
  error: "Não foi possível carregar as parcelas.",
  error401: "Sua sessão expirou.",
  error403: "Você não tem permissão para consultar parcelas.",
  error503: "Consulta de parcelas temporariamente indisponível.",
  retry: "Tentar novamente",
};

function FilterSelect({ name, label, options, all = "Todos", loading = false }) {
  return <label>{label}
    <select name={name} disabled={loading} aria-busy={loading || undefined}
      class="block max-w-full rounded-md border bg-background px-2 py-1">
      {loading ? <option value="">Carregando empresas…</option> : <>
        <option value="">{all}</option>
        {options.map(([value, text]) => <option key={value} value={value}>{text}</option>)}
      </>}
    </select>
  </label>;
}

function InstallmentList({ api, ctx, scopeKey, companies, active, titleId }) {
  const [filters, setFilters] = useState({});
  const [invalid, setInvalid] = useState(false);
  const client = useQueryClient();
  const categoryText = useCategoryText();
  const companyLabels = useCompanyLabel(ctx, { active: active && !titleId });
  const [showCategory, setShowCategory] = useState(true);
  const form = useRef(null);
  const trigger = useRef(null);
  const query = useInfiniteQuery({
    queryKey: [...scopeKey, filters],
    enabled: active && !titleId,
    initialPageParam: null,
    queryFn: ({ pageParam, signal }) => api.listInstallments({ ...filters, cursor: pageParam }, signal),
    getNextPageParam: (page) => page.nextCursor ?? undefined,
    retry: false,
  });

  useEffect(() => {
    if (active && !titleId && trigger.current) {
      (trigger.current.isConnected ? trigger.current : form.current)?.focus();
      trigger.current = null;
    }
  }, [active, titleId]);

  function apply(event) {
    event.preventDefault();
    const next = Object.fromEntries([...new FormData(event.currentTarget)].filter(([, value]) => value));
    const badRange = Boolean(next.due_from && next.due_to && next.due_from > next.due_to);
    setInvalid(badRange);
    if (!badRange && JSON.stringify(next) !== JSON.stringify(filters)) {
      client.removeQueries({ queryKey: [...scopeKey, next], exact: true });
      setFilters(next);
    }
  }

  const items = query.data?.pages.flatMap((page) => page.items) ?? [];
  const retry = () => query.isFetchNextPageError ? query.fetchNextPage() : query.refetch();
  const scopeUnavailable = query.error?.code === "FINANCE_SCOPE_UNAVAILABLE";
  return <div hidden={Boolean(titleId)}>
    <form ref={form} tabIndex={-1} onSubmit={apply} class="mb-3 flex flex-wrap items-end gap-3">
      {[["due_from", "Vencimento da parcela de"], ["due_to", "Vencimento da parcela até"]].map(([name, label]) =>
        <label key={name}>{label}<Input name={name} type="date" aria-invalid={invalid}
          aria-describedby={invalid ? "installments-date-error" : undefined} /></label>)}
      <FilterSelect name="status" label="Situação da parcela" options={Object.entries(statuses)} all="Todas" />
      <FilterSelect name="direction" label="Direção" options={Object.entries(directions)} all="Todas" />
      {companies.length > 0 && <FilterSelect name="company_id" label="Empresa" loading={companyLabels.pending}
        options={companies.map((id) => [id, companyLabels.label(id)])} all="Todas do escopo" />}
      <Button type="submit">Aplicar filtros</Button>
    </form>
    {invalid && <p role="alert" id="installments-date-error">O vencimento inicial deve ser anterior ou igual ao final.</p>}
    <label class="flex min-h-9 items-center gap-2"><input type="checkbox" checked={showCategory}
      onChange={(event) => setShowCategory(event.currentTarget.checked)} />{categoryText("category")}</label>
    <PaymentFeedback query={query} retry={retry} t={(key) => key === "error503" && scopeUnavailable
      ? "Escopo financeiro temporariamente indisponível." : feedback[key]} />
    {query.isSuccess && items.length === 0 && <p role="status">Nenhuma parcela encontrada.</p>}
    {items.length > 0 && (!query.isError ||
      (query.isFetchNextPageError && ![401, 403, 503].includes(query.error?.status))) &&
      <Table aria-label="Parcelas">
        <TableHeader><TableRow>{["Vencimento da parcela", "Situação da parcela", "Direção",
          "Pessoa", "Valor da parcela", "Saldo de principal", "Título", ...(showCategory ? [categoryText("category")] : [])].map((label) =>
          <TableHead key={label} scope="col">{label}</TableHead>)}</TableRow></TableHeader>
        <TableBody>{items.map((item) => <TableRow key={item.id}>
          <TableCell>{formatDueDate(item.due_date)}</TableCell>
          <TableCell>{statuses[item.status] ?? item.status}</TableCell>
          <TableCell>{directions[item.direction] ?? item.direction}</TableCell>
          <TableCell>{item.party_name || "—"}</TableCell>
          <TableCell>{formatCents(item.amount_cents)}</TableCell>
          <TableCell>{formatCents(item.balance_cents)}</TableCell>
          <TableCell><a class="underline" href={"#/m/financeiro/parcelas?id=" + encodeURIComponent(item.title_id)}
            onClick={(event) => { trigger.current = event.currentTarget; }}>
            {item.title_description || "Abrir título"} · Parcela {item.number}
          </a></TableCell>
          {showCategory && <TableCell>{item.category_name || "\u2014"}</TableCell>}
        </TableRow>)}</TableBody>
      </Table>}
    {query.hasNextPage && !query.isError && <Button type="button" variant="outline"
      aria-busy={query.isFetchingNextPage} aria-disabled={query.isFetching}
      onClick={() => { if (!query.isFetching) void query.fetchNextPage(); }}>Carregar mais</Button>}
  </div>;
}

export default function ParcelasPanel({ ctx, titleId, active = true }) {
  const user = ctx.session.currentUser?.();
  const scope = accessScope(ctx);
  if (!scope) return <p role="status" aria-busy="true">{feedback.loading}</p>;
  if (!user.effectivePermissions?.includes("finance:read")) return <p role="alert">{feedback.error403}</p>;
  const companies = [...(user.financeCompanyIds ?? [])].sort();
  const scopeKey = ["finance", "installments", scope.tenantId, scope.userId, scope.companyId, companies];
  return <QueryClientProvider client={getQueryClient()}>
    <InstallmentList key={JSON.stringify(scopeKey)} scopeKey={scopeKey} companies={companies}
      api={ctx.clientAPI} ctx={ctx} titleId={titleId} active={active} />
    {titleId && <TitleDetail key={JSON.stringify([scopeKey, titleId])} user={user} titleId={titleId} ctx={ctx} />}
  </QueryClientProvider>;
}
