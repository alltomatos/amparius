// Fonte única de ícones do client web (ADR 0052, decisão 1).
//
// Não há SVG desenhado à mão: cada nome aponta para um ícone do lucide-preact,
// importado NOMEADAMENTE (namespace impede o tree-shaking e paga o pacote
// inteiro em todo fluxo). Quem consome usa o wrapper <Icon name="..." /> —
// nenhuma tela importa "lucide-preact" diretamente.
//
// Módulo novo exige entrada aqui: `tests/icons.test.jsx` falha quando um
// módulo visível (MODULE_DEFS/ENTITLEMENT_MODULE_TO_UI) fica sem ícone.
import {
  Check,
  ChevronLeft,
  ChevronRight,
  Flower2,
  ListTree,
  LogOut,
  User,
  UserPlus,
  Package,
  Plus,
  Settings,
  Users,
  Wallet,
  X,
} from "lucide-preact";

/** nome estável -> componente lucide. Só entra o que a UI realmente usa. */
export const ICONS = {
  check: Check,
  "chevron-left": ChevronLeft,
  "chevron-right": ChevronRight,
  "flower-2": Flower2,
  menus: ListTree,
  user: User,
  "user-plus": UserPlus,
  "log-out": LogOut,
  package: Package,
  plus: Plus,
  settings: Settings,
  users: Users,
  wallet: Wallet,
  x: X,
};

/** id do módulo da UI -> nome em ICONS (não repete componente nem SVG). */
export const MODULE_ICONS = {
  financeiro: "wallet",
  funerario: "flower-2",
  cadastros: "menus",
  access_control: "users",
  estoque: "package",
  configuracoes: "settings",
};
