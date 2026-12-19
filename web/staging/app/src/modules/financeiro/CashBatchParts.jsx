import { useEffect, useRef } from "preact/hooks";
import { Button } from "../../components/ui/button.jsx";
import { useMessages } from "../../i18n.js";
import messages from "./cash-batch.pt-BR.json";
import common from "../../locales/finance.pt-BR.json";
import { BATCH_STATUSES } from "./cash-batch.js";

export function useBatchText() {
  return useMessages({ ...common, ...messages });
}

/** Mensagem de erro/estado com foco programático (role=alert, tabindex=-1). */
export function Feedback({ feedback, t, children }) {
  const ref = useRef(null);
  useEffect(() => {
    if (feedback && ref.current) ref.current.focus();
  }, [feedback]);
  if (!feedback) return null;
  const isError = feedback.kind === "error";
  return <div ref={ref} tabIndex={-1} role={isError ? "alert" : "status"}
    class="grid gap-2 rounded-md border p-3 text-sm outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
    <p>{t(feedback.key, feedback.values)}</p>
    {feedback.flag === "companyMismatch" && <div><Button type="button" variant="outline" size="sm"
      onClick={() => document.querySelector("[data-company-switcher]")?.focus()}>{t("finance.cashBatch.switchCompany")}</Button></div>}
    {children}
  </div>;
}

export function statusLabel(status, t) {
  return t("finance.cashBatch.status." + (BATCH_STATUSES.includes(status) ? status : "unknown"));
}

