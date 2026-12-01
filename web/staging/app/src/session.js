// Ponte para a sessão existente (auth-session.js) e o cliente HTTP
// (client-api.js), ambos globais em window — reaproveitados sem reescrita,
// no mesmo padrão já usado por company-switch-ui.js. Este módulo só monta
// as instâncias; a lógica de token/refresh/login continua nos arquivos
// originais.
//
// O token do app é só em memória (auth-session.js): por isso o clientAPI
// recebe um provedor que lê o token vigente a cada requisição. Um clientAPI
// criado com token fixo ficaria sem Authorization depois do login — toda
// leitura do Financeiro (títulos, caixa) responderia 401.
export function bootstrapSession(windowRef = window) {
  const config = windowRef.AMPARIUS_CONFIG || {};
  const apiFactory = windowRef.AmpariusClientAPIFactory;
  const sessionLib = windowRef.AmpariusAuthSession;
  if (!apiFactory || !sessionLib) {
    throw new Error(
      "client-api.js e auth-session.js precisam ser carregados (script clássico) antes do bundle da navegação.",
    );
  }
  const fetchImpl = windowRef.fetch ? windowRef.fetch.bind(windowRef) : undefined;
  let readToken = () => "";
  const clientAPI = apiFactory({
    apiBase: config.apiBase,
    fetch: fetchImpl,
    accessTokenProvider: () => readToken(),
  });
  const session = sessionLib.createAuthSession({ clientAPI });
  readToken = () => (typeof session.getAccessToken === "function" ? session.getAccessToken() : "");
  return { session, clientAPI, apiBase: config.apiBase || "", fetchImpl: fetchImpl || windowRef.fetch.bind(windowRef) };
}

// authorizedFetch é o único ponto novo de chamada HTTP desta fatia (Caixa e
// Pagamentos ainda não têm função dedicada em client-api.js, só `listTitles`
// para Parcelas). Reaproveita o token da sessão já aberta; nunca lê/grava
// token em localStorage.
export function authorizedFetch(ctx, path, init = {}) {
  const token = ctx.session.getAccessToken();
  const headers = Object.assign({}, init.headers, {
    Authorization: `Bearer ${token}`,
  });
  return ctx.fetchImpl(`${ctx.apiBase}${path}`, Object.assign({}, init, { headers }));
}
