// Restauração da sessão no boot do SPA (cartão Qr8O3EIX).
//
// O accessToken vive só em memória (auth-session.js), então todo F5 o perde.
// O refreshToken sobrevive no sessionStorage; o desenho (auth-01d-telas-login
// §3.2/§3.3) exige renovação silenciosa ao abrir, antes de decidir entre o
// login e o app. Este módulo é o ponto único dessa decisão, fora do entry para
// poder ser testado sem montar a tela.
//
// Saídas:
//   "authenticated"  sessão válida (já estava ou a renovação confirmou);
//   "anonymous"      sem refreshToken, ou a geração mudou durante a renovação;
//   "expired"        REFRESH_INVALID/REUSE: refreshToken revogado; a sessão
//                    já foi encerrada e o chamador mostra a faixa de expiração;
//   "offline"        falha não autenticacional (rede/5xx): NÃO limpa o token.

export async function restoreSession(session) {
  if (!session || typeof session.isAuthenticated !== "function") return "anonymous";
  if (session.isAuthenticated()) return "authenticated";
  if (!session.hasRefreshToken()) return "anonymous";
  // Geração que pediu a restauração: no reload o accessToken é null. Se um
  // login/logout acontecer enquanto o refresh está em voo, a sessão já é
  // outra e a recusa desta geração não pode encerrá-la (mesma guarda de epoch
  // usada na troca de empresa e na renovação preventiva).
  const generationToken = session.getAccessToken();
  try {
    await session.refreshNow();
  } catch (err) {
    const code = err && err.code;
    if (session.getAccessToken() !== generationToken) return "anonymous";
    if (code === "REFRESH_INVALID" || code === "REFRESH_REUSE_DETECTED") {
      session.expire?.(code);
      return "expired";
    }
    if (code === "REFRESH_RACE_TIMEOUT") return "expired";
    if (code === "SESSION_CLOSED") return "anonymous";
    return "offline";
  }
  return session.isAuthenticated() ? "authenticated" : "anonymous";
}
