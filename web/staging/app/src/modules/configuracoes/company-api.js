// Cliente HTTP da tela Configurações > Empresa (#260 FIN-UI-00).
//
// Consome apenas o contrato publicado em docs/contracts/identity-company-v1.md:
//   GET  /v1/identity/company                                  (identity.company:read)
//   POST /v1/identity/companies                                (identity.company:write)
//   POST /v1/identity/companies/{companyId}/establishments     (identity.company:write)
// GET /v1/companies é o mesmo endpoint autenticado que alimenta o seletor de
// empresa no shell (client-api.js listCompanies); aqui só serve para exibir o
// nome/CNPJ mascarado da empresa ativa — nunca para autorizar nada.
import { authorizedFetch } from "../../session.js";

const IDENTITY = "/v1/identity";

async function failure(response) {
  const payload = await response.json?.().catch(() => null);
  const error = new Error(payload?.message || "Falha na operação");
  error.status = response.status;
  error.code = payload?.code || "";
  return error;
}

async function write(ctx, path, body, idempotencyKey, signal) {
  const response = await authorizedFetch(ctx, IDENTITY + path, {
    method: "POST",
    headers: { "Content-Type": "application/json", "Idempotency-Key": idempotencyKey },
    body: JSON.stringify(body),
    signal,
  });
  if (!response.ok) throw await failure(response);
  return response.json();
}

/** @returns {Promise<boolean>} hasCompany = predicado "matriz apta" do servidor. */
export async function companyStatus(ctx, signal) {
  const response = await authorizedFetch(ctx, `${IDENTITY}/company`, { signal });
  if (!response.ok) throw await failure(response);
  const payload = await response.json();
  if (typeof payload?.hasCompany !== "boolean") throw new Error("Invalid company status");
  return payload.hasCompany;
}

export function registerCompany(ctx, body, idempotencyKey, signal) {
  return write(ctx, "/companies", body, idempotencyKey, signal);
}

export function registerEstablishment(ctx, companyId, body, idempotencyKey, signal) {
  return write(ctx, `/companies/${encodeURIComponent(companyId)}/establishments`,
    body, idempotencyKey, signal);
}

/** Empresas vinculadas ao usuário (nome + CNPJ mascarado pelo servidor). */
export async function listLinkedCompanies(ctx, signal) {
  const response = await authorizedFetch(ctx, "/v1/companies?limit=50", { signal });
  if (!response.ok) throw await failure(response);
  const payload = await response.json();
  return Array.isArray(payload?.items) ? payload.items : [];
}

const BY_CODE = {
  PERMISSION_DENIED: "permission_denied",
  SCOPE_FORBIDDEN: "permission_denied",
  TENANT_COMPANY_NOT_REGISTERED: "tenant_company_missing",
  COMPANY_DOCUMENT_NOT_SANITIZED: "document_not_sanitized",
  IDEMPOTENCY_CONFLICT: "idempotency_conflict",
  COMPANY_ALREADY_REGISTERED: "already_registered",
  COMPANY_NOT_FOUND: "company_not_found",
  VALIDATION_ERROR: "validation",
};

/**
 * Traduz a falha da API para a chave do catálogo company.pt-BR.json. Nunca
 * devolve o código cru para a tela; 401 vira "generic" porque o encerramento
 * da sessão é tratado pelo authorizedFetch/auth-session.
 */
export function companyErrorKey(error) {
  if (error?.code && BY_CODE[error.code]) return BY_CODE[error.code];
  if (error?.status === 403) return "permission_denied";
  if (error?.status === 400) return "validation";
  return "generic";
}
