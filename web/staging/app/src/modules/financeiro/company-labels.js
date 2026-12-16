import { useQuery } from "@tanstack/preact-query";
import { accessScope } from "../configuracoes/access-api.js";

// Resolve o rótulo das empresas do escopo financeiro sem trocar o valor do
// filtro (o UUID continua sendo enviado como company_id). GET /v1/companies
// exige context:read; sem permissão ou em falha, o chamador cai no id.
export function useCompanyLabel(ctx, { active = true } = {}) {
  const scope = accessScope(ctx);
  const api = ctx.clientAPI;
  const canRead = Boolean(ctx.session.currentUser?.()?.effectivePermissions?.includes("context:read"));
  const query = useQuery({
    queryKey: ["finance", "company-labels", scope?.tenantId, scope?.userId, scope?.companyId],
    enabled: Boolean(active && scope && api.listCompanies && canRead),
    queryFn: async () => {
      const items = [];
      let cursor;
      do {
        const page = await api.listCompanies({ cursor });
        items.push(...(page.items || []));
        cursor = page.nextCursor;
      } while (cursor);
      return items;
    },
  });
  return (id) => {
    const entry = query.data?.find((item) => item.id === id);
    if (!entry) return id;
    return [entry.legalName, entry.cnpj].filter(Boolean).join(" · ") || id;
  };
}
