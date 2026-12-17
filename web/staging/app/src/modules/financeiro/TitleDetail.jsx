import TitleCostCenter from "./TitleCostCenter.jsx";
import TitleCategory from "./TitleCategory.jsx";
import { ReversalMark } from "./ReversalMark.jsx";
import { accessScope } from "../configuracoes/access-api.js";
import { clearTenantCache } from "../../tenant/query.js";
import { useEffect, useRef, useState } from "preact/hooks";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/preact-query";
import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { bankAccountLabel, bankAccountsKey, loadBankAccounts } from "./bank-accounts.js";
import { formatCents, formatDueDate } from "./format.js";
import { TITLE_LIST, METHODS, formatPaymentDate } from "./title-settlement.js";
import messages from "./title-detail.pt-BR.json";

const PAGE_SIZE = 20;
const t = (key) => Object.hasOwn(messages, key) ? messages[key] : undefined;
const variants = { open: "secondary", partially_paid: "outline", paid: "default", cancelled: "secondary" };

function Status({ value }) {
  return <Badge variant={variants[value] || "outline"}>{t(value) || value}</Badge>;
}

function ReadState({ query, children }) {
  if (query.isPending) return <p class="animate-pulse rounded bg-muted p-3" aria-busy="true">{t("loading")}</p>;
  if (query.isError && !query.data) return <ReadError query={query} />;
  return children;
}

function ReadError({ query, retry = () => query.refetch() }) {
  return <div role="alert" class="flex flex-wrap items-center gap-2">
    <span>{t(query.error?.status === 403 ? "denied" : query.error?.status === 404 ? "missing" : "readError")}</span><Button variant="outline" onClick={retry}>{t("retry")}</Button>
  </div>;
}

function useOnline() {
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

export function TitleDetail(props) {
  if (!props.user.effectivePermissions?.includes("finance:read")) {
    return <p role="alert">{t("denied")}</p>;
  }
  const scope = accessScope(props.ctx);
  const storageKey = scope && "amparius.finance.approvals:" +
    JSON.stringify([scope.tenantId, scope.companyId, scope.userId, props.titleId]);
  return <TitleDetailView key={storageKey} storageKey={storageKey} tenantId={scope?.tenantId} {...props} />;
}

function loadApprovals(key) {
  try {
    return key ? JSON.parse(sessionStorage.getItem(key), (field, value) => field === "amount_cents" ? BigInt(value) : value) || {} : {};
  } catch {
    return {};
  }
}

function saveApprovals(key, approvals) {
  if (!key) return;
  try {
    if (Object.keys(approvals).length) sessionStorage.setItem(key, JSON.stringify(approvals, (_, value) => typeof value === "bigint" ? String(value) : value));
    else sessionStorage.removeItem(key);
  } catch {
    // A informação continua disponível nesta tela quando o storage está bloqueado.
  }
}

function TitleDetailView({ titleId, user, ctx, tenantId, storageKey, listHref = TITLE_LIST, expectedDirection }) {
  const { clientAPI: api, session } = ctx;
  const client = useQueryClient();
  const online = useOnline();
  const [previewDenied, setPreviewDenied] = useState(false);
  const [selected, setSelected] = useState(null);
  const [resumeApproval, setResumeApproval] = useState(null);
  const [SettlementDialog, setSettlementDialog] = useState(null);
  const [dialogLoadFailed, setDialogLoadFailed] = useState(false);
  const [approvals, setApprovals] = useState(() => loadApprovals(storageKey));
  const [success, setSuccess] = useState(false);
  const trigger = useRef(null);
  const expired = useRef(false);
  const scope = ["finance-title-detail", tenantId, user.companyId, user.id, titleId];
  const title = useQuery({ queryKey: [...scope, "title"], queryFn: () => api.getTitle(titleId), retry: false });
  const directionAccepted = !expectedDirection || (title.isSuccess && title.data?.direction === expectedDirection);
  const installments = useQuery({
    enabled: directionAccepted,
    queryKey: [...scope, "installments"], queryFn: () => api.listTitleInstallments(titleId), retry: false,
  });
  const history = useInfiniteQuery({
    enabled: directionAccepted,
    queryKey: [...scope, "settlements"],
    queryFn: ({ pageParam }) => api.listTitleSettlements(titleId, { limit: PAGE_SIZE, offset: pageParam }),
    initialPageParam: 0,
    getNextPageParam: (page, _pages, offset) => page.length === PAGE_SIZE ? offset + PAGE_SIZE : undefined,
    retry: false,
  });
  const rows = installments.data || [];
  const payable = expectedDirection === "payable";
  const installmentIds = rows.map(({ id }) => id);
  const linkedApprovals = useQuery({
    enabled: payable && directionAccepted && installments.isSuccess && installmentIds.length > 0,
    queryKey: [...scope, "approvals", installmentIds],
    queryFn: async () => (await Promise.all(installmentIds.map(async (subjectId) => {
      const items = await api.listApprovals({ kind: "payment_release", subjectId });
      return items.filter((item) => item.kind === "payment_release" && item.subject_id === subjectId)
        .map((item) => ({ ...item, id: item.approval_id }));
    }))).flat(),
    retry: false,
  });
  const settlements = history.data?.pages.flat() || [];
  const hasSettlementAccount = settlements.some((entry) => entry.bank_account_id);
  const bankAccounts = useQuery({
    queryKey: bankAccountsKey(tenantId, user.id, user.companyId, title.data?.company_id, "all"),
    enabled: Boolean(hasSettlementAccount && title.data?.company_id && user.effectivePermissions.includes("finance:read") &&
      typeof api.listBankAccounts === "function"),
    queryFn: ({ signal }) => loadBankAccounts(api, title.data.company_id, { status: "" }, signal),
    retry: false,
  });
  const accountLabel = (id) => {
    if (!id) return "—";
    if (bankAccounts.isPending) return t("loading");
    const entry = bankAccounts.data?.find((item) => item.id === id);
    return entry ? bankAccountLabel(entry) : t("accountUnavailable");
  };
  const canWrite = user.effectivePermissions.includes("finance:write");
  const status = previewDenied ? 403 : title.error?.status;
  const unauthorized = [title, installments, history, linkedApprovals].some((query) => query.error?.status === 401);

  function sameSession() {
    const current = session?.currentUser();
    return !session || (current?.id === user.id && current.companyId === user.companyId &&
      accessScope(ctx)?.tenantId === tenantId);
  }

  async function expire() {
    if (expired.current || !sameSession()) return;
    expired.current = true;
    await clearTenantCache(client);
    try {
      await session.logout();
    } finally {
      location.reload();
    }
  }

  useEffect(() => { if (unauthorized) void expire(); }, [unauthorized]);
  useEffect(() => {
    if (installments.data && !installments.data.length) console.warn("Título financeiro sem parcelas.");
    for (const row of installments.data || []) {
      if (!["open", "partially_paid", "paid"].includes(row.status)) console.warn("Status de parcela fora do contrato.");
    }
  }, [installments.data]);

  async function openSettlement(row, button, approval = null) {
    trigger.current = button;
    setDialogLoadFailed(false);
    try {
      const Dialog = SettlementDialog || (await import("./SettlementDialog.jsx")).SettlementDialog;
      if (!button.isConnected || button.closest("[hidden]") || trigger.current !== button || !sameSession()) return;
      setSettlementDialog(() => Dialog);
      setSuccess(false);
      setResumeApproval(approval);
      setSelected(row);
    } catch {
      if (button.isConnected && trigger.current === button && sameSession()) setDialogLoadFailed(true);
    }
  }

  function close() {
    setSelected(null);
    requestAnimationFrame(() => {
      if (trigger.current?.isConnected) trigger.current.focus();
    });
  }

  async function refreshConflict(id) {
    void title.refetch();
    const result = await installments.refetch();
    const fresh = result.data?.find((row) => row.id === id);
    const balance = !result.isError && fresh
      ? `${t("currentBalance")}: ${formatCents(fresh.balance_cents)}.`
      : t("balanceUnavailable");
    return `${t("conflict")} ${balance}`;
  }

  function settled(id) {
    const next = { ...approvals };
    delete next[id];
    setApprovals(next);
    saveApprovals(storageKey, next);
    close();
    setSuccess(true);
    void client.invalidateQueries({ queryKey: scope });
    void client.invalidateQueries({ queryKey: ["finance", "installments", tenantId, user.id] });
    void client.invalidateQueries({ queryKey: ["finance", "titles", user.companyId, user.id] });
    void client.invalidateQueries({ queryKey: ["finance", "titles", tenantId, user.id, title.data.direction] });
  }

  const back = <a class="underline" href={listHref}>{t("back")}</a>;
  if (status === 403 || status === 404 || unauthorized) {
    return <div class="grid gap-3">{back}<p role="alert">{t(unauthorized ? "loading" : status === 403 ? "denied" : "missing")}</p></div>;
  }

  if (expectedDirection && !directionAccepted) {
    return <div class="grid gap-3">{back}{title.isError ? <ReadError query={title} /> : <ReadState query={title}>
      <p role="alert">{t("wrongDirection")}</p>
    </ReadState>}</div>;
  }

  return (
    <div class="grid min-w-0 gap-5">
      {back}
      {!online && <p role="status">{t("offline")}</p>}
      {success && <p role="status">{t("success")}</p>}
      <ReadState query={title}>
        {title.data && <header class="grid gap-2 rounded-lg border p-4">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-lg font-semibold">{t("title")}{titleId.slice(0, 8)}</h2>
            <Badge variant="outline">{t(title.data.direction)}</Badge>
            <Status value={title.data.status} />
          </div>
          {title.data.description && <p>{title.data.description}</p>}
          <p>{title.data.party_name ? `${t(title.data.direction === "receivable" ? "customer" : "supplier")}: ${title.data.party_name}` : t("noParty")}</p>
          <p>{t("due")}: {formatDueDate(title.data.due_date)}</p>
          <TitleCostCenter ctx={ctx} title={title.data} user={user} scope={scope}
            canWrite={canWrite} online={online} refresh={title.refetch}
            update={(data) => {
              if (!sameSession()) return;
              client.setQueryData([...scope, "title"], (previous) => ({ ...previous, ...data }));
              void title.refetch();
            }} />
          <TitleCategory ctx={ctx} title={title.data} canWrite={canWrite && Boolean(api.reclassifyTitle)}
            online={online} update={(data) => {
              client.setQueryData([...scope, "title"], (previous) => ({ ...previous, ...data }));
              void title.refetch();
            }} refresh={title.refetch} />
          <dl class="flex flex-wrap gap-6">
            {[["total", "amount_cents"], ["paidAmount", "paid_cents"], ["balance", "balance_cents"]].map(([label, key]) =>
              <div key={key}><dt>{t(label)}</dt><dd class="font-semibold tabular-nums">{formatCents(title.data[key])}</dd></div>)}
          </dl>
        </header>}
      </ReadState>
      <section class="grid gap-2">
        <h3 class="font-semibold">{t("installments")}</h3>
        <ReadState query={installments}>
          {!rows.length ? <p>{t("noInstallments")}</p> : <Table aria-label={t("installments")}>
            <TableHeader><TableRow>{["installment", "due", "amount", "paidAmount", "balance", "status", "actions"].map((key) =>
              <TableHead key={key}>{t(key)}</TableHead>)}</TableRow></TableHeader>
            <TableBody>{rows.map((row) => {
              const tooltipId = "settlement-reason-" + row.id;
              const reason = !canWrite ? "writeDenied" : row.balance_cents <= 0 ? "noBalance" : !online ? "offline" : null;
              return <TableRow key={row.id}>
                <TableCell>{row.number}</TableCell><TableCell>{formatDueDate(row.due_date)}</TableCell>
                {[row.amount_cents, row.paid_cents, row.balance_cents].map((value, i) => <TableCell key={i}>{formatCents(value)}</TableCell>)}
                <TableCell><Status value={row.status} /></TableCell>
                <TableCell>{title.data && title.data.status !== "cancelled" && <span class="group relative inline-flex">
                  <Button size="sm" disabled={!title.data || title.isError}
                    aria-disabled={reason ? "true" : undefined}
                    className={reason ? "cursor-not-allowed opacity-50" : undefined}
                    aria-describedby={reason ? tooltipId : undefined}
                    onClick={(event) => {
                      if (!reason) void openSettlement(row, event.currentTarget);
                    }}>{t(!payable && approvals[row.id] ? "resume" : "settle")}</Button>
                  {reason && <span id={tooltipId} role="tooltip"
                    class="pointer-events-none absolute bottom-full right-0 z-10 mb-1 w-max max-w-56 rounded bg-foreground px-2 py-1 text-xs whitespace-normal text-background opacity-0 group-hover:opacity-100 group-focus-within:opacity-100">
                    {t(reason)}
                  </span>}
                </span>}</TableCell>
              </TableRow>;
            })}</TableBody>
          </Table>}
        </ReadState>
        {payable && installmentIds.length > 0 && (linkedApprovals.isError
          ? <ReadError query={linkedApprovals} />
          : <ReadState query={linkedApprovals}>
            {linkedApprovals.data?.map((approval) => {
              const row = rows.find(({ id }) => id === approval.subject_id);
              if (!row) return null;
              return <div key={approval.id} class="grid gap-1 rounded-lg border p-3">
                <p>{t("approvalId")}: <code>{approval.id}</code></p>
                <p>{t("installment")} {row.number} · {t("approvedAmount")}: {formatCents(approval.amount_cents)}</p>
                <p>{t("status")}: {t(approval.status) || approval.status} · {t(approval.consumed ? "approvalUsed" : "approvalUnused")}</p>
                <a class="underline" href={`#/m/financeiro/aprovacoes?id=${encodeURIComponent(approval.id)}&titulo=${encodeURIComponent(titleId)}&origem=contas-a-pagar`}>{t("queue")}</a>
                {canWrite && online && title.isSuccess && installments.isSuccess && title.data.status !== "cancelled" &&
                  row.balance_cents > 0n && approval.status === "approved" && approval.consumed === false &&
                  approval.requested_by === user.id &&
                  <Button type="button" size="sm" className="justify-self-start"
                    onClick={(event) => void openSettlement(row, event.currentTarget, approval)}>{t("resumePayable")}</Button>}
              </div>;
            })}
          </ReadState>)}
        {!payable && Object.values(approvals).map(({ id }) => <div key={id} role="status" class="rounded-lg border p-3">
          <p>{t("approval")}</p><p>{t("approvalId")}: <code>{id}</code></p>
          <p><a class="underline" href={"#/m/financeiro/aprovacoes?id=" + encodeURIComponent(id) + "&titulo=" + encodeURIComponent(titleId)}>{t("queue")}</a></p>
        </div>)}
      </section>
      <section class="grid gap-2">
        <h3 class="font-semibold">{t("history")}</h3>
        <ReadState query={history}>
          {!settlements.length ? <p>{t("noHistory")}</p> : <Table aria-label={t("history")}>
            <TableHeader><TableRow>{["paidAt", "installment", "amount", "interestPaid", "penaltyPaid", "discountApplied", "method", "reference", "account", "cashSession"].map((key) =>
              <TableHead key={key}>{t(key)}</TableHead>)}</TableRow></TableHeader>
            <TableBody>{settlements.map((entry) => <TableRow key={entry.id}>
              <TableCell>{formatPaymentDate(entry.paid_at)}
                {entry.reversal && <ReversalMark reversal={entry.reversal} />}
              </TableCell>
              <TableCell>{rows.find((row) => row.id === entry.installment_id)?.number ?? "—"}</TableCell>
              <TableCell>{formatCents(entry.payment_amount_cents)}</TableCell>
              <TableCell>{formatCents(entry.interest_paid_cents)}</TableCell>
              <TableCell>{formatCents(entry.penalty_paid_cents)}</TableCell>
              <TableCell>{formatCents(entry.discount_total_cents)}</TableCell>
              <TableCell>{METHODS.includes(entry.method) ? t(entry.method) : "—"}</TableCell>
              <TableCell>{entry.reference || "—"}</TableCell>
              <TableCell>{accountLabel(entry.bank_account_id)}</TableCell>
              <TableCell>{entry.cash_session_id ? <a class="underline" href={`#/m/financeiro/caixa?id=${encodeURIComponent(entry.cash_session_id)}`}>{entry.cash_session_id.slice(0, 8)}</a> : "—"}</TableCell>
            </TableRow>)}</TableBody>
          </Table>}
          {history.isFetchNextPageError ? <ReadError query={history} retry={() => history.fetchNextPage()} /> :
            history.hasNextPage && <Button variant="outline" disabled={history.isFetching} onClick={() => history.fetchNextPage()}>{t("more")}</Button>}
        </ReadState>
      </section>
      {dialogLoadFailed && <p role="alert">{t("dialogLoadFailed")}</p>}
      {selected && SettlementDialog && <SettlementDialog key={selected.id} api={api}
        tenantId={tenantId} companyId={title.data?.company_id}
        previewTitleId={payable || title.data?.direction === "receivable" ? titleId : undefined}
        onPreviewDenied={() => { close(); setPreviewDenied(true); }} user={user} installment={selected}
        approval={payable ? resumeApproval : approvals[selected.id]}
        online={online} sameSession={sameSession} t={t} onClose={() => {
          close();
          if (resumeApproval) void linkedApprovals.refetch();
        }} onSuccess={() => settled(selected.id)}
        onApproval={(approval) => {
          if (payable) {
            close();
            void linkedApprovals.refetch();
            return;
          }
          const next = { ...approvals, [selected.id]: approval };
          setApprovals(next);
          saveApprovals(storageKey, next);
          close();
        }} onConflict={refreshConflict} onExpired={expire} />}
    </div>
  );
}
