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
import { useState } from "preact/hooks";
import { useQuery } from "@tanstack/preact-query";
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
const createColumns = (t, linkDetails) => helper.columns([
  helper.accessor("due_date", {
    header: t("finance.titles.due_date"),
    cell: (ctx) => <span class="tabular-nums">{formatDueDate(ctx.getValue())}</span>,
  }),
  helper.accessor("description", {
    header: t("finance.titles.description"),
    cell: (ctx) => (
      <span class="block max-w-[22rem] truncate" title={ctx.getValue() || ""}>
        {linkDetails ? (
          <a class="underline" href={`#/m/financeiro/parcelas?id=${encodeURIComponent(ctx.row.original.id)}`}>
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

/**
 * @param tenantId id da empresa ativa (escopo obrigatório da queryKey).
 * @param userId id do usuário logado (escopo obrigatório da queryKey).
 * @param api clientAPI (listTitles).
 * @param direction/status filtros; "all" em status desliga o filtro.
 */
export function TitlesTable({ tenantId, userId, api, direction, linkDetails, status = "all" }) {
  const t = useMessages(messages);
  const columns = createColumns(t, linkDetails);
  const pageSizeDefault = 10;
  // Escopo = empresa + usuário + filtros. A tabela não remonta na troca de
  // empresa; sem escopar pageIndex/cursors, a página 2 da empresa B saía com o
  // cursor da A (servidor filtra por tenant, mas a página vinha errada/vazia).
  const scopeKey = `${tenantId || ""}|${userId || ""}|${direction || ""}|${status}`;
  const freshPager = (scope) => ({ scope, pageIndex: 0, pageSize: pageSizeDefault, cursors: [null] });

  const [pager, setPager] = useState(() => freshPager(scopeKey));
  // Derivado (não "setState no render") para que a primeira requisição do
  // escopo novo já saia sem cursor do escopo anterior.
  const active = pager.scope === scopeKey ? pager : freshPager(scopeKey);
  const pageIndex = active.pageIndex;
  const pageSize = active.pageSize;
  const cursor = active.cursors[pageIndex] ?? null;

  const query = useQuery({
    queryKey: financeTitlesKey({
      tenantId,
      userId,
      direction: direction || "all",
      status,
      pageIndex,
      pageSize,
    }),
    queryFn: () =>
      api.listTitles({
        direction: direction || undefined,
        status: status === "all" ? undefined : status,
        cursor,
        limit: pageSize,
      }),
  });

  const rows = query.data?.items ?? EMPTY;
  const nextCursor = query.data?.nextCursor ?? null;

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
      <div class="overflow-hidden rounded-lg border">
        <Table aria-label={t("finance.titles.list")}>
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
                    <span class="text-muted-foreground">{t("finance.titles.error")}</span>
                    <Button type="button" variant="outline" size="sm" onClick={() => query.refetch()}>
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
            {!query.isPending &&
              !query.isError &&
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

      <div class="flex flex-wrap items-center justify-between gap-3 text-sm text-muted-foreground">
        <span>
          {t("finance.titles.page")} {pageIndex + 1}
          {query.isFetching && !query.isPending ? " · atualizando…" : ""}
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
      </div>
    </div>
  );
}
