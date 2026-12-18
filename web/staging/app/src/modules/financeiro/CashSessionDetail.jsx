// Detalhe e reconciliação de uma sessão de caixa (Financeiro, fatia 5).
//
// Fontes (somente o que a borda expõe em hml):
//   GET /v1/finance/cash-sessions/{id}           -> reconciliação (mesmo handler)
//   GET /v1/finance/cash-sessions/{id}/movements -> movimentos
//   POST /v1/finance/cash-movements              -> registrar entrada/saída
//   POST /v1/finance/cash-sessions/{id}/close    -> fechar com valor contado
//
// O esperado é calculado pelo servidor (abertura + entradas − saídas + baixas
// em dinheiro) e a diferença é persistida no fechamento: a tela mostra, nunca
// "resolve" por conta própria.
import { ToleranceSnapshot, indeterminateAuthor, useToleranceText } from "./ToleranceSnapshot.jsx";
import { readCashCloseSnapshot } from "./cash-tolerances.js";
import { useMessages } from "../../i18n.js";
import messages from "../../locales/finance.pt-BR.json";
import { useRef, useState } from "preact/hooks";
import { useQuery } from "@tanstack/preact-query";

import { Badge } from "../../components/ui/badge.jsx";
import { Button, buttonVariants } from "../../components/ui/button.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { DifferenceCell } from "./CashDifference.jsx";
import { CashDialogLoader } from "./CashDialogLoader.jsx";
import {
  SESSION_STATUS_VARIANT,
  cashOperatorName,
  sessionStatusLabel,
  toCents,
} from "./cash.js";
import { formatCents, formatDateTime } from "./format.js";
import { financeCashApprovalKey, financeCashMovementsKey, financeCashSessionKey } from "../../tenant/query.js";


function EmptyValue() {
  return <span class="text-muted-foreground">—</span>;
}

function SummaryItem({ label, children, hint }) {
  return (
    <div class="grid gap-1">
      <dt class="text-xs text-muted-foreground">{label}</dt>
      <dd class="text-sm font-medium tabular-nums">{children}</dd>
      {hint ? <p class="text-xs text-muted-foreground">{hint}</p> : null}
    </div>
  );
}

/**
 * @param sessionId sessão escolhida na lista.
 * @param canWrite espelho de finance:write (servidor continua autoridade).
 * @param onChanged chamado após movimento/fechamento, com o id da sessão.
 * @param onHide fecha o detalhe (a lista continua onde estava).
 */
export function CashSessionDetail({ tenantId, userId, api, ctx, sessionId, canWrite, onChanged, onHide }) {
  const t = useMessages(messages);
  const toleranceText = useToleranceText();
  const MOVEMENT_KIND_LABEL = { in: t("finance.detail.in"), out: t("finance.detail.out") };
  const [movementOpen, setMovementOpen] = useState(false);
  const [closeOpen, setCloseOpen] = useState(false);
  const [staleApprovalId, setStaleApprovalId] = useState(null);
  const movementTriggerRef = useRef(null);
  const closeTriggerRef = useRef(null);

  const detail = useQuery({
    queryKey: financeCashSessionKey({ tenantId, userId, sessionId }),
    queryFn: () => api.getCashSession(sessionId),
  });

  const movements = useQuery({
    queryKey: financeCashMovementsKey({ tenantId, userId, sessionId }),
    queryFn: () => api.listCashMovements(sessionId),
  });

  const session = detail.data;
  const snapshot = useQuery({
    queryKey: ["finance", "cash-session", tenantId, userId, sessionId, "tolerance"],
    queryFn: ({ signal }) => readCashCloseSnapshot(ctx, sessionId, signal),
    enabled: Boolean(ctx?.fetchImpl && session?.status === "closed"),
    retry: false,
  });
  const isOpen = !!session && session.status === "open";
  // A API verifica o operador em cada escrita, inclusive quando a UI tem
  // dados incompletos sobre quem abriu a sessão.
  const ownsSession = !!session && (!session.userId || session.userId === userId);
  const blockReason = !canWrite
    ? t("finance.detail.read_only")
    : !ownsSession
      ? t("finance.cash.not_opener")
      : null;

  // Pedido de fechamento vinculado: o desfecho não cabe na sessão (que segue
  // aberta), então a tela lê o pedido pelo id. Sem essa leitura, repetir o
  // fechamento criava outro pedido em vez de concluir o aprovado (pK2PIlMh).
  const hasApproval = Boolean(session && session.requiresApproval && session.approvalId);
  const approval = useQuery({
    queryKey: financeCashApprovalKey({ tenantId, userId, approvalId: session && session.approvalId }),
    queryFn: () => api.getApproval(session.approvalId),
    enabled: hasApproval,
    // O desfecho muda por decisão de outra pessoa: ao remontar o detalhe, não
    // reaproveita um "pendente" do cache por 30 s.
    staleTime: 0,
  });
  const approvalItem = approval.data || null;
  const approvalStatus = approvalItem && approvalItem.status ? String(approvalItem.status) : "";
  const approvalApproved = approvalStatus === "approved";
  const approvalRejected = approvalStatus === "rejected";
  // O esperado da sessão pode mudar depois do pedido (movimento/baixa em outra
  // aba). Nesse caso o snapshot aprovado não fecha mais: a tela libera um novo
  // fechamento em vez de insistir num pedido que o servidor vai recusar.
  const approvalStale = isOpen && hasApproval && (staleApprovalId === session.approvalId || (approvalApproved &&
    approvalItem.expected_amount_cents !== null && approvalItem.expected_amount_cents !== undefined &&
    session && session.expectedAmountCents !== null && session.expectedAmountCents !== undefined &&
    toCents(approvalItem.expected_amount_cents) !== toCents(session.expectedAmountCents)));
  const approvalUnknown = hasApproval && !approvalStale && approval.isError;
  const approvalEffective = approvalApproved && !approvalStale;
  // Enquanto o pedido não é lido, a tela não oferece um novo fechamento:
  // repetir às cegas é justamente o ciclo que esta fatia elimina.
  const approvalPendingLike = hasApproval && !approvalUnknown && !approvalRejected && !approvalStale &&
    (approval.isPending || !approvalStatus || approvalStatus === "pending");
  const awaitingDecision = (approvalPendingLike || approvalApproved) && !approvalStale;

  const canAct = isOpen && !blockReason && !detail.isError;

  function afterChange(id) {
    if (typeof onChanged === "function") onChanged(id);
  }

  const movementsRows = movements.data || [];

  return (
    <section aria-label={t("finance.detail.label")} class="grid gap-4 rounded-lg border p-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <h3 class="text-base font-semibold">{t("finance.detail.title")}</h3>
          {session ? (
            <Badge variant={SESSION_STATUS_VARIANT[session.status] || "outline"}>
              {sessionStatusLabel(session.status, t)}
            </Badge>
          ) : null}
        </div>
        <Button type="button" variant="ghost" size="sm" onClick={onHide}>
          {t("finance.detail.hide")}
        </Button>
      </div>

      {detail.isPending ? (
        <div class="grid gap-2" aria-busy="true">
          <div class="h-6 w-2/3 animate-pulse rounded bg-muted" />
          <div class="h-6 w-1/2 animate-pulse rounded bg-muted" />
        </div>
      ) : null}

      {!detail.isPending && detail.isError ? (
        <div role="alert" class="flex items-center justify-between gap-3 text-sm">
          <span class="text-muted-foreground">{t("finance.detail.error")}</span>
          <Button type="button" variant="outline" size="sm" onClick={() => detail.refetch()}>
            {t("finance.detail.retry")}
          </Button>
        </div>
      ) : null}

      {session ? (
        <div class="grid gap-4">
          <div class="flex flex-wrap gap-x-6 gap-y-1 text-sm text-muted-foreground">
            <span>
              {t("finance.sessions.open_date")} <span class="text-foreground tabular-nums">{formatDateTime(session.openedAt)}</span>
            </span>
            <span>
              {t("finance.sessions.close_date")} <span class="text-foreground tabular-nums">{formatDateTime(session.closedAt)}</span>
            </span>
            <span>
              {t("finance.detail.operator")} <span class="text-foreground">{cashOperatorName(session.openedByName, t)}</span>
            </span>
          </div>

          {snapshot.data && !snapshot.isError && <ToleranceSnapshot record={snapshot.data} />}
          {snapshot.isError && <div role="alert" class="flex flex-wrap items-center gap-2">
            Não foi possível consultar a tolerância aplicada.
            <Button type="button" variant="outline" onClick={() => snapshot.refetch()}>Tentar novamente</Button>
          </div>}
          <dl class="grid gap-4 sm:grid-cols-3">
            <SummaryItem label={t("finance.detail.opening")}>{formatCents(session.openingAmountCents)}</SummaryItem>
            <SummaryItem label={t("finance.detail.income")}>{formatCents(session.movementInCents)}</SummaryItem>
            <SummaryItem label={t("finance.detail.outgo")}>{formatCents(session.movementOutCents)}</SummaryItem>
            <SummaryItem label={t("finance.detail.cash_payments")} hint={t("finance.detail.cash_hint")}>
              {formatCents(toCents(session.paymentsByMethodCents?.cash) ?? 0n)}
            </SummaryItem>
            <SummaryItem label={t("finance.detail.expected")} hint={t("finance.detail.expected_hint")}>
              {formatCents(session.expectedAmountCents)}
            </SummaryItem>
            <SummaryItem label={t("finance.detail.counted")}>
              {session.countedAmountCents === null || session.countedAmountCents === undefined ? (
                <EmptyValue />
              ) : (
                formatCents(session.countedAmountCents)
              )}
            </SummaryItem>
          </dl>

          <div class="flex flex-wrap items-center gap-2 text-sm">
            <span class="text-muted-foreground">{t("finance.detail.difference")}</span>
            <DifferenceCell value={session.differenceAmountCents} />
            {isOpen ? (
              <span class="text-xs text-muted-foreground">
                {t("finance.detail.recorded")}
              </span>
            ) : null}
          </div>

          {session.note ? <p class="text-sm text-muted-foreground">{t("finance.detail.note")} {session.note}</p> : null}

          {hasApproval ? (
            <div class="grid gap-2 rounded-lg border p-3" role="status" aria-live="polite">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-sm font-medium">{t("finance.detail.approval_title")}</span>
                <Badge variant={approvalRejected || approvalStale ? "outline" : "secondary"}>
                  {approvalStale
                    ? t("finance.detail.approval_stale")
                    : approvalUnknown
                    ? t("finance.detail.approval_unknown")
                    : approval.isPending
                      ? t("finance.detail.approval_loading")
                      : approvalApproved
                          ? t("finance.detail.approval_approved")
                          : approvalRejected
                            ? t("finance.detail.approval_rejected")
                            : t("finance.detail.approval_pending")}
                </Badge>
              </div>
              {approvalItem && approvalItem.difference_amount_cents !== null && approvalItem.difference_amount_cents !== undefined ? (
                <p class="text-sm">
                  {t("finance.detail.approval_difference")} <DifferenceCell value={approvalItem.difference_amount_cents} />
                </p>
              ) : null}
              {isOpen ? <p class="text-sm text-muted-foreground">
                {approvalStale
                  ? t("finance.detail.approval_stale_hint")
                  : approvalApproved
                    ? t("finance.detail.approval_approved_hint")
                    : approvalRejected
                      ? t("finance.detail.approval_rejected_hint")
                      : approvalUnknown
                        ? t("finance.detail.approval_unknown_hint")
                        : t("finance.detail.approval_pending_hint")}
              </p> : null}
              {approvalItem && <ToleranceSnapshot record={approvalItem} />}
              {approvalItem?.note && <p class="text-sm text-muted-foreground">{t("finance.detail.approval_note")} {approvalItem.note}</p>}
              {approvalItem?.blocked_reason === indeterminateAuthor && <p>{toleranceText.blocked()}</p>}
              {approvalUnknown ? (
                <div role="alert" class="flex items-center justify-between gap-3 text-sm">
                  <span class="text-muted-foreground">{t("finance.detail.approval_error")}</span>
                  <Button type="button" variant="outline" size="sm" onClick={() => approval.refetch()}>
                    {t("finance.detail.retry")}
                  </Button>
                </div>
              ) : (
                <div class="flex flex-wrap gap-2">
                  <a
                    class={buttonVariants({ variant: "outline", size: "sm" }) + " w-fit"}
                    href={"#/m/financeiro/aprovacoes?id=" + encodeURIComponent(session.approvalId)}
                  >
                    {t("finance.detail.approval_link")}
                  </a>
                </div>
              )}
            </div>
          ) : null}

          {isOpen ? (
            <div class="grid gap-2">
              <div class="flex flex-wrap gap-2">
                <Button
                  ref={movementTriggerRef}
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!canAct || awaitingDecision || approvalUnknown}
                  aria-describedby={[
                    blockReason ? "cash-action-block" : null,
                    awaitingDecision ? "cash-approval-block" : null,
                  ].filter(Boolean).join(" ") || undefined}
                  onClick={() => setMovementOpen(true)}
                >
                  {t("finance.detail.register")}
                </Button>
                {approvalPendingLike || approvalUnknown ? null : (
                  <Button
                    ref={closeTriggerRef}
                    type="button"
                    size="sm"
                    disabled={!canAct}
                    aria-describedby={blockReason ? "cash-action-block" : undefined}
                    onClick={() => setCloseOpen(true)}
                  >
                    {approvalEffective ? t("finance.detail.approval_conclude") : t("finance.detail.close")}
                  </Button>
                )}
              </div>
              {blockReason ? (
                <p id="cash-action-block" class="text-xs text-muted-foreground">
                  {blockReason}
                </p>
              ) : null}
              {awaitingDecision ? (
                <p id="cash-approval-block" class="text-xs text-muted-foreground">
                  {t("finance.detail.approval_blocks_movement")}
                </p>
              ) : null}
            </div>
          ) : null}

          <div class="grid gap-2">
            <h4 class="text-sm font-semibold">{t("finance.detail.movements")}</h4>
            <div class="overflow-hidden rounded-lg border">
              <Table aria-label={t("finance.detail.movements_label")}>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("finance.detail.kind")}</TableHead>
                    <TableHead class="text-right">{t("finance.detail.amount")}</TableHead>
                    <TableHead>{t("finance.detail.reason")}</TableHead>
                    <TableHead>{t("finance.detail.when")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {movements.isPending ? (
                    <TableRow aria-hidden="true">
                      <TableCell colSpan={4}>
                        <div class="h-6 w-full animate-pulse rounded bg-muted" />
                      </TableCell>
                    </TableRow>
                  ) : null}
                  {!movements.isPending && movements.isError ? (
                    <TableRow>
                      <TableCell colSpan={4}>
                        <div role="alert" class="flex items-center justify-between gap-3 py-4 text-sm">
                          <span class="text-muted-foreground">{t("finance.detail.movements_error")}</span>
                          <Button type="button" variant="outline" size="sm" onClick={() => movements.refetch()}>
                            {t("finance.detail.retry")}
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ) : null}
                  {!movements.isPending && !movements.isError && movementsRows.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={4} class="py-6 text-center text-sm text-muted-foreground" role="status">
                        {t("finance.detail.movements_empty")}
                      </TableCell>
                    </TableRow>
                  ) : null}
                  {!movements.isPending && !movements.isError
                    ? movementsRows.map((movement) => (
                        <TableRow key={movement.id}>
                          <TableCell>
                            <Badge variant={movement.kind === "in" ? "secondary" : "outline"}>
                              {MOVEMENT_KIND_LABEL[movement.kind] || movement.kind}
                            </Badge>
                          </TableCell>
                          <TableCell class="text-right tabular-nums">{formatCents(movement.amountCents)}</TableCell>
                          <TableCell class="whitespace-normal">{movement.reason || "—"}</TableCell>
                          <TableCell class="tabular-nums">{formatDateTime(movement.occurredAt)}</TableCell>
                        </TableRow>
                      ))
                    : null}
                </TableBody>
              </Table>
            </div>
          </div>
        </div>
      ) : null}

      {movementOpen && <CashDialogLoader name="MovementDialog" onClose={() => setMovementOpen(false)}>{(LoadedDialog) => <LoadedDialog
        open={movementOpen}
        onOpenChange={setMovementOpen}
        api={api}
        sessionId={sessionId}
        returnFocusRef={movementTriggerRef}
        onCreated={() => afterChange(sessionId)}
      />}</CashDialogLoader>}
      {closeOpen && <CashDialogLoader name="CloseSessionDialog" onClose={() => setCloseOpen(false)}>{(LoadedDialog) => <LoadedDialog
        open={closeOpen}
        onOpenChange={setCloseOpen}
        api={api}
        session={session}
        returnFocusRef={closeTriggerRef}
        approval={approvalEffective && approvalItem
          ? {
              id: session.approvalId,
              tolerance_applied_cents: approvalItem.tolerance_applied_cents,
              tolerance_applied_level: approvalItem.tolerance_applied_level,
              countedAmountCents: approvalItem.counted_amount_cents,
              differenceAmountCents: approvalItem.difference_amount_cents,
            }
          : null}
        onApprovalCreated={() => detail.refetch()}
        onApprovalStale={(id) => {
          setStaleApprovalId(id);
          if (id === session.approvalId) approval.refetch();
          else detail.refetch();
        }}
        onClosed={(closed) => afterChange(closed && closed.id ? closed.id : sessionId)}
      />}</CashDialogLoader>}
    </section>
  );
}
