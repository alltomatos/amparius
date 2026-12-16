import { useInfiniteQuery } from "@tanstack/preact-query";
import { useEffect, useState } from "preact/hooks";
import { Input } from "../../components/ui/input.jsx";
import { Button } from "../../components/ui/button.jsx";
import { accessScope } from "../configuracoes/access-api.js";
import { useCategoryText } from "./categories.js";

export function CategoryFields({ ctx, companyId, value, currentLabel, onChange }) {
  const t = useCategoryText();
  const scope = accessScope(ctx);
  const [search, setSearch] = useState("");
  const query = useInfiniteQuery({
    queryKey: ["finance", "categories", scope?.tenantId, scope?.userId, scope?.companyId, companyId, "picker"],
    enabled: Boolean(scope && ctx.clientAPI.listCategories),
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) => ctx.clientAPI.listCategories({
      company_id: companyId, status: "active", offset: pageParam, limit: 100,
    }, signal),
    getNextPageParam: (page) => page.next_offset ?? undefined,
  });
  useEffect(() => {
    if (query.hasNextPage && !query.isFetching && !query.isError) void query.fetchNextPage();
  }, [query.data, query.isFetching, query.isError]);
  const options = (query.data?.pages.flatMap((page) => page.items) || [])
    .filter((item) => item.status === "active" && (!item.company_id || (companyId && item.company_id === companyId)))
    .sort((a, b) => a.display_order - b.display_order || a.name.localeCompare(b.name));
  const ready = query.isSuccess && !query.hasNextPage;
  return <div class="grid gap-2">
    <label class="grid gap-1">{t("find")}<Input value={search} disabled={!ready}
      onInput={(event) => setSearch(event.currentTarget.value)}
      onKeyDown={(event) => { if (event.key === "Enter") event.preventDefault(); }} /></label>
    <label class="grid gap-1">{t("category")}
      <select name="category" class="rounded-md border bg-background p-2" value={value} disabled={!ready}
        onChange={(event) => onChange(event.currentTarget.value, options.find((item) => item.id === event.currentTarget.value)?.name)}>
        <option value="">{t("none")}</option>
        {value && currentLabel && !options.some((item) => item.id === value) &&
          <option value={value} disabled>{currentLabel}</option>}
        {options.filter((item) => item.id === value || item.name.toLocaleLowerCase().includes(search.trim().toLocaleLowerCase()))
          .map((item) => <option key={item.id} value={item.id}>{item.name}{" · "}{t(item.direction_hint)}{!item.company_id && " · " + t("global")}</option>)}
      </select>
    </label>
    {query.isError && <div role="alert">{t("loadError")} <Button type="button" onClick={() =>
      query.hasNextPage ? query.fetchNextPage() : query.refetch()}>{t("retry")}</Button></div>}
  </div>;
}
