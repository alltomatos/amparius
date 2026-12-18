import { translator, useMessages } from "../../i18n.js";
import messages from "../../locales/finance-cash-tolerance.pt-BR.json";
import { formatCents } from "./format.js";

const levels = new Set(["point", "company", "tenant", "none"]);
const defaultText = translator(messages);

export const indeterminateAuthor = "CASH_CLOSE_AUTHOR_INDETERMINATE";

// `t` recebe a chave completa do catálogo (finance.tolerance.*); sem ele usa pt-BR.
export function toleranceLabel(cents, level, t = defaultText) {
  return cents == null || !levels.has(level)
    ? t("finance.tolerance.unrecorded")
    : formatCents(cents) + " · " + t("finance.tolerance.level." + level);
}

export function useToleranceText() {
  const t = useMessages(messages);
  return {
    label: (cents, level) => toleranceLabel(cents, level, t),
    open: () => t("finance.tolerance.open"),
    blocked: () => t("finance.tolerance.author_indeterminate"),
  };
}

export function ToleranceSnapshot({ record }) {
  const text = useToleranceText();
  const t = useMessages(messages);
  const value = text.label(record?.tolerance_applied_cents, record?.tolerance_applied_level);
  return <p class="text-sm">{t("finance.tolerance.applied", { value })}</p>;
}
