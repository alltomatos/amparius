// CW-01: classes fixas do login, com a mesma apar?ncia dos primitivos shadcn.
// As classes j? est?o combinadas para dispensar tailwind-merge no primeiro render.
//
// O que NÃO muda: `auth-session.js`, `auth-catalog.js` e o contrato /v1/auth/*.
// `createLoginFlow` continua sendo o único caminho para `session.login`, e o
// retorno `company_selection_required` abre o seletor de empresa e reenvia com
// companyId — mesmo fluxo de web/staging/login.js.
//
// Critérios da §3 de docs/design/ux-navegacao-modulos-client-web.md:
//   1. sucesso sem MFA navega direto (onAuthenticated);
//   2. MFA_REQUIRED abre o campo de código sem perder e-mail/senha;
//   3. credencial inválida nunca enumera usuário — mesma mensagem sempre;
//   4. offline desabilita o botão e mostra banner; reconectar reabilita;
//   5. contraste garantido pelo painel de marca sólido (texto branco);
//   6. sessão expirada preserva a rota de destino (resolvida no App).
//
// CSP: nenhum componente aplica estilo inline (nem por atributo, nem pela
// propriedade de estilo do elemento); o spinner é `animate-spin` do Tailwind
// compilado, não <style> em runtime.
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import { readRememberedEmail, rememberEmail } from "./remember-email.js";
import { Language, useMessages } from "./i18n.js";
import messages from "./locales/login.pt-BR.json";
import { sessionExpiredText } from "./locales/session-expired.js";
import { createLoginFlow } from "./login-controller.js";
import { Root as LoginLabel } from "@radix-ui/react-label";

const buttonClass = "inline-flex shrink-0 items-center justify-center gap-2 rounded-md text-sm font-medium whitespace-nowrap transition-all outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:pointer-events-none disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4";
const labelClass = "flex items-center gap-2 text-sm leading-none font-medium select-none group-data-[disabled=true]:pointer-events-none group-data-[disabled=true]:opacity-50 peer-disabled:cursor-not-allowed peer-disabled:opacity-50";
const inputClass = "h-9 w-full min-w-0 rounded-md border border-input bg-transparent px-3 py-1 text-base shadow-xs transition-[color,box-shadow] outline-none selection:bg-primary selection:text-primary-foreground file:inline-flex file:h-7 file:border-0 file:bg-transparent file:text-sm file:font-medium file:text-foreground placeholder:text-muted-foreground disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-50 md:text-sm dark:bg-input/30 focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-invalid:border-destructive aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40";

// Códigos que respondem à mesma mensagem. Qualquer variação de "não existe",
// "senha errada" ou "tenant ambíguo" cai aqui: o usuário nunca descobre se o
// e-mail existe (anti-enumeração, §3 critério 3).
// Lacuna de contrato conhecida: /v1/auth/login v1 recebe {email,password,
// companyId} e não tem campo de OTP. O campo de código aparece e é preservado
// (critério 2), mas o envio continua e-mail/senha até o contrato/backend
// aceitarem o código — não inventar payload aqui (acionar o Engenheiro Go).
const GENERIC_CREDENTIAL_CODES = new Set([
  "INVALID_CREDENTIALS",
  "AMBIGUOUS_TENANT_RESOLUTION",
  "USER_NOT_FOUND",
  "INVALID_PASSWORD",
]);
const ATTEMPTS_BEFORE_HINT = 3;
// Decisão do Analista (opção a) para o contrato /v1/auth/login v1, que não tem
// campo de OTP: em `status === "mfa"` NÃO se chama o fluxo de novo. A tela
// informa que o recurso ainda não está habilitado em vez de inventar payload.
export const MFA_NOT_ENABLED_MESSAGE = messages["auth.login.mfa_disabled"];

function catalogError(catalog, code) {
  if (catalog && typeof catalog.errorMessage === "function") return catalog.errorMessage(code);
  if (catalog && catalog.CATALOG && code) return catalog.CATALOG[`errors.AUTH.${code}`] || "";
  return "";
}

export function Login({ ctx, catalog, onAuthenticated, initialEmail, sessionExpired }) {
  const t = useMessages(messages);
  const { locale } = useContext(Language);
  const [form, setForm] = useState(() => ({ email: initialEmail || readRememberedEmail(), password: "", mfaCode: "" }));
  const [remember, setRemember] = useState(() => Boolean(form.email));
  const [status, setStatus] = useState("idle"); // idle | loading | error | mfa
  const [selecting, setSelecting] = useState(false);
  const [message, setMessage] = useState("");
  // gntFjdb1: a faixa de sessao expirada vale so para a tentativa seguinte;
  // some no primeiro envio (erro de credenciais mostra so o alerta dele).
  const peerNotice = ctx.session?.peerLogoutNotice?.(locale);
  const [showExpired, setShowExpired] = useState(sessionExpired || peerNotice);
  const sessionNotice = showExpired && (peerNotice || sessionExpiredText(locale));
  const [attempts, setAttempts] = useState(0);
  const [companies, setCompanies] = useState([]);
  const [pendingCompany, setPendingCompany] = useState("");
  const [pendingCredentials, setPendingCredentials] = useState(null);
  const [online, setOnline] = useState(
    typeof navigator === "undefined" ? true : navigator.onLine,
  );

  const emailRef = useRef(null);
  const codeRef = useRef(null);
  const flow = createLoginFlow(ctx.session);

  // §3 critério 4: reconectar remove o banner e reabilita o botão sem reload.
  useEffect(() => {
    function onOnline() {
      setOnline(true);
    }
    function onOffline() {
      setOnline(false);
    }
    window.addEventListener("online", onOnline);
    window.addEventListener("offline", onOffline);
    return () => {
      window.removeEventListener("online", onOnline);
      window.removeEventListener("offline", onOffline);
    };
  }, []);

  // §3 idle: foco no e-mail; MFA: foco no código, sem tocar nos campos acima.
  useEffect(() => {
    if (selecting) return;
    if (status === "mfa" && codeRef.current) {
      codeRef.current.focus();
    } else if (status === "idle" && emailRef.current) {
      emailRef.current.focus();
    }
  }, [selecting, status]);

  function setField(name, value) {
    if (name === "email" && !value.trim()) rememberEmail("");
    setForm((current) => ({ ...current, [name]: value }));
  }

  async function submit(e) {
    e.preventDefault();
    if (!online || status === "loading") return;
    // Contrato v1 sem OTP: com MFA pendente, nada é enviado. Não inventar
    // `mfaCode` no payload — o campo fica desabilitado com aviso.
    if (status === "mfa") return;
    setShowExpired(false);

    if (!selecting && !form.email.trim()) {
      setStatus("error");
      setMessage(t("auth.login.email_required"));
      attemptsReset();
      return;
    }
    if (!selecting && !form.password) {
      setStatus("error");
      setMessage(t("auth.login.password_required"));
      attemptsReset();
      return;
    }

    setStatus("loading");
    setMessage("");
    try {
      const result = await flow.submit({
        email: selecting && pendingCredentials ? pendingCredentials.email : form.email,
        password: selecting && pendingCredentials ? pendingCredentials.password : form.password,
        ...(selecting ? { companyId: pendingCompany } : {}),
      });

      if (result.status === "company_selection_required") {
        // Senha validada: guarda as credenciais para o reenvio com companyId.
        setPendingCredentials({ email: form.email, password: form.password });
        setCompanies(result.companies);
        setPendingCompany((result.companies[0] && result.companies[0].id) || "");
        setStatus("idle");
        setSelecting(true);
        return;
      }

      if (remember) rememberEmail(form.email.trim());
      onAuthenticated(form.email);
    } catch (err) {
      handleAuthError(err);
    }
  }

  function handleAuthError(err) {
    const code = err && err.code;
    setShowExpired(false);

    if (code === "MFA_REQUIRED") {
      // §3 critério 2: estado muda, `form` fica intacto.
      setStatus("mfa");
      setMessage("");
      return;
    }
    if (code === "MFA_INVALID" || code === "TOTP_INVALID") {
      setStatus("mfa");
      setMessage(catalogError(catalog, "TOTP_INVALID"));
      return;
    }

    const nextAttempts = attempts + 1;
    setAttempts(nextAttempts);
    setStatus("error");

    if (!code || GENERIC_CREDENTIAL_CODES.has(code)) {
      setMessage(t("auth.login.credentials"));
      return;
    }
    setMessage(catalogError(catalog, code) || t("auth.login.credentials"));
  }

  function attemptsReset() {
    setAttempts(0);
  }

  function backToCredentials() {
    setPendingCredentials(null);
    setSelecting(false);
    setCompanies([]);
    setPendingCompany("");
    setStatus("idle");
    setMessage("");
    attemptsReset();
  }

  const busy = status === "loading";
  const disabled = busy || !online || status === "mfa";
  const title = selecting ? t("auth.login.company_title") : status === "mfa" ? t("auth.login.mfa_title") : t("auth.login.submit");
  const description = selecting
    ? t("auth.login.company_description")
    : status === "mfa"
      ? t("auth.login.mfa_description")
      : t("auth.login.description");
  const submitLabel = selecting
    ? t("auth.login.submit_company")
    : status === "mfa"
      ? t("auth.login.submit_mfa")
      : t("auth.login.submit");

  return (
    <div class="cw-login-page grid min-h-screen grid-cols-1 lg:grid-cols-[1.1fr_1fr]">
      <section class="cw-login-brand flex flex-col justify-center gap-6 px-6 py-10 lg:px-16">
        <img
          src="/assets/brand/amparius-logo.svg"
          alt={t("auth.login.brand_alt")}
          width={240}
          height={176}
          class="h-auto w-56 rounded-lg bg-white/95 p-4 shadow-lg lg:w-64"
        />
        <div class="max-w-md text-white">
          <h2 class="text-2xl font-semibold tracking-tight lg:text-3xl">
            {t("auth.login.brand_title")}
          </h2>
          <p class="mt-2 text-sm text-white/80 lg:text-base">
            {t("auth.login.brand_description")}
          </p>
        </div>
        <ul class="hidden max-w-md gap-2 text-sm text-white/80 lg:grid">
          <li>{t("auth.login.brand_permissions")}</li>
          <li>{t("auth.login.brand_companies")}</li>
          <li>{t("auth.login.brand_audit")}</li>
        </ul>
      </section>

      <section class="flex items-center justify-center px-4 py-10 lg:px-10">
        <div data-slot="card" class="flex flex-col gap-6 rounded-xl border bg-card py-6 text-card-foreground w-full max-w-[400px] shadow-xl">
          <div data-slot="card-header" class="@container/card-header grid auto-rows-min grid-rows-[auto_auto] items-start gap-2 px-6 has-data-[slot=card-action]:grid-cols-[1fr_auto] [.border-b]:pb-6">
            <div class="flex items-center justify-between gap-2">
              <h1 class="text-xl font-semibold leading-none tracking-tight">{title}</h1>
              <button type="button" class="context-help-trigger" data-help="erp.login" aria-label={t("help.open_button")}>?</button>
            </div>
            <p class="text-sm text-muted-foreground">{description}</p>
          </div>

          <div data-slot="card-content" class="px-6">
            {sessionNotice && (
              <div role="status" class="cw-notice">
                {sessionNotice}
              </div>
            )}

            {!online && (
              <div
                role="status"
                class="cw-notice"
              >
                {t("auth.login.offline")}
              </div>
            )}

            <form onSubmit={submit} class="grid gap-4" noValidate>
              {selecting ? (
                <div class="grid gap-2">
                  <LoginLabel data-slot="label" class={labelClass} for="cw-company">{t("auth.login.company")}</LoginLabel>
                  <select
                    id="cw-company"
                    name="company"
                    class="h-9 w-full min-w-0 rounded-md border border-input bg-background px-3 text-sm shadow-xs outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-50"
                    disabled={disabled}
                    value={pendingCompany}
                    onChange={(e) => setPendingCompany(e.currentTarget.value)}
                  >
                    {companies.map((company) => {
                      const label = company.legalName || company.name || company.id;
                      return (
                        <option key={company.id} value={company.id}>
                          {company.cnpj ? `${label} — ${company.cnpj}` : label}
                        </option>
                      );
                    })}
                  </select>
                  <p class="text-xs text-muted-foreground">
                    {t("auth.login.company_hint")}
                  </p>
                </div>
              ) : (
                <>
                  <div class="grid gap-2">
                    <LoginLabel data-slot="label" class={labelClass} for="cw-email">{t("auth.login.email")}</LoginLabel>
                    <input data-slot="input" class={inputClass}
                      ref={emailRef}
                      id="cw-email"
                      name="email"
                      type="email"
                      autoComplete="email"
                      inputMode="email"
                      spellcheck={false}
                      placeholder="nome@empresa.com.br"
                      disabled={busy}
                      value={form.email}
                      onInput={(e) => setField("email", e.currentTarget.value)}
                    />
                  </div>

                  <div class="grid gap-2">
                    <LoginLabel data-slot="label" class={labelClass} for="cw-password">{t("auth.login.password")}</LoginLabel>
                    <input data-slot="input" class={inputClass}
                      id="cw-password"
                      name="password"
                      type="password"
                      autoComplete="current-password"
                      placeholder={t("auth.login.password_placeholder")}
                      disabled={busy}
                      value={form.password}
                      onInput={(e) => setField("password", e.currentTarget.value)}
                    />
                  </div>

                  <LoginLabel data-slot="label" class={labelClass}>
                    <input
                      type="checkbox"
                      checked={remember}
                      disabled={busy}
                      onChange={(event) => {
                        const checked = event.currentTarget.checked;
                        setRemember(checked);
                        if (!checked) rememberEmail("");
                      }}
                    />
                    {t("auth.login.remember")}
                  </LoginLabel>

                  {status === "mfa" && (
                    <div class="grid gap-2">
                      <LoginLabel data-slot="label" class={labelClass} for="cw-mfa">{t("auth.login.mfa")}</LoginLabel>
                      <input data-slot="input" class={inputClass}
                        ref={codeRef}
                        id="cw-mfa"
                        name="one-time-code"
                        type="text"
                        inputMode="numeric"
                        autoComplete="one-time-code"
                        placeholder="000000"
                        disabled
                        value={form.mfaCode}
                        onInput={(e) => setField("mfaCode", e.currentTarget.value)}
                      />
                      <p role="alert" class="text-xs font-medium text-amber-800">
                        {t("auth.login.mfa_disabled")}
                      </p>
                    </div>
                  )}
                </>
              )}

              {message && (
                <div class="grid gap-1" role="alert">
                  <p class="text-sm font-medium text-destructive">{message}</p>
                  {attempts >= ATTEMPTS_BEFORE_HINT && (
                    <p class="text-xs text-muted-foreground">{t("auth.login.attempts_hint")}</p>
                  )}
                </div>
              )}

              <button type="submit" data-slot="button" data-variant="default" data-size="default" class={buttonClass + " bg-primary text-primary-foreground hover:bg-primary/90 h-9 px-4 py-2 has-[>svg]:px-3 mt-1 w-full"} disabled={disabled || (selecting && !pendingCompany)}>
                {busy ? (
                  <>
                    <span
                      aria-hidden="true"
                      class="size-4 animate-spin rounded-full border-2 border-primary-foreground/40 border-t-primary-foreground"
                    />
                    {t("auth.login.loading")}
                  </>
                ) : (
                  submitLabel
                )}
              </button>

              {selecting && (
                <button type="button" data-slot="button" data-variant="ghost" data-size="default" class={buttonClass + " hover:bg-accent hover:text-accent-foreground dark:hover:bg-accent/50 h-9 px-4 py-2 has-[>svg]:px-3 w-full"} disabled={busy} onClick={backToCredentials}>
                  {t("auth.login.back")}
                </button>
              )}
            </form>
          </div>

          <div data-slot="card-footer" class="flex items-center justify-center px-6 [.border-t]:pt-6">
            <p class="text-xs text-muted-foreground">{t("auth.login.footer")}</p>
          </div>
        </div>
      </section>
    </div>
  );
}
