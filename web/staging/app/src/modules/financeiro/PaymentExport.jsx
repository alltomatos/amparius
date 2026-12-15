import { useEffect, useRef, useState } from "preact/hooks";
import { onlineManager } from "@tanstack/preact-query";
import { Button } from "../../components/ui/button.jsx";

const httpErrors = [400, 401, 403, 404, 503];

const exportDate = new Intl.DateTimeFormat("pt-BR", {
  timeZone: "America/Sao_Paulo",
  dateStyle: "short",
});

export default function PaymentExport({ api, filters, t }) {
  const [online, setOnline] = useState(() => onlineManager.isOnline());
  const [status, setStatus] = useState("");
  const request = useRef(null);
  const [exported, setExported] = useState(null);
  const scope = [
    ...["paid_from", "paid_to", "method", "direction", "company_id"].map((key) => {
      const value = filters[key];
      if (!value) return null;
      const label = key === "method" || key === "direction" ? t(value) : value;
      return t(key) + ": " + label;
    }).filter(Boolean),
    t("export.authorized"),
  ].join(" ? ");
  useEffect(() => {
    const unsubscribe = onlineManager.subscribe(setOnline);
    setOnline(onlineManager.isOnline());
    return () => {
      unsubscribe();
      request.current?.abort();
    };
  }, []);

  async function download() {
    if (request.current || !onlineManager.isOnline()) return;
    const controller = new AbortController();
    request.current = controller;
    setExported({ scope });
    setStatus("pending");
    try {
      const { blob, filename, generatedAt } = await api.exportPayments(filters, controller.signal);
      if (controller.signal.aborted) return;
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = filename;
      document.body.append(link);
      try {
        link.click();
      } finally {
        link.remove();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
      }
      const instant = generatedAt ? Date.parse(generatedAt) : NaN;
      const civilDate = Number.isFinite(instant)
        ? exportDate.format(instant)
        : filename.slice(11, -4).split("-").reverse().join("/");
      setExported({ scope, civilDate });
      setStatus("success");
    } catch (error) {
      if (controller.signal.aborted) return;
      if (error?.code === "DOWNLOAD_INTERRUPTED") setStatus("interrupted");
      else if (!onlineManager.isOnline()) setStatus("offline");
      else setStatus(httpErrors.includes(error?.status) ? "error" + error.status : "error");
    } finally {
      request.current = null;
    }
  }

  const pending = status === "pending";
  const feedback = status;
  const alert = feedback.startsWith("error") || feedback === "interrupted";
  return <div class="mb-3">
    <p>{t("export.scope")} {scope}</p>
    {status !== "success" && <p>{t("export.datePending")}</p>}
    <Button type="button" variant="outline" aria-disabled={!online || pending}
      aria-busy={pending} onClick={download}>{t("export.action")}</Button>
    {!online && feedback !== "offline" && <p role="status">{t("export.offline")}</p>}
    {feedback && <div role={alert ? "alert" : "status"}>
      <p>{t("export." + feedback)}</p>
      {exported && (pending || status === "success") && <>
        <p>{t("export.requestScope")} {exported.scope}</p>
        {exported.civilDate && <p>{t("export.date")} {exported.civilDate}</p>}
      </>}
    </div>}
  </div>;
}
