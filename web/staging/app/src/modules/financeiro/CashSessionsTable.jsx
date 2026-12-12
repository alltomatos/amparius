// Lista de sessões de caixa (Financeiro, fatia 5). Mesmo padrão da tabela de
// títulos: shadcn Table + TanStack Table (adapter oficial @tanstack/preact-table)
// + TanStack Query, paginação por cursor do servidor.
//
// Sem `keepPreviousData` de propósito: trocar de empresa não pode reaproveitar
// as linhas do tenant anterior nem por um frame (ADR 0052, decisão 5). O custo
// é o esqueleto a cada página; o benefício é que dado de outra empresa nunca
// aparece na tela.
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
import { useState } from "preact/hooks";
import { useQuery } from "@tanstack/preact-query";
import { createColumnHelper, rowPaginationFeature, tableFeatures, useTable } from "@tanstack/preact-table";

import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { Icon } from "../../components/icon.jsx";
import { SESSION_STATUS_VARIANT, cashOperatorName, sessionStatusLabel } from "./cash.js";
import { DifferenceCell } from "./CashDifference.jsx";
import { formatCents, formatDateTime } from "./format.js";
import { financeCashSessionsKey } from "../../tenant/query.js";

const features = tableFeatures({ rowPaginationFeature });

const helper = createColumnHelper();
const createColumns = (t) => helper.columns([
  helper.accessor("openedAt", {
    header: t("finance.sessions.open_date"),
    cell: (ctx) => <span class="tabular-nums">{formatDateTime(ctx.getValue())}</span>,
  }),
  helper.accessor("closedAt", {
    header: t("finance.sessions.close_date"),
    cell: (ctx) => <span class="tabular-nums">{formatDateTime(ctx.getValue())}</span>,
  }),
  helper.accessor("openedByName", {
    header: t("finance.sessions.operator"),
    cell: (ctx) => cashOperatorName(ctx.getValue(), t),
  }),
  helper.accessor("openingAmountCents", {
    header: t("finance.sessions.opening"),
    meta: { align: "right" },
    cell: (ctx) => <span class="tabular-nums">{formatCents(ctx.getValue())}</span>,
  }),
  helper.accessor("expectedAmountCents", {
    header: t("finance.sessions.expected"),
    meta: { align: "right" },
    cell: (ctx) => <span class="tabular-nums">{formatCents(ctx.getValue())}</span>,
  }),
  helper.accessor("countedAmountCents", {
    header: t("finance.sessions.counted"),
    meta: { align: "right" },
    cell: (ctx) => <span class="tabular-nums">{formatCents(ctx.getValue())}</span>,
  }),
  helper.accessor("differenceAmountCents", {
    header: t("finance.sessions.difference"),
    meta: { align: "right" },
    cell: (ctx) => <DifferenceCell value={ctx.getValue()} />,
  }),
  helper.accessor("status", {
    header: t("finance.sessions.status"),
    cell: (ctx) => (
      <div class="flex flex-wrap items-center gap-1">
        <Badge variant={SESSION_STATUS_VARIANT[ctx.getValue()] || "outline"}>
          {sessionStatusLabel(ctx.getValue(), t)}
        </Badge>
        {ctx.row.original.requiresApproval ? (
          <Badge variant="outline">{t("finance.sessions.approval")}</Badge>
        ) : null}
      </div>
    ),
  }),
]);

const EMPTY = [];

/**
 * @param tenantId id da empresa ativa (escopo obrigatório da queryKey).
 * @param userId id do usuário logado (escopo obrigatório da queryKey).
 * @param api clientAPI (listCashSessions).
 * @param status "all" | "open" | "closed".
 * @param onStatusChange troca o filtro (o pai controla, para "ver abertas" no 409).
 * @param selectedId sessão cujo detalhe está aberto.
 * @param onSelect abre o detalhe de uma sessão.
 */
export function CashSessionsTable({
  tenantId,
  userId,
  api,
  status = "all",
  onStatusChange,
  selectedId,
  onSelect,
}) {
  const t = useMessages(messages);
  const columns = createColumns(t);
  const pageSizeDefault = 10;
  // Escopo da paginação = empresa + usuário + filtro. O módulo NÃO remonta na
  // troca de empresa, então guardar só pageIndex/cursors deixava o request da
  // empresa B sair com o cursor da A (a página voltava errada/vazia).
  const scopeKey = `${tenantId || ""}|${userId || ""}|${status}`;
  const freshPager = (scope) => ({ scope, pageIndex: 0, pageSize: pageSizeDefault, cursors: [null] });

  const [pager, setPager] = useState(() => freshPager(scopeKey));
  // Derivar em vez de "setState no render": NENHUMA requisição pode sair com o
  // cursor do escopo anterior, nem a primeira do escopo novo.
  const active = pager.scope === scopeKey ? pager : freshPager(scopeKey);
  const pageIndex = active.pageIndex;
  const pageSize = active.pageSize;
  const cursor = active.cursors[pageIndex] ?? null;

  const query = useQuery({
    queryKey: financeCashSessionsKey({
      tenantId,
      userId,
      status,
      pageIndex,
      pageSize,
    }),
    queryFn: () =>
      api.listCashSessions({
        status: status === "all" ? undefined : status,
        cursor,
        limit: pageSize,
      }),
  });

  const rows = query.data?.items ?? EMPTY;
  const nextCursor = query.data?.nextCursor ?? null;

  const actionColumn = helper.display({
    id: "actions",
    header: t("finance.sessions.detail"),
    cell: (ctx) => (
      <Button
        type="button"
        variant={ctx.row.original.id === selectedId ? "secondary" : "outline"}
        size="sm"
        aria-label={t("finance.sessions.view_detail", { date: formatDateTime(ctx.row.original.openedAt) })}
        onClick={() => onSelect(ctx.row.original.id)}
      >
        {t("finance.sessions.detail")}
      </Button>
    ),
  });

  const table = useTable({
    features,
    columns: [...columns, actionColumn],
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
      <div role="group" aria-label={t("finance.sessions.filter")} class="flex flex-wrap items-center gap-2">
        <span class="text-sm text-muted-foreground">{t("finance.sessions.status_label")}</span>
        {["all", "open", "closed"].map((filter) => (
          <Button
            key={filter}
            type="button"
            variant={status === filter ? "secondary" : "ghost"}
            size="sm"
            aria-pressed={status === filter ? "true" : "false"}
            onClick={() => onStatusChange && onStatusChange(filter)}
          >
            {t("finance.sessions." + filter)}
          </Button>
        ))}
      </div>

      <div class="overflow-hidden rounded-lg border">
        <Table aria-label={t("finance.sessions.list")}>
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
                  <TableCell colSpan={columns.length + 1}>
                    <div class="h-6 w-full animate-pulse rounded bg-muted" />
                  </TableCell>
                </TableRow>
              ))}
            {!query.isPending && query.isError && (
              <TableRow>
                <TableCell colSpan={columns.length + 1}>
                  <div role="alert" class="flex items-center justify-between gap-3 py-6 text-sm">
                    <span class="text-muted-foreground">{t("finance.sessions.error")}</span>
                    <Button type="button" variant="outline" size="sm" onClick={() => query.refetch()}>
                      {t("finance.sessions.retry")}
                    </Button>
                  </div>
                </TableCell>
              </TableRow>
            )}
            {!query.isPending && !query.isError && rows.length === 0 && (
              <TableRow>
                <TableCell colSpan={columns.length + 1} class="py-10 text-center text-sm text-muted-foreground" role="status">
                  {t("finance.sessions.empty")}
                </TableCell>
              </TableRow>
            )}
            {!query.isPending &&
              !query.isError &&
              table.getRowModel().rows.map((row) => (
                <TableRow
                  key={row.id}
                  tabIndex={0}
                  class={row.original.id === selectedId ? "bg-muted/50" : undefined}
                  aria-label={t("finance.sessions.row", {
                    date: formatDateTime(row.original.openedAt),
                    status: sessionStatusLabel(row.original.status, t),
                  })}
                >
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
          {t("finance.sessions.page")} {pageIndex + 1}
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
            {t("finance.sessions.previous")}
          </Button>
          <Button type="button" variant="outline" size="sm" disabled={!nextCursor} onClick={() => table.nextPage()}>
            {t("finance.sessions.next")}
            <Icon name="chevron-right" />
          </Button>
        </div>
      </div>
    </div>
  );
}
