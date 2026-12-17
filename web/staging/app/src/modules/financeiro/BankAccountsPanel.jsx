import { useId, useRef, useState } from "preact/hooks";
import { QueryClientProvider, useInfiniteQuery, useQueryClient } from "@tanstack/preact-query";
import { getQueryClient } from "../../tenant/query.js";
import { accessScope } from "../configuracoes/access-api.js";
import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { useCompanyLabel } from "./company-labels.js";
import BankAccountDialog from "./BankAccountDialog.jsx";
import { formatCents, formatDueDate } from "./format.js";
import { bankAccountKindLabel, useBankAccountOnline, useBankAccountText } from "./bank-accounts.js";

function bankInfo(item, t) {
  const parts = [
    item.bank_code ? `${t("bankCodeShort")} ${item.bank_code}` : null,
    item.branch ? `${t("branchShort")} ${item.branch}` : null,
    item.account_number ? `${t("accountNumberShort")} ${item.account_number}` : null,
  ].filter(Boolean);
  return parts.length ? parts.join(" · ") : "—";
}

function BankAccountsList({ ctx, scope, user, active }) {
  const t = useBankAccountText();
  const online = useBankAccountOnline();
  const client = useQueryClient();
  const api = ctx.clientAPI;
  const canWrite = user.effectivePermissions.includes("finance:write") && typeof api.createBankAccount === "function";
  const companies = [...new Set([scope.companyId, ...(user.financeCompanyIds ?? [])])];
  const [selectedCompany, setSelectedCompany] = useState(scope.companyId);
  const companyId = companies.includes(selectedCompany) ? selectedCompany : scope.companyId;
  const companyLabels = useCompanyLabel(ctx, { active: active && online && companies.length > 1 });
  const isActiveCompany = companyId === scope.companyId;
  const [dialog, setDialog] = useState(null);
  const [feedback, setFeedback] = useState("");
  const sectionRef = useRef(null);
  const titleId = useId();
  const companyHintId = useId();
  const key = [scope.tenantId, scope.userId, scope.companyId];
  const query = useInfiniteQuery({
    queryKey: ["finance", "bank-accounts", ...key, companyId, "list"],
    enabled: online && active,
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) => api.listBankAccounts({
      company_id: companyId, limit: 50, offset: pageParam,
    }, signal),
    getNextPageParam: (page) => page.next_offset ?? undefined,
    retry: false,
  });
  const rows = query.data?.pages.flatMap((page) => page.items) || [];
  const error = query.error;
  const errorCode = error?.code?.split(".").at(-1);
  const limitExceeded = errorCode === "FINANCE_AMOUNT_LIMIT_EXCEEDED";
  const errorMessage = query.isError
    ? limitExceeded ? t("limitExceeded")
      : errorCode === "FINANCE_SCOPE_DENIED" ? t("scopeDenied")
      : error.status === 401 ? t("sessionExpired")
      : error.status === 503 ? t("listUnavailable")
      : error.status === 403 ? t("denied")
        : error.status === 404 ? t("missingCompany")
          : t(query.isFetchNextPageError ? "loadMoreError" : "loadError")
    : "";
  return <div class="grid gap-4">
    <section ref={sectionRef} tabIndex={-1} aria-labelledby={titleId} class="grid gap-3">
      <h2 id={titleId} class="font-semibold">{t("title")}</h2>
      {!online ? <p role="status">{t("offline")}</p> : <>
        <div class="flex flex-wrap items-center gap-3">
          <label class="grid gap-1">{t("company")}
            <select class="rounded-md border bg-background p-2" value={companyId} disabled={Boolean(dialog)}
              onChange={(event) => { setSelectedCompany(event.currentTarget.value); setFeedback(""); }}>
              {companies.map((id) => <option key={id} value={id}>{companyLabels.label(id)}</option>)}
            </select>
          </label>
          <p id={companyHintId} class="text-sm text-muted-foreground">{t(!canWrite ? "readOnly" : isActiveCompany ? "companyHint" : "switchActive")}</p>
          {canWrite && <Button type="button" disabled={!isActiveCompany} aria-describedby={!isActiveCompany ? companyHintId : undefined} onClick={(event) => { setFeedback(""); setDialog({ trigger: event.currentTarget }); }}>
            {t("create")}
          </Button>}
        </div>
        {feedback && <p role="status">{feedback}</p>}
        {query.isError && <p role="alert">{errorMessage}{" "}
          <Button variant="outline" onClick={() => query.isFetchNextPageError ? query.fetchNextPage() : query.refetch()}>
            {t("retry")}
          </Button>
        </p>}
        {query.isSuccess && !rows.length && <p role="status">{t("empty")}</p>}
        {(!limitExceeded && (query.isPending || rows.length > 0)) &&
          <Table aria-label={t("title")} aria-busy={query.isPending}>
            <TableHeader><TableRow>{["name", "kind", "bankInfo", "openingBalance", "openingBalanceAt", "status"].map((label) =>
              <TableHead key={label} scope="col">{t(label)}</TableHead>)}</TableRow></TableHeader>
            <TableBody>{query.isPending ? Array.from({ length: 3 }, (_, index) => <TableRow key={index}>
              <TableCell colSpan={6}><div class="cw-skeleton">{index === 0 && <span class="sr-only">{t("loading")}</span>}</div></TableCell>
            </TableRow>) : rows.map((item) => <TableRow key={item.id}>
              <TableCell>{item.name}</TableCell>
              <TableCell><Badge variant="outline">{bankAccountKindLabel(item, t)}</Badge></TableCell>
              <TableCell>{bankInfo(item, t)}</TableCell>
              <TableCell class="tabular-nums">{formatCents(item.opening_balance_cents)}</TableCell>
              <TableCell>{item.opening_balance_at
                ? formatDueDate(item.opening_balance_at)
                : <span class="text-muted-foreground">{t("missingDate")}</span>}</TableCell>
              <TableCell><Badge variant={item.status === "active" ? "default" : "secondary"}>
                {t(item.status === "active" ? "active" : "inactive")}
              </Badge></TableCell>
            </TableRow>)}</TableBody>
          </Table>}
        {query.hasNextPage && !query.isError && <Button variant="outline" disabled={query.isFetching}
          onClick={() => query.fetchNextPage()}>{t("more")}</Button>}
      </>}
    </section>
    {active && dialog && <BankAccountDialog ctx={ctx} companyId={scope.companyId} trigger={dialog.trigger}
      close={() => setDialog(null)} onSaved={() => {
        setFeedback(t("created"));
        void client.invalidateQueries({ queryKey: ["finance", "bank-accounts"] });
      }} />}
  </div>;
}

export default function BankAccountsPanel({ ctx, active }) {
  const scope = accessScope(ctx);
  const user = ctx.session.currentUser?.();
  const t = useBankAccountText();
  if (!user?.effectivePermissions?.includes("finance:read")) return <p role="alert">{t("denied")}</p>;
  if (!scope) return <p role="status">{t("loading")}</p>;
  return <QueryClientProvider client={getQueryClient()}>
    <BankAccountsList key={JSON.stringify([scope, user.financeCompanyIds])} ctx={ctx} scope={scope} user={user} active={active} />
  </QueryClientProvider>;
}
