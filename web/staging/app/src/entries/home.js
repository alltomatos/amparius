// Entrada de MEDIÇÃO da home autenticada (ADR 0052, decisão 7). Só reexports
// das telas atuais; ver src/entries/login.js.
export { AppShell } from "../AppShell.js";
export { ModuleGrid } from "../ModuleGrid.js";
export { ModuleIconBar } from "../ModuleIconBar.js";
export { TenantSwitcher } from "../TenantSwitcher.js";
export { createSwitchController } from "../tenant/switch-controller.js";
export { NavPreferenceToggle, fetchNavPreference, saveNavPreference } from "../NavPreferenceToggle.js";
export { visibleModules, findModule, MODULE_DEFS } from "../modules.js";
