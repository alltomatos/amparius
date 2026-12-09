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
  const fetchImpl = windowRef.fetch && (async (...args) => {
    const response = await windowRef.fetch(...args);
    if (response.status === 429) {
      const error = clientAPI.normalizeError(null, 429, response.headers);
      windowRef.dispatchEvent(new CustomEvent("amparius:rate-limit", { detail: error.retryAfter }));
    }
    return response;
  });
  let readToken = () => "";
  let session = null;
  const clientAPI = apiFactory({
    apiBase: config.apiBase,
    fetch: fetchImpl,
    accessTokenProvider: () => readToken(),
    // 401 de qualquer chamada via clientAPI passa pelo mesmo encerramento do
    // authorizedFetch, com a guarda de token vigente (P1).
    onUnauthorized: (tokenUsed) => expireIfCurrent(session, tokenUsed),
  });
  session = sessionLib.createAuthSession({ clientAPI });
  readToken = () => (typeof session.getAccessToken === "function" ? session.getAccessToken() : "");
  const ctx = {
    session,
    apiBase: config.apiBase || "",
    fetchImpl: fetchImpl || windowRef.fetch.bind(windowRef),
  };
  return { ...ctx, clientAPI };
}

// 401 de modulo (clientAPI): encerra somente quando o token enviado ainda e o
// vigente. Resposta tardia de A nao derruba a sessao de B, e requisicao sem
// token nao encerra nada (P1 do parecer 75ffc2b).
export function expireIfCurrent(session, tokenUsed) {
  if (!tokenUsed || typeof session?.getAccessToken !== "function") return false;
  if (session.getAccessToken() !== tokenUsed) return false;
  session.expire?.("UNAUTHORIZED");
  return true;
}

// 401 aqui significa sessão encerrada/ inválida: usa o mesmo encerramento
// local do Sair (session.expire -> logout) antes de devolver a resposta.
export async function authorizedFetch(ctx, path, init = {}) {
  const token = ctx.session.getAccessToken();
  const headers = { ...init.headers };
  if (token) headers.Authorization = `Bearer ${token}`;
  const response = await ctx.fetchImpl(`${ctx.apiBase}${path}`, Object.assign({}, init, { headers }));
  // 401 só encerra a sessão se o token enviado ainda for o vigente: a resposta
  // de A não pode derrubar a sessão de B depois de um logout/login na mesma aba.
  // Sem token no envio não há sessão a encerrar.
  if (response?.status === 401 && token && ctx.session.getAccessToken() === token) {
    ctx.session.expire?.("UNAUTHORIZED");
  }
  return response;
}
