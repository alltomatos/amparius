// Gate da sessão restrita sem empresa (#260-A2 / ADR 0063) no client web.
//
// O servidor é quem bloqueia: sem matriz apta, toda rota operacional responde
// 409 TENANT_COMPANY_NOT_REGISTERED e GET /v1/users/me/visible-modules devolve
// lista vazia. O client web só reflete isso — não inventa módulo nem estado
// local — prendendo a navegação em Configurações > Empresa até a promoção da
// sessão após o cadastro da matriz.
export const COMPANY_ROUTE = "#/settings/company";

/** Sessão restrita = token sem empresa (companyId null) ou marcado pelo servidor. */
export function isRestricted(user) {
  return Boolean(user && (user.restricted === true || !user.companyId));
}

/** Com sessão restrita, qualquer rota cai em Configurações > Empresa. */
export function gateRoute(hash, restricted) {
  return restricted ? COMPANY_ROUTE : (hash || "#/");
}
