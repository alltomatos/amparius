// Regras puras da tela de Caixa do Financeiro (fatia 5).
//
// Tudo aqui é função sem DOM, para ser testável sem navegador e para a tela
// não repetir regra de dinheiro: centavos em BigInt (nunca float), diferença
// com sinal e palavra (cor nunca é o único sinal — WCAG 1.4.1) e tradução dos
// erros de domínio do backend (internal/modules/finance/cash_session.go +
// production_http.go) para texto honesto em português.
import { formatCents } from "./format.js";

const currencyFormatter = new Intl.NumberFormat("pt-BR", { style: "currency", currency: "BRL" });

export const SESSION_STATUS_LABEL = { open: "Aberta", closed: "Fechada" };
export const SESSION_STATUS_VARIANT = { open: "secondary", closed: "outline" };
export const CASH_SESSION_NOT_OPENER_MESSAGE = "Somente quem abriu a sessão pode registrar movimentos ou fechar o caixa.";

export function cashOperatorName(name) {
  return name || "Nome não informado";
}

export function sessionStatusLabel(status) {
  return SESSION_STATUS_LABEL[status] || status || "—";
}

// Espelho da política de papéis do servidor (internal/platform/auth/auth.go,
// DefaultRolePolicy): só owner, admin e manager têm finance:write. O servidor
// continua sendo a autoridade — se ele responder 403, a tela mostra o erro
// real; esta checagem só evita oferecer uma ação que vai ser negada.
const FINANCE_WRITE_ROLES = new Set(["owner", "admin", "manager"]);

export function canWriteFinance(roles) {
  if (!Array.isArray(roles)) return false;
  return roles.some((role) => FINANCE_WRITE_ROLES.has(String(role || "").trim()));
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
export function parseAmountToCents(input, { positive = false } = {}) {
  const raw = String(input === null || input === undefined ? "" : input).trim();
  if (!raw) return { error: "Informe um valor." };

  let text = raw.replace(/R\$/gi, "").replace(/\s+/g, "");
  if (!/^[0-9.,]+$/.test(text)) return { error: "Valor inválido: use apenas números, vírgula e ponto." };

  let integerPart;
  let fractionPart = "";
  if (text.includes(",")) {
    const [whole, decimals = "", ...rest] = text.split(",");
    if (rest.length > 0) return { error: "Valor inválido: use uma vírgula para os centavos." };
    if (whole.includes(".") && !/^\d{1,3}(\.\d{3})+$/.test(whole)) {
      return { error: "Valor inválido: use, por exemplo, 1.234,56." };
    }
    integerPart = whole.replace(/\./g, "");
    fractionPart = decimals;
  } else if (text.includes(".")) {
    const parts = text.split(".");
    if (parts.length > 2) {
      if (parts.slice(1).some((part) => part.length !== 3)) {
        return { error: "Valor inválido: use, por exemplo, 1.234,56." };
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

  if (!/^\d+$/.test(integerPart || "")) return { error: "Valor inválido: informe o valor em reais." };
  if (fractionPart.length > 2) return { error: "Valor inválido: os centavos têm no máximo 2 dígitos." };

  const digits = (integerPart + fractionPart.padEnd(2, "0")).replace(/^0+(?=\d)/, "");
  if (digits.length > 15) return { error: "Valor inválido: valor acima do limite." };

  const cents = BigInt(digits);
  if (positive && cents <= 0n) return { error: "O valor deve ser maior que zero." };
  return { cents };
}

/**
 * Apresentação da diferença de caixa: valor com sinal, seta ▲/▼ e a palavra
 * ("sobrou"/"faltou"), porque cor sozinha não comunica (e não passa em
 * contraste nem em leitor de tela).
 */
export function differenceView(value) {
  const cents = toCents(value);
  if (cents === null) return { text: "—", symbol: "", tone: "neutral", words: "Sem apuração" };
  if (cents === 0n) return { text: currencyFormatter.format(0), symbol: "", tone: "neutral", words: "Sem diferença" };
  const absolute = cents < 0n ? -cents : cents;
  const formatted = currencyFormatter.format(Number(absolute) / 100);
  return cents < 0n
    ? { text: `−${formatted}`, symbol: "▼", tone: "negative", words: "Faltou" }
    : { text: `+${formatted}`, symbol: "▲", tone: "positive", words: "Sobrou" };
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
export function writeErrorMessage(err) {
  const code = err && err.code ? String(err.code) : "";
  switch (code) {
    case "CASH_SESSION_ALREADY_OPEN":
      return "Já existe um caixa aberto para este usuário. Feche o caixa atual antes de abrir outro.";
    case "CASH_SESSION_ALREADY_CLOSED":
      return "Esta sessão de caixa já foi fechada. Atualize a lista para ver o fechamento.";
    case "CASH_SESSION_NOT_OPENER":
      return CASH_SESSION_NOT_OPENER_MESSAGE;
    case "IDEMPOTENCY_CONFLICT":
      return "Esta operação já foi enviada com outro conteúdo. Recarregue a tela e tente novamente.";
    case "VALIDATION_ERROR":
      return "Os dados enviados não são válidos. Revise o valor e tente novamente.";
    case "PERMISSION_DENIED":
      return "Seu perfil não permite alterar o caixa (finance:write).";
    case "AUTHENTICATION_REQUIRED":
      return "Sua sessão expirou. Entre novamente para continuar.";
    case "OFFLINE":
      return "Sem conexão com o servidor. Tente novamente quando a rede voltar.";
    case "UNAVAILABLE":
    case "FINANCE_UNAVAILABLE":
      return "O financeiro está indisponível agora. Tente novamente em instantes.";
    case "FINANCE_REFERENCE_NOT_FOUND":
      return "Esta sessão de caixa não existe mais nesta empresa. Atualize a lista.";
    default:
      return "Não foi possível concluir a operação. Tente novamente.";
  }
}

export function errorCode(err) {
  return err && err.code ? String(err.code) : "";
}

export { formatCents };
