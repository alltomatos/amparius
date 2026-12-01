// Formatação de valores do Financeiro. `amount_cents` chega como BigInt
// (client-api.js preserva a precisão de int64); `Number(...)` antes de dividir
// evita o TypeError de misturar BigInt com Number no `/`.
const currencyFormatter = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" });
const dateFormatter = new Intl.DateTimeFormat("pt-BR", { timeZone: "UTC" });

export function formatCents(amountCents) {
  if (amountCents === null || amountCents === undefined) return "—";
  return currencyFormatter.format(Number(amountCents) / 100);
}

export function formatDueDate(value) {
  if (!value) return "—";
  const parsed = new Date(value);
  if (Number.isNaN(parsed.getTime())) return value;
  return dateFormatter.format(parsed);
}
