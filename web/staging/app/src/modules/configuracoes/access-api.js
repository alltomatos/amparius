import { authorizedFetch } from "../../session.js";

export const invitePath = "/v1/auth/invite";

export function accessScope(ctx) {
  const user = ctx.session.currentUser?.();
  try {
    const payload = ctx.session.getAccessToken().split(".")[1].replace(/-/g, "+").replace(/_/g, "/");
    const { tenant_id: tenantId, sub, company_id: companyId } = JSON.parse(atob(payload));
    if (tenantId && user?.id && user.id === sub && user.companyId === companyId) {
      return { tenantId, userId: sub, companyId };
    }
  } catch {
    // Sem escopo autenticado, nenhuma consulta é iniciada.
  }
  return null;
}

export async function accessRequest(ctx, path, { method = "GET", body, signal, idempotencyKey } = {}) {
  const headers = method === "GET" ? {} : { "Idempotency-Key": idempotencyKey };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  const response = await authorizedFetch(ctx, path === invitePath ? path : "/v1/identity" + path, {
    method, headers, signal, body: JSON.stringify(body),
  });
  if (!response.ok) {
    const payload = await response.json?.().catch(() => null);
    throw Object.assign(new Error("Falha na operação"), { status: response.status, code: payload?.code });
  }
  if (response.status === 204) return null;
  return response.json();
}

export function accessError(error) {
  switch (error.status) {
    case 401: return "401 — Sessão inválida ou expirada. Entre novamente.";
    case 403: return "403 — Acesso negado.";
    case 409: return "409 — Conflito. Consulte os dados atuais antes de tentar novamente.";
    default: return "Não foi possível concluir a operação.";
  }
}
