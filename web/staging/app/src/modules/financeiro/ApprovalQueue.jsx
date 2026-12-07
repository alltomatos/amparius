import { useEffect, useRef, useState } from "preact/hooks";
import { useQuery, useQueryClient } from "@tanstack/preact-query";
import { accessScope } from "../configuracoes/access-api.js";
import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "../../components/ui/dialog.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { formatCents } from "./format.js";
import { formatPaymentDate, TITLE_LIST } from "./title-settlement.js";

const APPROVAL_QUEUE = "#/m/financeiro/aprovacoes";
const denied = "Você não tem permissão para ver aprovações financeiras.";
const offline = "Você está offline. Os pedidos exibidos podem estar desatualizados.";
const limited = "Muitas tentativas. Aguarde um momento e tente de novo.";
const statuses = { pending: "Pendente", approved: "Aprovado", rejected: "Rejeitado" };
const kinds = {
  payment_release: ["Baixa a pagar", "finance:approve_payment"],
  cash_close: ["Fechamento de caixa", "finance:approve_cash"],
  cash_batch: ["Lote de caixa", "finance:approve_cash_batch"],
};
const decisions = { approved: "Aprovar", rejected: "Rejeitar" };
const errors = {
  COMPANY_NOT_ALLOWED: "Você só pode decidir pedidos da empresa ativa.",
  SELF_APPROVAL_NOT_ALLOWED: "Você não pode decidir um pedido que você mesmo solicitou.",
  APPROVAL_ALREADY_DECIDED: "Este pedido já foi decidido por outra pessoa.",
};
const pageSize = 20;
const abbreviated = (id) => id ? id.slice(0, 8) : "—";
const typeLabel = (row) => kinds[row.kind]?.[0] || "Outro tipo";
const detailLink = (row) => APPROVAL_QUEUE + "?id=" + encodeURIComponent(row.approval_id);

export function ApprovalQueue({ ctx, detailId: detailRoute }) {
  const user = ctx.session.currentUser?.();
  if (!user?.effectivePermissions?.includes("finance:read")) return <p role="alert">{denied}</p>;
  const scope = accessScope(ctx);
  if (!scope) return <p role="status">Aguardando a sessão autenticada…</p>;
  const params = new URLSearchParams(detailRoute ? "id=" + detailRoute : "");
  return <Queue key={JSON.stringify([scope, detailRoute])} ctx={ctx} user={user} scope={scope}
    detailId={params.get("id")} titleId={params.get("titulo")} />;
}

function DecisionButtons({ row, user, blocked, onDecision }) {
  if (row.status !== "pending") return null;
  const permission = kinds[row.kind]?.[1];
  if (!permission || !user.effectivePermissions.includes(permission)) {
    return <p class="text-sm">Você não pode decidir este pedido.</p>;
  }
  const reason = row.requested_by === user.id
    ? "Você solicitou este pedido e não pode decidi-lo."
    : row.company_id !== user.companyId ? errors.COMPANY_NOT_ALLOWED : "";
  return <div class="flex flex-wrap gap-2">
    {Object.entries(decisions).map(([value, label]) => (
      <Button key={value} size="sm" variant="outline" aria-disabled={Boolean(reason) || blocked}
        title={reason || undefined} className="aria-disabled:opacity-60" onClick={(event) => {
          if (!reason && !blocked) onDecision(row, value, event.currentTarget);
        }}>{label}</Button>
    ))}
    {reason && <span class="text-sm">{reason}</span>}
  </div>;
}

function Queue({ ctx, user, scope, detailId, titleId }) {
  const api = ctx.clientAPI;
  const cache = useQueryClient();
  const [status, setStatus] = useState("pending");
  const [kind, setKind] = useState("");
  const [activeOnly, setActiveOnly] = useState(true);
  const [page, setPage] = useState(0);
  const [online, setOnline] = useState(() => navigator.onLine);
  const [confirmation, setConfirmation] = useState(null);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState("");
  const [retryAt, setRetryAt] = useState(0);
  const sending = useRef(false);
  const trigger = useRef(null);
  const prefix = ["finance-approvals", scope.tenantId, scope.companyId, scope.userId];
  const queryStatus = detailId ? "" : status;
  const list = useQuery({
    queryKey: [...prefix, queryStatus],
    queryFn: () => api.listApprovals({ status: queryStatus || undefined }),
    retry: false,
    enabled: online,
  });
  const companies = useQuery({
    queryKey: [...prefix, "companies"],
    queryFn: () => api.listCompanies(),
    enabled: online && Boolean(list.data) && !list.isError && Boolean(api.listCompanies),
    retry: false,
  });
  const companyName = (id) => companies.data?.items.find((item) => item.id === id)?.legalName || abbreviated(id);

  useEffect(() => {
    const update = () => setOnline(navigator.onLine);
    window.addEventListener("online", update);
    window.addEventListener("offline", update);
    return () => {
      window.removeEventListener("online", update);
      window.removeEventListener("offline", update);
    };
  }, []);
  useEffect(() => {
    if (list.error?.status === 429) throttle(list.error);
  }, [list.error]);
  useEffect(() => {
    if (!retryAt) return;
    const timer = setTimeout(() => setRetryAt(0), Math.max(0, retryAt - Date.now()));
    return () => clearTimeout(timer);
  }, [retryAt]);

  function throttle(error) {
    if (error.retryAfter > 0) setRetryAt(Date.now() + Math.min(error.retryAfter, 2147483) * 1000);
  }

  function openDecision(row, value, button) {
    trigger.current = button;
    setFeedback("");
    setNote("");
    setConfirmation({ id: row.approval_id, value });
  }

  const rows = list.data || [];
  const target = rows.find((row) => row.approval_id === confirmation?.id);
  const blocked = !online || retryAt > 0 || busy || list.isError || list.isFetching;
  async function submit(event) {
    event.preventDefault();
    const active = accessScope(ctx);
    if (sending.current || blocked || !navigator.onLine || !target || target.status !== "pending" ||
        target.company_id !== scope.companyId || target.requested_by === scope.userId ||
        !ctx.session.currentUser?.()?.effectivePermissions?.includes(kinds[target.kind]?.[1]) ||
        active?.tenantId !== scope.tenantId || active?.companyId !== scope.companyId || active?.userId !== scope.userId) return;
    sending.current = true;
    setBusy(true);
    setFeedback("");
    try {
      await api.decideApproval(target.approval_id, { decision: confirmation.value, note: note.trim() || undefined });
      setConfirmation(null);
      setFeedback(confirmation.value === "approved" ? "Pedido aprovado." : "Pedido rejeitado.");
      await cache.invalidateQueries({ queryKey: prefix });
    } catch (error) {
      if (error.status === 429) throttle(error);
      setFeedback(errors[error.code] || (error.status === 429 ? limited : error.status === 403
        ? "Você não tem permissão para decidir este pedido."
        : error.status === 404 ? "Pedido de aprovação não encontrado." : "Não foi possível registrar a decisão. Tente de novo."));
      if ([403, 404, 409].includes(error.status)) {
        setConfirmation(null);
        await cache.invalidateQueries({ queryKey: prefix });
      }
    } finally {
      sending.current = false;
      setBusy(false);
    }
  }

  if (list.error?.status === 403) return <p role="alert">{denied}</p>;
  const row = detailId && rows.find((item) => item.approval_id === detailId);
  const filtered = rows.filter((item) => (!status || item.status === status) &&
    (!kind || item.kind === kind) && (!activeOnly || item.company_id === scope.companyId));
  const lastPage = Math.max(0, Math.ceil(filtered.length / pageSize) - 1);
  const currentPage = Math.min(page, lastPage);
  const defaults = status === "pending" && !kind && activeOnly;
  function reset() {
    setStatus("pending");
    setKind("");
    setActiveOnly(true);
    setPage(0);
  }
  const renderActions = (item) => <DecisionButtons row={item} user={user} blocked={blocked} onDecision={openDecision} />;
  const renderStatus = (item) => <Badge variant={item.status === "approved" ? "default" : "secondary"}>{statuses[item.status] || "Desconhecido"}</Badge>;

  return <section class="grid gap-4 p-4" aria-label="Aprovações financeiras">
    <h2 tabIndex={-1} class="text-lg font-semibold">{detailId ? "Pedido de aprovação" : "Aprovações financeiras"}</h2>
    {detailId && <a class="underline" href={APPROVAL_QUEUE}>Voltar para a fila</a>}
    {!online && <p role="status">{offline}</p>}
    {feedback && !confirmation && <p role="status" tabIndex={-1}>{feedback}</p>}
    {list.isError && <div role="alert">
      <p>{list.error.status === 429 ? limited : "Não foi possível carregar os pedidos de aprovação. Tente novamente."}</p>
      <Button variant="outline" disabled={!online || retryAt > 0 || list.isFetching} onClick={() => list.refetch()}>Tentar de novo</Button>
    </div>}
    {online && list.isPending && <p class="animate-pulse rounded bg-muted p-3" aria-busy="true">Carregando pedidos…</p>}
    {list.data && !list.isError && (detailId ? row ? <div class="grid gap-3">
      <div>{renderStatus(row)}</div>
      <dl class="grid gap-2 sm:grid-cols-2">
        {[
          ["Tipo", typeLabel(row)], ["Valor", formatCents(row.amount_cents)],
          ["Empresa", companyName(row.company_id)], ["Referência", row.subject_id],
          ["Solicitado por", abbreviated(row.requested_by)], ["Solicitado em", formatPaymentDate(row.requested_at)],
          ...(row.decided_by ? [["Decidido por", abbreviated(row.decided_by)], ["Decidido em", formatPaymentDate(row.decided_at)]] : []),
          ...[["Esperado", row.expected_amount_cents], ["Contado", row.counted_amount_cents], ["Diferença", row.difference_amount_cents]]
            .filter(([, value]) => value != null).map(([label, value]) => [label, formatCents(value)]),
        ].map(([label, value]) => <div key={label}><dt class="font-medium">{label}</dt><dd class="break-all">{value}</dd></div>)}
      </dl>
      {row.subject_type === "installment" && <div>
        {row.status === "approved" && <p>Repita a baixa manualmente na parcela com o mesmo valor.</p>}
        {row.status === "rejected" && <p>Uma nova tentativa de baixa exige um novo pedido.</p>}
        <a class="underline" href={titleId ? TITLE_LIST + "?id=" + encodeURIComponent(titleId) : TITLE_LIST}>{titleId ? "Voltar ao título" : "Ir para Parcelas"}</a>
      </div>}
      {renderActions(row)}
    </div> : <p>Pedido de aprovação não encontrado.</p> : <>
      <div class="flex flex-wrap items-center gap-3">
        <label>Status <select class="rounded border p-1" value={status} onChange={(event) => { setStatus(event.currentTarget.value); setPage(0); }}>
          <option value="pending">Pendentes</option><option value="approved">Aprovados</option>
          <option value="rejected">Rejeitados</option><option value="">Todos</option>
        </select></label>
        <label>Tipo <select class="rounded border p-1" value={kind} onChange={(event) => { setKind(event.currentTarget.value); setPage(0); }}>
          <option value="">Todos os tipos</option>
          {Object.entries(kinds).map(([value, [label]]) => <option key={value} value={value}>{label}</option>)}
        </select></label>
        <label><input type="checkbox" checked={!activeOnly} onChange={(event) => { setActiveOnly(!event.currentTarget.checked); setPage(0); }} /> Ver de todas as empresas</label>
      </div>
      {filtered.length ? <Table>
        <TableHeader><TableRow>{["Tipo", "Valor", "Empresa", "Solicitação", "Status", "Ações"].map((label) =>
          <TableHead key={label} scope="col">{label}</TableHead>)}</TableRow></TableHeader>
        <TableBody>{filtered.slice(currentPage * pageSize, (currentPage + 1) * pageSize).map((item) => <TableRow key={item.approval_id}>
          <TableCell><Badge variant="outline">{typeLabel(item)}</Badge></TableCell>
          <TableCell>{formatCents(item.amount_cents)}{item.difference_amount_cents != null && <div>Diferença: {formatCents(item.difference_amount_cents)}</div>}</TableCell>
          <TableCell>{companyName(item.company_id)}</TableCell>
          <TableCell>{abbreviated(item.requested_by)}<div>{formatPaymentDate(item.requested_at)}</div></TableCell>
          <TableCell>{renderStatus(item)}</TableCell>
          <TableCell><a class="underline" href={detailLink(item)}>Ver detalhe</a>{renderActions(item)}</TableCell>
        </TableRow>)}</TableBody>
      </Table> : <div>
        <p>{defaults ? "Nenhum pedido pendente." : "Nenhum pedido encontrado com os filtros atuais."}</p>
        {!defaults && <Button variant="outline" onClick={reset}>Limpar filtros</Button>}
      </div>}
      {lastPage > 0 && <nav aria-label="Páginas de pedidos" class="flex items-center gap-2">
        <Button variant="outline" disabled={!currentPage} onClick={() => setPage(currentPage - 1)}>Anterior</Button>
        <span>{currentPage + 1} de {lastPage + 1}</span>
        <Button variant="outline" disabled={currentPage === lastPage} onClick={() => setPage(currentPage + 1)}>Próxima</Button>
      </nav>}
    </>)}
    {confirmation && <Dialog open onOpenChange={(open) => { if (!open && !sending.current) setConfirmation(null); }}>
      <DialogContent showCloseButton={false} onCloseAutoFocus={(event) => {
        event.preventDefault();
        (trigger.current?.isConnected ? trigger.current : document.querySelector('[aria-label="Aprovações financeiras"] h2'))?.focus();
      }}>
        <DialogTitle>{decisions[confirmation.value]} pedido</DialogTitle>
        <DialogDescription>{confirmation.value === "approved" ? "A baixa deverá ser repetida manualmente." : "A rejeição encerra este pedido."}</DialogDescription>
        <form class="grid gap-3" onSubmit={submit}>
          <label class="grid gap-1">Motivo (opcional)
            <textarea class="rounded border p-2" value={note} disabled={busy} onInput={(event) => setNote(event.currentTarget.value)} />
          </label>
          {(feedback || !online) && <p role="alert">{!online ? offline : feedback}</p>}
          <div class="flex flex-wrap gap-2">
            <Button type="button" variant="outline" disabled={busy} onClick={() => setConfirmation(null)}>Cancelar</Button>
            <Button type="submit" disabled={blocked || !target || target.status !== "pending"}>
              {busy ? "Enviando…" : "Confirmar " + (confirmation.value === "approved" ? "aprovação" : "rejeição")}
            </Button>
          </div>
        </form>
      </DialogContent>
    </Dialog>}
  </section>;
}
