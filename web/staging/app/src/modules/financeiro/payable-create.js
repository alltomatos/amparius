import { parseSettlementAmount } from "./title-settlement.js";

function civilDate(value) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value) || value.startsWith("0000")) return false;
  const date = new Date(value);
  return Number.isFinite(+date) && date.toISOString().slice(0, 10) === value;
}

export function payableBody({ party, amount, due, origin, description, rows }, direction = "payable") {
  const cents = parseSettlementAmount(amount);
  const installments = (rows ?? [{ amount, due }]).map((row, index) => ({
    number: index + 1,
    amount_cents: Number(parseSettlementAmount(row.amount)),
    due_date: row.due,
  }));
  if (!cents || !civilDate(due) || installments.some((row) => !row.amount_cents || !civilDate(row.due_date))) {
    return { error: "invalid" };
  }
  if (installments.reduce((total, row) => total + BigInt(row.amount_cents), 0n) !== cents) {
    return { error: "sum" };
  }
  return { body: {
    direction,
    status: "open",
    origin,
    party_id: party || undefined,
    amount_cents: Number(cents),
    due_date: due,
    description: description.trim() || undefined,
    installments,
  } };
}
