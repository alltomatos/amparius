import { useEffect, useState } from "preact/hooks";
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";

export const BANK_ACCOUNT_MAX_CENTS = 999999999999999n;
export const ELECTRONIC_METHODS = ["pix", "bank_transfer", "card", "boleto"];
export const BANK_ACCOUNT_KINDS = ["checking", "savings"];

export function useBankAccountText() {
  const translate = useMessages(messages);
  return (key, values) => translate("finance.bankAccounts." + key, values);
}

export function useBankAccountOnline() {
  const [online, setOnline] = useState(() => navigator.onLine);
  useEffect(() => {
    const update = () => setOnline(navigator.onLine);
    window.addEventListener("online", update);
    window.addEventListener("offline", update);
    return () => {
      window.removeEventListener("online", update);
      window.removeEventListener("offline", update);
    };
  }, []);
  return online;
}

export function isElectronicMethod(method) {
  return ELECTRONIC_METHODS.includes(method);
}

export function parseBankBalance(value) {
  const match = /^(\d{1,13})(?:[,.](\d{1,2}))?$/.exec(String(value ?? "").trim());
  if (!match) return null;
  const cents = BigInt(match[1]) * 100n + BigInt((match[2] || "").padEnd(2, "0"));
  return cents <= BANK_ACCOUNT_MAX_CENTS ? cents : null;
}

export function bankAccountLabel(item) {
  const name = item?.name || "";
  const parts = [
    item?.bank_code ? `Banco ${item.bank_code}` : null,
    item?.branch ? `Ag. ${item.branch}` : null,
    item?.account_number ? `Conta ${item.account_number}` : null,
  ].filter(Boolean);
  return parts.length ? `${name} · ${parts.join(" · ")}` : name;
}

export function bankAccountKindLabel(item, t) {
  if (item?.kind === "checking") return t("checking");
  if (item?.kind === "savings") return t("savings");
  if (item?.kind === "cash") return t("cashLegacy");
  return item?.kind || "—";
}

export function bankAccountsKey(tenantId, userId, companyId, targetCompanyId, status = "active") {
  return ["finance", "bank-accounts", tenantId, userId, companyId, targetCompanyId, status || "all"];
}

export async function loadBankAccounts(api, companyId, { status = "active" } = {}, signal) {
  const items = [];
  let offset = 0;
  for (let page = 0; page < 100; page += 1) {
    const result = await api.listBankAccounts({
      company_id: companyId,
      ...(status ? { status } : {}),
      limit: 100,
      offset,
    }, signal);
    if (!result || !Array.isArray(result.items)) throw new Error("Resposta inválida de contas bancárias.");
    items.push(...result.items);
    const next = result.next_offset;
    if (next == null) return items;
    if (!Number.isSafeInteger(next) || next <= offset) throw new Error("Paginação inválida de contas bancárias.");
    offset = next;
  }
  throw new Error("Lista de contas bancárias excedeu o limite de páginas.");
}
