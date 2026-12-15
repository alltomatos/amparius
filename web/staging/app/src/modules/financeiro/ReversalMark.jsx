import messages from "../../locales/finance.pt-BR.json";
import { useMessages } from "../../i18n.js";

const date = new Intl.DateTimeFormat("pt-BR", {
  dateStyle: "short", timeStyle: "short", timeZone: "America/Sao_Paulo",
});

export function ReversalMark({ reversal }) {
  const t = useMessages(messages);
  return <span class="block">
    <span class="rounded border px-1 font-medium">{t("finance.payments.reversed")}</span>
    {" "}<time dateTime={reversal.reversed_at}>{date.format(new Date(reversal.reversed_at))}</time>
    {" · "}{t("finance.payments.reverse." + reversal.reason_code, {}, t("finance.payments.unknown"))}
  </span>;
}
