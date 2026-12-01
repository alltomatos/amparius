// Ponto único da troca de empresa (ADR 0052, decisão 5; CW-05 requisito 7).
//
// A ordem é contrato e não pode voltar a viver espalhada em AppShell/app.js:
//   1. sinaliza `loading` ANTES de tocar no tenant ativo — sem isso a tela
//      renderiza por um frame a empresa nova com dados/cache da anterior;
//   2. troca a sessão no servidor (`auth-session.switchCompany` → refresh);
//   3. só em sucesso, cancela o que está em voo e limpa o cache (`clear`);
//   4. só então ativa o novo tenant na UI.
//
// Em recusa (`COMPANY_NOT_ALLOWED`, `TENANT_MISMATCH`) nada é limpo: a empresa
// anterior continua ativa e o cache dela permanece (teste (e)).
import { clearTenantCache } from "./query.js";

/**
 * @param {object} options
 * @param {object} options.client QueryClient do TanStack (instância única).
 * @param {(companyId: string) => Promise<{ok: boolean, code?: string}>} options.switchTo
 * @param {string} options.companyId empresa de destino.
 * @param {() => void} [options.onBeforeSwitch] chamado antes do switchTo.
 * @param {(companyId: string) => void} [options.onSwitched] chamado após o clear.
 * @param {(outcome: {ok: boolean, code?: string}) => void} [options.onRejected]
 */
export async function switchCompanyTenant({
  client,
  switchTo,
  companyId,
  onBeforeSwitch,
  onSwitched,
  onRejected,
}) {
  if (typeof onBeforeSwitch === "function") onBeforeSwitch();

  const outcome = await switchTo(companyId);
  if (!outcome || outcome.ok !== true) {
    if (typeof onRejected === "function") onRejected(outcome || { ok: false });
    return outcome;
  }

  await clearTenantCache(client);
  if (typeof onSwitched === "function") onSwitched(companyId);
  return outcome;
}

/** Logout: mesmo clear do ponto único, para não haver dois caminhos de cache. */
export function resetTenantSession(client) {
  return clearTenantCache(client);
}
