// Aba Caixa do módulo Financeiro (fatia 5): lista de sessões + detalhe/
// reconciliação + ações de escrita. Substitui a lista em <ul> da fatia 3.
//
// Regras de escopo:
// - tenant_id e user_id vêm do contexto autenticado (ctx.session.currentUser),
//   nunca de header;
// - sem sessão resolvida a aba não monta tabela nem consulta: queryKey sem
//   tenant/user cruzaria empresas (ADR 0052, decisão 5);
// - o cancelQueries()+clear() da troca de empresa é global (src/tenant/
//   switch-company.js) e continua valendo: aqui só se usam as chaves escopadas.
import { useMessages } from "../../i18n.js";
import { useToleranceText } from "./ToleranceSnapshot.jsx";
import messages from "../../locales/finance.pt-BR.json";
import { Suspense, lazy } from "preact/compat";
import { useRef, useState } from "preact/hooks";
import { QueryClientProvider, useQueryClient } from "@tanstack/preact-query";

import { Button } from "../../components/ui/button.jsx";
import { getQueryClient } from "../../tenant/query.js";
import { canWriteFinance } from "./cash.js";
import { CashSessionsTable } from "./CashSessionsTable.jsx";
import { CashSessionDetail } from "./CashSessionDetail.jsx";
import { accessScope } from "../configuracoes/access-api.js";
import { CashPointsPanel } from "./CashPointsPanel.jsx";
import { CashTolerancePanel } from "./CashTolerancePanel.jsx";
import { configureTolerance } from "./cash-tolerances.js";
import { CashDialogLoader } from "./CashDialogLoader.jsx";

// Lote de tesouraria: chunk próprio, só baixado ao abrir (orçamento do Financeiro).
const CashBatchPanel = lazy(() => import("./CashBatchPanel.jsx"));

export function CaixaPanel({ ctx, detailId }) {
  const [showPoints, setShowPoints] = useState(false);
  const t = useMessages(messages);
  const user = ctx.session.currentUser ? ctx.session.currentUser() : null;
  if (!user || !user.id || !user.companyId) {
    // Sem sessão resolvida ainda: nunca monta a tabela sem tenant/user.
    return (
      <div class="p-6 text-sm text-muted-foreground" aria-busy="true">
        {t("finance.cash.loading")}
      </div>
    );
  }
  const scope = accessScope(ctx);
  return (
    <QueryClientProvider client={getQueryClient()}>
      <CaixaView key={`${scope?.tenantId}:${user.companyId}:${user.id}:${detailId || ""}`} detailId={detailId} user={user} api={ctx.clientAPI} ctx={ctx} scope={scope}
        showPoints={showPoints} togglePoints={() => setShowPoints(!showPoints)} />
    </QueryClientProvider>
  );
}

function CaixaView({ user, api, detailId, ctx, scope, showPoints, togglePoints }) {
  const t = useMessages(messages);
  const toleranceText = useToleranceText();
  const client = useQueryClient();
  const [status, setStatus] = useState("all");
  const params = new URLSearchParams("id=" + (detailId || ""));
  const routeId = params.get("id");
  const batchId = routeId?.startsWith("batch:") ? routeId.slice(6) : null;
  const [selectedId, setSelectedId] = useState(batchId ? null : routeId || null);
  const [openDialog, setOpenDialog] = useState(false);
  const [showTolerance, setShowTolerance] = useState(false);
  const [showBatches, setShowBatches] = useState(Boolean(batchId));
  const [notice, setNotice] = useState(null);
  const openTriggerRef = useRef(null);

  const canWrite = canWriteFinance(user);

  // Invalida só as consultas do caixa: a tabela de títulos tem chave própria
  // e não precisa refazer a busca porque o caixa mudou.
  function refreshCash() {
    return Promise.all([
      client.invalidateQueries({ queryKey: ["finance", "cash-sessions"] }),
      client.invalidateQueries({ queryKey: ["finance", "cash-session"] }),
      client.invalidateQueries({ queryKey: ["finance", "cash-movements"] }),
    ]);
  }

  function handleOpened(session) {
    setNotice("finance.cash.opened");
    if (session && session.id) setSelectedId(session.id);
    refreshCash();
  }

  function handleChanged(sessionId) {
    if (sessionId) setSelectedId(sessionId);
    refreshCash();
  }

  return (
    <div class="grid gap-4">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="grid gap-1">
          <h2 class="text-lg font-semibold">{t("finance.cash.title")}</h2>
          <p class="text-sm text-muted-foreground">
            {t("finance.cash.description")}
          </p>
        </div>
        <Button
          ref={openTriggerRef}
          type="button"
          disabled={!canWrite}
          aria-describedby={!canWrite ? "cash-write-block" : undefined}
          onClick={() => setOpenDialog(true)}
        >
          {t("finance.cash.open")}
        </Button>
      </div>

      {!canWrite ? (
        <p id="cash-write-block" class="text-sm text-muted-foreground">
          {t("finance.cash.read_only")}
        </p>
      ) : null}

      {notice ? (
        <p role="status" class="text-sm text-muted-foreground">
          {t(notice)}
        </p>
      ) : null}

      {scope && user.effectivePermissions?.includes("finance:read") && <div class="grid gap-3">
        <div>
          <Button type="button" variant="outline" aria-expanded={showPoints}
            onClick={togglePoints}>{t("finance.cashPoints.title")}</Button>
        </div>
        {showPoints && <CashPointsPanel ctx={ctx} scope={scope} canWrite={canWrite} />}
      </div>}

      {scope && user.effectivePermissions?.includes("finance:read") && <div class="grid min-w-0 gap-3">
        <div><Button type="button" variant="outline" aria-expanded={showBatches}
          onClick={() => setShowBatches(!showBatches)}>{t("finance.cashBatch.open")}</Button></div>
        {showBatches && <Suspense fallback={<p class="text-sm text-muted-foreground" role="status">{t("finance.cashBatch.loading")}</p>}>
          <CashBatchPanel ctx={ctx} scope={scope} user={user} batchId={batchId} rejectionId={params.get("rejeicao")} /></Suspense>}
      </div>}

      {scope && (user.effectivePermissions?.includes("finance:read") || user.effectivePermissions?.includes(configureTolerance)) && <div class="grid min-w-0 gap-3">
        <div><Button type="button" variant="outline" aria-expanded={showTolerance}
          onClick={() => setShowTolerance(!showTolerance)}>{toleranceText.open()}</Button></div>
        {showTolerance && <CashTolerancePanel ctx={ctx} scope={scope} />}
      </div>}

      <CashSessionsTable
        tenantId={user.companyId}
        userId={user.id}
        api={api}
        status={status}
        onStatusChange={(next) => {
          setStatus(next);
          setSelectedId(null);
        }}
        selectedId={selectedId}
        onSelect={(id) => {
          setNotice(null);
          setSelectedId(id);
        }}
      />

      {selectedId ? (
        <CashSessionDetail
          key={selectedId}
          tenantId={user.companyId}
          userId={user.id}
          api={api}
          ctx={ctx}
          sessionId={selectedId}
          canWrite={canWrite}
          onChanged={handleChanged}
          onHide={() => setSelectedId(null)}
        />
      ) : null}

      {openDialog && <CashDialogLoader name="OpenCashDialog" onClose={() => setOpenDialog(false)}>{(LoadedDialog) => <LoadedDialog
        open={openDialog}
        onOpenChange={setOpenDialog}
        api={api}
        user={user}
        returnFocusRef={openTriggerRef}
        onOpened={handleOpened}
        onViewOpenSessions={() => {
          setStatus("open");
          setSelectedId(null);
          setNotice("finance.cash.open_only");
        }}
      />}</CashDialogLoader>}
    </div>
  );
}
