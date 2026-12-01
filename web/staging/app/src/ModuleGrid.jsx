// CW-02: grade de módulos (home). Consome o mesmo mapa de ícones e a mesma
// lista filtrada da ModuleIconBar; aqui em cards grandes. Cada card é um
// Button do shadcn (variante outline) — o card inteiro é o alvo de clique, com
// raio 14 px e ícone outline em repouso (§4).
import { Button } from "./components/ui/button.jsx";
import { Card } from "./components/ui/card.jsx";
import { Icon } from "./components/icon.jsx";
import { MODULE_ICONS } from "./icons.js";
import { cn } from "./lib/utils.js";

export function ModuleGrid({ status, modules, onSelect, onRetry }) {
  if (status === "loading") {
    return (
      <div
        class="grid grid-cols-2 gap-4 md:grid-cols-3 xl:grid-cols-4"
        aria-busy="true"
        aria-label="Carregando módulos"
      >
        {Array.from({ length: 6 }, (_, i) => (
          <Card key={i} className="h-32 animate-pulse border-border bg-muted py-0 shadow-none" />
        ))}
      </div>
    );
  }
  if (status === "error") {
    return (
      <Card role="alert" className="items-center gap-3 border-destructive/40 p-8 text-center">
        <p class="text-base font-medium">Não foi possível carregar os módulos.</p>
        <p class="text-sm text-muted-foreground">Verifique a conexão e tente novamente.</p>
        <Button type="button" className="mt-1" onClick={onRetry}>
          Tentar novamente
        </Button>
      </Card>
    );
  }
  if (!modules.length) {
    return (
      <Card role="status" className="items-center gap-2 p-8 text-center">
        <p class="text-base font-medium">Nenhum módulo liberado</p>
        <p class="text-sm text-muted-foreground">
          Nenhum módulo liberado para seu papel nesta empresa.
        </p>
      </Card>
    );
  }
  return (
    <div class="grid grid-cols-2 gap-4 md:grid-cols-3 xl:grid-cols-4">
      {modules.map((m) => (
        <Button
          key={m.id}
          type="button"
          variant="outline"
          aria-label={m.label}
          onClick={() => onSelect(m.id)}
          className={cn(
            "group h-32 flex-col gap-3 whitespace-normal rounded-xl border-border bg-card p-6 text-card-foreground shadow-sm transition",
            "hover:border-primary/40 hover:bg-card hover:shadow-md",
          )}
        >
          <span class="flex size-12 items-center justify-center rounded-md bg-accent text-primary transition-colors group-hover:bg-primary group-hover:text-primary-foreground">
            <Icon name={MODULE_ICONS[m.id]} size={32} class="size-8" />
          </span>
          <span class="text-sm font-medium">{m.label}</span>
        </Button>
      ))}
    </div>
  );
}
