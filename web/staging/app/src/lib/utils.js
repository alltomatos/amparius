// Helper `cn` do shadcn (ADR 0052, decisão 3): clsx + tailwind-merge, escrito
// localmente. Nunca importar o pacote npm chamado `cn` (name squat).
import { clsx } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs) {
  return twMerge(clsx(inputs));
}
