// Leituras de apoio do lote de tesouraria (#277): pontos e sessões, para que a
// tela identifique cada sessão por ponto + data/hora, nunca por UUID. Toda
// chave de consulta leva tenant + usuário + empresa ativa (ADR 0052, dec. 5).
import { useEffect, useRef, useState } from "preact/hooks";
import { useQueries, useQuery } from "@tanstack/preact-query";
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
    const result = await api.listCashSessions({ status, cursor, limit: PAGE, signal });
    items.push(...result.items);
    cursor = result.nextCursor;
    if (!cursor) return { items, truncated: false };
    if (signal?.aborted) break;
  }
  return { items, truncated: true };
}

/** Pontos + sessões da situação pedida, escopados pela empresa ativa. */
export function useCashLookup(ctx, scope, { status, enabled = true, fresh = false }) {
  const api = ctx.clientAPI;
  const points = useQuery({
    queryKey: batchKey(scope, "points"),
    enabled,
    refetchOnMount: fresh ? "always" : undefined,
    queryFn: ({ signal }) => api.listCashPoints({ signal }),
    retry: false,
  });
  const sessions = useQuery({
    queryKey: batchKey(scope, "sessions", status),
    enabled,
    refetchOnMount: fresh ? "always" : undefined,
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
    ready: points.isSuccess && sessions.isSuccess && !points.isFetching && !sessions.isFetching,
    truncated: Boolean(sessions.data?.truncated),
    pointsById,
    sessionsById,
    pointList,
    sessionList,
    labelParts: (sessionId) => sessionLabelParts(sessionsById.get(sessionId), pointsById),
    candidates: () => candidateSessions(sessionList, pointList, scope.companyId),
    destinations: (batch) => destinationSessions(sessionList, pointList, scope.companyId, batch),
    refetch: () => Promise.all([points.refetch({ throwOnError: true }), sessions.refetch({ throwOnError: true })]),
  };
}

/** Uma leitura anterior ? ?ltima queda nunca libera uma escrita. */
export function useBatchReconciliation(online, refresh) {
  const [blocked, setBlocked] = useState(!online);
  const [failed, setFailed] = useState(false);
  const generation = useRef(0);
  const required = useRef(!online);
  const reader = useRef(refresh);
  reader.current = refresh;

  async function reconcile(refresh = reader.current) {
    required.current = true;
    setBlocked(true);
    setFailed(false);
    const attempt = ++generation.current;
    if (navigator.onLine === false) return;
    try {
      await refresh();
      if (attempt !== generation.current || navigator.onLine === false) return;
      required.current = false;
      setBlocked(false);
    } catch {
      if (attempt === generation.current) setFailed(true);
    }
  }

  useEffect(() => {
    function offline() {
      generation.current++;
      required.current = true;
      setBlocked(true);
    }
    window.addEventListener("offline", offline);
    return () => {
      window.removeEventListener("offline", offline);
      generation.current++;
    };
  }, []);
  useEffect(() => {
    if (online && required.current) void reconcile();
  }, [online]);

  return { blocked, failed, reconcile, canSend: () => !required.current && navigator.onLine !== false };
}

/** Usa leituras individuais autorizadas para sess?es fora da lista paginada. */
export function useSessionLabels(ctx, scope, ids, points, { known, enabled = true } = {}) {
  const api = ctx.clientAPI;
  const missing = [...new Set(ids.filter((id) => id && !known?.has(id)))];
  const results = useQueries({
    queries: missing.map((id) => ({
      queryKey: batchKey(scope, "session-label", id),
      enabled: enabled && Boolean(api.getCashSession),
      retry: false,
      queryFn: ({ signal }) => api.getCashSession(id, signal),
    })),
  });
  const labels = new Map(missing.map((id, index) => [
    id, results[index].isError ? null : sessionLabelParts(results[index].data, points),
  ]));
  return (id) => labels.get(id) ?? sessionLabelParts(known?.get(id), points);
}
