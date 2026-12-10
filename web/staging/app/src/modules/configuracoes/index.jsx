import { accessRoute, canAccess } from "./access-route.js";
import { loadMessages } from "../../locales/load-app.js";
// Módulo Configurações (sempre visível): aba "Navegação" (CW-04 §8) e aba
// "Empresa" (#260 FIN-UI-00, matriz/filiais). A aba Empresa só aparece para
// quem tem identity.company:read/write; a tela decide formulário × aviso.
import { useContext, useState } from "preact/hooks";
import { Language, locales, useMessages } from "../../i18n.js";
import messages from "../../locales/shell.pt-BR.json";
import { Card, CardContent, CardHeader } from "../../components/ui/card.jsx";
import { Label } from "../../components/ui/label.jsx";
import { saveLocalePreference } from "../../tenant/ui-preference.js";
import { NavPreferenceToggle } from "../../NavPreferenceToggle.jsx";
import { TabBar } from "../../TabBar.js";
import CompanySettings, { hasCompanyPermission } from "./CompanySettings.jsx";

export default function ConfiguracoesModule({ ctx, activeTab, onTabChange, navMode, onNavModeChange, onLanguageChange, onCompanyPromoted, preferenceLoading }) {
  const t = useMessages(messages);
  const { locale } = useContext(Language);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState(false);

  const user = ctx.session.currentUser?.();
  const showCompany = hasCompanyPermission(user, "read") || hasCompanyPermission(user, "write");
  const tab = activeTab === "company" && showCompany ? "company" : "navigation";
  const tabs = [
    { id: "navigation", label: t("settings.page.navigation") },
    ...(showCompany ? [{ id: "company", label: t("settings.page.company") }] : []),
  ];
  function selectTab(id) {
    if (onTabChange) onTabChange(id);
    else location.hash = `#/settings/${id}`;
  }

  async function changeLanguage(event) {
    const select = event.currentTarget;
    const next = select.value;
    select.value = locale;
    if (saving || preferenceLoading || next === locale) return;
    function scope() {
      const current = ctx.session.currentUser?.();
      return current ? current.companyId + ":" + current.id : "";
    }
    const currentScope = scope();
    setSaving(true);
    setError(false);
    try {
      const messages = await loadMessages(next);
      if (scope() !== currentScope) return;
      const saved = await saveLocalePreference(ctx, next);
      if (scope() === currentScope) {
        onLanguageChange({ locale: saved, messages });
      }
    } catch {
      if (scope() === currentScope) setError(true);
    } finally {
      setSaving(false);
    }
  }

  const allowed = canAccess(ctx.session.currentUser?.());

  return (
    <section class="mx-auto grid w-full max-w-[1000px] gap-4" aria-label={t("shell.module.configuracoes")}>
      <TabBar tabs={tabs} activeTab={tab} onSelect={selectTab} />
      {tab === "company" ? <CompanySettings ctx={ctx} onPromoted={onCompanyPromoted} /> : (
        <>
          <h1 class="text-xl font-semibold tracking-tight">{t("settings.page.navigation")}</h1>
          {allowed && <a href={accessRoute}>{t("shell.access.admin")}</a>}
          <NavPreferenceToggle ctx={ctx} initial={navMode} onApplied={onNavModeChange} />
          <Card className="gap-4">
            <CardHeader>
              <Label for="settings-language">{t("settings.page.language")}</Label>
            </CardHeader>
            <CardContent className="grid gap-3">
              <select
                id="settings-language"
                class="h-9 w-full rounded-md border border-input bg-background px-3 text-sm"
                value={locale}
                disabled={saving || preferenceLoading}
                onChange={changeLanguage}
              >
                {Object.entries(locales).map(([value, label]) => (
                  <option key={value} value={value} lang={value}>{label}</option>
                ))}
              </select>
              {saving && <p role="status">{t("settings.page.language_loading")}</p>}
              {error && <p role="alert">{t("settings.page.language_error")}</p>}
            </CardContent>
          </Card>
        </>
      )}
    </section>
  );
}
