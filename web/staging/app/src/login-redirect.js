// Destino depois do login (CW-01 §3 critério 6; ADR/desenho auth-01d §3.3):
// a sessão expirada guarda a rota de destino em memória de navegação (nunca
// storage) e manda a URL para o login; o login bem-sucedido volta para ela.
//
// Só aceita rota interna do SPA (`#/...`). Hash de âncora (ex.: `#recuperar`),
// hash vazio ou URL externa caem na home — nunca navega para fora.
export const POST_LOGIN_HASH = "#/home";

export function destinationAfterLogin(hash) {
  const value = typeof hash === "string" ? hash.trim() : "";
  if (!value.startsWith("#/")) return POST_LOGIN_HASH;
  if (value === "#/" || value === POST_LOGIN_HASH) return POST_LOGIN_HASH;
  return value;
}

// Expiração: a URL vai para o login/raiz e a rota atual fica guardada só em
// memória (o chamador decide onde guardar; nada de localStorage/sessionStorage).
export function expiryNavigation(hash) {
  return { redirectTo: "#/", destination: destinationAfterLogin(hash) };
}

// Login bem-sucedido: usa o destino guardado quando ele veio de uma expiração;
// sem destino (ex.: Sair, login direto) vai para a home.
export function loginDestination(saved, current) {
  const value = typeof saved === "string" && saved.trim() ? saved : current;
  return destinationAfterLogin(value);
}
