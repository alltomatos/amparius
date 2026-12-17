import { useRef, useState } from "preact/hooks";
import { Button } from "../../components/ui/button.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { HelpButton } from "../../help.js";
import { categoryError, useCategoryText } from "./categories.js";

export function CategoryDialog({ title, description, close, trigger, fallbackFocus, preferFallback, save, children, disabled, onConflict, errorKey = categoryError, errorText, helpScreen = "erp.finance.categories", getData, lockOnUncertain }) {
  const t = useCategoryText();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [locked, setLocked] = useState(false);
  const sending = useRef(false);
  const request = useRef(null);
  const fields = useRef(null);
  async function submit(event) {
    event.preventDefault();
    if (sending.current || disabled) return;
    const data = locked ? request.current.data : getData?.() ?? Object.fromEntries(new FormData(event.currentTarget));
    const fingerprint = JSON.stringify(data);
    if (request.current?.fingerprint !== fingerprint) request.current = { data, fingerprint, key: crypto.randomUUID() };
    sending.current = true;
    setBusy(true);
    setError("");
    try {
      await save(data, request.current.key);
      close();
    } catch (error) {
      const message = errorKey(error);
      setError(message);
      if (lockOnUncertain) setLocked(!error.status || error.status >= 500);
      if (message === "version" || message === "inactiveError") onConflict?.();
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  return <Dialog open onOpenChange={(open) => { if (!open && !sending.current) close(); }}>
    <DialogContent showCloseButton={false} className="max-h-[90dvh] overflow-auto" onOpenAutoFocus={(event) => {
      const field = fields.current?.querySelector("input:not(:disabled), select:not(:disabled)");
      if (field) {
        event.preventDefault();
        field.focus();
      }
    }} onCloseAutoFocus={(event) => {
      event.preventDefault();
      if (!preferFallback && trigger?.isConnected && !trigger.disabled) trigger.focus();
      else if (fallbackFocus?.current?.isConnected) fallbackFocus.current.focus();
      else if (trigger?.isConnected && !trigger.disabled) trigger.focus();
    }}>
      <div class="flex items-center gap-2">
        <DialogTitle>{title}</DialogTitle>
        {helpScreen && <HelpButton screen={helpScreen} />}
      </div>
      <DialogDescription>{description}</DialogDescription>
      <form class="grid gap-3" onSubmit={submit}>
        <fieldset ref={fields} class="grid gap-3" disabled={busy || locked}>{children}</fieldset>
        {error && <p role="alert">{(errorText || t)(error)}</p>}
        <div class="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="outline" disabled={busy} onClick={close}>{t("cancel")}</Button>
          <Button type="submit" disabled={busy || disabled || error === "version"}>{t("save")}</Button>
        </div>
      </form>
    </DialogContent>
  </Dialog>;
}
