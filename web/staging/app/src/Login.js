// CW-01: shell visual novo sobre a sessão existente (auth-session.js) e o
// catálogo de erros (auth-catalog.js) — lógica reaproveitada sem reescrita.
// O retorno de `session.login` é sempre respeitado: sessão completa OU
// company_selection_required, que abre o seletor de empresa e reenvia com
// companyId (mesmo fluxo de web/staging/login.js, que a tela antiga já fazia).
import { h } from "preact";
import { useEffect, useState } from "preact/hooks";
import { createLoginFlow } from "./login-controller.js";

export function Login({ ctx, catalog, onAuthenticated }) {
  const [form, setForm] = useState({ email: "", password: "", mfaCode: "" });
  const [status, setStatus] = useState("idle"); // idle | loading | error | mfa
  const [selecting, setSelecting] = useState(false);
  const [message, setMessage] = useState("");
  const [companies, setCompanies] = useState([]);
  const [pendingCompany, setPendingCompany] = useState("");
  const [pendingCredentials, setPendingCredentials] = useState(null);
  const [online, setOnline] = useState(typeof navigator === "undefined" ? true : navigator.onLine);

  const flow = createLoginFlow(ctx.session);

  useEffect(() => {
    function on() {
      setOnline(true);
    }
    function off() {
      setOnline(false);
    }
    window.addEventListener("online", on);
    window.addEventListener("offline", off);
    return () => {
      window.removeEventListener("online", on);
      window.removeEventListener("offline", off);
    };
  }, []);

  async function submit(e) {
    e.preventDefault();
    if (!online) return;
    setStatus("loading");
    setMessage("");
    try {
      const result = await flow.submit({ email: form.email, password: form.password });
      if (result.status === "company_selection_required") {
        setPendingCredentials({ email: form.email, password: form.password });
        setCompanies(result.companies);
        setPendingCompany((result.companies[0] && result.companies[0].id) || "");
        setStatus("idle");
        setSelecting(true);
        return;
      }
      onAuthenticated(form.email);
    } catch (err) {
      handleAuthError(err);
    }
  }

  async function submitCompany(e) {
    e.preventDefault();
    if (!online || !pendingCredentials) return;
    setStatus("loading");
    setMessage("");
    try {
      const result = await flow.submit({
        email: pendingCredentials.email,
        password: pendingCredentials.password,
        companyId: pendingCompany,
      });
      if (result.status === "company_selection_required") {
        setCompanies(result.companies);
        setPendingCompany((result.companies[0] && result.companies[0].id) || "");
        setStatus("idle");
        return;
      }
      onAuthenticated(pendingCredentials.email);
    } catch (err) {
      handleAuthError(err);
    }
  }

  function backToCredentials() {
    setPendingCredentials(null);
    setSelecting(false);
    setCompanies([]);
    setPendingCompany("");
    setStatus("idle");
    setMessage("");
  }

  function handleAuthError(err) {
    const code = err && err.code;
    if (code === "MFA_REQUIRED") {
      setStatus("mfa");
      setMessage("");
    } else if (code === "MFA_INVALID") {
      setStatus("mfa");
      setMessage(catalogMessage(catalog, code));
    } else {
      setStatus("error");
      setMessage(catalogMessage(catalog, code) || "Credenciais inválidas.");
    }
  }

  if (selecting) {
    return h(
      "div",
      { class: "cw-login-page" },
      h(LoginBrandPanel),
      h(
        "form",
        { class: "cw-login-card", onSubmit: submitCompany },
        h("h1", { class: "cw-login-title" }, "Escolha a empresa"),
        h("p", { class: "cw-login-hint" }, "Este e-mail tem mais de uma empresa vinculada."),
        h("label", { for: "cw-company" }, "Empresa"),
        h(
          "select",
          {
            id: "cw-company",
            autofocus: true,
            disabled: status === "loading",
            value: pendingCompany,
            onChange: (e) => setPendingCompany(e.target.value),
          },
          companies.map((company) => {
            const label = company.legalName || company.name || company.id;
            return h(
              "option",
              { key: company.id, value: company.id },
              company.cnpj ? `${label} — ${company.cnpj}` : label,
            );
          }),
        ),
        message ? h("p", { role: "alert", class: "cw-error-text" }, message) : null,
        h(
          "button",
          { type: "submit", disabled: !online || !pendingCompany || status === "loading", class: "cw-login-submit" },
          status === "loading" ? h("span", { class: "cw-spinner", "aria-hidden": "true" }) : "Entrar na empresa",
        ),
        h("button", { type: "button", class: "cw-login-back", onClick: backToCredentials }, "Voltar"),
      ),
    );
  }

  return h(
    "div",
    { class: "cw-login-page" },
    h(LoginBrandPanel),
    h(
      "form",
      { class: "cw-login-card", onSubmit: submit },
      !online &&
        h(
          "div",
          { class: "cw-offline-banner", role: "status" },
          "Sem conexão. O login precisa de internet; o atendimento no balcão continua no aplicativo da loja.",
        ),
      h("label", { for: "cw-email" }, "E-mail"),
      h("input", {
        id: "cw-email",
        type: "email",
        autofocus: true,
        disabled: status === "loading",
        value: form.email,
        onInput: (e) => setForm(Object.assign({}, form, { email: e.target.value })),
      }),
      h("label", { for: "cw-password" }, "Senha"),
      h("input", {
        id: "cw-password",
        type: "password",
        disabled: status === "loading",
        value: form.password,
        onInput: (e) => setForm(Object.assign({}, form, { password: e.target.value })),
      }),
      status === "mfa" &&
        h(
          "div",
          null,
          h("label", { for: "cw-mfa" }, "Código"),
          h("input", {
            id: "cw-mfa",
            type: "text",
            value: form.mfaCode,
            onInput: (e) => setForm(Object.assign({}, form, { mfaCode: e.target.value })),
          }),
        ),
      status === "error" || (status === "mfa" && message) ? h("p", { role: "alert", class: "cw-error-text" }, message) : null,
      h(
        "button",
        { type: "submit", disabled: !online || status === "loading", class: "cw-login-submit" },
        status === "loading" ? h("span", { class: "cw-spinner", "aria-hidden": "true" }) : "Entrar",
      ),
    ),
  );
}

function LoginBrandPanel() {
  return h(
    "div",
    { class: "cw-login-brand" },
    h("img", {
      class: "cw-login-brand-logo",
      src: "/assets/brand/amparius-logo.svg",
      alt: "Amparius — Sistema Funerário e Cemiterial",
      width: 240,
      height: 176,
    }),
  );
}

function catalogMessage(catalog, code) {
  if (!catalog || !code) return "";
  if (typeof catalog.messageFor === "function") return catalog.messageFor(code);
  return catalog[code] || "";
}
