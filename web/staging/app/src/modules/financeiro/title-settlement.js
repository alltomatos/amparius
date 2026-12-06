export const METHODS = ["cash", "pix", "bank_transfer", "card", "boleto"];
export const TITLE_LIST = "#/m/financeiro/parcelas";

export function parseSettlementAmount(value) {
  const match = /^(\d+)(?:[,.](\d{1,2}))?$/.exec(value.trim());
  if (!match) return null;
  const cents = BigInt(match[1]) * 100n + BigInt((match[2] || "").padEnd(2, "0"));
  return cents > 0n && cents <= BigInt(Number.MAX_SAFE_INTEGER) ? cents : null;
}

export function settlementAmountInput(cents) {
  const amount = BigInt(cents);
  return `${amount / 100n},${String(amount % 100n).padStart(2, "0")}`;
}

export async function findOpenSession(api, userId, signal) {
  let cursor;
  do {
    const page = await api.listCashSessions({ status: "open", cursor });
    if (signal.aborted) return null;
    const session = page.items.find((item) => item.userId === userId);
    if (session) return session;
    cursor = page.nextCursor;
  } while (cursor);
  return null;
}

const formatter = new Intl.DateTimeFormat("sv-SE", {
  timeZone: "America/Sao_Paulo", dateStyle: "short", timeStyle: "medium",
});
const dateTime = new Intl.DateTimeFormat("pt-BR", {
  timeZone: "America/Sao_Paulo", dateStyle: "short", timeStyle: "short",
});

export function paymentDateInput(date = new Date()) {
  return formatter.format(date).replace(" ", "T");
}

export function paymentDateUTC(value) {
  // Resolve o deslocamento da zona no instante escolhido, inclusive em datas
  // históricas em que São Paulo observava horário de verão.
  if (!value) return undefined;
  const wallTime = Date.parse(value + "Z");
  if (!Number.isFinite(wallTime)) return null;
  const rendered = Date.parse(paymentDateInput(new Date(wallTime)) + "Z");
  const instant = new Date(wallTime + (wallTime - rendered));
  const expected = value.length === 16 ? value + ":00" : value;
  return paymentDateInput(instant) === expected ? instant.toISOString() : null;
}

export function formatPaymentDate(value) {
  const date = new Date(value || "");
  return Number.isNaN(date.getTime()) ? "—" : dateTime.format(date);
}
