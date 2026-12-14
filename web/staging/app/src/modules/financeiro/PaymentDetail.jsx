import { useEffect, useRef } from "preact/hooks";
import { useQuery } from "@tanstack/preact-query";
import { Button } from "../../components/ui/button.jsx";
import { formatCents, formatDateTime, formatDueDate } from "./format.js";

export function PaymentFeedback({ query, retry, t }) {
  const status = query.error?.status;
  if (query.isPaused || (query.isError && navigator.onLine === false)) {
    return <p role="status">{t("offline")}</p>;
  }
  if (query.isError) {
    const key = [401, 403, 404, 503].includes(status) ? "error" + status : "error";
    return <div class="flex flex-wrap items-center gap-2">
      <p role="alert">{t(key)}</p>
      {![401, 403, 404].includes(status) && <Button type="button" variant="outline" onClick={retry}>{t("retry")}</Button>}
    </div>;
  }
  if (query.isPending) return <p class="cw-skeleton" role="status" aria-busy="true">{t("loading")}</p>;
  return null;
}

const composition = [
  "settlement_id", "payment_amount_cents", "principal_before_cents", "principal_after_cents",
  "penalty_total_cents", "interest_total_cents", "discount_total_cents", "penalty_paid_cents",
  "interest_paid_cents", "principal_paid_cents", "principal_written_off_cents", "charges_paid_cents",
  "total_due_cents", "days_late", "grace_days", "rule_id", "rule_version", "interest_from", "computed_at",
];

export function PaymentDetail({ api, scopeKey, id, listHref, t }) {
  const heading = useRef(null);
  useEffect(() => { heading.current?.focus(); }, []);
  const query = useQuery({
    queryKey: [...scopeKey, "detail", id],
    queryFn: ({ signal }) => api.getPayment(id, signal),
    retry: false,
  });
  const item = query.isSuccess && query.data;
  const field = (key, value) => <div key={key}><dt class="font-medium">{t(key)}</dt>
    <dd class="break-all">{value ?? t("unknown")}</dd></div>;
  function settlementValue(key) {
    const value = item[key];
    if (key.endsWith("_cents")) return formatCents(value);
    if (key === "interest_from") return formatDueDate(value);
    if (key === "computed_at" && value) return formatDateTime(value);
    return value;
  }

  return <section class="grid gap-3">
    <h2 ref={heading} tabIndex={-1} class="font-semibold">{t("detail")}</h2>
    <a class="underline" href={listHref}>{t("back")}</a>
    <PaymentFeedback query={query} retry={() => query.refetch()} t={t} />
    {item && <>
      <dl class="grid gap-2">
        {["id", "title_id", "installment_id", "company_id"].map((key) => field(key, item[key]))}
        {field("date", formatDateTime(item.paid_at))}
        {field("party", item.party_name)}
        {field("amount", formatCents(item.amount_cents))}
        {field("method", t(item.method, item.method))}
        {field("direction", t(item.direction, item.direction))}
        {field("status", t(item.reversed ? "reversed" : "settled"))}
        {item.reversal != null && field("reversal", item.reversal.id ?? t("reversed"))}
      </dl>
      <h3 class="font-semibold">{t("composition")}</h3>
      {item.settlement_id ? <dl class="grid gap-2">{composition.map((key) => field(key, settlementValue(key)))}</dl>
        : <p>{t("no_settlement")}</p>}
    </>}
  </section>;
}
