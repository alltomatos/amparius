// Módulo Configurações (sempre visível) — aba "Navegação" (CW-04 §8).
import { NavPreferenceToggle } from "../../NavPreferenceToggle.jsx";

export default function ConfiguracoesModule({ ctx, navMode, onNavModeChange }) {
  return (
    <section class="mx-auto grid w-full max-w-[1000px] gap-4" aria-label="Configurações">
      <h1 class="text-xl font-semibold tracking-tight">Navegação</h1>
      <NavPreferenceToggle ctx={ctx} initial={navMode} onApplied={onNavModeChange} />
    </section>
  );
}
