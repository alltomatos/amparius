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
import { useRef, useState } from "preact/hooks";
import { QueryClientProvider, useQueryClient } from "@tanstack/preact-query";

import { Button } from "../../components/ui/button.jsx";
import { getQueryClient } from "../../tenant/query.js";
import { canWriteFinance } from "./cash.js";
import { CashSessionsTable } from "./CashSessionsTable.jsx";
import { CashSessionDetail } from "./CashSessionDetail.jsx";
import { OpenCashDialog } from "./CashDialogs.jsx";

export function CaixaPanel({ ctx }) {
  const user = ctx.session.currentUser ? ctx.session.currentUser() : null;
  if (!user || !user.id || !user.companyId) {
    // Sem sessão resolvida ainda: nunca monta a tabela sem tenant/user.
    return (
      <div class="p-6 text-sm text-muted-foreground" aria-busy="true">
        Carregando…
      </div>
    );
  }
  return (
    <QueryClientProvider client={getQueryClient()}>
      <CaixaView user={user} api={ctx.clientAPI} />
    </QueryClientProvider>
  );
}

function CaixaView({ user, api }) {
  const client = useQueryClient();
  const [status, setStatus] = useState("all");
  const [selectedId, setSelectedId] = useState(null);
  const [openDialog, setOpenDialog] = useState(false);
  const [notice, setNotice] = useState(null);
  const openTriggerRef = useRef(null);

  const canWrite = canWriteFinance(user.roles);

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
    setNotice("Sessão de caixa aberta.");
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
          <h2 class="text-lg font-semibold">Caixa</h2>
          <p class="text-sm text-muted-foreground">
            Abertura, movimentos, reconciliação e fechamento das sessões de caixa.
          </p>
        </div>
        <Button
          ref={openTriggerRef}
          type="button"
          disabled={!canWrite}
          aria-describedby={!canWrite ? "cash-write-block" : undefined}
          onClick={() => setOpenDialog(true)}
        >
          Abrir caixa
        </Button>
      </div>

      {!canWrite ? (
        <p id="cash-write-block" class="text-sm text-muted-foreground">
          Seu perfil tem acesso de leitura ao financeiro. Abrir caixa exige a permissão finance:write (owner, admin ou
          manager).
        </p>
      ) : null}

      {notice ? (
        <p role="status" class="text-sm text-muted-foreground">
          {notice}
        </p>
      ) : null}

      <CashSessionsTable
        // Remonta ao trocar empresa/usuário: página, cursores e filtro não
        // atravessam tenants (P1 da fatia 5).
        key={`${user.companyId}:${user.id}`}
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
          tenantId={user.companyId}
          userId={user.id}
          api={api}
          sessionId={selectedId}
          canWrite={canWrite}
          onChanged={handleChanged}
          onHide={() => setSelectedId(null)}
        />
      ) : null}

      <OpenCashDialog
        open={openDialog}
        onOpenChange={setOpenDialog}
        api={api}
        returnFocusRef={openTriggerRef}
        onOpened={handleOpened}
        onViewOpenSessions={() => {
          setStatus("open");
          setSelectedId(null);
          setNotice("Mostrando apenas as sessões abertas.");
        }}
      />
    </div>
  );
}
