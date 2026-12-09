// Texto imediato da faixa de sessão expirada. Fica fora dos catálogos grandes
// para o login anônimo poder mostrar o idioma da sessão antes do catálogo
// carregar; o teste de catálogo garante que os valores são idênticos aos de
// locales/login.*.json (sem drift).
export const SESSION_EXPIRED_COPY = {
  "pt-BR": "Sessão expirada. Entre novamente.",
  "es-419": "La sesión expiró. Ingrese nuevamente.",
};

export function sessionExpiredText(locale) {
  return SESSION_EXPIRED_COPY[locale] || SESSION_EXPIRED_COPY["pt-BR"];
}
