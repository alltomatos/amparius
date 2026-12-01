// As leituras do app incluem opened_by_name, que o cliente compartilhado
// ainda descarta na normalização. As escritas continuam usando esse cliente.
const PATH = "/v1/finance/cash-sessions";

function readCents(key, value, context) {
  if (!key.endsWith("_cents") || typeof value !== "number") return value;
  if (/^-?\d+$/.test(context?.source || "")) return BigInt(context.source);
  return Number.isSafeInteger(value) ? BigInt(value) : value;
}

function cents(value, nullable = false) {
  if (typeof value === "bigint") return value;
  if (nullable && value == null) return null;
  throw new Error("Resposta de caixa inválida.");
}

function cashSession(raw) {
  return {
    id: raw.id,
    userId: raw.user_id ?? null,
    openedByName: typeof raw.opened_by_name === "string" ? raw.opened_by_name.trim() || null : null,
    openedAt: raw.opened_at ?? null,
    closedAt: raw.closed_at ?? null,
    openingAmountCents: cents(raw.opening_amount_cents),
    status: raw.status || "",
    expectedAmountCents: cents(raw.expected_amount_cents, true),
    countedAmountCents: cents(raw.counted_amount_cents, true),
    differenceAmountCents: cents(raw.difference_amount_cents, true),
    closedBy: raw.closed_by ?? null,
    note: raw.note || "",
  };
}

export function cashSessionReads(fetchAuthorized, normalizeError) {
  async function read(path) {
    let response;
    try {
      response = await fetchAuthorized(path, {
        headers: { Accept: "application/json" },
        cache: "no-store",
        redirect: "error",
      });
    } catch (cause) {
      throw Object.assign(normalizeError(null, 0), { cause });
    }
    if (!response.ok) {
      const payload = await response.json().catch(() => null);
      throw normalizeError(payload, response.status);
    }
    return JSON.parse(await response.text(), readCents);
  }

  return {
    async listCashSessions({ status, cursor, limit } = {}) {
      const params = new URLSearchParams({ limit: limit || 50 });
      if (status) params.set("status", status);
      if (cursor) params.set("cursor", cursor);
      const payload = await read(`${PATH}?${params}`);
      if (!Array.isArray(payload?.items) ||
          (payload.next_cursor != null && typeof payload.next_cursor !== "string")) {
        throw new Error("Resposta de caixa inválida.");
      }
      return { items: payload.items.map(cashSession), nextCursor: payload.next_cursor || null };
    },

    async getCashSession(id) {
      const sessionId = String(id || "").trim();
      if (!sessionId) throw normalizeError({ code: "VALIDATION_ERROR", message: "Sessão de caixa é obrigatória." }, 400);
      const raw = await read(`${PATH}/${encodeURIComponent(sessionId)}`);
      const payments = raw.payments_by_method_cents;
      return {
        ...cashSession(raw),
        expectedAmountCents: cents(raw.expected_amount_cents),
        movementInCents: cents(raw.movement_in_cents),
        movementOutCents: cents(raw.movement_out_cents),
        paymentsByMethodCents: payments && typeof payments === "object" && !Array.isArray(payments)
          ? Object.fromEntries(Object.entries(payments).map(([method, amount]) => [
            method, cents(readCents("amount_cents", amount), true),
          ]))
          : {},
      };
    },
  };
}
