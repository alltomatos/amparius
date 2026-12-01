// Entrada de MEDIÇÃO do fluxo Financeiro (ADR 0052, decisão 7). Importa
// estaticamente o módulo que hoje é lazy para medir o pior caso do fluxo; as
// telas são as atuais, sem reescrita.
export { AppShell } from "../AppShell.js";
export { ModuleShell } from "../ModuleShell.js";
export { visibleModules } from "../modules.js";
export { default as FinanceiroModule } from "../modules/financeiro/index.js";
