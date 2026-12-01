// Cache por tenant do client web (ADR 0052, decisão 5).
//
// Regras que valem para toda query de dado de servidor:
// - a queryKey SEMPRE inclui tenant_id E user_id, porque o usuário troca de
//   empresa sem logout;
// - na troca de empresa e no logout: `await cancelQueries()` ANTES de
//   `clear()`. No @tanstack/query-core 5.108.4 o `clear()` já cancela a query
//   em voo, mas o par explícito é contrato entre versões e o teste que detecta
//   vazamento é o controle negativo SEM `clear`;
// - existe UMA instância de QueryClient no processo (exportada abaixo).
import { QueryClient } from "@tanstack/preact-query";

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 0,
      staleTime: 30_000,
      refetchOnWindowFocus: false,
    },
  },
});

function requireScope({ tenantId, userId } = {}) {
  if (!tenantId) throw new Error("queryKey sem tenant_id: cache cruzaria empresas.");
  if (!userId) throw new Error("queryKey sem user_id: cache cruzaria usuários.");
}

/**
 * queryKey com escopo obrigatório. `scope` é o nome estável da consulta
 * (ex.: "finance.titles"); `filters` entra como último elemento.
 */
export function scopedQueryKey(scope, { tenantId, userId, ...filters } = {}) {
  requireScope({ tenantId, userId });
  return [scope, tenantId, userId, filters];
}

export function financeTitlesKey({ tenantId, userId, direction, status, pageIndex, pageSize } = {}) {
  requireScope({ tenantId, userId });
  return ["finance", "titles", tenantId, userId, direction, status, pageIndex, pageSize];
}

/** Cancela o que está em voo e limpa o cache. Ordem é contrato. */
export async function clearTenantCache(client = queryClient) {
  await client.cancelQueries();
  client.clear();
}

/** Troca de empresa: cancelar em voo, limpar cache, só então montar a nova tela. */
export async function switchTenant(client, applyNewTenant = () => {}) {
  await clearTenantCache(client);
  applyNewTenant();
}

/**
 * Versão ERRADA, usada só no controle negativo do teste: troca a tela sem
 * mexer no cache. O tenant anterior continua no cache e o caso (b) falha — é
 * isso que prova que o teste detecta o vazamento.
 */
export async function switchTenantWithoutClear(client, applyNewTenant = () => {}) {
  applyNewTenant();
}
