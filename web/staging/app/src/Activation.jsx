import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { Button } from "./components/ui/button";
import { Input } from "./components/ui/input";
import copy from "./locales/activation.pt-BR.json";

function PasswordField({ id, label, value, setValue, busy, error, errorRef }) {
  const [visible, setVisible] = useState(false);
  const input = useRef(null);
  return <div class="grid gap-2">
    <label for={id}>{label}</label>
    <Input ref={input} id={id} type={visible ? "text" : "password"} value={value}
      autocomplete="new-password" disabled={busy} aria-disabled={busy}
      aria-invalid={!!error} aria-describedby={error ? id + "-error" : undefined}
      onInput={event => setValue(event.currentTarget.value)} />
    <Button type="button" variant="outline" disabled={busy}
      aria-label={(visible ? copy.hide : copy.show) + " · " + label}
      onClick={() => { setVisible(!visible); input.current.focus(); }}>
      {visible ? copy.hide : copy.show}
    </Button>
    {error && <p ref={errorRef} id={id + "-error"} role="alert" tabIndex={-1}>
      <span aria-hidden="true">⚠ </span>{error}
    </p>}
  </div>;
}

export default function Activation({ token, session, onAuthenticated }) {
  const [password, setPassword] = useState("");
  const [confirmation, setConfirmation] = useState("");
  const [companies, setCompanies] = useState([]);
  const [busy, setBusy] = useState(false);
  const [screen, setScreen] = useState(token ? "" : "missing");
  const [error, setError] = useState(null);
  const pending = useRef(false);
  const heading = useRef(null);
  const errorRef = useRef(null);

  useLayoutEffect(() => {
    (errorRef.current || heading.current)?.focus();
  }, [screen, error, companies]);

  async function activate(companyId) {
    if (pending.current) return;
    pending.current = true;
    setBusy(true);
    try {
      const result = await session.completeActivation(token, password, companyId);
      if (result.status === "company_selection_required") {
        setError(null);
        setConfirmation("");
        if (result.companies.length) setCompanies(result.companies);
        else setScreen("unavailable");
      } else {
        setPassword("");
        setConfirmation("");
        onAuthenticated(result.user);
      }
    } catch (failure) {
      if (failure.code === "COMPANY_NOT_ALLOWED" && companies.length) {
        setError({ field: "company", message: copy.company });
      } else {
        setCompanies([]);
        setPassword("");
        setConfirmation("");
        // O contrato atual usa o mesmo código para corpo inválido e token inexistente.
        if (failure.code === "VALIDATION_ERROR" && failure.status === 400 && failure.message !== "dados inválidos") {
          setError({ field: "password", message: failure.message || copy.unavailable[1] });
        } else {
          const terminal = { VALIDATION_ERROR: "invalid", TOKEN_EXPIRED: "expired", TOKEN_ALREADY_USED: "used", TOKEN_INVALID: "invalid", INVALID_TOKEN: "invalid", COMPANY_NOT_ALLOWED: "companyDenied" };
          setError(null);
          setScreen(failure.status === 429 ? "limited" : terminal[failure.code] || "unavailable");
        }
      }
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  function submit(event) {
    event.preventDefault();
    if (password !== confirmation) {
      setError({ field: "confirmation", message: copy.mismatch });
      return;
    }
    void activate();
  }

  return <main class="min-h-screen grid place-items-center bg-background p-4 text-foreground" lang="pt-BR">
    <section class="grid w-full max-w-md gap-4 rounded-xl border bg-card p-6">
      <img src="/assets/brand/amparius-logo.svg" alt="Amparius" class="mx-auto w-36" />
      <h1 ref={heading} tabIndex={-1} role={screen ? "alert" : undefined} class="text-xl font-semibold">
        {screen ? copy[screen][0] : companies.length ? copy.choose : copy.title}
      </h1>
      {screen ? <>
        <p>{copy[screen][1]}</p>
        {screen === "used" && <a class="underline" href="/">{copy.login}</a>}
        {["limited", "unavailable"].includes(screen) &&
          <Button onClick={() => setScreen("")}>{copy.retry}</Button>}
      </> : companies.length ? <div class="grid gap-2" aria-busy={busy}>
        {error && <p role="alert" tabIndex={-1} ref={errorRef}>{error.message}</p>}
        {companies.map(company => <Button key={company.id} variant="outline"
          class="h-auto whitespace-normal" aria-disabled={busy} onClick={() => activate(company.id)}>
          {company.legalName} {company.cnpj}
        </Button>)}
        {busy && <p role="status">{copy.sending}</p>}
      </div> : <form class="grid gap-4" onSubmit={submit}>
        <PasswordField id="new-password" label={copy.password} value={password} setValue={setPassword}
          busy={busy} error={error?.field === "password" && error.message} errorRef={errorRef} />
        <PasswordField id="confirm-password" label={copy.confirmation} value={confirmation} setValue={setConfirmation}
          busy={busy} error={error?.field === "confirmation" && error.message} errorRef={errorRef} />
        <Button type="submit" aria-disabled={busy} aria-busy={busy}>
          {busy ? copy.sending : copy.submit}
        </Button>
      </form>}
    </section>
  </main>;
}
