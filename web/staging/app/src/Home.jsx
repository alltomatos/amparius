// CW-02: home do client web — saudação + grade de módulos. A visibilidade já
// vem decidida do servidor (visible-modules); esta tela só apresenta.
import { useMessages } from "./i18n.js";
import messages from "./locales/shell.pt-BR.json";
import { ModuleGrid } from "./ModuleGrid.jsx";

function subtitle(t, status, count) {
  if (status === "loading") return t("home.modules.loading");
  if (status === "error") return t("home.modules.error");
  if (count === 1) return t("home.modules.one");
  return `${count} módulos liberados para o seu papel nesta empresa.`;
}

export function Home({ status, modules, onSelect, onRetry }) {
  const t = useMessages(messages);
  const count = status === "success" ? modules.length : 0;
  return (
    <div class="mx-auto grid w-full max-w-[1000px] gap-8">
      <header class="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 class="text-2xl font-semibold tracking-tight">{t("home.modules.heading")}</h1>
          <p class="mt-1 text-sm text-muted-foreground">{subtitle(t, status, count)}</p>
        </div>
      </header>

      <ModuleGrid status={status} modules={modules} onSelect={onSelect} onRetry={onRetry} />
    </div>
  );
}
