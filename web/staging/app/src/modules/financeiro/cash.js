// Regras puras da tela de Caixa do Financeiro (fatia 5).
//
// Tudo aqui é função sem DOM, para ser testável sem navegador e para a tela
// não repetir regra de dinheiro: centavos em BigInt (nunca float), diferença
// com sinal e palavra (cor nunca é o único sinal — WCAG 1.4.1) e tradução dos
// erros de domínio do backend (internal/modules/finance/cash_session.go +
// production_http.go) para texto honesto em português.
import { translator } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json" with { type: "json" };
import { formatCents } from "./format.js";

const currencyFormatter = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" });

export const SESSION_STATUS_VARIANT = { open: "secondary", closed: "outline" };
const defaultText = translator(messages);
export const CASH_SESSION_NOT_OPENER_MESSAGE = defaultText("finance.cash.not_opener");

export function cashOperatorName(name, t = defaultText) {
  return name || t("finance.cash.operator_missing");
}

export function sessionStatusLabel(status, t = defaultText) {
  return status === "open" || status === "closed" ? t("finance.cash.status_" + status) : status || "—";
}

// Gate de escrita pela permissão efetiva que o login devolve
// (effectivePermissions), nunca por papel legado: usuário com finance:write
// via grupo pode ter roles vazio. O servidor continua sendo a autoridade — se
// ele responder 403, a tela mostra o erro real. Sem a lista de permissões
// efetivas no payload (qualquer caminho), o padrão é somente leitura.
export const FINANCE_WRITE_PERMISSION = "finance:write";

export function canWriteFinance(user) {
  const permissions = user && user.effectivePermissions;
  if (!Array.isArray(permissions)) return false;
  return permissions.some((permission) => String(permission || "").trim() === FINANCE_WRITE_PERMISSION);
}

/** BigInt | number | string inteira -> BigInt. null/undefined -> null. */
export function toCents(value) {
  if (value === null || value === undefined) return null;
  if (typeof value === "bigint") return value;
  if (typeof value === "number" && Number.isInteger(value)) return BigInt(value);
  if (typeof value === "string" && /^-?\d+$/.test(value.trim())) return BigInt(value.trim());
  throw new Error(`centavos inválidos: ${String(value)}`);
}

/**
 * Centavos para o corpo JSON do backend, que espera número inteiro.
 * Recusa valor fora do inteiro seguro do JS em vez de perder precisão em
 * silêncio.
 */
export function centsToWire(value) {
  const cents = toCents(value);
  if (cents === null) return null;
  if (cents > BigInt(Number.MAX_SAFE_INTEGER) || cents < BigInt(-Number.MAX_SAFE_INTEGER)) {
    throw new Error("valor acima do limite seguro para envio");
  }
  return Number(cents);
}

/**
 * Texto digitado em reais -> centavos. Aceita "780,50", "780.50", "1.234,56",
 * "R$ 780,50" e "780". Zero é aceito (contagem zerada é um fechamento válido);
 * movimento usa { positive: true }, porque o backend exige valor > 0.
 */
export function parseAmountToCents(input, { positive = false, t = defaultText } = {}) {
  const raw = String(input === null || input === undefined ? "" : input).trim();
  if (!raw) return { error: t("finance.cash.amount_required") };

  let text = raw.replace(/R\$/gi, "").replace(/\s+/g, "");
  if (!/^[0-9.,]+$/.test(text)) return { error: t("finance.cash.amount_characters") };

  let integerPart;
  let fractionPart = "";
  if (text.includes(",")) {
    const [whole, decimals = "", ...rest] = text.split(",");
    if (rest.length > 0) return { error: t("finance.cash.amount_comma") };
    if (whole.includes(".") && !/^\d{1,3}(\.\d{3})+$/.test(whole)) {
      return { error: t("finance.cash.amount_example") };
    }
    integerPart = whole.replace(/\./g, "");
    fractionPart = decimals;
  } else if (text.includes(".")) {
    const parts = text.split(".");
    if (parts.length > 2) {
      if (parts.slice(1).some((part) => part.length !== 3)) {
        return { error: t("finance.cash.amount_example") };
      }
      integerPart = parts.join("");
    } else if (parts[1].length === 3) {
      // "1.234" é milhar, não 1 real e 234 centavos.
      integerPart = parts[0] + parts[1];
    } else {
      [integerPart, fractionPart = ""] = parts;
    }
  } else {
    integerPart = text;
  }

  if (!/^\d+$/.test(integerPart || "")) return { error: t("finance.cash.amount_currency") };
  if (fractionPart.length > 2) return { error: t("finance.cash.amount_precision") };

  const digits = (integerPart + fractionPart.padEnd(2, "0")).replace(/^0+(?=\d)/, "");
  if (digits.length > 15) return { error: t("finance.cash.amount_limit") };

  const cents = BigInt(digits);
  if (positive && cents <= 0n) return { error: t("finance.cash.amount_positive") };
  return { cents };
}

/**
 * Apresentação da diferença de caixa: valor com sinal, seta ▲/▼ e a palavra
 * ("sobrou"/"faltou"), porque cor sozinha não comunica (e não passa em
 * contraste nem em leitor de tela).
 */
export function differenceView(value, t = defaultText) {
  const cents = toCents(value);
  if (cents === null) return { text: "—", symbol: "", tone: "neutral", words: t("finance.cash.difference_pending") };
  if (cents === 0n) return { text: currencyFormatter.format(0), symbol: "", tone: "neutral", words: t("finance.cash.difference_zero") };
  const absolute = cents < 0n ? -cents : cents;
  const formatted = currencyFormatter.format(Number(absolute) / 100);
  return cents < 0n
    ? { text: `−${formatted}`, symbol: "▼", tone: "negative", words: t("finance.cash.difference_negative") }
    : { text: `+${formatted}`, symbol: "▲", tone: "positive", words: t("finance.cash.difference_positive") };
}

/** Centavos -> texto do campo de valor ("780,50"), sem símbolo de moeda. */
export function centsToInput(value) {
  const cents = toCents(value);
  if (cents === null) return "";
  const negative = cents < 0n;
  const absolute = negative ? -cents : cents;
  const whole = absolute / 100n;
  const fraction = (absolute % 100n).toString().padStart(2, "0");
  return (negative ? "-" : "") + whole.toString() + "," + fraction;
}

/** Diferença prevista do fechamento, em centavos, sem tocar no servidor. */
export function previewDifference(countedCents, expectedCents) {
  const counted = toCents(countedCents);
  const expected = toCents(expectedCents);
  if (counted === null || expected === null) return null;
  return counted - expected;
}

/**
 * Chave de idempotência por tentativa (crypto.randomUUID no navegador). A
 * mesma chave é reusada enquanto a tentativa não conclui: repetir depois de
 * um timeout não abre/move/fecha duas vezes.
 */
export function newIdempotencyKey() {
  const cryptoImpl = typeof globalThis !== "undefined" ? globalThis.crypto : undefined;
  if (cryptoImpl && typeof cryptoImpl.randomUUID === "function") return cryptoImpl.randomUUID();
  const bytes = new Uint8Array(16);
  if (cryptoImpl && typeof cryptoImpl.getRandomValues === "function") cryptoImpl.getRandomValues(bytes);
  else for (let i = 0; i < bytes.length; i++) bytes[i] = Math.floor(Math.random() * 256);
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, "0")).join("");
}

/** Códigos de domínio do backend -> texto que o operador entende. */
export function writeErrorMessage(err, t = defaultText) {
  const code = err && err.code ? String(err.code) : "";
  switch (code) {
    case "CASH_SESSION_ALREADY_OPEN":
      return t("finance.cash.already_open_at_point");
    case "CASH_POINT_INACTIVE":
      return t("finance.cash.point_inactive");
    case "FINANCE_COMPANY_MISMATCH":
      return t("finance.cash.point_company_mismatch");
    case "CASH_POINT_COMPANY_REQUIRED":
      return t("finance.cash.point_company_required");
    case "CASH_SESSION_ALREADY_CLOSED":
      return t("finance.cash.already_closed");
    case "CASH_SESSION_NOT_OPENER":
      return t("finance.cash.not_opener");
    case "IDEMPOTENCY_CONFLICT":
      return t("finance.cash.conflict");
    case "CASH_CLOSE_AUTHOR_INDETERMINATE":
      return "A aprovação está suspensa porque não foi possível confirmar a autoria do fechamento.";
    case "SELF_APPROVAL_NOT_ALLOWED":
      return "Quem realizou ou solicitou o fechamento não pode decidir sobre a própria aprovação.";
    case "APPROVAL_NOT_GRANTED":
      return t("finance.cash.approval_not_granted");
    case "APPROVAL_ALREADY_USED":
      return t("finance.cash.approval_already_used");
    case "VALIDATION_ERROR":
      return t("finance.cash.validation");
    case "PERMISSION_DENIED":
      return t("finance.cash.permission");
    case "AUTHENTICATION_REQUIRED":
      return t("finance.cash.expired");
    case "OFFLINE":
      return t("finance.cash.offline");
    case "UNAVAILABLE":
    case "FINANCE_UNAVAILABLE":
      return t("finance.cash.unavailable");
    case "FINANCE_REFERENCE_NOT_FOUND":
      return t("finance.cash.missing");
    default:
      return t("finance.cash.failure");
  }
}

export function errorCode(err) {
  return err && err.code ? String(err.code) : "";
}

/**
 * 409 de fechamento com diferença acima da tolerância: o backend NÃO fechou a
 * sessão; criou um pedido de aprovação e respondeu `approval_id` no topo e a
 * sessão (com a diferença) em `details`
 * (internal/modules/finance/cash_session_http.go, CASH_TOLERANCE_EXCEEDED).
 *
 * Só vira sucesso parcial quando código E id vêm no corpo. Qualquer outro 409
 * — inclusive o mesmo código sem `approval_id` — continua erro: a tela não
 * adivinha o que o servidor fez.
 */
export function cashCloseApproval(err) {
  if (!err || err.code !== "CASH_TOLERANCE_EXCEEDED") return null;
  const approvalId = typeof err.approvalId === "string" ? err.approvalId.trim() : "";
  if (!approvalId) return null;
  const raw = err.details && typeof err.details === "object" ? err.details.difference_amount_cents : undefined;
  let differenceCents = null;
  if (typeof raw === "number" && Number.isSafeInteger(raw)) differenceCents = BigInt(raw);
  else if (typeof raw === "string" && /^-?\d+$/.test(raw.trim())) differenceCents = BigInt(raw.trim());
  return { approvalId, differenceCents };
}

export { formatCents };
