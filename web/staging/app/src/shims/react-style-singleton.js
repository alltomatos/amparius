// Shim de CSP (ADR 0052, decisão 4/8): `react-remove-scroll-bar` (Dialog/Select
// via react-remove-scroll) injeta <style> em runtime pelo
// `react-style-singleton` para compensar a largura da scrollbar. Com
// `style-src 'self'` sem 'unsafe-inline' isso é violação. O efeito visual é
// coberto por `scrollbar-gutter: stable` no CSS global; aqui o singleton vira
// no-op e o console fica limpo.
export function styleSingleton() {
  return function NoopStyle() {
    return null;
  };
}

export function stylesheetSingleton() {
  return { add() {}, remove() {} };
}

export function styleHookSingleton() {
  return function useStyleNoop() {};
}

export default { styleSingleton, stylesheetSingleton, styleHookSingleton };
