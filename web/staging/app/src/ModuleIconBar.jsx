// CW-05/CW-06/CW-04 sidebar: barra de ícones de módulo, reaproveitada tanto no
// modo "top" (barra fixa) quanto "sidebar" (coluna) — só muda o eixo do
// layout, nunca a lista de módulos nem a regra de visibilidade.
//
// Rótulo (§6, regra fechada): visível em ≥960 px e em <600 px (touch não tem
// hover); em 600–959 px só tooltip, com o texto escondido visualmente mas
// ainda acessível (sr-only). O nome do botão vem SEMPRE de aria-label, então
// um controle só-ícone nunca fica sem nome.
//
// Usa o Button do shadcn (variant ghost) e o mesmo mapa de `src/icons.js` do
// ModuleGrid — não existe segundo conjunto de ícones.
import { useMessages } from "./i18n.js";
import messages from "./locales/shell.pt-BR.json";
import { Button } from "./components/ui/button.jsx";
import { Icon } from "./components/icon.jsx";
import { MODULE_ICONS } from "./icons.js";
import { cn } from "./lib/utils.js";

/** Esconde o rótulo apenas na faixa 600–959 px (só tooltip ali). */
export const MODULE_LABEL_CLASS = "min-[600px]:max-[959px]:sr-only";

export function ModuleIconBar({ modules, activeModule, mode = "top", onSelect }) {
  const t = useMessages(messages);
  const sidebar = mode === "sidebar";
  return (
    <nav
      aria-label={t("shell.menu.label")}
      class={cn(
        "flex min-w-0 items-center gap-1",
        sidebar ? "flex-col items-stretch" : "overflow-x-auto",
      )}
    >
      {modules.map((m) => {
        const active = m.id === activeModule;
        return (
          <Button
            key={m.id}
            type="button"
            variant="ghost"
            title={t(`shell.module.${m.id}`, {}, m.label)}
            aria-label={t(`shell.module.${m.id}`, {}, m.label)}
            aria-current={active ? "page" : undefined}
            onClick={() => onSelect(m.id)}
            className={cn(
              "group relative h-auto min-h-11 min-w-11 shrink-0 flex-col gap-1 whitespace-normal rounded-md px-2 py-1.5 text-muted-foreground",
              sidebar && "flex-row justify-start gap-3 px-3 text-left",
              active && "bg-accent font-semibold text-primary",
            )}
          >
            <Icon
              name={MODULE_ICONS[m.id]}
              size={sidebar ? 20 : 22}
              class={sidebar ? "size-[20px] shrink-0" : "size-[22px] shrink-0"}
            />
            <span class={cn("text-xs leading-tight", MODULE_LABEL_CLASS)}>{t(`shell.module.${m.id}`, {}, m.label)}</span>
          </Button>
        );
      })}
    </nav>
  );
}
