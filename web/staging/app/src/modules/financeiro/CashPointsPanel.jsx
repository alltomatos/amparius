import { useEffect, useId, useRef, useState } from "preact/hooks";
import { useQuery, useQueryClient } from "@tanstack/preact-query";
import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Input } from "../../components/ui/input.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
import { accessScope } from "../configuracoes/access-api.js";
import { HelpButton } from "../../help.js";
import { canWriteFinance } from "./cash.js";

const codePattern = String.raw`[a-z0-9][a-z0-9\-]{0,63}`;
const validCode = new RegExp("^" + codePattern + "$");
const failureKeys = {
  CASH_POINT_CODE_CONFLICT: "codeConflict",
  CASH_POINT_COMPANY_REQUIRED: "companyRequired",
  FINANCE_COMPANY_MISMATCH: "companyMismatch",
  VERSION_CONFLICT: "versionConflict",
  CASH_POINT_INACTIVE: "pointInactive",
};
const statusKeys = { 400: "invalid", 401: "expired", 403: "forbidden", 404: "missing" };

export function CashPointsPanel({ ctx, scope, canWrite }) {
  const translate = useMessages(messages);
  const t = (key, values) => translate("finance.cashPoints." + key, values);
  const api = ctx.clientAPI;
  const cache = useQueryClient();
  const headingId = useId();
  const codeHintId = useId();
  const formTitleId = useId();
  const formRef = useRef(null);
  const section = useRef(null);
  const trigger = useRef(null);
  const sending = useRef(false);
  const [target, setTarget] = useState(null);
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState(null);
  const points = useQuery({
    queryKey: ["finance", "cash-points", scope.tenantId, scope.userId, scope.companyId],
    queryFn: ({ signal }) => api.listCashPoints({ signal }),
    retry: false,
  });
  const rows = (points.data || []).filter((item) => item.company_id === scope.companyId || item.company_id === null);
  const writesEnabled = canWrite && points.isSuccess && !points.isFetching && !busy;
  const stillInScope = () => {
    const current = accessScope(ctx);
    return current?.tenantId === scope.tenantId && current.userId === scope.userId && current.companyId === scope.companyId;
  };

  useEffect(() => {
    if (target) {
      formRef.current?.querySelector("input, button")?.focus();
    } else if (trigger.current) {
      (trigger.current.isConnected && !trigger.current.disabled ? trigger.current : section.current)?.focus();
      trigger.current = null;
    }
  }, [target]);

  function open(event, point) {
    trigger.current = event.currentTarget;
    setFeedback(null);
    setTarget({ point });
  }

  async function refresh() {
    if (!stillInScope()) return;
    await Promise.all([
      points.refetch(),
      cache.invalidateQueries({ queryKey: ["finance", "cash-sessions", "opening", scope.companyId, scope.userId] }),
    ]);
  }

  async function submit(event) {
    event.preventDefault();
    if (!writesEnabled || sending.current || !stillInScope() ||
        !canWriteFinance(ctx.session.currentUser?.())) return;
    if (navigator.onLine === false) {
      setFeedback({ key: "offline", inForm: true });
      return;
    }
    const point = target.point;
    const form = new FormData(event.currentTarget);
    const code = String(form.get("code") ?? "").trim();
    const name = String(form.get("name") ?? "").trim();
    if (!point && (!validCode.test(code) || !name)) {
      setFeedback({ key: "invalid", inForm: true });
      return;
    }
    sending.current = true;
    setBusy(true);
    setFeedback(null);
    try {
      if (point) {
        await api.updateCashPointStatus(point.id, {
          status: point.status === "active" ? "inactive" : "active",
          expected_version: point.version,
        });
      } else {
        await api.createCashPoint({ code, name });
      }
      setTarget(null);
      setFeedback({ key: point ? "updated" : "created", success: true });
      await refresh();
    } catch (error) {
      const domainCode = error?.code?.split(".").at(-1);
      const uncertain = !error?.status || error.status >= 500 || error.status === 408;
      const shouldRefresh = uncertain || Boolean(failureKeys[domainCode]) || error?.status === 404;
      const key = failureKeys[domainCode] || statusKeys[error?.status] ||
        (uncertain ? point ? "updateUncertain" : "createUncertain" : "saveError");
      setFeedback({ key, inForm: !shouldRefresh });
      if (shouldRefresh) {
        setTarget(null);
        await refresh();
      }
    } finally {
      setBusy(false);
      sending.current = false;
    }
  }

  const point = target?.point;
  const action = point?.status === "active" ? "deactivate" : "activate";
  return <section ref={section} tabIndex={-1} aria-labelledby={headingId} class="grid gap-3 rounded-md border p-4">
    <div class="flex items-center gap-2">
      <h3 id={headingId} class="font-semibold">{t("title")}</h3>
      <HelpButton screen="erp.finance.cash.points" />
    </div>
    {canWrite && <div><Button type="button" disabled={!writesEnabled} onClick={(event) => open(event, null)}>
      {t("create")}
    </Button></div>}
    {feedback && !feedback.inForm && <p role={feedback.success ? "status" : "alert"}>{t(feedback.key)}</p>}
    {points.isPending && <p role="status">{t("loading")}</p>}
    {points.isError && <div role="alert">
      <p>{t(statusKeys[points.error?.status] || "loadError")}</p>
      <Button type="button" variant="outline" disabled={points.isFetching} onClick={() => points.refetch()}>{t("retry")}</Button>
    </div>}
    {points.isSuccess && !rows.length && <p role="status">{t("empty")}</p>}
    {points.isSuccess && rows.length > 0 && <Table aria-label={t("title")} aria-busy={points.isFetching}>
      <TableHeader><TableRow>{["code", "name", "status", "version", ...(canWrite ? ["actions"] : [])]
        .map((label) => <TableHead key={label} scope="col">{t(label)}</TableHead>)}</TableRow></TableHeader>
      <TableBody>{rows.map((item) => <TableRow key={item.id}>
        <TableCell>{item.code}</TableCell>
        <TableCell>{item.name} {item.company_id === null && <Badge variant="outline">{t("legacy")}</Badge>}</TableCell>
        <TableCell><Badge variant={item.status === "active" ? "default" : "secondary"}>
          {t(item.status === "active" ? "active" : "inactive")}
        </Badge></TableCell>
        <TableCell>{item.version}</TableCell>
        {canWrite && <TableCell>{item.company_id === scope.companyId && <Button type="button" variant="outline"
          disabled={!writesEnabled} onClick={(event) => open(event, item)}>
          {t(item.status === "active" ? "deactivate" : "activate")} <span class="sr-only">{item.name}</span>
        </Button>}</TableCell>}
      </TableRow>)}</TableBody>
    </Table>}
    {target && <section aria-labelledby={formTitleId} class="grid gap-3 rounded-md border p-3"
      onKeyDown={(event) => {
        if (event.key === "Escape" && !sending.current) {
          event.preventDefault();
          setTarget(null);
        }
      }}>
        <h4 id={formTitleId} class="font-semibold">{t(point ? action : "create")}</h4>
        <p>{t(point ? action + "Description" : "createDescription", { name: point?.name })}</p>
        <form ref={formRef} class="grid gap-3" onSubmit={submit}>
          {!point && <fieldset class="grid gap-3" disabled={busy}>
            <label class="grid gap-1">{t("code")}
              <Input name="code" required maxLength={64} pattern={codePattern} aria-describedby={codeHintId} />
            </label>
            <p class="text-sm text-muted-foreground" id={codeHintId}>{t("codeHint")}</p>
            <label class="grid gap-1">{t("name")} <Input name="name" required /></label>
          </fieldset>}
          {feedback?.inForm && <p role="alert">{t(feedback.key)}</p>}
          <div class="flex flex-wrap gap-2">
            <Button type="button" variant="outline" disabled={busy} onClick={() => setTarget(null)}>{t("cancel")}</Button>
            <Button type="submit" disabled={!writesEnabled}>{t(busy ? "saving" : point ? action : "save")}</Button>
          </div>
        </form>
    </section>}
  </section>;
}
