// Regras puras do lote de tesouraria (#277, FIN-UI-17b). Sem DOM: testável sem
// navegador. O lote é EXCLUSIVAMENTE online (ADR 0058 §8): nada aqui enfileira
// escrita; quem decide o que é verdade é sempre o servidor.
import { useEffect, useState } from "preact/hooks";
import { formatDateTime } from "./format.js";

export const BATCH_STATUSES = ["draft", "pending_approval", "closed", "imported", "cancelled"];
export const BATCH_LIST_LIMIT = 100;
export const MIN_SESSIONS_TO_CREATE = 2;
export const WRITE_PERMISSION = "finance:write";
export const BATCH_METHODS = ["cash", "pix", "bank_transfer", "card", "boleto"];

/** Online/offline reativo. Enquanto offline, toda escrita fica bloqueada. */
export function useBatchOnline() {
  const [online, setOnline] = useState(() => typeof navigator === "undefined" || navigator.onLine !== false);
  useEffect(() => {
    const update = () => setOnline(navigator.onLine !== false);
    window.addEventListener("online", update);
    window.addEventListener("offline", update);
    return () => {
      window.removeEventListener("online", update);
      window.removeEventListener("offline", update);
    };
  }, []);
  return online;
}

export function hasPermission(user, permission) {
  return Array.isArray(user?.effectivePermissions) && user.effectivePermissions.includes(permission);
}

export function newBatchKey() {
  const impl = globalThis.crypto;
  if (impl && typeof impl.randomUUID === "function") return impl.randomUUID();
  const bytes = new Uint8Array(16);
  if (impl && typeof impl.getRandomValues === "function") impl.getRandomValues(bytes);
  else for (let i = 0; i < bytes.length; i += 1) bytes[i] = Math.floor(Math.random() * 256);
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
}

/**
 * Estado da lista. A API só aceita status/limit (sem cursor nem recorte por
 * empresa): filtramos localmente pela empresa ativa, mas página bruta cheia
 * nunca comprova "vazio" nem "nenhum lote desta empresa".
 */
export function listState(rawItems, companyId, limit = BATCH_LIST_LIMIT) {
  const raw = Array.isArray(rawItems) ? rawItems : [];
  const items = raw.filter((item) => item.companyId === companyId);
  const truncated = raw.length >= limit;
  return { items, truncated, empty: items.length === 0 && !truncated, emptyButTruncated: items.length === 0 && truncated };
}

export function activeItems(batch) {
  return (batch?.items || []).filter((item) => !item.releasedAt);
}

export function methodKey(method) {
  return BATCH_METHODS.includes(method) ? method : "unknown";
}

/** Todas as formas ativas contadas (e ao menos uma forma). */
export function allMethodsCounted(batch) {
  return Boolean(batch) && batch.methods.length > 0 && batch.methods.every((method) => method.counted);
}

/** Fechar só com contagem completa, rascunho e sem totais pendentes. */
export function canCloseBatch(batch) {
  return batch?.status === "draft" && allMethodsCounted(batch) && activeItems(batch).length > 0;
}

/** O lote ainda aceita edição de composição/contagem. */
export function isEditable(batch) {
  return batch?.status === "draft";
}

/** Cancelável em draft/pending_approval/closed; importado é final. */
export function isCancellable(batch) {
  return batch?.status === "draft" || batch?.status === "pending_approval" || batch?.status === "closed";
}

/**
 * Tolerância: `null/null` (snapshot ausente, legado) NUNCA vira o texto de
 * `0/none` (regra explícita de zero). Níveis `point` não existem para lote.
 */
export function toleranceView(cents, level) {
  if (level == null && cents == null) return { kind: "unknownLegacy" };
  if (level === "none" && cents === 0n) return { kind: "none" };
  if (cents != null && (level === "company" || level === "tenant")) return { kind: "level", level, cents };
  return { kind: "unknownLegacy" };
}

/** Rótulo "ponto · abertura · fechamento" de uma sessão; nunca UUID. */
export function sessionLabelParts(session, pointsById) {
  if (!session) return null;
  const point = pointsById?.get(session.pointId);
  return {
    ponto: point ? point.name || point.code : null,
    abertura: formatDateTime(session.openedAt),
    fechamento: formatDateTime(session.closedAt),
  };
}

/** Candidatas: fechadas, de ponto da empresa ativa (nunca `legacy`/sem empresa). */
export function candidateSessions(sessions, points, companyId) {
  const byId = new Map((points || []).map((point) => [point.id, point]));
  return (sessions || []).filter((session) => {
    const point = byId.get(session.pointId);
    return session.status === "closed" && point && point.company_id === companyId && point.code !== "legacy";
  });
}

/** Destinos possíveis: abertas, da empresa ativa, fora das já conferidas. */
export function destinationSessions(sessions, points, companyId, batch) {
  const used = new Set((batch?.items || []).map((item) => item.sessionId));
  const byId = new Map((points || []).map((point) => [point.id, point]));
  return (sessions || []).filter((session) => {
    const point = byId.get(session.pointId);
    return session.status === "open" && !used.has(session.id) && point && point.company_id === companyId;
  });
}

/**
 * Traduz o erro do servidor para { key, values, flag }. Textos únicos por
 * código: a tela nunca tenta decompor causas que o servidor não distingue.
 *  - flag "companyMismatch": mostrar atalho para o seletor de empresa.
 *  - flag "reload": reler o estado do servidor antes de qualquer reenvio.
 */
export function batchErrorView(err, { online = true, context = "action", resolveSession } = {}) {
  if (!online) return { key: "finance.cashBatch.offlineBlocked", values: {} };
  const code = err?.code ? String(err.code).split(".").at(-1) : "";
  if (err?.status === 404) return { key: "finance.common.notFound", values: {} };
  switch (code) {
    case "OFFLINE":
      return { key: "finance.cashBatch.offlineBlocked", values: {}, flag: "reload" };
    case "AUTHENTICATION_REQUIRED":
      return { key: "finance.cashBatch.expired", values: {} };
    case "SELF_APPROVAL_NOT_ALLOWED":
      return { key: "finance.cashBatch.selfApprovalBlocked", values: {} };
    case "PERMISSION_DENIED":
    case "FINANCE_SCOPE_DENIED":
      return { key: "finance.cashBatch.forbidden", values: {} };
    case "FINANCE_REFERENCE_NOT_FOUND":
    case "NOT_FOUND":
      return { key: "finance.common.notFound", values: {} };
    case "FINANCE_COMPANY_MISMATCH":
      return { key: "finance.cashBatch.companyMismatch", values: {}, flag: "companyMismatch" };
    case "VERSION_CONFLICT":
      return { key: "finance.cashBatch.versionConflict", values: {}, flag: "reload" };
    case "CASH_BATCH_INVALID_STATE":
      return { key: "finance.cashBatch.close.invalidState", values: {}, flag: "reload" };
    case "CASH_BATCH_SESSION_INELIGIBLE": {
      if (context === "add") return { key: "finance.cashBatch.addSession.ineligible", values: {}, flag: "reload" };
      if (context === "create") {
        const sessionId = typeof err?.details?.session_id === "string" ? err.details.session_id : "";
        const parts = sessionId && resolveSession ? resolveSession(sessionId) : null;
        if (parts && parts.ponto) {
          return {
            key: "finance.cashBatch.create.ineligibleSession",
            values: { ponto: parts.ponto, data: parts.fechamento },
            flag: "reload",
            sessionId,
          };
        }
      }
      return { key: "finance.cashBatch.create.ineligibleGroup", values: {}, flag: "reload" };
    }
    default:
      return { key: "finance.common.genericError", values: {}, flag: "reload" };
  }
}

/**
 * 409 CASH_TOLERANCE_EXCEEDED do close: o servidor criou o pedido e o lote vai
 * a pending_approval. O pedido é aberto pelo `approval_id` da RAIZ — `details.id`
 * é o id do lote, nunca do pedido.
 */
export function batchCloseApproval(err) {
  if (!err || err.code !== "CASH_TOLERANCE_EXCEEDED") return null;
  const approvalId = typeof err.approvalId === "string" ? err.approvalId.trim() : "";
  if (!approvalId) return null;
  return {
    approvalId,
    toleranceCents: err.toleranceAppliedCents ?? null,
    toleranceLevel: err.toleranceAppliedLevel ?? null,
  };
}

/** Link da fila de aprovações pelo id do pedido (nunca por busca local). */
export function approvalHref(approvalId) {
  return "#/m/financeiro/aprovacoes?id=" + encodeURIComponent(approvalId);
}

/**
 * Corpo incremental de /count: só o que mudou na edição atual. Valores vazios
 * ou iguais ao último lido ficam de fora; justificativa só vazia é omitida (o
 * servidor preserva a anterior).
 */
export function buildCountPayload(batch, draft) {
  const methods = [];
  for (const method of batch.methods) {
    const edit = draft.methods?.[method.method];
    if (!edit) continue;
    const amountChanged = edit.cents != null && (!method.counted || edit.cents !== method.countedCents);
    const justification = String(edit.justification || "").trim();
    const justificationChanged = justification && justification !== method.justification;
    if (!amountChanged && !justificationChanged) continue;
    // Justificar sem trocar o valor reenvia o valor já contado (o servidor
    // exige o campo); sem contagem prévia, o valor é obrigatório.
    const cents = edit.cents != null ? edit.cents : method.countedCents;
    if (cents == null) continue;
    methods.push({ method: method.method, countedCents: cents, justification });
  }
  const items = [];
  for (const { sessionId, justification } of activeItems(batch)) {
    const text = String(draft.items?.[sessionId] || "").trim();
    if (text && text !== justification) items.push({ sessionId, justification: text });
  }
  return { methods, items };
}
