import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
// Apresentação única da diferença de caixa: seta ▲/▼ + valor com sinal +
// palavra ("sobrou"/"faltou"). Cor nunca é o único sinal (WCAG 1.4.1) e o
// texto é lido por leitor de tela sem depender do glifo.
import { differenceView } from "./cash.js";

export function DifferenceCell({ value, class: extraClass }) {
  const t = useMessages(messages);
  const view = differenceView(value, t);
  const tone =
    view.tone === "negative"
      ? "text-destructive"
      : view.tone === "positive"
        ? "text-emerald-700 dark:text-emerald-400"
        : "text-muted-foreground";
  return (
    <span class={`inline-flex items-center gap-1 tabular-nums ${tone}${extraClass ? ` ${extraClass}` : ""}`}>
      {view.symbol ? (
        <span aria-hidden="true">{view.symbol}</span>
      ) : null}
      <span>{view.text}</span>
      <span class="text-xs">({view.words})</span>
    </span>
  );
}
