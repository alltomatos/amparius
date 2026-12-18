import { authorizedFetch } from "../../session.js";

export const configureTolerance = "finance:configure_cash_tolerance";
const path = "/v1/finance/cash-tolerances";

async function request(ctx, url, { method = "GET", body, signal } = {}) {
  const response = await authorizedFetch(ctx, url, {
    method, signal, cache: "no-store",
    ...(body ? { headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) } : {}),
  });
  if (!response.ok) {
    const error = await response.json().catch(() => null);
    throw Object.assign(new Error("Falha na operação de caixa"), { status: response.status, code: error?.code });
  }
  return JSON.parse(await response.text(), (key, value, context) => {
    if (!key.endsWith("_cents") || typeof value !== "number") return value;
    if (/^-?\d+$/.test(context?.source ?? "")) return BigInt(context.source);
    if (Number.isSafeInteger(value)) return BigInt(value);
    throw new Error("Centavos fora da precisão suportada");
  });
}

export function listCashTolerances(ctx, { scope, onDate, companyId, pointId }, signal) {
  const query = new URLSearchParams({ scope, on_date: onDate });
  if (companyId) query.set("company_id", companyId);
  if (pointId) query.set("point_id", pointId);
  return request(ctx, path + "?" + query, { signal });
}

export function saveCashTolerance(ctx, rule, { scope, companyId, pointId, amountCents, from, to }) {
  if (rule) return request(ctx, path + "/" + encodeURIComponent(rule.id), {
    method: "PATCH", body: { expected_version: rule.version, valid_to: to },
  });
  return request(ctx, path, {
    method: "POST",
    body: { scope, ...(companyId ? { company_id: companyId } : {}), ...(pointId ? { point_id: pointId } : {}),
      amount_cents: Number(amountCents), valid_from: from, valid_to: to },
  });
}

// O adaptador clássico de sessões descarta os campos novos. Usamos a leitura
// autenticada do mesmo detalhe para obter exclusivamente o snapshot persistido.
export async function readCashCloseSnapshot(ctx, id, signal) {
  const raw = await request(ctx, "/v1/finance/cash-sessions/" + encodeURIComponent(id), { signal });
  return { tolerance_applied_cents: raw.tolerance_applied_cents, tolerance_applied_level: raw.tolerance_applied_level };
}
