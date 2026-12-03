import { lazy, Suspense } from "preact/compat";
import { accessRoute, canAccess } from "./access-route.js";
import { loadMessages } from "../../locales/load-app.js";
// Módulo Configurações (sempre visível) — aba "Navegação" (CW-04 §8).
import { useContext, useState } from "preact/hooks";
import { Language, locales, useMessages } from "../../i18n.js";
import messages from "../../locales/shell.pt-BR.json";
import { Card, CardContent, CardHeader } from "../../components/ui/card.jsx";
import { Label } from "../../components/ui/label.jsx";
import { saveLocalePreference } from "../../tenant/ui-preference.js";
import { NavPreferenceToggle } from "../../NavPreferenceToggle.jsx";

const AccessAdmin = lazy(() => import("./AccessAdmin.jsx"));

export default function ConfiguracoesModule({ ctx, activeTab, navMode, onNavModeChange, onLanguageChange, preferenceLoading }) {
  const t = useMessages(messages);
  const { locale } = useContext(Language);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState(false);

  async function changeLanguage(event) {
    const select = event.currentTarget;
    const next = select.value;
    select.value = locale;
    if (saving || preferenceLoading || next === locale) return;
    function scope() {
      const user = ctx.session.currentUser?.();
      return user ? user.companyId + ":" + user.id : "";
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
  if (activeTab === "access") {
    if (!allowed) return <p role="alert">403 — Acesso negado.</p>;
    return <Suspense fallback={<p role="status">Carregando…</p>}><AccessAdmin ctx={ctx} /></Suspense>;
  }

  return (
    <section class="mx-auto grid w-full max-w-[1000px] gap-4" aria-label={t("shell.module.configuracoes")}>
      <h1 class="text-xl font-semibold tracking-tight">{t("settings.page.navigation")}</h1>
      {allowed && <a href={accessRoute}>Administração de acessos</a>}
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
    </section>
  );
}
