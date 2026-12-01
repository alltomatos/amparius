// Destino depois do login (CW-01 §3 critério 6): sessão expirada em outra tela
// volta para a rota que o usuário estava abrindo, não para a home.
//
// Só aceita rota interna do SPA (`#/...`). Hash de âncora (ex.: `#recuperar`)
// ou hash vazio cai na home — nunca navega para uma URL externa vinda do hash.
export const POST_LOGIN_HASH = "#/home";

export function destinationAfterLogin(hash) {
  const value = typeof hash === "string" ? hash.trim() : "";
  if (!value.startsWith("#/")) return POST_LOGIN_HASH;
  if (value === "#/" || value === POST_LOGIN_HASH) return POST_LOGIN_HASH;
  return value;
}
