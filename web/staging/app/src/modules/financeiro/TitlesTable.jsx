// Tabela de títulos do Financeiro (CW-03 §5, Fatia 4): shadcn Table +
// TanStack Table (adapter oficial @tanstack/preact-table) + TanStack Query
// (adapter oficial @tanstack/preact-query), paginação por cursor do servidor.
// Referência: D:\dev\amparius-spike\src\screens\titles-panel.jsx.
//
// A queryKey leva tenant_id E user_id (financeTitlesKey, ADR 0052 decisão 5):
// trocar de empresa sem logout não pode herdar nem repopular cache do tenant
// anterior. A troca em si é tratada fora deste componente, no ponto único
// de cancelQueries+clear (src/tenant/switch-company.js).
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
import payableMessages from "../../locales/finance-payable.pt-BR.json";
import { useCategoryText } from "./categories.js";
import { useState } from "preact/hooks";
import { useInfiniteQuery, useQuery } from "@tanstack/preact-query";
import { createColumnHelper, rowPaginationFeature, tableFeatures, useTable } from "@tanstack/preact-table";

import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { Icon } from "../../components/icon.jsx";
import { formatCents, formatDueDate } from "./format.js";
import { financeTitlesKey } from "../../tenant/query.js";

const features = tableFeatures({ rowPaginationFeature });

const statusLabels = (t) => ({
  open: t("finance.titles.open"),
  partially_paid: t("finance.titles.partial"),
  paid: t("finance.titles.paid"),
  cancelled: t("finance.titles.cancelled"),
});
const STATUS_VARIANT = {
  open: "secondary",
  partially_paid: "outline",
  paid: "default",
  cancelled: "destructive",
};

const helper = createColumnHelper();
const createColumns = (t, linkDetails, listHref, categoryLabel) => helper.columns([
  ...(categoryLabel ? [helper.accessor("category_name", { header: categoryLabel, cell: (ctx) => ctx.getValue() || "\u2014" })] : []),
  helper.accessor("due_date", {
    header: t("finance.titles.due_date"),
    cell: (ctx) => <span class="tabular-nums">{formatDueDate(ctx.getValue())}</span>,
  }),
  helper.accessor("description", {
    header: t("finance.titles.description"),
    cell: (ctx) => (
      <span class="block max-w-[22rem] truncate" title={ctx.getValue() || ""}>
        {linkDetails ? (
          <a class="underline" href={`${listHref}?id=${encodeURIComponent(ctx.row.original.id)}`}>
            {ctx.getValue() || t("finance.titles.row", { id: ctx.row.original.id.slice(0, 8) })}
          </a>
        ) : ctx.getValue() || "—"}
      </span>
    ),
  }),
  // Contrato atual (internal/modules/finance/http.go, titleResponse) só
  // devolve party_id, nunca party_name — resolução de nome é demanda de
  // backend (encaminhada ao Engenheiro Go), não inventamos o campo aqui.
  helper.accessor("party_name", {
    header: t("finance.titles.counterparty"),
    cell: (ctx) => ctx.getValue() || t("finance.titles.counterparty_unknown"),
  }),
  helper.accessor("status", {
    header: t("finance.titles.status"),
    cell: (ctx) => (
      <Badge variant={STATUS_VARIANT[ctx.getValue()] || "outline"}>
        {statusLabels(t)[ctx.getValue()] || ctx.getValue()}
      </Badge>
    ),
  }),
  helper.accessor("amount_cents", {
    header: t("finance.titles.amount"),
    meta: { align: "right" },
    cell: (ctx) => <span class="tabular-nums font-medium">{formatCents(ctx.getValue())}</span>,
  }),
]);

const EMPTY = [];
const titleMessages = { ...messages, ...payableMessages };

/**
 * @param tenantId id da empresa ativa (escopo obrigatório da queryKey).
 * @param userId id do usuário logado (escopo obrigatório da queryKey).
 * @param api clientAPI (listTitles).
 * @param direction/status filtros; "all" em status desliga o filtro.
 */
export function TitlesTable({ tenantId, userId, api, direction, linkDetails, status = "all", companyId,
  listHref = "#/m/financeiro/parcelas", paused = false }) {
  const t = useMessages(titleMessages);
  const payable = direction === "payable";
  const receivable = direction === "receivable";
  const hasFilters = payable || receivable;
  const [filters, setFilters] = useState({ situation: status, dueFrom: "", dueTo: "" });
  const { situation, dueFrom, dueTo } = filters;
  const selectedStatus = hasFilters ? situation : status;
  const invalidDates = Boolean(dueFrom && dueTo && dueFrom > dueTo);
  const categoryText = useCategoryText();
  const [showCategory, setShowCategory] = useState(true);
  const columns = createColumns(t, linkDetails, listHref, showCategory && categoryText("category"));
  const pageSizeDefault = 10;
  // Escopo = empresa + usuário + filtros. A tabela não remonta na troca de
  // empresa; sem escopar pageIndex/cursors, a página 2 da empresa B saía com o
  // cursor da A (servidor filtra por tenant, mas a página vinha errada/vazia).
  const scopeKey = JSON.stringify([tenantId, companyId, userId, direction, selectedStatus, dueFrom, dueTo]);
  const freshPager = (scope) => ({ scope, pageIndex: 0, pageSize: pageSizeDefault, cursors: [null] });

  const [pager, setPager] = useState(() => freshPager(scopeKey));
  // Derivado (não "setState no render") para que a primeira requisição do
  // escopo novo já saia sem cursor do escopo anterior.
  const active = pager.scope === scopeKey ? pager : freshPager(scopeKey);
  const pageIndex = active.pageIndex;
  const pageSize = active.pageSize;
  const cursor = active.cursors[pageIndex] ?? null;

  function filter(field, value) {
    setFilters((current) => ({ ...current, [field]: value }));
    setPager(freshPager(null));
  }

  const page = useQuery({
    enabled: !receivable && !paused && !invalidDates,
    queryKey: [...financeTitlesKey({
      tenantId,
      userId,
      direction: direction || "all",
      status: selectedStatus,
      pageIndex,
      pageSize,
    }), ...(payable ? [companyId, dueFrom, dueTo, cursor] : [])],
    queryFn: () =>
      api.listTitles({
        direction: direction || undefined,
        status: selectedStatus === "all" ? undefined : selectedStatus,
        ...(payable ? { dueFrom: dueFrom || undefined, dueTo: dueTo || undefined } : {}),
        cursor,
        limit: pageSize,
      }),
  });

  const allPages = useInfiniteQuery({
    enabled: receivable && !paused && !invalidDates,
    queryKey: ["finance", "titles", tenantId, userId, direction, companyId, selectedStatus, dueFrom, dueTo, "pages"],
    initialPageParam: null,
    queryFn: ({ pageParam }) => api.listTitles({
      direction,
      status: selectedStatus === "all" ? undefined : selectedStatus,
      dueFrom: dueFrom || undefined,
      dueTo: dueTo || undefined,
      cursor: pageParam,
      limit: pageSizeDefault,
    }),
    getNextPageParam: (lastPage) => lastPage.nextCursor || undefined,
  });
  const query = receivable ? allPages : page;
  const rows = receivable
    ? allPages.data?.pages.flatMap((item) => item.items) ?? EMPTY
    : page.data?.items ?? EMPTY;
  const nextCursor = page.data?.nextCursor ?? null;
  const accessDenied = query.error?.status === 403;
  const showRows = !accessDenied && !query.isPending && (!query.isError || (receivable && rows.length > 0));

  const table = useTable({
    features,
    columns,
    data: rows,
    manualPagination: true,
    pageCount: pageIndex + (nextCursor ? 2 : 1),
    state: { pagination: { pageIndex, pageSize } },
    onPaginationChange: (updater) => {
      setPager((previous) => {
        const base = previous.scope === scopeKey ? previous : freshPager(scopeKey);
        const next =
          typeof updater === "function" ? updater({ pageIndex: base.pageIndex, pageSize: base.pageSize }) : updater;
        const cursors = [...base.cursors];
        if (next.pageIndex > base.pageIndex && nextCursor) cursors[next.pageIndex] = nextCursor;
        return { scope: scopeKey, pageIndex: next.pageIndex, pageSize: next.pageSize, cursors };
      });
    },
  });

  const headers = table.getHeaderGroups();

  return (
    <div class="grid min-w-0 gap-3">
      {hasFilters && <div class="flex flex-wrap items-end gap-3">
        <label class="grid gap-1 text-sm">
          {t("finance.titles.status")}
          <select class="rounded-md border bg-background px-2 py-1" value={situation}
            onChange={(event) => filter("situation", event.currentTarget.value)}>
            <option value="all">{t("finance.payable.all")}</option>
            {Object.entries(statusLabels(t)).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
          </select>
        </label>
        {["dueFrom", "dueTo"].map((field) => (
          <label key={field} class="grid gap-1 text-sm">
            {t("finance.payable." + field)}
            <input class="rounded-md border bg-background px-2 py-1" type="date" value={filters[field]}
              aria-invalid={invalidDates || undefined}
              onInput={(event) => filter(field, event.currentTarget.value)} />
          </label>
        ))}
      </div>}
      <label class="flex min-h-9 items-center gap-2"><input type="checkbox" checked={showCategory}
        onChange={(event) => setShowCategory(event.currentTarget.checked)} />{categoryText("category")}</label>
      {invalidDates ? <p role="alert">{t("finance.payable.invalid_dates")}</p> : <>
        <div class="overflow-hidden rounded-lg border">
          <Table aria-label={t(receivable ? "finance.tabs.contas_a_receber" : payable ? "finance.tabs.contas_a_pagar" : "finance.titles.list")} aria-busy={query.isPending}>
            <TableHeader>
              {headers.map((group) => (
                <TableRow key={group.id}>
                  {group.headers.map((header) => (
                    <TableHead
                      key={header.id}
                      class={header.column.columnDef.meta?.align === "right" ? "text-right" : undefined}
                    >
                      <table.FlexRender header={header} />
                    </TableHead>
                  ))}
                </TableRow>
              ))}
            </TableHeader>
            <TableBody>
              {query.isPending &&
                Array.from({ length: 4 }, (_, i) => (
                  <TableRow key={`skeleton-${i}`} aria-hidden="true">
                    <TableCell colSpan={columns.length}>
                      <div class="h-6 w-full animate-pulse rounded bg-muted" />
                    </TableCell>
                  </TableRow>
                ))}
              {!query.isPending && query.isError && (
                <TableRow>
                  <TableCell colSpan={columns.length}>
                    <div role="alert" class="flex items-center justify-between gap-3 py-6 text-sm">
                      <span class="text-muted-foreground">{t(accessDenied ? "finance.receivable.scope_denied"
                        : receivable && query.error?.status === 404 ? "finance.receivable.missing" : "finance.titles.error")}</span>
                      <Button type="button" variant="outline" size="sm" onClick={() => allPages.isFetchNextPageError ? allPages.fetchNextPage() : query.refetch()}>
                        {t("finance.titles.retry")}
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              )}
              {!query.isPending && !query.isError && rows.length === 0 && (
                <TableRow>
                  <TableCell colSpan={columns.length} class="py-10 text-center text-sm text-muted-foreground" role="status">
                    {t("finance.titles.empty")}
                  </TableCell>
                </TableRow>
              )}
              {showRows &&
                table.getRowModel().rows.map((row) => (
                  <TableRow key={row.id} tabIndex={0} aria-label={row.original.description || t("finance.titles.row", { id: row.original.id })}>
                    {row.getAllCells().map((cell) => (
                      <TableCell
                        key={cell.id}
                        class={cell.column.columnDef.meta?.align === "right" ? "text-right" : undefined}
                      >
                        <table.FlexRender cell={cell} />
                      </TableCell>
                    ))}
                  </TableRow>
                ))}
            </TableBody>
          </Table>
        </div>

        {!accessDenied && (receivable ? allPages.hasNextPage && (
          <Button type="button" variant="outline" disabled={allPages.isFetching}
            onClick={() => allPages.fetchNextPage()}>
            {t(allPages.isFetchingNextPage ? "finance.titles.refreshing" : "finance.receivable.more")}
          </Button>
        ) : <div class="flex flex-wrap items-center justify-between gap-3 text-sm text-muted-foreground">
          <span>
            {t("finance.titles.page")} {pageIndex + 1}
            {payable && query.isSuccess && <> · {t("finance.payable.page_total", {
              total: formatCents(rows.reduce((sum, row) => sum + BigInt(row.amount_cents), 0n)),
            })}</>}
            {query.isFetching && !query.isPending ? ` · ${t("finance.titles.refreshing")}` : ""}
          </span>
          <div class="flex items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={!table.getCanPreviousPage()}
              onClick={() => table.previousPage()}
            >
              <Icon name="chevron-left" />
              {t("finance.titles.previous")}
            </Button>
            <Button type="button" variant="outline" size="sm" disabled={!nextCursor} onClick={() => table.nextPage()}>
              {t("finance.titles.next")}
              <Icon name="chevron-right" />
            </Button>
          </div>
        </div>)}
      </>}
    </div>
  );
}
