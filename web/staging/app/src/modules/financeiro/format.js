// Formatação de valores do Financeiro. `amount_cents` chega como BigInt
// (client-api.js preserva a precisão de int64); `Number(...)` antes de dividir
// evita o TypeError de misturar BigInt com Number no `/`.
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
  return currencyFormatter.format(Number(amountCents) / 100);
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

/**
 * Sessões e movimentos devolvem só user_id (internal/modules/finance/
 * http.go, cashSessionResponse) — o nome do operador é demanda de backend,
 * não inventamos o dado aqui. O identificador curto é honesto e cabe na
 * coluna; o completo fica no title.
 */
export function shortId(value) {
  if (!value) return "";
  const text = String(value);
  return text.length > 8 ? `${text.slice(0, 8)}…` : text;
}
