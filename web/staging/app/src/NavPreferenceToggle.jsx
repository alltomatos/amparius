// CW-04 (§8): preferência de navegação (ícones no topo × sidebar), gravada no
// servidor por usuário/tenant.
//
// A tela lê o valor autoritativo com GET /v1/users/me/ui-preference ao montar
// (o App já leu uma vez, mas outra aba/dispositivo pode ter mudado) e grava
// com PUT. Estados obrigatórios: `loading` na leitura, `saving` na gravação e
// `error` nos dois — falha nunca vira valor aplicado (nada de otimista).
import { useMessages } from "./i18n.js";
import messages from "./locales/shell.pt-BR.json";
import { useEffect, useState } from "preact/hooks";
import { Button } from "./components/ui/button.jsx";
import { Card, CardContent, CardHeader } from "./components/ui/card.jsx";
import { Icon } from "./components/icon.jsx";
import { cn } from "./lib/utils.js";
import {
  DEFAULT_NAV_MODE,
  fetchNavPreference,
  saveNavPreference,
} from "./tenant/ui-preference.js";

export function NavPreferenceToggle({ ctx, initial, onApplied }) {
  const t = useMessages(messages);
  const OPTIONS = [
    { value: "top", label: t("settings.navigation.top"), hint: t("settings.navigation.top_hint") },
    { value: "sidebar", label: t("settings.navigation.sidebar"), hint: t("settings.navigation.sidebar_hint") },
  ];
  const [value, setValue] = useState(initial || DEFAULT_NAV_MODE);
  const [status, setStatus] = useState(initial ? "idle" : "loading");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState(null);
  const [reloadKey, setReloadKey] = useState(0);

  useEffect(() => {
    let cancelled = false;
    setStatus("loading");
    fetchNavPreference(ctx).then((result) => {
      if (cancelled) return;
      if (result.status === "error") {
        setStatus("error");
        setError({ key: "settings.navigation.read_error", code: result.code });
        return;
      }
      setValue(result.navMode);
      setStatus("idle");
      setError(null);
      if (typeof onApplied === "function") onApplied(result.navMode);
    });
    return () => {
      cancelled = true;
    };
  }, [ctx, reloadKey]);

  async function choose(next) {
    if (next === value || saving || status === "loading") return;
    setSaving(true);
    setError(null);
    const result = await saveNavPreference(ctx, next);
    setSaving(false);
    if (!result.ok) {
      // Mantém a opção anterior: só aplica o que o servidor confirmou.
      setError({ key: "settings.navigation.save_error", code: result.code });
      return;
    }
    setValue(result.navMode);
    if (typeof onApplied === "function") onApplied(result.navMode);
  }

  const busy = saving || status === "loading";

  return (
    <Card className="gap-4">
      <CardHeader>
        <h2 id="nav-preference-title" class="text-sm font-semibold">
          {t("settings.navigation.title")}
        </h2>
        <p class="text-sm text-muted-foreground">
          {t("settings.navigation.description")}
        </p>
      </CardHeader>

      <CardContent className="grid gap-3">
        {status === "loading" ? (
          <p role="status" class="text-sm text-muted-foreground">
            {t("settings.navigation.loading")}
          </p>
        ) : (
          <div role="radiogroup" aria-labelledby="nav-preference-title" class="grid gap-3 sm:grid-cols-2">
            {OPTIONS.map((option) => {
              const checked = value === option.value;
              return (
                <Button
                  key={option.value}
                  type="button"
                  variant={checked ? "secondary" : "outline"}
                  role="radio"
                  aria-checked={checked}
                  disabled={busy}
                  onClick={() => choose(option.value)}
                  className={cn(
                    "h-auto min-h-11 justify-start gap-3 whitespace-normal p-3 text-left",
                    checked && "border-primary",
                  )}
                >
                  <span
                    aria-hidden="true"
                    className={cn(
                      "mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-full border",
                      checked ? "border-primary bg-primary text-primary-foreground" : "border-input",
                    )}
                  >
                    {checked && <Icon name="check" size={11} class="size-[11px]" />}
                  </span>
                  <span>
                    <span class="block text-sm font-medium">{option.label}</span>
                    <span class="block text-xs text-muted-foreground">{option.hint}</span>
                  </span>
                </Button>
              );
            })}
          </div>
        )}

        {saving && (
          <p role="status" class="text-xs text-muted-foreground">
            {t("settings.navigation.saving")}
          </p>
        )}

        {error && (
          <div role="alert" class="grid gap-2">
            <p class="text-sm font-medium text-destructive">{t(error.key, { code: error.code })}</p>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="justify-self-start"
              onClick={() => {
                setError(null);
                setReloadKey((key) => key + 1);
              }}
            >
              {t("settings.navigation.retry")}
            </Button>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
