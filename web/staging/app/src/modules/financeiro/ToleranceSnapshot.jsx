import { formatCents } from "./format.js";

export const toleranceLevels = {
  point: "Ponto de caixa",
  company: "Empresa",
  tenant: "Organização",
  none: "Sem regra vigente",
};

export const indeterminateAuthor = "CASH_CLOSE_AUTHOR_INDETERMINATE";
export const blockedOffline = "A aprovação está suspensa porque não foi possível confirmar a autoria do fechamento.";

export function toleranceLabel(cents, level) {
  return cents == null || !Object.hasOwn(toleranceLevels, level)
    ? "Sem registro"
    : formatCents(cents) + " · " + toleranceLevels[level];
}

export function ToleranceSnapshot({ record }) {
  return <p class="text-sm">Tolerância aplicada: {toleranceLabel(record?.tolerance_applied_cents, record?.tolerance_applied_level)}</p>;
}
