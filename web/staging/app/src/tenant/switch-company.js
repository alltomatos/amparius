// Ponto único da troca de empresa (ADR 0052, decisão 5; CW-05 requisito 7).
//
// A ordem é contrato e não pode voltar a viver espalhada em AppShell/app.js:
//   1. sinaliza `loading` ANTES de tocar no tenant ativo — sem isso a tela
//      renderiza por um frame a empresa nova com dados/cache da anterior;
//   2. troca a sessão no servidor (`auth-session.switchCompany` → refresh);
//   3. confere a PÓS-CONDIÇÃO: a sessão tem de estar na empresa pedida
//      (P1.2 do Analista) — senão nada é limpo nem ativado;
//   4. só em sucesso, cancela o que está em voo e limpa o cache (`clear`);
//   5. só então ativa o novo tenant na UI.
//
// Em recusa (`COMPANY_NOT_ALLOWED`, `TENANT_MISMATCH`) nada é limpo: a empresa
// anterior continua ativa e o cache dela permanece (testes (e)/(g)).
//
// O QueryClient NÃO é importado estaticamente: o shell autenticado não paga o
// TanStack Query antes de existir cache para limpar. `clearTenantCache` é
// carregado por import() no momento da troca/logout (ver tenant/query.js).

async function clearTenantCacheLazy(client) {
  const { clearTenantCache } = await import("./query.js");
  return clearTenantCache(client);
}

/**
 * @param {object} options
 * @param {object} [options.client] QueryClient já existente (teste ou módulo).
 * @param {(companyId: string) => Promise<{ok: boolean, code?: string}>} options.switchTo
 * @param {string} options.companyId empresa de destino.
 * @param {() => string} [options.currentCompanyId] empresa ativa na sessão
 *   depois da troca; quando presente, é a segunda barreira da pós-condição.
 * @param {() => void} [options.onBeforeSwitch] chamado antes do switchTo.
 * @param {(companyId: string) => void} [options.onSwitched] chamado após o clear.
 * @param {(outcome: {ok: boolean, code?: string}) => void} [options.onRejected]
 */
export async function switchCompanyTenant({
  client,
  switchTo,
  companyId,
  currentCompanyId,
  onBeforeSwitch,
  onSwitched,
  onRejected,
}) {
  if (typeof onBeforeSwitch === "function") onBeforeSwitch();

  const outcome = await switchTo(companyId);
  if (!outcome || outcome.ok !== true) {
    // SESSION_CLOSED (parecer 9e1bc2d): o logout já encerrou a sessão
    // enquanto esta troca estava em voo — não há tela de troca nem empresa
    // anterior para reportar erro para (TenantSwitcher já está desmontado
    // ou prestes a estar). Propagar via onRejected pintaria o código cru
    // (role=alert) numa tela que o usuário já deixou.
    if (!outcome || outcome.code !== "SESSION_CLOSED") {
      if (typeof onRejected === "function") onRejected(outcome || { ok: false });
    }
    return outcome;
  }

  // Segunda barreira: o controlador (company-switch.js) já confere, mas a UI
  // não ativa a empresa nova nem limpa o cache da atual se a sessão não
  // estiver nela. Defesa em profundidade, não substituto da primeira.
  if (typeof currentCompanyId === "function") {
    const active = String(currentCompanyId() || "");
    if (active !== String(companyId)) {
      const rejected = { ok: false, code: "TENANT_MISMATCH" };
      if (typeof onRejected === "function") onRejected(rejected);
      return rejected;
    }
  }

  await clearTenantCacheLazy(client);
  if (typeof onSwitched === "function") onSwitched(companyId);
  return outcome;
}

/** Logout: mesmo clear do ponto único, para não haver dois caminhos de cache. */
export function resetTenantSession(client) {
  return clearTenantCacheLazy(client);
}
