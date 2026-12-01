// CW-02: home do client web — saudação + grade de módulos. A visibilidade já
// vem decidida do servidor (visible-modules); esta tela só apresenta.
import { ModuleGrid } from "./ModuleGrid.jsx";

function subtitle(status, count) {
  if (status === "loading") return "Carregando os módulos liberados para o seu papel.";
  if (status === "error") return "Não foi possível confirmar seus módulos agora.";
  if (count === 1) return "1 módulo liberado para o seu papel nesta empresa.";
  return `${count} módulos liberados para o seu papel nesta empresa.`;
}

export function Home({ status, modules, onSelect, onRetry }) {
  const count = status === "success" ? modules.length : 0;
  return (
    <div class="mx-auto grid w-full max-w-[1000px] gap-8">
      <header class="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 class="text-2xl font-semibold tracking-tight">Módulos disponíveis</h1>
          <p class="mt-1 text-sm text-muted-foreground">{subtitle(status, count)}</p>
        </div>
      </header>

      <ModuleGrid status={status} modules={modules} onSelect={onSelect} onRetry={onRetry} />
    </div>
  );
}
