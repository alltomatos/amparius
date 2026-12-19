// Leituras de apoio do lote de tesouraria (#277): pontos e sessões, para que a
// tela identifique cada sessão por ponto + data/hora, nunca por UUID. Toda
// chave de consulta leva tenant + usuário + empresa ativa (ADR 0052, dec. 5).
import { useQuery } from "@tanstack/preact-query";
import { sessionLabelParts, candidateSessions, destinationSessions } from "./cash-batch.js";

const PAGE = 100;
const MAX_PAGES = 5;

export function batchKey(scope, ...rest) {
  return ["finance", "cash-batch", scope.tenantId, scope.userId, scope.companyId, ...rest];
}

async function loadSessions(api, status, signal) {
  const items = [];
  let cursor = null;
  for (let page = 0; page < MAX_PAGES; page += 1) {
    const result = await api.listCashSessions({ status, cursor, limit: PAGE });
    items.push(...result.items);
    cursor = result.nextCursor;
    if (!cursor) return { items, truncated: false };
    if (signal?.aborted) break;
  }
  return { items, truncated: true };
}

/** Pontos + sessões da situação pedida, escopados pela empresa ativa. */
export function useCashLookup(ctx, scope, { status, enabled = true }) {
  const api = ctx.clientAPI;
  const points = useQuery({
    queryKey: batchKey(scope, "points"),
    enabled,
    queryFn: ({ signal }) => api.listCashPoints({ signal }),
    retry: false,
  });
  const sessions = useQuery({
    queryKey: batchKey(scope, "sessions", status),
    enabled,
    queryFn: ({ signal }) => loadSessions(api, status, signal),
    retry: false,
  });
  const pointList = points.data || [];
  const pointsById = new Map(pointList.map((point) => [point.id, point]));
  const sessionList = sessions.data?.items || [];
  const sessionsById = new Map(sessionList.map((session) => [session.id, session]));
  return {
    points,
    sessions,
    pending: points.isPending || sessions.isPending,
    error: points.error || sessions.error,
    isError: points.isError || sessions.isError,
    truncated: Boolean(sessions.data?.truncated),
    pointsById,
    sessionsById,
    pointList,
    sessionList,
    labelParts: (sessionId) => sessionLabelParts(sessionsById.get(sessionId), pointsById),
    candidates: () => candidateSessions(sessionList, pointList, scope.companyId),
    destinations: (batch) => destinationSessions(sessionList, pointList, scope.companyId, batch),
    refetch: () => Promise.all([points.refetch(), sessions.refetch()]),
  };
}
