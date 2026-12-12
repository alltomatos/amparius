// Cache por tenant do client web (ADR 0052, decisão 5; revisão da fatia 3).
//
// Regras que valem para toda query de dado de servidor:
// - a queryKey SEMPRE inclui tenant_id E user_id, porque o usuário troca de
//   empresa sem logout;
// - na troca de empresa e no logout: `await cancelQueries()` ANTES de
//   `clear()`. No @tanstack/query-core 5.108.4 o `clear()` já cancela a query
//   em voo, mas o par explícito é contrato entre versões e o teste que detecta
//   vazamento é o controle negativo SEM `clear`;
// - existe UMA instância de QueryClient no processo, criada sob demanda.
//
// Por que sob demanda (fatia 3, gate home-app): o shell autenticado não usa
// hook de query nenhum — só precisa limpar o cache na troca. Criar o
// QueryClient no carregamento do shell custava ~9 KB gzip do home-app. A
// instância continua única; quem consultar servidor usa getQueryClient() e
// monta o provider no próprio chunk do módulo.
import { QueryClient } from "@tanstack/preact-query";

let instance = null;

const defaultOptions = {
  queries: {
    retry: 0,
    staleTime: 30_000,
    refetchOnWindowFocus: false,
  },
};

/** Instância única, criada no primeiro uso. */
export function getQueryClient() {
  if (!instance) instance = new QueryClient({ defaultOptions });
  return instance;
}

/** A instância existente, sem criar uma nova (usado no clear da troca). */
export function peekQueryClient() {
  return instance;
}

/** Só para teste: descarta a instância entre casos. */
export function resetQueryClientForTests() {
  instance = null;
}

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

// Caixa (fatia 5). Três escopos distintos: a página da lista, a reconciliação
// de uma sessão e os movimentos dela. Todos com tenant+user pelo mesmo motivo
// de financeTitlesKey.
export function financeCashSessionsKey({ tenantId, userId, status, pageIndex, pageSize } = {}) {
  requireScope({ tenantId, userId });
  return ["finance", "cash-sessions", tenantId, userId, status, pageIndex, pageSize];
}

export function financeCashSessionKey({ tenantId, userId, sessionId } = {}) {
  requireScope({ tenantId, userId });
  return ["finance", "cash-session", tenantId, userId, sessionId];
}

export function financeCashMovementsKey({ tenantId, userId, sessionId } = {}) {
  requireScope({ tenantId, userId });
  return ["finance", "cash-movements", tenantId, userId, sessionId];
}

// Pedido de aprovação vinculado a uma sessão de caixa. Mesmo escopo
// tenant+user: o desfecho (pendente/aprovado/rejeitado) é lido por id.
export function financeCashApprovalKey({ tenantId, userId, approvalId } = {}) {
  requireScope({ tenantId, userId });
  return ["finance", "cash-approval", tenantId, userId, approvalId];
}

/**
 * Cancela o que está em voo e limpa o cache. Ordem é contrato.
 * Sem cliente explícito, usa a instância existente — e não cria uma à toa: se
 * nada consultou o servidor ainda, não há cache para limpar.
 */
export async function clearTenantCache(client) {
  const target = client || peekQueryClient();
  if (!target) return;
  await target.cancelQueries();
  target.clear();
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
