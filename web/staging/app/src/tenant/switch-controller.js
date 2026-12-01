// Criador do controlador de troca de empresa (company-switch.js, carregado
// como script clássico em web/staging/). Fica num módulo SEM TanStack e SEM
// componentes: a entrada de login (src/app.js) usa só isto, não o
// TenantSwitcher inteiro — senão o usuário deslogado pagaria o QueryClient.
export function createSwitchController(windowRef, ctx) {
  const switchLib = windowRef.AmpariusCompanySwitch;
  if (!switchLib || !ctx) return null;
  return switchLib.createCompanySwitch({ session: ctx.session, clientAPI: ctx.clientAPI });
}
