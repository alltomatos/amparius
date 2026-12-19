// CW-05 (§6 requisito 7): TenantSwitcher reaproveita company-switch.js
// (lógica de GET /v1/companies + POST /v1/auth/refresh com companyId) sem
// reescrita — só o shell visual é novo. Em erro (TENANT_MISMATCH/
// COMPANY_NOT_ALLOWED/PERMISSION_DENIED), company-switch.js já chama
// onBlocked mantendo a empresa anterior ativa; este componente mostra a
// mensagem amigável do catálogo, nunca o código cru do servidor.
//
// Troca bem-sucedida avisa o AppShell (onCompanyChanged) para recarregar
// visible-modules e a preferência da NOVA empresa, nunca manter a grade da
// anterior (critério 1 de CW-05). A recusa mantém a empresa anterior ativa e
// mostra mensagem amigável do catálogo (nunca o código cru do servidor).
//
// Não usa hook do TanStack Query: o QueryClient é opcional (`client`) e só
// existe quando algum módulo consultou o servidor. Sem ele, o clear da troca
// acontece sobre a instância única já criada (tenant/query.js).
import { useMessages } from "./i18n.js";
import messages from "./locales/shell.pt-BR.json";
import { useEffect, useState } from "preact/hooks";
import { switchCompanyTenant } from "./tenant/switch-company.js";

const switchErrorKeys = {
  COMPANY_NOT_ALLOWED: "shell.company.denied",
  REFRESH_INVALID: "shell.company.session_invalid",
  REFRESH_REUSE_DETECTED: "shell.company.session_invalid",
  TENANT_MISMATCH: "shell.company.mismatch",
};

function switchErrorMessage(t, code) {
  if (code === "SESSION_CLOSED") return ""; // sem codigo cru: troca encerrada em silencio
  return t(switchErrorKeys[code] || "shell.company.error");
}

// Falha ao carregar GET /v1/companies não é falha de troca: 403 vira falta de
// permissão para listar empresas; qualquer outra (rede/servidor) vira falha
// de carregamento da lista.
function isLoadDenied(err) {
  return Boolean(err) && (err.status === 403 ||
    err.code === "PERMISSION_DENIED" || /NO_PERMISSION$/.test(String(err.code || "")));
}

export function TenantSwitcher({
  controller,
  client,
  user,
  activeCompanyId,
  currentCompanyId,
  onCompanyChanged,
  onLogout,
}) {
  const t = useMessages(messages);
  const [state, setState] = useState({
    status: "loading",
    companies: [],
    active: activeCompanyId || null,
    error: null,
  });

  useEffect(() => {
    let cancelled = false;
    if (!controller) {
      setState({ status: "empty", companies: [], active: activeCompanyId || null, error: null });
      return undefined;
    }
    controller
      .loadCompanies()
      .then(() => {
        if (cancelled) return;
        const companies = controller.listCompanies();
        const active = activeCompanyId || (companies[0] && companies[0].id) || null;
        setState({ status: companies.length ? "idle" : "empty", companies, active, error: null });
      })
      .catch((err) => {
        if (cancelled) return;
        setState({
          status: "load-error",
          companies: [],
          active: activeCompanyId || null,
          error: isLoadDenied(err) ? "load_denied" : "load_error",
        });
      });
    return () => {
      cancelled = true;
    };
  }, [controller]);

  async function handleSwitch(companyId) {
    if (!controller || !companyId || companyId === state.active) return;
    const previous = state.active;
    try {
      // Ordem única da troca (src/tenant/switch-company.js): loading ANTES de
      // qualquer mudança, switchTo, pós-condição da empresa, clear do cache, e
      // só então o novo ativo. Nada aqui limpa cache nem troca o ativo sozinho.
      await switchCompanyTenant({
        client,
        companyId,
        currentCompanyId,
        switchTo: (id) => controller.switchTo(id),
        onBeforeSwitch: () => setState((s) => Object.assign({}, s, { status: "loading" })),
        onSwitched: (id) => {
          // Recarrega módulos/preferência da nova empresa antes de pintar o
          // novo nome: os dois setStates caem no mesmo lote, sem frame com
          // "empresa nova + grade antiga".
          if (typeof onCompanyChanged === "function") onCompanyChanged(id);
          setState((s) => Object.assign({}, s, { status: "idle", active: id, error: null }));
        },
        onRejected: (result) => {
          // Recusa: mantém a empresa anterior (nunca troca "no escuro"), o
          // cache dela intacto e mostra o código do servidor.
          setState((s) =>
            Object.assign({}, s, { status: "error", active: previous, error: result.code }),
          );
        },
      });
    } catch (err) {
      setState((s) =>
        Object.assign({}, s, {
          status: "error",
          active: previous,
          error: (err && err.code) || "ERRO_DESCONHECIDO",
        }),
      );
    }
  }

  const email = user && user.email;

  return (
    <div class="flex min-w-0 items-center gap-2">
      {state.status !== "empty" && state.status !== "load-error" && (
        <select
          data-company-switcher
          aria-label={t("shell.company.switch")}
          disabled={state.status === "loading"}
          value={state.active || ""}
          onChange={(e) => handleSwitch(e.currentTarget.value)}
          class="h-9 max-w-[220px] min-w-0 truncate rounded-md border border-input bg-background px-2 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-50"
        >
          {state.companies.map((c) => (
            <option key={c.id} value={c.id}>
              {c.legalName || c.name}
            </option>
          ))}
        </select>
      )}
      {state.status === "error" && switchErrorMessage(t, state.error) && (
        <span role="alert" class="text-xs font-medium text-destructive">
          {switchErrorMessage(t, state.error)}
        </span>
      )}
      {state.status === "load-error" && (
        <span role="alert" class="text-xs font-medium text-destructive">
          {t("shell.company." + state.error)}
        </span>
      )}
      {email && (
        <span class="hidden max-w-[180px] truncate text-xs text-muted-foreground md:inline">{email}</span>
      )}
    </div>
  );
}
