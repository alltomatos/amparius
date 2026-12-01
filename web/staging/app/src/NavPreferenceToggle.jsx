// CW-04 (§8): preferência de navegação (ícones no topo × sidebar), gravada no
// servidor por usuário/tenant.
//
// A tela lê o valor autoritativo com GET /v1/users/me/ui-preference ao montar
// (o App já leu uma vez, mas outra aba/dispositivo pode ter mudado) e grava
// com PUT. Estados obrigatórios: `loading` na leitura, `saving` na gravação e
// `error` nos dois — falha nunca vira valor aplicado (nada de otimista).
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

const OPTIONS = [
  { value: "top", label: "Ícones no topo", hint: "Padrão — barra fixa com os módulos." },
  { value: "sidebar", label: "Menu lateral", hint: "Coluna fixa à esquerda." },
];

export function NavPreferenceToggle({ ctx, initial, onApplied }) {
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
        setError(`Não foi possível ler sua preferência (${result.code}).`);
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
      setError(`Não foi possível salvar a preferência (${result.code}).`);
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
          Preferência de navegação
        </h2>
        <p class="text-sm text-muted-foreground">
          Vale para o seu usuário nesta empresa e é gravada no servidor.
        </p>
      </CardHeader>

      <CardContent className="grid gap-3">
        {status === "loading" ? (
          <p role="status" class="text-sm text-muted-foreground">
            Carregando sua preferência…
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
            Salvando…
          </p>
        )}

        {error && (
          <div role="alert" class="grid gap-2">
            <p class="text-sm font-medium text-destructive">{error}</p>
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
              Tentar novamente
            </Button>
          </div>
        )}
      </CardContent>
    </Card>
  );
}
