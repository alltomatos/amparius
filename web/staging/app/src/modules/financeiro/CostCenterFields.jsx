import { useInfiniteQuery } from "@tanstack/preact-query";
import { Button } from "../../components/ui/button.jsx";
import { accessScope } from "../configuracoes/access-api.js";
import messages from "../../locales/finance.pt-BR.json";

export const centerText = (key) => messages["finance.costCenter." + key];

export function CostCenterFields({ ctx, companyId, value, currentLabel, onChange }) {
  const scope = accessScope(ctx);
  const enabled = Boolean(scope && companyId && ctx.clientAPI.listCostCenters &&
    ctx.session.currentUser()?.effectivePermissions?.includes("finance:read"));
  const query = useInfiniteQuery({
    queryKey: ["finance", "cost-centers", scope?.tenantId, scope?.userId, scope?.companyId, companyId],
    enabled,
    retry: false,
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) => ctx.clientAPI.listCostCenters({
      company_id: companyId, status: "active", limit: 100, offset: pageParam,
    }, signal),
    getNextPageParam: (page) => page.next_offset ?? undefined,
  });
  const options = (query.data?.pages.flatMap((page) => page.items) || [])
    .filter((item) => item.company_id === companyId && item.status === "active");
  const error = query.error?.status;
  return <div class="grid gap-2">
    <label class="grid gap-1">{centerText("label")}
      <select name="costCenter" class="rounded-md border bg-background p-2" value={value}
        disabled={!enabled || query.isPending || (query.isError && !query.data)}
        onChange={(event) => {
          const id = event.currentTarget.value;
          onChange(id, options.find((item) => item.id === id)?.name);
        }}>
        <option value="">{centerText("emptyOption")}</option>
        {value && !options.some((item) => item.id === value) &&
          <option value={value} disabled>{currentLabel || centerText("missing")}</option>}
        {options.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}
      </select>
    </label>
    {enabled && query.isPending && <p role="status">{centerText("loading")}</p>}
    {(!enabled || query.isError) && <p role="alert">{centerText(!enabled || error === 403
      ? "denied" : error === 404 ? "missing" : "loadError")}</p>}
    {(query.hasNextPage || (query.isError && error !== 403 && error !== 404)) &&
      <Button type="button" variant="outline" disabled={query.isFetching}
        onClick={() => query.hasNextPage ? query.fetchNextPage() : query.refetch()}>
        {centerText(query.isError ? "retry" : "more")}
      </Button>}
  </div>;
}
