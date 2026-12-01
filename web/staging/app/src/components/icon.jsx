// Wrapper único de ícone do client web (ADR 0052, decisão 1).
//
// - resolve o nome pelo mapa de `src/icons.js` (um conjunto só para o produto);
// - repassa `size`/`class` e demais atributos ao SVG do lucide-preact;
// - é decorativo por padrão (`aria-hidden`), mas quando recebe `label` ou
//   `aria-label` vira imagem nomeada — é assim que um controle só-ícone
//   mantém nome acessível. Nunca use ícone sozinho como único nome de botão.
import { h } from "preact";
import { ICONS } from "../icons.js";

export function Icon({ name, size = 16, class: className, label, ...props }) {
  const Component = ICONS[name];
  if (!Component) return null;

  const accessibleName = label || props["aria-label"];
  return h(Component, {
    size,
    class: className,
    role: accessibleName ? "img" : undefined,
    "aria-label": accessibleName || undefined,
    "aria-hidden": accessibleName ? undefined : "true",
    ...props,
  });
}
