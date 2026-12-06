const currencyFormatter = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" });
const dateFormatter = new Intl.DateTimeFormat("pt-BR", { timeZone: "UTC" });
// Instantes (opened_at/closed_at/occurred_at) chegam em UTC (RFC3339); a
// apresentação é sempre no fuso da operação (America/Fortaleza), como manda o
// AGENTS.md §3 ("conversão para America/Sao_Paulo só na borda de
// apresentação" — Fortaleza é o fuso da loja piloto).
const dateTimeFormatter = new Intl.DateTimeFormat("pt-BR", {
  timeZone: "America/Fortaleza",
  dateStyle: "short",
  timeStyle: "short",
});

export function formatCents(amountCents) {
  if (amountCents === null || amountCents === undefined) return "—";
  if (typeof amountCents !== "bigint") return currencyFormatter.format(Number(amountCents) / 100);
  const negative = amountCents < 0n;
  const absolute = negative ? -amountCents : amountCents;
  const whole = absolute / 100n;
  const reais = negative ? (whole === 0n ? -0 : -whole) : whole;
  const fraction = String(absolute % 100n).padStart(2, "0");
  return currencyFormatter.formatToParts(reais).map((part) =>
    part.type === "fraction" ? fraction : part.value,
  ).join("");
}

export function formatDueDate(value) {
  if (!value) return "—";
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return value;
  return dateFormatter.format(parsed);
}

/** Instante (UTC) -> data e hora no fuso de Fortaleza. */
export function formatDateTime(value) {
  if (!value) return "—";
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return String(value);
  return dateTimeFormatter.format(parsed);
}
