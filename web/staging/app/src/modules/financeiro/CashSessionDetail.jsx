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
import { useRef, useState } from "preact/hooks";
import { useQuery } from "@tanstack/preact-query";

import { Badge } from "../../components/ui/badge.jsx";
import { Button } from "../../components/ui/button.jsx";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "../../components/ui/table.jsx";
import { DifferenceCell } from "./CashDifference.jsx";
import { CloseSessionDialog, MovementDialog } from "./CashDialogs.jsx";
import { SESSION_STATUS_VARIANT, sessionStatusLabel, toCents } from "./cash.js";
import { formatCents, formatDateTime, shortId } from "./format.js";
import { financeCashMovementsKey, financeCashSessionKey } from "../../tenant/query.js";

const MOVEMENT_KIND_LABEL = { in: "Entrada", out: "Saída" };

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
export function CashSessionDetail({ tenantId, userId, api, sessionId, canWrite, onChanged, onHide }) {
  const [movementOpen, setMovementOpen] = useState(false);
  const [closeOpen, setCloseOpen] = useState(false);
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
  const isOpen = !!session && session.status === "open";
  // Quem abriu a sessão é quem opera o caixa dela.
  // ATENÇÃO: isto é convenção desta tela, não regra do servidor. O backend
  // aceita fechar/movimentar uma sessão aberta por outro usuário, desde que
  // quem chama tenha finance:write (CloseCashSession grava closed_by = quem
  // fechou). A UI restringe para evitar fechamento por engano e diz o motivo;
  // se o produto quiser a regra de verdade, é demanda de backend (impedir
  // operação por quem não abriu, ou devolver o operador/permissão da sessão) —
  // encaminhada ao Engenheiro Go, fora desta fatia.
  const ownsSession = !!session && (!session.userId || session.userId === userId);
  const blockReason = !canWrite
    ? "Seu perfil tem acesso de leitura ao financeiro. Abrir, movimentar e fechar caixa exigem finance:write."
    : !ownsSession
      ? "Esta sessão foi aberta por outro usuário. Por convenção desta tela, movimentar e fechar ficam com quem abriu — o servidor ainda aceita qualquer usuário com finance:write."
      : null;
  const canAct = isOpen && !blockReason;

  function afterChange(id) {
    if (typeof onChanged === "function") onChanged(id);
  }

  const movementsRows = movements.data || [];

  return (
    <section aria-label="Detalhe da sessão de caixa" class="grid gap-4 rounded-lg border p-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2">
          <h3 class="text-base font-semibold">Sessão de caixa</h3>
          {session ? (
            <Badge variant={SESSION_STATUS_VARIANT[session.status] || "outline"}>
              {sessionStatusLabel(session.status)}
            </Badge>
          ) : null}
        </div>
        <Button type="button" variant="ghost" size="sm" onClick={onHide}>
          Ocultar detalhe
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
          <span class="text-muted-foreground">Não foi possível carregar a sessão de caixa.</span>
          <Button type="button" variant="outline" size="sm" onClick={() => detail.refetch()}>
            Tentar novamente
          </Button>
        </div>
      ) : null}

      {session ? (
        <div class="grid gap-4">
          <div class="flex flex-wrap gap-x-6 gap-y-1 text-sm text-muted-foreground">
            <span>
              Aberta em <span class="text-foreground tabular-nums">{formatDateTime(session.openedAt)}</span>
            </span>
            <span>
              Fechada em <span class="text-foreground tabular-nums">{formatDateTime(session.closedAt)}</span>
            </span>
            <span>
              Operador{" "}
              <span class="font-mono text-xs text-foreground" title={session.userId || ""}>
                {session.userId ? shortId(session.userId) : "não informado"}
              </span>
            </span>
          </div>

          <dl class="grid gap-4 sm:grid-cols-3">
            <SummaryItem label="Abertura">{formatCents(session.openingAmountCents)}</SummaryItem>
            <SummaryItem label="Entradas">{formatCents(session.movementInCents)}</SummaryItem>
            <SummaryItem label="Saídas">{formatCents(session.movementOutCents)}</SummaryItem>
            <SummaryItem label="Baixas em dinheiro" hint="Pagamentos recebidos em espécie nesta sessão.">
              {formatCents(toCents(session.paymentsByMethodCents?.cash) ?? 0n)}
            </SummaryItem>
            <SummaryItem label="Esperado" hint="Abertura + entradas − saídas + baixas em dinheiro.">
              {formatCents(session.expectedAmountCents)}
            </SummaryItem>
            <SummaryItem label="Contado">
              {session.countedAmountCents === null || session.countedAmountCents === undefined ? (
                <EmptyValue />
              ) : (
                formatCents(session.countedAmountCents)
              )}
            </SummaryItem>
          </dl>

          <div class="flex flex-wrap items-center gap-2 text-sm">
            <span class="text-muted-foreground">Diferença:</span>
            <DifferenceCell value={session.differenceAmountCents} />
            {isOpen ? (
              <span class="text-xs text-muted-foreground">
                (apuração persistida no fechamento; o esperado acima é o cálculo atual do servidor)
              </span>
            ) : null}
          </div>

          {session.note ? <p class="text-sm text-muted-foreground">Observação do fechamento: {session.note}</p> : null}

          {isOpen ? (
            <div class="grid gap-2">
              <div class="flex flex-wrap gap-2">
                <Button
                  ref={movementTriggerRef}
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={!canAct}
                  aria-describedby={blockReason ? "cash-action-block" : undefined}
                  onClick={() => setMovementOpen(true)}
                >
                  Registrar movimento
                </Button>
                <Button
                  ref={closeTriggerRef}
                  type="button"
                  size="sm"
                  disabled={!canAct}
                  aria-describedby={blockReason ? "cash-action-block" : undefined}
                  onClick={() => setCloseOpen(true)}
                >
                  Fechar caixa
                </Button>
              </div>
              {blockReason ? (
                <p id="cash-action-block" class="text-xs text-muted-foreground">
                  {blockReason}
                </p>
              ) : null}
            </div>
          ) : null}

          <div class="grid gap-2">
            <h4 class="text-sm font-semibold">Movimentos</h4>
            <div class="overflow-hidden rounded-lg border">
              <Table aria-label="Movimentos da sessão de caixa">
                <TableHeader>
                  <TableRow>
                    <TableHead>Tipo</TableHead>
                    <TableHead class="text-right">Valor</TableHead>
                    <TableHead>Motivo</TableHead>
                    <TableHead>Quando</TableHead>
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
                          <span class="text-muted-foreground">Não foi possível carregar os movimentos.</span>
                          <Button type="button" variant="outline" size="sm" onClick={() => movements.refetch()}>
                            Tentar novamente
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ) : null}
                  {!movements.isPending && !movements.isError && movementsRows.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={4} class="py-6 text-center text-sm text-muted-foreground" role="status">
                        Nenhum movimento registrado nesta sessão.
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

      <MovementDialog
        open={movementOpen}
        onOpenChange={setMovementOpen}
        api={api}
        sessionId={sessionId}
        returnFocusRef={movementTriggerRef}
        onCreated={() => afterChange(sessionId)}
      />
      <CloseSessionDialog
        open={closeOpen}
        onOpenChange={setCloseOpen}
        api={api}
        session={session}
        returnFocusRef={closeTriggerRef}
        onClosed={(closed) => afterChange(closed && closed.id ? closed.id : sessionId)}
      />
    </section>
  );
}
