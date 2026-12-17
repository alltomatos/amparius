import { useRef, useState } from "preact/hooks";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { HelpButton } from "../../help.js";
import { parseBankBalance, useBankAccountOnline, useBankAccountText } from "./bank-accounts.js";

function errorKey(error) {
  const code = error?.code?.split(".").at(-1);
  switch (code) {
    case "FINANCE_COMPANY_MISMATCH": return "companyMismatch";
    case "BANK_ACCOUNT_DUPLICATE": return "duplicate";
    case "IDEMPOTENCY_CONFLICT": return "idempotency";
    case "FINANCE_AMOUNT_LIMIT_EXCEEDED": return "limitExceededCreate";
    default:
      if (!error?.status || error.status === 0) return "uncertain";
      if (error.status >= 500) return "unavailable";
      return ({ 400: "validation", 403: "createDenied", 404: "missing" })[error.status] || "unavailable";
  }
}

export default function BankAccountDialog({ ctx, companyId, trigger, close, onSaved }) {
  const t = useBankAccountText();
  const online = useBankAccountOnline();
  const [form, setForm] = useState({
    name: "", kind: "checking", bank_code: "", branch: "", account_number: "",
    opening_balance: "", opening_balance_at: "",
  });
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [locked, setLocked] = useState(false);
  const attempt = useRef(null);
  const sending = useRef(false);
  const fields = useRef(null);

  function update(field, value) {
    setForm((current) => ({ ...current, [field]: value }));
  }

  async function submit(event) {
    event.preventDefault();
    if (sending.current || busy || !online || navigator.onLine === false) return;
    let body;
    let key;
    if (locked && attempt.current) {
      ({ body, key } = attempt.current);
    } else {
      const name = form.name.trim();
      const cents = parseBankBalance(form.opening_balance);
      const parsedDate = Date.parse(form.opening_balance_at + "T00:00:00Z");
      const date = /^\d{4}-\d{2}-\d{2}$/.test(form.opening_balance_at) && Number.isFinite(parsedDate) &&
        new Date(parsedDate).toISOString().slice(0, 10) === form.opening_balance_at;
      if (!name || name.length > 120 || !["checking", "savings"].includes(form.kind) || cents === null || !date) {
        setError("validation");
        return;
      }
      body = { company_id: companyId, name, kind: form.kind, opening_balance_cents: cents, opening_balance_at: form.opening_balance_at };
      for (const [field, limit] of [["bank_code", 10], ["branch", 20], ["account_number", 30]]) {
        const value = String(form[field] || "").trim();
        if (value.length > limit) return setError("validation");
        if (value) body[field] = value;
      }
      key = crypto.randomUUID();
      attempt.current = { body, key };
    }
    sending.current = true;
    setBusy(true);
    setError("");
    try {
      const result = await ctx.clientAPI.createBankAccount(body, key);
      attempt.current = null;
      onSaved(result);
      close();
    } catch (failure) {
      const definitive = [400, 403, 404, 409].includes(failure.status);
      if (definitive) {
        attempt.current = null;
        setLocked(false);
      } else {
        setLocked(true);
      }
      setError(errorKey(failure));
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  return <Dialog open onOpenChange={(open) => { if (!open && !sending.current) close(); }}>
    <DialogContent showCloseButton={false} className="max-h-[90dvh] overflow-auto" onOpenAutoFocus={(event) => {
      const field = fields.current?.querySelector("input:not(:disabled), select:not(:disabled)");
      if (field) { event.preventDefault(); field.focus(); }
    }} onCloseAutoFocus={(event) => {
      event.preventDefault();
      if (trigger?.isConnected && !trigger.disabled) trigger.focus();
    }}>
      <div class="flex items-center gap-2">
        <DialogTitle>{t("create")}</DialogTitle>
        <HelpButton screen="erp.finance.bank-accounts.create" />
      </div>
      <DialogDescription>{t("formDescription")}</DialogDescription>
      <form class="grid gap-3" onSubmit={submit}>
        <fieldset ref={fields} class="grid gap-3" disabled={busy || locked}>
          <label class="grid gap-1">{t("nameLabel")}
            <Input name="name" required maxLength={120} value={form.name}
              onInput={(event) => update("name", event.currentTarget.value)} />
          </label>
          <label class="grid gap-1">{t("kindLabel")}
            <select name="kind" class="rounded-md border bg-background p-2" value={form.kind}
              onChange={(event) => update("kind", event.currentTarget.value)}>
              <option value="checking">{t("checking")}</option>
              <option value="savings">{t("savings")}</option>
            </select>
          </label>
          <label class="grid gap-1">{t("bankCode")}
            <Input name="bank_code" inputMode="numeric" maxLength={10} value={form.bank_code}
              onInput={(event) => update("bank_code", event.currentTarget.value)} />
          </label>
          <label class="grid gap-1">{t("branch")}
            <Input name="branch" maxLength={20} value={form.branch}
              onInput={(event) => update("branch", event.currentTarget.value)} />
          </label>
          <label class="grid gap-1">{t("accountNumber")}
            <Input name="account_number" maxLength={30} value={form.account_number}
              onInput={(event) => update("account_number", event.currentTarget.value)} />
          </label>
          <label class="grid gap-1">{t("openingBalance")}
            <Input name="opening_balance" required inputMode="decimal" value={form.opening_balance}
              onInput={(event) => update("opening_balance", event.currentTarget.value)} />
          </label>
          <label class="grid gap-1">{t("openingBalanceAt")}
            <Input name="opening_balance_at" type="date" required value={form.opening_balance_at}
              onInput={(event) => update("opening_balance_at", event.currentTarget.value)} />
          </label>
        </fieldset>
        {locked && <p role="status">{t("lockedHint")}</p>}
        {!online && <p role="status">{t("offline")}</p>}
        {error && <p role="alert">{t(error)}</p>}
        <div class="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="outline" disabled={busy} onClick={close}>{t("cancel")}</Button>
          <Button type="submit" disabled={busy || !online}>{t(busy ? "saving" : locked ? "retry" : "save")}</Button>
        </div>
      </form>
    </DialogContent>
  </Dialog>;
}
