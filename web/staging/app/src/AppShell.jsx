// CW-05/CW-06 (AppShell): envolve home/módulo/configurações. `navMode` decide
// topo×sidebar (CW-04); a barra permanece fixa (sticky) ao rolar.
//
// `modulesLoading` esmaece a barra de módulos enquanto a troca de empresa
// recarrega visible-modules (§6), sem travar o seletor. `onCompanyChanged`
// propaga a troca para o App recarregar módulos e preferência da nova empresa;
// `onLogout` liga o botão t("shell.actions.logout") à sessão real.
//
// Sidebar (§8, variante clássica): coluna fixa em ≥1024 px; abaixo disso vira
// cabeçalho compacto + faixa rolável de ícones (CW-06), nunca uma coluna
// comendo a tela.
import { useMessages } from "./i18n.js";
import messages from "./locales/shell.pt-BR.json";
import { Button } from "./components/ui/button.jsx";
import { Icon } from "./components/icon.jsx";
import { ModuleIconBar } from "./ModuleIconBar.jsx";
import { TenantSwitcher } from "./TenantSwitcher.jsx";
import { cn } from "./lib/utils.js";

function BrandMark({ onGoHome }) {
  const t = useMessages(messages);
  return (
    <Button
      type="button"
      variant="ghost"
      onClick={onGoHome}
      aria-label={t("shell.actions.home")}
      className="h-11 shrink-0 gap-2 px-2"
    >
      <img
        src="/assets/brand/amparius-logo.svg"
        alt=""
        aria-hidden="true"
        width={132}
        height={97}
        class="h-8 w-auto"
      />
      <span class="hidden text-base font-semibold text-brand-900 sm:inline">Amparius</span>
    </Button>
  );
}

export function AppShell({
  modules,
  activeModule,
  navMode,
  onSelectModule,
  onGoHome,
  switcher,
  restricted,
  client,
  user,
  activeCompanyId,
  currentCompanyId,
  onCompanyChanged,
  onLogout,
  modulesLoading,
  help,
  children,
}) {
  const t = useMessages(messages);
  const barMode = navMode === "sidebar" ? "sidebar" : "top";
  const bar = (
    <ModuleIconBar modules={modules} activeModule={activeModule} mode={barMode} onSelect={onSelectModule} />
  );
  // CW-06: em tela estreita a sidebar vira faixa horizontal, nunca coluna.
  const topBar = (
    <ModuleIconBar modules={modules} activeModule={activeModule} mode="top" onSelect={onSelectModule} />
  );
  const switcherNode = restricted ? null : (
    <TenantSwitcher
      controller={switcher}
      client={client}
      user={user}
      activeCompanyId={activeCompanyId}
      currentCompanyId={currentCompanyId}
      onCompanyChanged={onCompanyChanged}
    />
  );
  const logoutButton = (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      aria-label={t("shell.actions.logout")}
      onClick={() => onLogout && onLogout()}
    >
      <Icon name="log-out" class="size-4" />
      <span class="hidden sm:inline">{t("shell.actions.logout")}</span>
    </Button>
  );
  const barClass = modulesLoading ? "pointer-events-none opacity-60 transition-opacity" : "";

  if (barMode === "sidebar") {
    return (
      <div class="flex min-h-screen overflow-x-hidden">
        <aside class="hidden w-60 shrink-0 flex-col gap-6 border-r border-border bg-card p-4 lg:flex">
          <BrandMark onGoHome={onGoHome} />
          {switcherNode}
          <div className={cn("min-h-0 flex-1 overflow-y-auto", barClass)}>{bar}</div>
          <div class="flex items-center gap-2 border-t border-border pt-4">{help}{logoutButton}</div>
        </aside>

        <div class="flex min-w-0 flex-1 flex-col">
          <header class="flex flex-col gap-2 border-b border-border bg-card px-3 py-2 lg:hidden">
            <div class="flex items-center justify-between gap-2">
              <BrandMark onGoHome={onGoHome} />
              <div class="flex items-center gap-2">
                {help}
                {switcherNode}
                {logoutButton}
              </div>
            </div>
            <div class={cn("min-w-0", barClass)}>{topBar}</div>
          </header>
          <main class="min-w-0 flex-1 px-4 py-6 sm:px-6">{children}</main>
        </div>
      </div>
    );
  }

  return (
    <div class="flex min-h-screen flex-col overflow-x-hidden">
      <header class="sticky top-0 z-20 border-b border-border bg-card/95 backdrop-blur">
        <div class="flex flex-wrap items-center gap-2 px-3 py-2 sm:px-6">
          <BrandMark onGoHome={onGoHome} />
          {/* CW-06: abaixo de 600 px a faixa de ícones cai para a linha de
              baixo (largura total) em vez de espremer o cabeçalho. */}
          <div class={cn("order-3 w-full min-w-0 min-[600px]:order-none min-[600px]:w-auto min-[600px]:flex-1", barClass)}>
            {bar}
          </div>
          <div class="ml-auto flex shrink-0 items-center gap-2">
            {help}
            {switcherNode}
            {logoutButton}
          </div>
        </div>
      </header>
      <main class="mx-auto w-full max-w-[1200px] flex-1 px-4 py-6 sm:px-6">{children}</main>
    </div>
  );
}
