// CNPJ no client web (#260 FIN-UI-00, Configurações > Empresa).
//
// Máscara progressiva e dígito verificador no cliente apenas para evitar ida
// inútil à rede e dar foco no campo errado. O servidor continua sendo a
// autoridade (party.NormalizeCNPJ / party.Root): esta checagem nunca autoriza
// nada e nunca é mais restritiva que a regra oficial.
//
// Aceita o CNPJ numérico e o alfanumérico (2026): as 12 primeiras posições
// aceitam 0-9/A-Z; o valor de cada caractere é `charCode - 48` (tabela da
// Receita Federal) e os dois dígitos verificadores continuam numéricos.

const ALNUM = /[0-9A-Z]/g;
const WEIGHTS_1 = [5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2];
const WEIGHTS_2 = [6, 5, 4, 3, 2, 9, 8, 7, 6, 5, 4, 3, 2];

/** Remove máscara, sobe para caixa alta e limita a 14 posições. */
export function documentDigits(value) {
  return String(value || "").toUpperCase().match(ALNUM)?.join("").slice(0, 14) || "";
}

/** Máscara progressiva 00.000.000/0000-00, sem exigir o valor completo. */
export function formatDocument(value) {
  const chars = documentDigits(value);
  let out = chars.slice(0, 2);
  if (chars.length > 2) out += "." + chars.slice(2, 5);
  if (chars.length > 5) out += "." + chars.slice(5, 8);
  if (chars.length > 8) out += "/" + chars.slice(8, 12);
  if (chars.length > 12) out += "-" + chars.slice(12, 14);
  return out;
}

function checkDigit(chars, weights) {
  let sum = 0;
  for (let index = 0; index < weights.length; index += 1) {
    sum += (chars.charCodeAt(index) - 48) * weights[index];
  }
  const rest = sum % 11;
  return rest < 2 ? 0 : 11 - rest;
}

/** true só para 14 posições com dígitos verificadores corretos. */
export function isValidDocument(value) {
  const chars = documentDigits(value);
  if (!/^[0-9A-Z]{12}[0-9]{2}$/.test(chars)) return false;
  // Sequência não atribuível pela Receita (00000000000000 etc.), mesmo com DV
  // que bate por construção — o servidor também recusa.
  if (/^(.)\1{13}$/.test(chars)) return false;
  return Number(chars[12]) === checkDigit(chars, WEIGHTS_1) &&
    Number(chars[13]) === checkDigit(chars, WEIGHTS_2);
}

/** Raiz do CNPJ (8 primeiras posições) ou "" quando ainda não há 8. */
export function documentRoot(value) {
  const chars = documentDigits(value);
  return chars.length >= 8 ? chars.slice(0, 8) : "";
}

/**
 * Compara a raiz de dois CNPJs. Só responde true quando as duas raízes são
 * conhecidas e iguais — sem raiz não há prova, então a decisão é do servidor.
 */
export function sameRoot(left, right) {
  const a = documentRoot(left);
  const b = documentRoot(right);
  return Boolean(a && b && a === b);
}
