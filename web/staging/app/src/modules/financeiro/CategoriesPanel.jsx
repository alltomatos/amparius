import { useState } from "preact/hooks";
import { QueryClientProvider, useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/preact-query";
import { getQueryClient } from "../../tenant/query.js";
import { accessRequest, accessScope } from "../configuracoes/access-api.js";
import { Button } from "../../components/ui/button.jsx";
import { Badge } from "../../components/ui/badge.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { CategoryDialog } from "./CategoryDialog.jsx";
import { useCategoryOnline, useCategoryText } from "./categories.js";

function CategoryList({ ctx, scope, user, active }) {
  const t = useCategoryText();
  const online = useCategoryOnline();
  const client = useQueryClient();
  const api = ctx.clientAPI;
  const write = user.effectivePermissions.includes("finance:write");
  const [inactives, setInactives] = useState(false);
  const [company, setCompany] = useState(scope.companyId || "");
  const [action, setAction] = useState(null);
  const key = [scope.tenantId, scope.userId, scope.companyId];
  const financeScope = useQuery({
    queryKey: ["finance", "category-scope", ...key],
    enabled: online && active && write && user.effectivePermissions.includes("identity.user:read"),
    queryFn: ({ signal }) => accessRequest(ctx, "/users/" + encodeURIComponent(scope.userId) + "/finance-scope", { signal }),
  });
  const global = financeScope.isSuccess && financeScope.data?.scope === "global";
  const companies = useQuery({
    queryKey: ["finance", "category-companies", ...key],
    enabled: online && active && Boolean(api.listCompanies) && user.effectivePermissions.includes("context:read"),
    queryFn: async () => {
      const items = [];
      let cursor;
      do {
        const page = await api.listCompanies({ cursor });
        items.push(...page.items);
        cursor = page.nextCursor;
      } while (cursor);
      return items;
    },
  });
  const allowed = user.financeCompanyIds || [];
  const companyLabel = (id) => {
    const entry = companies.data?.find((item) => item.id === id);
    return entry ? [entry.legalName, entry.cnpj].filter(Boolean).join(" · ") : id;
  };
  const query = useInfiniteQuery({
    queryKey: ["finance", "categories", ...key, company, inactives],
    enabled: online && active,
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) => api.listCategories({
      company_id: company || undefined, status: inactives ? undefined : "active", offset: pageParam, limit: 50,
    }, signal),
    getNextPageParam: (page) => page.next_offset ?? undefined,
  });
  const rows = query.data?.pages.flatMap((page) => page.items) || [];
  const invalidate = () => {
    for (const prefix of [["finance", "categories"], ["finance", "titles"], ["finance", "installments"], ["finance-title-detail"]]) {
      void client.invalidateQueries({ queryKey: prefix });
    }
  };
  const open = (mode, item, event) => setAction({ mode, item, trigger: event.currentTarget });
  const close = () => setAction(null);
  const save = async (data, requestKey) => {
    const { mode, item } = action;
    if (mode === "create") {
      await api.createCategory({
        name: data.name.trim(), direction_hint: data.direction, company_id: data.company || null,
      }, requestKey);
    } else {
      await api.updateCategory(item.id, {
        expected_version: item.version,
        ...(mode === "rename" ? { name: data.name.trim() } : { status: item.status === "active" ? "inactive" : "active" }),
      });
    }
    invalidate();
  };
  return <div class="grid gap-4">
    <section class="grid gap-3">
      <h2 class="font-semibold">{t("categories")}</h2>
      {!online ? <p role="status">{t("offline")}</p> : <>
        <div class="flex flex-wrap items-end gap-3">
          <label class="grid gap-1">{t("company")}
            <select class="rounded-md border bg-background p-2" value={company} onChange={(event) => setCompany(event.currentTarget.value)}>
              <option value="">{t("allCompanies")}</option>
              {[...new Set([scope.companyId, ...allowed].filter(Boolean))].map((id) =>
                <option key={id} value={id}>{companyLabel(id)}</option>)}
            </select>
          </label>
          <label class="flex min-h-9 items-center gap-2"><input type="checkbox" checked={inactives}
            onChange={(event) => setInactives(event.currentTarget.checked)} />{t("showInactive")}</label>
          {write && (allowed.includes(scope.companyId) || global) &&
            <Button type="button" onClick={(event) => open("create", null, event)}>{t("create")}</Button>}
        </div>
        {query.isError && <p role="alert">{t("loadError")} <Button onClick={() =>
          query.isFetchNextPageError ? query.fetchNextPage() : query.refetch()}>{t("retry")}</Button></p>}
        {query.isSuccess && !rows.length && <p role="status">{t("empty")}</p>}
        {(query.isPending || (!query.isError && rows.length > 0)) && <Table aria-label={t("categories")} aria-busy={query.isPending}>
          <TableHeader><TableRow>{["name", "usage", "company", "status", "actions"].map((label) =>
            <TableHead key={label} scope="col">{t(label)}</TableHead>)}</TableRow></TableHeader>
          <TableBody>{query.isPending ? Array.from({ length: 3 }, (_, index) => <TableRow key={index}>
            <TableCell colSpan={5}><div class="cw-skeleton">{index === 0 && <span class="sr-only">{t("loading")}</span>}</div></TableCell>
          </TableRow>) : rows.map((item) => <TableRow key={item.id}>
            <TableCell>{item.name}</TableCell>
            <TableCell><Badge variant="outline">{t(item.direction_hint)}</Badge></TableCell>
            <TableCell><Badge variant="outline">{item.company_id ? companyLabel(item.company_id) : t("global")}</Badge></TableCell>
            <TableCell><Badge variant="outline">{t(item.status)}</Badge></TableCell>
            <TableCell>{write && (item.company_id ? allowed.includes(item.company_id) : global) &&
              <div class="flex flex-wrap gap-2">
                <Button variant="outline" onClick={(event) => open("rename", item, event)}>{t("rename")}</Button>
                <Button variant="outline" onClick={(event) => open(item.status === "active" ? "deactivate" : "reactivate", item, event)}>
                  {t(item.status === "active" ? "deactivate" : "reactivate")}
                </Button>
              </div>}</TableCell>
          </TableRow>)}</TableBody>
        </Table>}
        {query.hasNextPage && !query.isError && <Button variant="outline" disabled={query.isFetching}
          onClick={() => query.fetchNextPage()}>{t("more")}</Button>}
      </>}
    </section>
    <section class="rounded-md border bg-muted p-4 text-muted-foreground">
      <h2 class="font-semibold">{t("accounting")}</h2><p>{t("accountingPending")}</p>
    </section>
    {active && action && <CategoryDialog title={t(action.mode)} trigger={action.trigger} close={close} save={save}
      onConflict={invalidate} disabled={!online || !write || (action.item && !action.item.company_id && !global)}
      description={action.mode === "deactivate" || action.mode === "reactivate"
        ? t(action.mode) + " “" + action.item.name + "”? " + t("keepTitles") : t("form")}>
      {["create", "rename"].includes(action.mode) && <label class="grid gap-1">{t("name")}
        <Input required maxLength={80} name="name" defaultValue={action.item?.name || ""} />
      </label>}
      {action.mode === "create" && <>
        <label class="grid gap-1">{t("usage")}<select class="rounded-md border bg-background p-2" name="direction">
          {["both", "payable", "receivable"].map((use) => <option key={use} value={use}>{t(use)}</option>)}
        </select></label>
        <label class="grid gap-1">{t("company")}<select class="rounded-md border bg-background p-2" name="company">
          {allowed.includes(scope.companyId) && <option value={scope.companyId}>{t("thisCompany")}</option>}
          {global && <option value="">{t("tenant")}</option>}
        </select></label>
      </>}
      {action.mode === "rename" && <p>{t(action.item.direction_hint)} · {action.item.company_id ? companyLabel(action.item.company_id) : t("global")}</p>}
    </CategoryDialog>}
  </div>;
}

export default function CategoriesPanel({ ctx, active }) {
  const scope = accessScope(ctx);
  const user = ctx.session.currentUser?.();
  const t = useCategoryText();
  if (!scope || !user.effectivePermissions?.includes("finance:read")) return <p role="alert">{t("denied")}</p>;
  return <QueryClientProvider client={getQueryClient()}>
    <CategoryList key={JSON.stringify(scope)} ctx={ctx} scope={scope} user={user} active={active} />
  </QueryClientProvider>;
}
